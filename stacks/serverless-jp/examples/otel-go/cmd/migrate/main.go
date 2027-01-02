// スキーマのマイグレーションと、Lambda 用の DB のロールの準備を Aurora DSQL に適用するコマンド。
// 手元の AWS の認証情報(dsql:DbConnectAdmin)で DSQL のパブリックエンドポイントに接続する。
// 何度実行しても同じ結果になる。
//
// 環境変数:
//   - DSQL_ENDPOINT(必須): クラスタのエンドポイント
//   - LAMBDA_ROLE_ARN(必須): API の Lambda の実行ロールの ARN
//   - INITIAL_ADMIN_EMAIL: 最初の admin の email。app.users が空のときだけ登録する
package main

import (
	"context"
	"log/slog"
	"os"

	"example.com/orders-api/internal/platform"
	"example.com/orders-api/internal/user"
)

func main() {
	if err := run(context.Background()); err != nil {
		slog.Error("マイグレーションに失敗した", "error", err)
		os.Exit(1)
	}
	slog.Info("マイグレーションを適用した")
}

func run(ctx context.Context) error {
	pool, err := platform.OpenDSQLPoolFromEnv(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		return err
	}
	if err := platform.EnsureAppRole(ctx, platform.NewPGAppRoleDB(pool), os.Getenv("LAMBDA_ROLE_ARN")); err != nil {
		return err
	}
	created, err := user.SeedInitialAdmin(ctx, pool, os.Getenv("INITIAL_ADMIN_EMAIL"))
	if err != nil {
		return err
	}
	slog.Info("初期 admin を確認した", "created", created)
	return nil
}
