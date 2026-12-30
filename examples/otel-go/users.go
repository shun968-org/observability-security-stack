package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound は、ユーザやグループの所属が見つからないことを表す。
var ErrNotFound = errors.New("見つからない")

// User は users テーブルの 1 行と、所属グループの一覧。
type User struct {
	Email     string    `json:"email"`
	Role      Role      `json:"role"`
	Groups    []string  `json:"groups"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// UserStore はユーザとグループ所属の保存先。テストではメモリ実装、本番では Postgres 実装を使う。
type UserStore interface {
	// Get は email のユーザを所属グループつきで返す。なければ ErrNotFound。
	Get(ctx context.Context, email string) (User, error)
	// List はすべてのユーザを email 順で返す。
	List(ctx context.Context) ([]User, error)
	// Upsert は email がなければ登録し、あればロールを変更する。所属グループは変えない。
	Upsert(ctx context.Context, email string, role Role) error
	// Delete は email のユーザと所属を消す。なければ ErrNotFound。
	Delete(ctx context.Context, email string) error
	// CountAdmins は admin の人数を返す。最後の admin を守るのに使う。
	CountAdmins(ctx context.Context) (int, error)
	// AddToGroup はユーザをグループに追加する。すでに所属していてもエラーにしない。
	AddToGroup(ctx context.Context, email, group string) error
	// RemoveFromGroup はユーザをグループから外す。所属していなければ ErrNotFound。
	RemoveFromGroup(ctx context.Context, email, group string) error
	// IsMember はユーザがグループに所属しているかを返す。
	IsMember(ctx context.Context, email, group string) (bool, error)
}

// normalizeEmail は、保存と検索で同じ表記になるようにそろえる。
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// memoryUserStore は UserStore のメモリ実装。DB_HOST が空のローカル実行とテストで使う。
type memoryUserStore struct {
	mu     sync.RWMutex
	users  map[string]User
	groups map[string]map[string]struct{}
}

// newMemoryUserStore は空のメモリ実装を作る。initialAdmin が空でなければ admin として入れる。
// 初期 admin はグループに所属しない。
func newMemoryUserStore(initialAdmin string) *memoryUserStore {
	s := &memoryUserStore{
		users:  make(map[string]User),
		groups: make(map[string]map[string]struct{}),
	}
	if email := normalizeEmail(initialAdmin); email != "" {
		now := time.Now().UTC()
		s.users[email] = User{Email: email, Role: RoleAdmin, CreatedAt: now, UpdatedAt: now}
	}
	return s
}

// sortedGroups は、email の所属グループを並べたスライスを返す。呼び出し側でロックを取ること。
func (s *memoryUserStore) sortedGroups(email string) []string {
	out := make([]string, 0, len(s.groups[email]))
	for g := range s.groups[email] {
		out = append(out, g)
	}
	sort.Strings(out)
	return out
}

func (s *memoryUserStore) Get(_ context.Context, email string) (User, error) {
	email = normalizeEmail(email)
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[email]
	if !ok {
		return User{}, ErrNotFound
	}
	u.Groups = s.sortedGroups(email)
	return u, nil
}

func (s *memoryUserStore) List(_ context.Context) ([]User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.users))
	for email, u := range s.users {
		u.Groups = s.sortedGroups(email)
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (s *memoryUserStore) Upsert(_ context.Context, email string, role Role) error {
	email = normalizeEmail(email)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[email]
	if !ok {
		u = User{Email: email, CreatedAt: now}
	}
	u.Role = role
	u.UpdatedAt = now
	s.users[email] = u
	return nil
}

func (s *memoryUserStore) Delete(_ context.Context, email string) error {
	email = normalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[email]; !ok {
		return ErrNotFound
	}
	delete(s.users, email)
	// user_groups は ON DELETE CASCADE なので、所属も一緒に消える。
	delete(s.groups, email)
	return nil
}

func (s *memoryUserStore) CountAdmins(_ context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, u := range s.users {
		if u.Role == RoleAdmin {
			n++
		}
	}
	return n, nil
}

func (s *memoryUserStore) AddToGroup(_ context.Context, email, group string) error {
	email = normalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[email]; !ok {
		return ErrNotFound
	}
	if s.groups[email] == nil {
		s.groups[email] = make(map[string]struct{})
	}
	s.groups[email][group] = struct{}{}
	return nil
}

func (s *memoryUserStore) RemoveFromGroup(_ context.Context, email, group string) error {
	email = normalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.groups[email][group]; !ok {
		return ErrNotFound
	}
	delete(s.groups[email], group)
	return nil
}

func (s *memoryUserStore) IsMember(_ context.Context, email, group string) (bool, error) {
	email = normalizeEmail(email)
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.groups[email][group]
	return ok, nil
}

// pgUserStore は UserStore の Postgres 実装。
type pgUserStore struct {
	pool *pgxpool.Pool
}

func (s *pgUserStore) Get(ctx context.Context, email string) (User, error) {
	email = normalizeEmail(email)
	var u User
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT email, role, created_at, updated_at FROM users WHERE email = $1`, email,
	).Scan(&u.Email, &role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.Role = Role(role)
	u.Groups, err = s.groupsOf(ctx, email)
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// groupsOf は、email の所属グループを並べて返す。
func (s *pgUserStore) groupsOf(ctx context.Context, email string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT group_name FROM user_groups WHERE email = $1 ORDER BY group_name`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *pgUserStore) List(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT email, role, created_at, updated_at FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	index := map[string]int{}
	for rows.Next() {
		var u User
		var role string
		if err := rows.Scan(&u.Email, &role, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Role = Role(role)
		u.Groups = []string{}
		index[u.Email] = len(out)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	groupRows, err := s.pool.Query(ctx,
		`SELECT email, group_name FROM user_groups ORDER BY email, group_name`)
	if err != nil {
		return nil, err
	}
	defer groupRows.Close()
	for groupRows.Next() {
		var email, g string
		if err := groupRows.Scan(&email, &g); err != nil {
			return nil, err
		}
		if i, ok := index[email]; ok {
			out[i].Groups = append(out[i].Groups, g)
		}
	}
	return out, groupRows.Err()
}

func (s *pgUserStore) Upsert(ctx context.Context, email string, role Role) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (email, role) VALUES ($1, $2)
		 ON CONFLICT (email) DO UPDATE SET role = EXCLUDED.role, updated_at = now()`,
		normalizeEmail(email), string(role))
	return err
}

