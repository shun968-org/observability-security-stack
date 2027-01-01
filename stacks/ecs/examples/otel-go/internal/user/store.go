package user

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/orders-api/internal/platform"
)

// OpenStore は環境変数からユーザの保存先を用意する。
// DATABASE_DSN が設定されていれば、Secrets Manager を使わずその DSN で接続する(ローカル開発用)。
// DATABASE_DSN が空なら DB_HOST と DB_NAME、DB_SECRET_ARN(Secrets Manager)を使う。
// どちらも空なら DB を使わずメモリ実装にフォールバックする。
// seed が true なら、マイグレーションの後にローカル開発用の seed.sql を適用する。
// 戻り値の close は、終了時に接続を閉じるために呼ぶ。
func OpenStore(ctx context.Context, seed bool) (UserStore, func(), error) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_DSN"))
	host := strings.TrimSpace(os.Getenv("DB_HOST"))
	initialAdmin := NormalizeEmail(os.Getenv("INITIAL_ADMIN_EMAIL"))

	if dsn == "" && host == "" {
		if seed {
			slog.Warn("メモリ実装では seed.sql を適用しない")
		}
		slog.Info("DATABASE_DSN と DB_HOST が空なのでメモリのユーザストアを使う")
		return NewMemoryStore(initialAdmin), func() {}, nil
	}

	var pool *pgxpool.Pool
	var err error
	if dsn != "" {
		// DATABASE_DSN は DB_HOST より優先する。
		pool, err = platform.ConnectWithDSN(ctx, dsn)
	} else {
		pool, err = platform.ConnectDB(ctx, host)
	}
	if err != nil {
		return nil, nil, err
	}
	store, err := initPostgresStore(ctx, pool, initialAdmin, seed)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return store, pool.Close, nil
}

// initPostgresStore はマイグレーションを適用し、必要なら seed と初期 admin を入れる。
func initPostgresStore(ctx context.Context, pool *pgxpool.Pool, initialAdmin string, seed bool) (*pgUserStore, error) {
	return initPostgresStoreWith(ctx, pool, initialAdmin, seed, platform.ApplySeed)
}

// initPostgresStoreWith は seed の適用処理を差し替えられるようにした initPostgresStore。
// テストで seed の失敗を試すために分けている。
func initPostgresStoreWith(ctx context.Context, pool *pgxpool.Pool, initialAdmin string, seed bool, seedFn func(context.Context, platform.SQLExecutor) error) (*pgUserStore, error) {
	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		return nil, err
	}
	if seed {
		if err := seedFn(ctx, pool); err != nil {
			return nil, err
		}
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
