package user

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/orders-api/internal/platform"
)

// NewPostgresStore は、pgxpool(Aurora DSQL)を使う UserStore を作る。
// マイグレーションを適用し、users が空のときだけ initialAdmin を admin として登録する。
func NewPostgresStore(ctx context.Context, pool *pgxpool.Pool, initialAdmin string) (UserStore, error) {
	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		return nil, err
	}
	if initialAdmin = NormalizeEmail(initialAdmin); initialAdmin != "" {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
			return nil, fmt.Errorf("ユーザの人数の取得に失敗した: %w", err)
		}
		if n == 0 {
			if _, err := pool.Exec(ctx,
				`INSERT INTO users (email, role) VALUES ($1, 'admin')`, initialAdmin,
			); err != nil {
				return nil, fmt.Errorf("初期 admin の登録に失敗した: %w", err)
			}
		}
	}
	return &pgUserStore{pool: pool}, nil
}

// NewMemoryStoreFromEnv は、DB を使わないときのメモリ実装を返す。
// 初期 admin は initialAdmin が空でなければ入れる。
func NewMemoryStoreFromEnv(initialAdmin string) UserStore {
	slog.Info("DSQL_ENDPOINT が空なのでメモリのユーザストアを使う")
	return NewMemoryStore(initialAdmin)
}
