package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/awslabs/aurora-dsql-connectors/go/pgx/dsql"
	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DSQL の接続の決まり(ADR-0001)。トークンは 15 分で切れるが、開いた接続は最長 1 時間使える。
// 接続は実行環境ごとにモジュールスコープに置き、最大接続数を 1〜3、最大寿命を 55 分にする。
const (
	// maxConnLifetime は接続の最大寿命。DSQL の上限(1 時間)より短くする。
	maxConnLifetime = 55 * time.Minute
	// maxConnLifetimeJitter は接続の寿命をばらす幅。同時に切れないようにする。
	maxConnLifetimeJitter = 5 * time.Minute
	// maxConnIdleTime は使われない接続を閉じるまでの時間。
	maxConnIdleTime = 10 * time.Minute
	// defaultMaxConns は最大接続数の既定値。
	defaultMaxConns = 2
)

// DSQLPoolOptions は、DSQL の接続プールの設定。
type DSQLPoolOptions struct {
	// Endpoint は DSQL クラスタのパブリックエンドポイント(ホスト名)。
	Endpoint string
	// Region はクラスタのリージョン。空ならエンドポイントから決まる。
	Region string
	// User は DB のロール。空なら admin(dsql:DbConnectAdmin が要る)。
	// Lambda は dsql:DbConnect だけで接続できる専用のロール(orders_api)を使う。
	User string
	// MaxConns は最大接続数。1〜3 の範囲。
	MaxConns int
}

// OpenDSQLPool は、公式の Aurora DSQL Go コネクタ(pgx)で接続プールを作る。
// コネクタが IAM のトークンを接続を開くたびに作り、TLS(verify-full)を強制する。
// この関数は接続を確立しない。最初のクエリで接続する。
func OpenDSQLPool(ctx context.Context, opts DSQLPoolOptions) (*pgxpool.Pool, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		return nil, errors.New("DSQL のエンドポイントが空")
	}
	if opts.MaxConns < 1 || opts.MaxConns > 3 {
		return nil, fmt.Errorf("DSQL の最大接続数は 1〜3 にする: %d", opts.MaxConns)
	}

	poolCfg, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, fmt.Errorf("接続プールの設定を作れない: %w", err)
	}
	poolCfg.MaxConns = int32(opts.MaxConns)
	poolCfg.MaxConnLifetime = maxConnLifetime
	poolCfg.MaxConnLifetimeJitter = maxConnLifetimeJitter
	poolCfg.MaxConnIdleTime = maxConnIdleTime
	// DB のスパンを OpenTelemetry で計測する。otelpgx は既定で SQL の文を属性に載せるので、
	// 載せない設定にする。引数と結果は既定で載らない。
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithDisableSQLStatementInAttributes())

	pool, err := dsql.NewPool(ctx, dsql.Config{
		Host:   endpoint,
		Region: opts.Region,
		User:   opts.User,
	}, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("DSQL の接続プールを作れない: %w", err)
	}
	return pool, nil
}

// OpenDSQLPoolFromEnv は、環境変数から DSQL の接続プールを作る。
//   - DSQL_ENDPOINT: クラスタのパブリックエンドポイント
//   - DSQL_REGION: リージョン(空なら AWS_REGION)
//   - DSQL_USER: DB のロール(空なら admin)
//   - DSQL_MAX_CONNS: 最大接続数(空なら 2)
func OpenDSQLPoolFromEnv(ctx context.Context) (*pgxpool.Pool, error) {
	maxConns := defaultMaxConns
	if raw := strings.TrimSpace(os.Getenv("DSQL_MAX_CONNS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("DSQL_MAX_CONNS を数値にできない: %w", err)
		}
		maxConns = n
	}
	region := strings.TrimSpace(os.Getenv("DSQL_REGION"))
	if region == "" {
		region = strings.TrimSpace(os.Getenv("AWS_REGION"))
	}
	return OpenDSQLPool(ctx, DSQLPoolOptions{
		Endpoint: os.Getenv("DSQL_ENDPOINT"),
		Region:   region,
		User:     strings.TrimSpace(os.Getenv("DSQL_USER")),
		MaxConns: maxConns,
	})
}
