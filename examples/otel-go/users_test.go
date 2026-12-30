package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBuildDSN(t *testing.T) {
	cases := []struct {
		name           string
		host, dbName   string
		user, password string
		wantHost       string
		wantPath       string
		wantUserinfo   string
	}{
		{
			name:         "ポートがなければ 5432 を足す",
			host:         "db.example.com",
			dbName:       "orders",
			user:         "app",
			password:     "secret",
			wantHost:     "db.example.com:5432",
			wantPath:     "/orders",
			wantUserinfo: "app:secret",
		},
		{
			name:         "ポートがあればそのまま",
			host:         "db.example.com:6543",
			dbName:       "orders",
			user:         "app",
			password:     "secret",
			wantHost:     "db.example.com:6543",
			wantPath:     "/orders",
			wantUserinfo: "app:secret",
		},
		{
			name:         "記号を含むパスワードは URL エンコードされる",
			host:         "db.example.com",
			dbName:       "orders",
			user:         "app",
			password:     "p@ss/w:rd",
			wantHost:     "db.example.com:5432",
			wantPath:     "/orders",
			wantUserinfo: "app:p%40ss%2Fw%3Ard",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := buildDSN(tc.host, tc.dbName, tc.user, tc.password)
			if !strings.HasPrefix(dsn, "postgres://") {
				t.Fatalf("postgres:// で始まるはず: %s", dsn)
			}
			if !strings.Contains(dsn, "@"+tc.wantHost+tc.wantPath) {
				t.Fatalf("ホストと DB 名が合わない: %s", dsn)
			}
			if !strings.Contains(dsn, tc.wantUserinfo+"@") {
				t.Fatalf("ユーザ名とパスワードが合わない: %s", dsn)
			}
			if !strings.Contains(dsn, "sslmode=require") {
				t.Fatalf("sslmode=require が付くはず: %s", dsn)
			}
		})
	}
}

// fakeSecretsManager は、Secrets Manager の GetSecretValue に返す偽のサーバー。
// 環境変数 AWS_ENDPOINT_URL_SECRETS_MANAGER でこのサーバーに向ける。
func fakeSecretsManager(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// setFakeAWSEnv は、偽の Secrets Manager を使うための環境変数を設定する。
func setFakeAWSEnv(t *testing.T, endpoint string) {
	t.Helper()
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_CONFIG_FILE", "/dev/null")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/dev/null")
	t.Setenv("AWS_ENDPOINT_URL_SECRETS_MANAGER", endpoint)
	t.Setenv("DB_SECRET_ARN", "arn:aws:secretsmanager:us-east-1:123456789012:secret:test")
	t.Setenv("DB_NAME", "orders")
}

func TestConnectDBSecretErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{
			name:    "JSON が壊れている",
			status:  http.StatusOK,
			body:    `{"SecretString":"not-json"}`,
			wantErr: "シークレットの JSON を解釈できない",
		},
		{
			name:    "password がない",
			status:  http.StatusOK,
			body:    `{"SecretString":"{\"username\":\"app\"}"}`,
			wantErr: "シークレットに username か password がない",
		},
		{
			name:    "SecretString がない",
			status:  http.StatusOK,
			body:    `{"SecretBinary":"aGVsbG8="}`,
			wantErr: "シークレットに文字列がない",
		},
		{
			name:    "取得に失敗する",
			status:  http.StatusBadRequest,
			body:    `{"__type":"ResourceNotFoundException","message":"not found"}`,
			wantErr: "シークレットの取得に失敗した",
		},
		{
			name:    "接続に失敗する",
			status:  http.StatusOK,
			body:    `{"SecretString":"{\"username\":\"app\",\"password\":\"secret\"}"}`,
			wantErr: "DB への接続に失敗した",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeSecretsManager(t, tc.status, tc.body)
			setFakeAWSEnv(t, srv.URL)
			// どのケースでも接続先は使われないポートにする。
			_, err := connectDB(context.Background(), "127.0.0.1:1")
			if err == nil {
				t.Fatal("エラーになるはず")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーのはず: got %v", tc.wantErr, err)
			}
		})
	}
}

