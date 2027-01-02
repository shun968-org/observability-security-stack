package user

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/awslabs/aurora-dsql-connectors/go/pgx/occretry"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewPostgresStore は、pgxpool(Aurora DSQL)を使う UserStore を作る。
// 表の作成と初期 admin の登録は cmd/migrate が行う。Lambda のロールには DDL の権限がない。
func NewPostgresStore(pool *pgxpool.Pool) UserStore {
	return &pgUserStore{pool: occretry.New(pool, occretry.DefaultConfig())}
}

// SeedInitialAdmin は、app.users が空のときだけ email を admin として登録する。
// 登録したら true を返す。email が空なら何もしない。cmd/migrate が呼ぶ。
func SeedInitialAdmin(ctx context.Context, pool *pgxpool.Pool, email string) (bool, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return false, nil
	}
	created := false
	err := occretry.New(pool, occretry.DefaultConfig()).WithTransaction(ctx, func(tx pgx.Tx) error {
		created = false
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.users`).Scan(&n); err != nil {
			return fmt.Errorf("ユーザの人数の取得に失敗した: %w", err)
		}
		if n > 0 {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO app.users (email, role) VALUES ($1, 'admin')`, email); err != nil {
			return fmt.Errorf("初期 admin の登録に失敗した: %w", err)
		}
		created = true
		return nil
	})
	return created && err == nil, err
}

// NewMemoryStoreFromEnv は、DB を使わないときのメモリ実装を返す。
// 初期 admin は initialAdmin が空でなければ入れる。
func NewMemoryStoreFromEnv(initialAdmin string) UserStore {
	slog.Info("DSQL_ENDPOINT が空なのでメモリのユーザストアを使う")
	return NewMemoryStore(initialAdmin)
}
