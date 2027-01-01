// 注文とユーザ管理の API の起動。ここでは、環境変数の読み込み、OpenTelemetry の初期化、
// 依存の組み立て、HTTP サーバーの起動だけを行う。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"example.com/orders-api/internal/httpapi"
	"example.com/orders-api/internal/platform"
	"example.com/orders-api/internal/user"
)

func main() {
	// -seed を付けたときだけ、マイグレーションの後に統合テスト用の seed.sql を適用する。
	seed := flag.Bool("seed", false, "統合テスト用に seed.sql を適用する")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := platform.SetupOTel(ctx)
	if err != nil {
		slog.Error("OpenTelemetry の初期化に失敗した", "error", err)
		os.Exit(1)
	}
	defer func() {
		// ECS はタスクを止めるとき SIGTERM を送る。猶予のうちに送り切る。
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdown(c); err != nil {
			slog.Error("OpenTelemetry の終了に失敗した", "error", err)
		}
	}()

	ordersCreated, err := otel.Meter("example.com/orders-api").Int64Counter("orders.created",
		metric.WithDescription("作成した注文の件数"),
		metric.WithUnit("{order}"),
	)
	if err != nil {
		slog.Error("メトリクスの作成に失敗した", "error", err)
		os.Exit(1)
	}

	// ユーザの保存先を用意する。DATABASE_DSN と DB_HOST が空ならメモリ実装になる。
	store, closeStore, err := user.OpenStore(ctx, *seed)
	if err != nil {
		slog.Error("ユーザの保存先の初期化に失敗した", "error", err)
		os.Exit(1)
	}
	defer closeStore()

	// otelhttp がリクエストごとにスパンを作り、HTTP のメトリクスも記録する。
	// 受け取ったリクエストに traceparent ヘッダーがあれば、そのトレースの続きにする。
	srv := &http.Server{
		Addr:    ":8080",
		Handler: otelhttp.NewHandler(httpapi.NewHandlerFromEnv(store, ordersCreated), "orders-api"),
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("サーバーが止まった", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(c)
}
