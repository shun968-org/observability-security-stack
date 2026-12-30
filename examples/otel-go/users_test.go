package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	t.Setenv("DB_HOST", "db.example.com")
	t.Setenv("DB_SECRET_ARN", "")
	_, closeStore, err := openUserStore(context.Background())
	if err == nil {
		closeStore()
		t.Fatal("DB_HOST があるのに DB_SECRET_ARN が無ければエラーになるはず")
	}
	if !strings.Contains(err.Error(), "DB_SECRET_ARN") {
		t.Fatalf("DB_SECRET_ARN のエラーのはず: got %v", err)
	}
}
