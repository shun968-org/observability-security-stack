package platform

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// expectedMigrationVersions は、埋め込まれたマイグレーションのバージョンを
// ファイル名順に返す(seed.sql は含めない)。
func expectedMigrationVersions(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatalf("マイグレーションを読めない: %v", err)
	}
	var versions []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") || name == seedFileName {
			continue
		}
		versions = append(versions, strings.TrimSuffix(name, ".sql"))
	}
	return versions
}

// fakeMigrationDB は MigrationDB のフェイク。適用したバージョンを記録する。
type fakeMigrationDB struct {
	applied      map[string]bool
	calls        []string
	bodies       map[string]string
	ensureErr    error
	appliedErr   error
	applyErr     error
	ensureCalls  int
	appliedCalls int
}

func newFakeMigrationDB() *fakeMigrationDB {
	return &fakeMigrationDB{
		applied: map[string]bool{},
		bodies:  map[string]string{},
	}
}

func (f *fakeMigrationDB) EnsureSchemaMigrations(_ context.Context) error {
	f.ensureCalls++
	return f.ensureErr
}

func (f *fakeMigrationDB) AppliedVersions(_ context.Context) (map[string]bool, error) {
	f.appliedCalls++
	if f.appliedErr != nil {
		return nil, f.appliedErr
	}
	out := map[string]bool{}
	for k, v := range f.applied {
		out[k] = v
	}
	return out, nil
}

func (f *fakeMigrationDB) ApplyMigration(_ context.Context, version, sql string) error {
	f.calls = append(f.calls, version)
	if f.applyErr != nil {
		return f.applyErr
	}
	f.applied[version] = true
	f.bodies[version] = sql
	return nil
}

// fakeSQLExecutor は SQLExecutor のフェイク。実行した SQL を記録する。
type fakeSQLExecutor struct {
	queries []string
	err     error
}

func (f *fakeSQLExecutor) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.queries = append(f.queries, sql)
	return pgconn.CommandTag{}, f.err
}

func TestApplyMigrationsRecordsAndSkipsApplied(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db := newFakeMigrationDB()

	// Act: 1 回目は未適用のマイグレーションを適用する。
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("1 回目のマイグレーション適用に失敗した: %v", err)
	}
	firstCalls := append([]string(nil), db.calls...)

	// Assert: 埋め込まれたマイグレーションがファイル名順に 1 回ずつ適用され、記録される。
	// seed.sql はマイグレーションに含めない。
	wantVersions := expectedMigrationVersions(t)
	if strings.Join(firstCalls, ",") != strings.Join(wantVersions, ",") {
		t.Fatalf("マイグレーションがファイル名順に適用されるはず: want=%v got=%v", wantVersions, firstCalls)
	}
	for _, version := range wantVersions {
		if !db.applied[version] {
			t.Fatalf("適用済みのバージョン %s が記録されるはず", version)
		}
	}
	body := db.bodies["0001_init"]
	for _, want := range []string{"schema_migrations", "CREATE TABLE IF NOT EXISTS users", "CREATE TABLE IF NOT EXISTS user_groups"} {
		if !strings.Contains(body, want) {
			t.Fatalf("0001_init.sql に %q が含まれるはず", want)
		}
	}
	if !strings.Contains(db.bodies["0002_users_updated_at_trigger"], "CREATE TRIGGER users_set_updated_at") {
		t.Fatal("0002 のマイグレーションに updated_at のトリガーが含まれるはず")
	}
	if db.ensureCalls != 1 {
		t.Fatalf("schema_migrations の用意は 1 回のはず: got %d", db.ensureCalls)
	}

	// Act: 2 回目(再起動を想定)は適用済みなので何も適用しない。
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("2 回目のマイグレーション適用に失敗した: %v", err)
	}

	// Assert
	if len(db.calls) != len(wantVersions) {
		t.Fatalf("適用済みのマイグレーションは二重に適用しないはず: got %v", db.calls)
	}
}