func TestConnectDBRequiresSecretARN(t *testing.T) {
	t.Setenv("DB_SECRET_ARN", "")
	_, err := connectDB(context.Background(), "db.example.com")
	if err == nil || !strings.Contains(err.Error(), "DB_SECRET_ARN") {
		t.Fatalf("DB_SECRET_ARN が無いとエラーになるはず: got %v", err)
	}
}

func TestMemoryUserStore(t *testing.T) {
	ctx := context.Background()
	s := newMemoryUserStore("Initial@Example.com")

	// 初期 admin はグループなしで入る。
	u, err := s.Get(ctx, "initial@example.com")
	if err != nil {
		t.Fatalf("初期 admin が入っているはず: %v", err)
	}
	if u.Role != RoleAdmin || len(u.Groups) != 0 {
		t.Fatalf("初期 admin の内容が違う: %+v", u)
	}
	if _, err := s.Get(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録の取得は ErrNotFound のはず: got %v", err)
	}

	// Upsert と List(メール順)。
	if err := s.Upsert(ctx, "bob@example.com", RoleOperator); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	users, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List できない: %v", err)
	}
	if len(users) != 2 || users[0].Email != "bob@example.com" || users[1].Email != "initial@example.com" {
		t.Fatalf("email 順に 2 人返るはず: %+v", users)
	}

	// グループの追加・重複・確認・削除。
	if err := s.AddToGroup(ctx, "nobody@example.com", "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録ユーザのグループ追加は ErrNotFound のはず: got %v", err)
	}
	for _, g := range []string{"g2", "g1", "g1"} {
		if err := s.AddToGroup(ctx, "bob@example.com", g); err != nil {
			t.Fatalf("AddToGroup(%q) できない: %v", g, err)
		}
	}
	if ok, err := s.IsMember(ctx, "bob@example.com", "g1"); err != nil || !ok {
		t.Fatalf("g1 に所属しているはず: ok=%v err=%v", ok, err)
	}
	if ok, err := s.IsMember(ctx, "bob@example.com", "g3"); err != nil || ok {
		t.Fatalf("g3 には所属していないはず: ok=%v err=%v", ok, err)
	}
	u, err = s.Get(ctx, "bob@example.com")
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
		t.Fatalf("所属グループが並んで返るはず: %+v", u.Groups)
	}
	if err := s.RemoveFromGroup(ctx, "bob@example.com", "g3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("所属していないグループの削除は ErrNotFound のはず: got %v", err)
	}
	if err := s.RemoveFromGroup(ctx, "bob@example.com", "g1"); err != nil {
		t.Fatalf("RemoveFromGroup できない: %v", err)
	}
	if ok, _ := s.IsMember(ctx, "bob@example.com", "g1"); ok {
		t.Fatal("g1 から抜けているはず")
	}

	// admin の人数と削除(所属も一緒に消える)。
	if n, err := s.CountAdmins(ctx); err != nil || n != 1 {
		t.Fatalf("admin は 1 人のはず: n=%d err=%v", n, err)
	}
	if err := s.Delete(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録ユーザの削除は ErrNotFound のはず: got %v", err)
	}
	if err := s.Delete(ctx, "bob@example.com"); err != nil {
		t.Fatalf("Delete できない: %v", err)
	}
	if ok, _ := s.IsMember(ctx, "bob@example.com", "g2"); ok {
		t.Fatal("ユーザを消すと所属も消えるはず")
	}
	if _, err := s.Get(ctx, "bob@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("削除したユーザの取得は ErrNotFound のはず: got %v", err)
	}
	if n, _ := s.CountAdmins(ctx); n != 1 {
		t.Fatalf("admin は 1 人のままのはず: n=%d", n)
	}
}

