// スキーマのマイグレーションを Aurora DSQL に適用するコマンド。
// 手元の AWS の認証情報で DSQL のパブリックエンドポイントに接続する。
// 環境変数 DSQL_ENDPOINT(必須)、DSQL_REGION / AWS_REGION、DSQL_MAX_CONNS を読む。
//
// 例: DSQL_ENDPOINT=<クラスタのエンドポイント> go run ./cmd/migrate
package main

import (
	"context"
	"log/slog"
	"os"

	"example.com/orders-api/internal/platform"
)

func main() {
	ctx := context.Background()
	pool, err := platform.OpenDSQLPoolFromEnv(ctx)
	if err != nil {
		slog.Error("DSQL の接続プールを作れない", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		slog.Error("マイグレーションに失敗した", "error", err)
		os.Exit(1)
	}
	slog.Info("マイグレーションを適用した")
}