func TestApplyMigrationsErrors(t *testing.T) {
	boom := errors.New("テスト用のエラー")

	cases := []struct {
		name    string
		db      *fakeMigrationDB
		wantErr string
	}{
		{
			name:    "schema_migrations の用意に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.ensureErr = boom; return d }(),
			wantErr: "schema_migrations テーブルの作成に失敗した",
		},
		{
			name:    "適用済みの取得に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.appliedErr = boom; return d }(),
			wantErr: "適用済みのマイグレーションの取得に失敗した",
		},
		{
			name:    "マイグレーションの適用に失敗する",
			db:      func() *fakeMigrationDB { d := newFakeMigrationDB(); d.applyErr = boom; return d }(),
			wantErr: "マイグレーション 0001_init.sql の適用に失敗した",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			err := ApplyMigrations(context.Background(), tc.db)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーになるはず: got %v", tc.wantErr, err)
			}
		})
	}
}

func TestApplySeedExecutesSeedSQL(t *testing.T) {
	// Arrange
	exec := &fakeSQLExecutor{}

	// Act
	if err := ApplySeed(context.Background(), exec); err != nil {
		t.Fatalf("seed の適用に失敗した: %v", err)
	}

	// Assert
	if len(exec.queries) != 1 {
		t.Fatalf("seed を 1 回実行するはず: got %d", len(exec.queries))
	}
	sql := exec.queries[0]
	for _, want := range []string{
		"admin@example.com", "manager@example.com", "operator@example.com", "viewer@example.com",
		"ON CONFLICT", "DO NOTHING",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("seed.sql に %q が含まれるはず", want)
		}
	}
}

func TestApplySeedError(t *testing.T) {
	// Arrange
	exec := &fakeSQLExecutor{err: errors.New("テスト用のエラー")}

	// Act
	err := ApplySeed(context.Background(), exec)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "seed の適用に失敗した") {
		t.Fatalf("seed の適用エラーになるはず: got %v", err)
	}
}

// setupPGPool は、TEST_DATABASE_DSN があれば実際の Postgres に接続してプールを返す。
// 無ければ統合テストを飛ばす。
func setupPGPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("Postgres に接続できない: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Postgres に ping できない: %v", err)
	}
	return pool
}

// setupPGPoolWithSchema は、TEST_DATABASE_DSN があれば接続してマイグレーションを適用し、
// users を空にしたプールを返す。無ければ統合テストを飛ばす。
func setupPGPoolWithSchema(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := setupPGPool(t)
	ctx := context.Background()
	// マイグレーションでテーブルを用意する(すでに適用済みなら何もしない)。
	if err := ApplyMigrations(ctx, NewPGMigrationDB(pool)); err != nil {
		t.Fatalf("マイグレーションを適用できない: %v", err)
	}
	// TEST_DATABASE_DSN はテスト専用の DB を指す前提で、毎回空にしてから始める。
	// user_groups は ON DELETE CASCADE なので users を空にすれば所属も消える。
	if _, err := pool.Exec(ctx, `TRUNCATE users CASCADE`); err != nil {
		t.Fatalf("users を空にできない: %v", err)
	}
	return pool
}

// seedUser は seed で入ったユーザのロールと所属グループ。
type seedUser struct {
	Role   string
	Groups []string
}