func TestOpenUserStoreRequiresSecretARNWhenHostIsSet(t *testing.T) {
	// Arrange
	t.Setenv("DATABASE_DSN", "")
	t.Setenv("DB_HOST", "db.example.com")
	t.Setenv("DB_SECRET_ARN", "")

	// Act
	_, closeStore, err := openUserStore(context.Background(), false)

	// Assert
	if err == nil {
		closeStore()
		t.Fatal("DB_HOST があるのに DB_SECRET_ARN が無ければエラーになるはず")
	}
	if !strings.Contains(err.Error(), "DB_SECRET_ARN") {
		t.Fatalf("DB_SECRET_ARN のエラーのはず: got %v", err)
	}
}

func TestConnectWithDSNError(t *testing.T) {
	cases := []struct {
		name    string
		dsn     string
		wantErr string
	}{
		{
			name:    "接続に失敗する",
			dsn:     "postgres://postgres:postgres@127.0.0.1:1/postgres?sslmode=disable",
			wantErr: "DB への接続に失敗した",
		},
		{
			name:    "DSN が壊れている",
			dsn:     "not-a-dsn",
			wantErr: "DB の設定に失敗した",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := connectWithDSN(context.Background(), tc.dsn)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーになるはず: got %v", tc.wantErr, err)
			}
		})
	}
}

func TestOpenUserStoreDatabaseDSNError(t *testing.T) {
	// Arrange: DATABASE_DSN が DB_HOST より優先されることを、DB_HOST が空でも試す。
	t.Setenv("DATABASE_DSN", "postgres://postgres:postgres@127.0.0.1:1/postgres?sslmode=disable")
	t.Setenv("DB_HOST", "")

	// Act
	_, _, err := openUserStore(context.Background(), false)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "DB への接続に失敗した") {
		t.Fatalf("DATABASE_DSN で接続を試みて失敗するはず: got %v", err)
	}
}

func TestOpenUserStoreUsesDatabaseDSN(t *testing.T) {
	// Arrange: TEST_DATABASE_DSN があるときだけ実行する。
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	// DB_HOST は使われないポートにして、DATABASE_DSN が優先されることを確かめる。
	t.Setenv("DATABASE_DSN", dsn)
	t.Setenv("DB_HOST", "127.0.0.1:1")
	t.Setenv("DB_SECRET_ARN", "")
	t.Setenv("INITIAL_ADMIN_EMAIL", "")

	// Act
	store, closeStore, err := openUserStore(context.Background(), false)
	if err != nil {
		t.Fatalf("DATABASE_DSN で接続できるはず: %v", err)
	}
	defer closeStore()

	// Assert: Postgres 実装が使われ、読み書きできる。
	ctx := context.Background()
	email := fmt.Sprintf("dsn-test-%d@example.com", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = store.Delete(context.Background(), email)
	})
	if err := store.Upsert(ctx, email, RoleViewer); err != nil {
		t.Fatalf("Postgres 実装に Upsert できない: %v", err)
	}
	u, err := store.Get(ctx, email)
	if err != nil || u.Role != RoleViewer {
		t.Fatalf("Postgres 実装から Get できるはず: u=%+v err=%v", u, err)
	}
}

func TestResolveEmail(t *testing.T) {
	cases := []struct {
		name     string
		header   string
		devEmail string
		want     string
		wantErr  bool
	}{
		{
			name:     "ヘッダがあればヘッダを使う",
			header:   oidcHeader("Header@Example.com"),
			devEmail: "dev@example.com",
			want:     "header@example.com",
		},
		{
			name:     "ヘッダが壊れていれば devEmail があってもエラー",
			header:   "not-a-jwt",
			devEmail: "dev@example.com",
			wantErr:  true,
		},
		{
			name:     "ヘッダがなく devEmail があれば devEmail を使う",
			devEmail: "Dev@Example.com",
			want:     "dev@example.com",
		},
		{
			name:    "どちらもなければエラー",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got, err := resolveEmail(tc.header, tc.devEmail)

			// Assert
			if tc.wantErr {
				if err == nil {
					t.Fatalf("エラーになるはず: got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("エラーにならないはず: %v", err)
			}
			if got != tc.want {
				t.Fatalf("email が違う: got %q want %q", got, tc.want)
			}
		})
	}
}
