package platform

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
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
			_, err := ConnectDB(context.Background(), "127.0.0.1:1")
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
	_, err := ConnectDB(context.Background(), "db.example.com")
	if err == nil || !strings.Contains(err.Error(), "DB_SECRET_ARN") {
		t.Fatalf("DB_SECRET_ARN が無いとエラーになるはず: got %v", err)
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
			_, err := ConnectWithDSN(context.Background(), tc.dsn)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーになるはず: got %v", tc.wantErr, err)
			}
		})
	}
}

// sequenceFetcher は、呼ばれるたびに次のシークレット文字列を返す secretFetcher のフェイク。
// ローテーションで値が替わった状態を作る。
type sequenceFetcher struct {
	secrets []string
	calls   int
}

func (f *sequenceFetcher) SecretString(context.Context, string) (string, error) {
	if f.calls >= len(f.secrets) {
		return "", errors.New("シークレットの取得に失敗した")
	}
	s := f.secrets[f.calls]
	f.calls++
	return s, nil
}

func TestRefreshCredentialsUsesLatestSecret(t *testing.T) {
	// Arrange
	fetcher := &sequenceFetcher{secrets: []string{
		`{"username":"app","password":"old"}`,
		`{"username":"app","password":"new"}`,
	}}
	refresh := refreshCredentials(fetcher, "arn:test")
	first, second := &pgx.ConnConfig{}, &pgx.ConnConfig{}

	// Act
	err1 := refresh(context.Background(), first)
	err2 := refresh(context.Background(), second)

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatalf("エラーにならないはず: %v, %v", err1, err2)
	}
	if first.User != "app" || first.Password != "old" {
		t.Fatalf("1 回目は old のはず: %s / %s", first.User, first.Password)
	}
	if second.User != "app" || second.Password != "new" {
		t.Fatalf("2 回目は new のはず: %s / %s", second.User, second.Password)
	}
}

func TestRefreshCredentialsReturnsFetchError(t *testing.T) {
	// Arrange
	refresh := refreshCredentials(&sequenceFetcher{}, "arn:test")

	// Act
	err := refresh(context.Background(), &pgx.ConnConfig{})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "シークレットの取得に失敗した") {
		t.Fatalf("取得のエラーを返すはず: got %v", err)
	}
}