// getSeedUser は users と user_groups からユーザのロールと所属グループを読む。
func getSeedUser(ctx context.Context, pool *pgxpool.Pool, email string) (seedUser, error) {
	var u seedUser
	if err := pool.QueryRow(ctx, `SELECT role FROM users WHERE email = $1`, email).Scan(&u.Role); err != nil {
		return seedUser{}, err
	}
	rows, err := pool.Query(ctx,
		`SELECT group_name FROM user_groups WHERE email = $1 ORDER BY group_name`, email)
	if err != nil {
		return seedUser{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var group string
		if err := rows.Scan(&group); err != nil {
			return seedUser{}, err
		}
		u.Groups = append(u.Groups, group)
	}
	return u, rows.Err()
}

func TestPGApplyMigrationsRecordsAndDoesNotReapply(t *testing.T) {
	// Arrange: テーブルを消したまっさらな DB を用意する。
	pool := setupPGPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS user_groups, users, schema_migrations CASCADE`); err != nil {
		t.Fatalf("テーブルを消せない: %v", err)
	}
	db := NewPGMigrationDB(pool)

	// Act: 1 回目
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("1 回目のマイグレーション適用に失敗した: %v", err)
	}

	// Assert: 埋め込まれたマイグレーションがすべて記録され、テーブルができる。
	var version string
	if err := pool.QueryRow(ctx, `SELECT version FROM schema_migrations WHERE version = '0001_init'`).Scan(&version); err != nil {
		t.Fatalf("0001_init が記録されるはず: %v", err)
	}
	wantVersions := expectedMigrationVersions(t)
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(wantVersions) {
		t.Fatalf("schema_migrations は %d 行のはず: n=%d err=%v", len(wantVersions), n, err)
	}
	if _, err := pool.Exec(ctx, `SELECT count(*) FROM users`); err != nil {
		t.Fatalf("users テーブルができるはず: %v", err)
	}
	if _, err := pool.Exec(ctx, `SELECT count(*) FROM user_groups`); err != nil {
		t.Fatalf("user_groups テーブルができるはず: %v", err)
	}

	// Act: 2 回目(再起動を想定)
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("2 回目のマイグレーション適用に失敗した: %v", err)
	}

	// Assert: 二重に記録しない。
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(wantVersions) {
		t.Fatalf("再適用しても schema_migrations は %d 行のはず: n=%d err=%v", len(wantVersions), n, err)
	}
}

func TestPGApplySeedIdempotent(t *testing.T) {
	// Arrange
	pool := setupPGPoolWithSchema(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE users CASCADE`); err != nil {
		t.Fatalf("users を空にできない: %v", err)
	}

	// Act: 2 回適用してもエラーにならない(冪等)。
	if err := ApplySeed(ctx, pool); err != nil {
		t.Fatalf("1 回目の seed 適用に失敗した: %v", err)
	}
	if err := ApplySeed(ctx, pool); err != nil {
		t.Fatalf("2 回目の seed 適用に失敗した: %v", err)
	}

	// Assert: 期待した 4 人とグループ所属が重複せずに入る。
	want := map[string]struct {
		role   string
		groups []string
	}{
		"admin@example.com":    {"admin", []string{}},
		"manager@example.com":  {"manager", []string{"sales"}},
		"operator@example.com": {"operator", []string{"sales"}},
		"viewer@example.com":   {"viewer", []string{"sales", "support"}},
	}
	for email, w := range want {
		u, err := getSeedUser(ctx, pool, email)
		if err != nil {
			t.Fatalf("seed のユーザ %s が入っているはず: %v", email, err)
		}
		if u.Role != w.role {
			t.Fatalf("%s のロールが違う: got %s want %s", email, u.Role, w.role)
		}
		if len(u.Groups) != len(w.groups) {
			t.Fatalf("%s のグループが違う: got %v want %v", email, u.Groups, w.groups)
		}
		for i := range w.groups {
			if u.Groups[i] != w.groups[i] {
				t.Fatalf("%s のグループが違う: got %v want %v", email, u.Groups, w.groups)
			}
		}
	}
	var users, groups int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		t.Fatalf("users を数えられない: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_groups`).Scan(&groups); err != nil {
		t.Fatalf("user_groups を数えられない: %v", err)
	}
	if users != 4 || groups != 4 {
		t.Fatalf("重複せず 4 人・4 所属のはず: users=%d groups=%d", users, groups)
	}
}
