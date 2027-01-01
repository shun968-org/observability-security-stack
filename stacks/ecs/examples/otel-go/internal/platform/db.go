package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dbSecret struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// secretFetcher は Secrets Manager からシークレット文字列を取得する。
// テストではフェイクに差し替えて、AWS に接続せずにエラー処理を確かめる。
type secretFetcher interface {
	SecretString(ctx context.Context, secretARN string) (string, error)
}

// awsSecretFetcher は secretFetcher の AWS SDK 実装。
type awsSecretFetcher struct{}

func (awsSecretFetcher) SecretString(ctx context.Context, secretARN string) (string, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return "", fmt.Errorf("AWS の設定の読み込みに失敗した: %w", err)
	}
	client := secretsmanager.NewFromConfig(cfg)
	out, err := client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
		SecretId: aws.String(secretARN),
	})
	if err != nil {
		return "", fmt.Errorf("シークレットの取得に失敗した: %w", err)
	}
	if out.SecretString == nil {
		return "", errors.New("シークレットに文字列がない")
	}
	return *out.SecretString, nil
}

// fetchDBSecret は Secrets Manager から DB の接続情報を取得して解釈する。
func fetchDBSecret(ctx context.Context, fetcher secretFetcher, secretARN string) (dbSecret, error) {
	secretString, err := fetcher.SecretString(ctx, secretARN)
	if err != nil {
		return dbSecret{}, err
	}
	var secret dbSecret
	if err := json.Unmarshal([]byte(secretString), &secret); err != nil {
		return dbSecret{}, fmt.Errorf("シークレットの JSON を解釈できない: %w", err)
	}
	if secret.Username == "" || secret.Password == "" {
		return dbSecret{}, errors.New("シークレットに username か password がない")
	}
	return secret, nil
}

// refreshCredentials は、新しい接続を張る直前に最新のシークレットを読む関数を返す。
// 起動時のパスワードを使い続けると、ローテーションの後に張る接続が認証に失敗する(ADR-0008)。
func refreshCredentials(fetcher secretFetcher, secretARN string) func(context.Context, *pgx.ConnConfig) error {
	return func(ctx context.Context, cfg *pgx.ConnConfig) error {
		secret, err := fetchDBSecret(ctx, fetcher, secretARN)
		if err != nil {
			return err
		}
		cfg.User = secret.Username
		cfg.Password = secret.Password
		return nil
	}
}

// newPool は pgxpool の設定に OpenTelemetry のトレーサー(otelpgx)を付けてプールを作る。
// SQL の実行はスパンになる。文そのものは属性に載せず、結果の値も記録しない(ADR-0009)。
// beforeConnect は新しい接続のたびに呼ばれる。要らなければ nil にする。
func newPool(ctx context.Context, dsn string, beforeConnect func(context.Context, *pgx.ConnConfig) error) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithDisableSQLStatementInAttributes())
	cfg.BeforeConnect = beforeConnect
	return pgxpool.NewWithConfig(ctx, cfg)
}

func ConnectWithDSN(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := newPool(ctx, dsn, nil)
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

// connectDB は Secrets Manager からマスターユーザーのシークレットを取得して pgxpool で接続する。
func ConnectDB(ctx context.Context, host string) (*pgxpool.Pool, error) {
	return ConnectDBWith(ctx, host, awsSecretFetcher{})
}

// connectDBWith は secretFetcher から取得したシークレットで pgxpool に接続する。
func ConnectDBWith(ctx context.Context, host string, fetcher secretFetcher) (*pgxpool.Pool, error) {
	secretARN := strings.TrimSpace(os.Getenv("DB_SECRET_ARN"))
	if secretARN == "" {
		return nil, errors.New("DB_SECRET_ARN が設定されていない")
	}
	dbName := strings.TrimSpace(os.Getenv("DB_NAME"))

	secret, err := fetchDBSecret(ctx, fetcher, secretARN)
	if err != nil {
		return nil, err
	}

	pool, err := newPool(ctx, buildDSN(host, dbName, secret.Username, secret.Password), refreshCredentials(fetcher, secretARN))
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
