package order

import (
	"context"

	"github.com/awslabs/aurora-dsql-connectors/go/pgx/occretry"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgStore は注文の保存先の Aurora DSQL(PostgreSQL 互換)実装。
type PgStore struct {
	pool occretry.DB
}

// NewPgStore は pgxpool を使う Store を作る。
func NewPgStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: occretry.New(pool, occretry.DefaultConfig())}
}

// List は注文を古い順に返す。
func (s *PgStore) List(ctx context.Context) ([]Order, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id::text, item, created_at FROM app.orders ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.Item, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Create は注文を保存し、作った注文を返す。id は DSQL の gen_random_uuid() で作る。
func (s *PgStore) Create(ctx context.Context, item string) (Order, error) {
	var o Order
	err := s.pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`INSERT INTO app.orders (item) VALUES ($1) RETURNING id::text, item, created_at`,
			item,
		).Scan(&o.ID, &o.Item, &o.CreatedAt)
	})
	if err != nil {
		return Order{}, err
	}
	return o, nil
}