func (s *pgUserStore) Delete(ctx context.Context, email string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, normalizeEmail(email))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *pgUserStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'admin'`).Scan(&n)
	return n, err
}

func (s *pgUserStore) AddToGroup(ctx context.Context, email, group string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO user_groups (email, group_name) VALUES ($1, $2)
		 ON CONFLICT (email, group_name) DO NOTHING`,
		normalizeEmail(email), group)
	return err
}

func (s *pgUserStore) RemoveFromGroup(ctx context.Context, email, group string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM user_groups WHERE email = $1 AND group_name = $2`,
		normalizeEmail(email), group)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *pgUserStore) IsMember(ctx context.Context, email, group string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM user_groups WHERE email = $1 AND group_name = $2)`,
		normalizeEmail(email), group).Scan(&ok)
	return ok, err
}

// createUsersTable は users テーブルを無ければ作る。
const createUsersTable = `CREATE TABLE IF NOT EXISTS users (
	email TEXT PRIMARY KEY,
	role TEXT NOT NULL CHECK (role IN ('admin','manager','operator','viewer')),
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// createUserGroupsTable は user_groups テーブルを無ければ作る。
// 1 人は 0 個以上のグループに所属できる。ユーザを消すと所属も消える。
const createUserGroupsTable = `CREATE TABLE IF NOT EXISTS user_groups (
	email TEXT NOT NULL REFERENCES users(email) ON DELETE CASCADE,
	group_name TEXT NOT NULL,
	PRIMARY KEY (email, group_name)
)`

// dbSecret は Secrets Manager のシークレット JSON のうち、接続に使う項目。
type dbSecret struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// openUserStore は環境変数からユーザの保存先を用意する。
// DB_HOST が空なら DB を使わずメモリ実装にフォールバックする。
// 戻り値の close は、終了時に接続を閉じるために呼ぶ。
func openUserStore(ctx context.Context) (UserStore, func(), error) {
	host := strings.TrimSpace(os.Getenv("DB_HOST"))
	initialAdmin := normalizeEmail(os.Getenv("INITIAL_ADMIN_EMAIL"))

	if host == "" {
		slog.Info("DB_HOST が空なのでメモリのユーザストアを使う")
		return newMemoryUserStore(initialAdmin), func() {}, nil
	}

	pool, err := connectDB(ctx, host)
	if err != nil {
		return nil, nil, err
	}
	store, err := initPostgresStore(ctx, pool, initialAdmin)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return store, pool.Close, nil
}

// initPostgresStore は users と user_groups のテーブルを作り、必要なら初期 admin を入れる。
func initPostgresStore(ctx context.Context, pool *pgxpool.Pool, initialAdmin string) (*pgUserStore, error) {
	if _, err := pool.Exec(ctx, createUsersTable); err != nil {
		return nil, fmt.Errorf("users テーブルの作成に失敗した: %w", err)
	}
	if _, err := pool.Exec(ctx, createUserGroupsTable); err != nil {
		return nil, fmt.Errorf("user_groups テーブルの作成に失敗した: %w", err)
	}

	// users が 0 件のときだけ、最初の admin を登録する(グループなし)。
	if initialAdmin != "" {
		if _, err := pool.Exec(ctx,
			`INSERT INTO users (email, role)
			 SELECT $1, 'admin'
			 WHERE NOT EXISTS (SELECT 1 FROM users)
			 ON CONFLICT (email) DO NOTHING`,
			initialAdmin,
		); err != nil {
			return nil, fmt.Errorf("初期 admin の登録に失敗した: %w", err)
		}
	}

	return &pgUserStore{pool: pool}, nil
}

// connectDB は Secrets Manager からマスターユーザーのシークレットを取得して pgxpool で接続する。
func connectDB(ctx context.Context, host string) (*pgxpool.Pool, error) {
	secretARN := strings.TrimSpace(os.Getenv("DB_SECRET_ARN"))
	if secretARN == "" {
		return nil, errors.New("DB_SECRET_ARN が設定されていない")
	}
	dbName := strings.TrimSpace(os.Getenv("DB_NAME"))

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("AWS の設定の読み込みに失敗した: %w", err)
	}
	client := secretsmanager.NewFromConfig(cfg)
	out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretARN),
	})
	if err != nil {
		return nil, fmt.Errorf("シークレットの取得に失敗した: %w", err)
	}
	if out.SecretString == nil {
		return nil, errors.New("シークレットに文字列がない")
	}
	var secret dbSecret
	if err := json.Unmarshal([]byte(*out.SecretString), &secret); err != nil {
		return nil, fmt.Errorf("シークレットの JSON を解釈できない: %w", err)
	}
	if secret.Username == "" || secret.Password == "" {
		return nil, errors.New("シークレットに username か password がない")
	}

	pool, err := pgxpool.New(ctx, buildDSN(host, dbName, secret.Username, secret.Password))
	if err != nil {
		return nil, fmt.Errorf("DB の設定に失敗した: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("DB への接続に失敗した: %w", err)
	}
	return pool, nil
}

// buildDSN は pgx に渡す接続文字列を作る。SSL は必須(sslmode=require)。
func buildDSN(host, dbName, user, password string) string {
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "5432")
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   host,
		Path:   "/" + dbName,
	}
	q := u.Query()
	q.Set("sslmode", "require")
	u.RawQuery = q.Encode()
	return u.String()
}
