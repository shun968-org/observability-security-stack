package platform

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationFiles は migrations 配下の SQL をバイナリに埋め込む。
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrationDB は、マイグレーションの適用に使う DB の操作。
// テストではフェイクに差し替えて、Postgres なしで記録と二重適用の判定を確かめる。
type MigrationDB interface {
	// EnsureSchemaMigrations は schema_migrations テーブルがなければ作る。
	EnsureSchemaMigrations(ctx context.Context) error
	// AppliedVersions は適用済みのバージョンの集合を返す。
	AppliedVersions(ctx context.Context) (map[string]bool, error)
	// ApplyMigration は SQL を適用し、そのバージョンを schema_migrations に記録する。
	ApplyMigration(ctx context.Context, version, sql string) error
}

// PGMigrationDB は MigrationDB の Aurora DSQL(PostgreSQL 互換)実装。
type PGMigrationDB struct {
	pool *pgxpool.Pool
}

// NewPGMigrationDB は、pgxpool を使う MigrationDB を作る。
func NewPGMigrationDB(pool *pgxpool.Pool) *PGMigrationDB {
	return &PGMigrationDB{pool: pool}
}

func (d *PGMigrationDB) EnsureSchemaMigrations(ctx context.Context) error {
	_, err := d.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`)
	return err
}

func (d *PGMigrationDB) AppliedVersions(ctx context.Context) (map[string]bool, error) {
	rows, err := d.pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		out[version] = true
	}
	return out, rows.Err()
}

// ApplyMigration は、1 つのマイグレーションを適用し、そのバージョンを記録する。
// Aurora DSQL は 1 つのトランザクションで DDL を 1 つだけ実行でき、DDL と DML を
// 同じトランザクションに混ぜられないため、SQL の実行と記録を別々のトランザクションにする。
func (d *PGMigrationDB) ApplyMigration(ctx context.Context, version, sql string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, sql); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_, err = d.pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version)
	return err
}

// ApplyMigrations は migrations/*.sql をファイル名順に適用し、適用済みのバージョンを記録する。
// すでに適用済みのバージョンは飛ばすので、何度実行しても二重に適用しない。
// 各ファイルは 1 つの DDL 文だけにする(Aurora DSQL の制約)。
func ApplyMigrations(ctx context.Context, db MigrationDB) error {
	if err := db.EnsureSchemaMigrations(ctx); err != nil {
		return fmt.Errorf("schema_migrations テーブルの作成に失敗した: %w", err)
	}
	applied, err := db.AppliedVersions(ctx)
	if err != nil {
		return fmt.Errorf("適用済みのマイグレーションの取得に失敗した: %w", err)
	}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("マイグレーションの読み込みに失敗した: %w", err)
	}
	// fs.ReadDir はファイル名順に並べて返す。
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		version := strings.TrimSuffix(name, ".sql")
		if applied[version] {
			continue
		}
		body, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("マイグレーション %s の読み込みに失敗した: %w", name, err)
		}
		if err := db.ApplyMigration(ctx, version, string(body)); err != nil {
			return fmt.Errorf("マイグレーション %s の適用に失敗した: %w", name, err)
		}
		applied[version] = true
	}
	return nil
}
