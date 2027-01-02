package platform

import (
	"context"
	"strings"
	"testing"
	"time"
)

// setFakeAWSEnv は、接続せずに DSQL のコネクタが認証情報を解決できるよう環境変数を設定する。
func setFakeAWSEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AWS_REGION", "ap-northeast-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_CONFIG_FILE", "/dev/null")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/dev/null")
}

func TestOpenDSQLPoolValidatesOptions(t *testing.T) {
	setFakeAWSEnv(t)
	cases := []struct {
		name    string
		opts    DSQLPoolOptions
		wantErr string
	}{
		{
			name:    "エンドポイントが空",
			opts:    DSQLPoolOptions{Endpoint: "", MaxConns: 1},
			wantErr: "DSQL のエンドポイントが空",
		},
		{
			name:    "最大接続数が 0",
			opts:    DSQLPoolOptions{Endpoint: "abc.dsql.ap-northeast-1.on.aws", MaxConns: 0},
			wantErr: "最大接続数は 1〜3",
		},
		{
			name:    "最大接続数が 4",
			opts:    DSQLPoolOptions{Endpoint: "abc.dsql.ap-northeast-1.on.aws", MaxConns: 4},
			wantErr: "最大接続数は 1〜3",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := OpenDSQLPool(context.Background(), tc.opts)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%q を含むエラーのはず: got %v", tc.wantErr, err)
			}
		})
	}
}

func TestOpenDSQLPoolConfiguresPool(t *testing.T) {
	// Arrange
	setFakeAWSEnv(t)

	// Act
	pool, err := OpenDSQLPool(context.Background(), DSQLPoolOptions{
		Endpoint: "abc.dsql.ap-northeast-1.on.aws",
		Region:   "ap-northeast-1",
		MaxConns: 3,
	})

	// Assert
	if err != nil {
		t.Fatalf("プールを作れるはず: %v", err)
	}
	defer pool.Close()
	cfg := pool.Config()
	if cfg.MaxConns != 3 {
		t.Fatalf("最大接続数は 3 のはず: got %d", cfg.MaxConns)
	}
	if cfg.MaxConnLifetime != 55*time.Minute {
		t.Fatalf("最大寿命は 55 分のはず: got %s", cfg.MaxConnLifetime)
	}
	if cfg.ConnConfig.Tracer == nil {
		t.Fatal("DB のスパンを計測する Tracer が設定されているはず")
	}
}

func TestOpenDSQLPoolFromEnv(t *testing.T) {
	// Arrange
	setFakeAWSEnv(t)
	t.Setenv("DSQL_ENDPOINT", "abc.dsql.ap-northeast-1.on.aws")
	t.Setenv("DSQL_REGION", "")
	t.Setenv("DSQL_MAX_CONNS", "")

	// Act
	pool, err := OpenDSQLPoolFromEnv(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("プールを作れるはず: %v", err)
	}
	defer pool.Close()
	if pool.Config().MaxConns != defaultMaxConns {
		t.Fatalf("既定の最大接続数は %d のはず: got %d", defaultMaxConns, pool.Config().MaxConns)
	}
}

func TestOpenDSQLPoolFromEnvRejectsBadMaxConns(t *testing.T) {
	// Arrange
	setFakeAWSEnv(t)
	t.Setenv("DSQL_ENDPOINT", "abc.dsql.ap-northeast-1.on.aws")
	t.Setenv("DSQL_MAX_CONNS", "many")

	// Act
	_, err := OpenDSQLPoolFromEnv(context.Background())

	// Assert
	if err == nil || !strings.Contains(err.Error(), "DSQL_MAX_CONNS") {
		t.Fatalf("DSQL_MAX_CONNS のエラーになるはず: got %v", err)
	}
}
