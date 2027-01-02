package platform

import (
	"context"
	"fmt"
	"regexp"

	"github.com/awslabs/aurora-dsql-connectors/go/pgx/occretry"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AppRole は、API の Lambda が DSQL に接続するときの DB のロール。
const AppRole = "orders_api"

// iamRoleARN は IAM ロールの ARN。AWS IAM GRANT は引数($1)を取れず、
// 文に埋め込むしかないので、引用符などが入らないことをここで保証する。
var iamRoleARN = regexp.MustCompile(`^arn:aws:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$`)

// AppRoleDB は、ロールの準備に使う DB の操作。テストではフェイクに差し替える。
type AppRoleDB interface {
	// RoleExists は DB のロールがあるかを返す。
	RoleExists(ctx context.Context, role string) (bool, error)
	// RoleMapped は、DB のロールに IAM ロールが結び付いているかを返す。
	RoleMapped(ctx context.Context, role, arn string) (bool, error)
	// Exec は 1 つの文を実行する。
	Exec(ctx context.Context, sql string) error
}

// EnsureAppRole は、Lambda 用の DB のロールを作り、IAM ロールを結び付け、
// app スキーマの表の読み書きだけを許す。何度実行しても同じ結果になる。
// Aurora DSQL は 1 トランザクションに DDL を 1 つしか置けないので、1 文ずつ実行する。
func EnsureAppRole(ctx context.Context, db AppRoleDB, lambdaRoleARN string) error {
	if !iamRoleARN.MatchString(lambdaRoleARN) {
		return fmt.Errorf("IAM ロールの ARN の形式が正しくない")
	}
	exists, err := db.RoleExists(ctx, AppRole)
	if err != nil {
		return fmt.Errorf("DB のロールの確認に失敗した: %w", err)
	}
	if !exists {
		if err := db.Exec(ctx, `CREATE ROLE `+AppRole+` WITH LOGIN`); err != nil {
			return fmt.Errorf("DB のロールの作成に失敗した: %w", err)
		}
	}
	mapped, err := db.RoleMapped(ctx, AppRole, lambdaRoleARN)
	if err != nil {
		return fmt.Errorf("IAM ロールの結び付けの確認に失敗した: %w", err)
	}
	if !mapped {
		if err := db.Exec(ctx, `AWS IAM GRANT `+AppRole+` TO '`+lambdaRoleARN+`'`); err != nil {
			return fmt.Errorf("IAM ロールの結び付けに失敗した: %w", err)
		}
	}
	for _, sql := range []string{
		`GRANT USAGE ON SCHEMA app TO ` + AppRole,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA app TO ` + AppRole,
	} {
		if err := db.Exec(ctx, sql); err != nil {
			return fmt.Errorf("DB のロールへの権限の付与に失敗した: %w", err)
		}
	}
	return nil
}

// PGAppRoleDB は AppRoleDB の Aurora DSQL 実装。
type PGAppRoleDB struct {
	pool *pgxpool.Pool
}

// NewPGAppRoleDB は、pgxpool を使う AppRoleDB を作る。
func NewPGAppRoleDB(pool *pgxpool.Pool) *PGAppRoleDB {
	return &PGAppRoleDB{pool: pool}
}

func (d *PGAppRoleDB) RoleExists(ctx context.Context, role string) (bool, error) {
	var ok bool
	err := d.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = $1)`, role).Scan(&ok)
	return ok, err
}

func (d *PGAppRoleDB) RoleMapped(ctx context.Context, role, arn string) (bool, error) {
	var ok bool
	err := d.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sys.iam_pg_role_mappings WHERE pg_role_name = $1 AND arn = $2)`,
		role, arn).Scan(&ok)
	return ok, err
}

func (d *PGAppRoleDB) Exec(ctx context.Context, sql string) error {
	return occretry.ExecWithRetry(ctx, d.pool, occretry.DefaultConfig(), sql)
}
