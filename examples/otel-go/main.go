// OpenTelemetry の SDK を Go の API に組み込む最小の例。
// 送り先は OTLP の受け口(Collector)だけを知り、X-Ray や AMP は知らない。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// setupOTel は、トレースとメトリクスの Provider を作り、グローバルに登録する。
// 戻り値の shutdown は、終了時にバッファに残ったデータを送り切るために呼ぶ。
func setupOTel(ctx context.Context) (shutdown func(context.Context) error, err error) {
	// どのサービスのデータかを表す属性。service.name は必ず付ける。
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("orders-api"),
			semconv.ServiceVersion("0.1.0"),
		),
	)
	if err != nil {
		return nil, err
	}

	// 送り先は環境変数 OTEL_EXPORTER_OTLP_ENDPOINT で決まる(既定は localhost:4317)。
	// 同じタスクのサイドカーの Collector に送るので、コードに送り先を書かない。
	traceExporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		// まとめて送る。1 件ずつ送ると通信が増える。
		sdktrace.WithBatcher(traceExporter),
		// サンプリングはコードに書かず、環境変数で決める。
		// 例: OTEL_TRACES_SAMPLER=parentbased_traceidratio, OTEL_TRACES_SAMPLER_ARG=0.1
	)

	metricExporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, errors.Join(err, tp.Shutdown(ctx))
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		// 一定の間隔で集計し、Collector に送る。
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(30*time.Second))),
	)

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	// サービスをまたいでトレースをつなぐため、W3C Trace Context のヘッダーを使う。
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}

var (
	tracer = otel.Tracer("example.com/orders-api")
	meter  = otel.Meter("example.com/orders-api")
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := setupOTel(ctx)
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

	ordersCreated, err := meter.Int64Counter("orders.created",
		metric.WithDescription("作成した注文の件数"),
		metric.WithUnit("{order}"),
	)
	if err != nil {
		slog.Error("メトリクスの作成に失敗した", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := saveOrder(ctx, "A-001"); err != nil {
			http.Error(w, "保存に失敗した", http.StatusInternalServerError)
			return
		}
		ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("channel", "web")))
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// otelhttp がリクエストごとにスパンを作り、HTTP のメトリクスも記録する。
	// 受け取ったリクエストに traceparent ヘッダーがあれば、そのトレースの続きにする。
	srv := &http.Server{
		Addr:    ":8080",
		Handler: otelhttp.NewHandler(mux, "orders-api"),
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

// saveOrder は、自分で区切りたい処理を子スパンにする例。
func saveOrder(ctx context.Context, orderID string) error {
	ctx, span := tracer.Start(ctx, "saveOrder",
		trace.WithAttributes(attribute.String("order.id", orderID)),
	)
	defer span.End()

	// ログにトレース ID を入れておくと、ログとトレースを ID で突き合わせられる。
	slog.InfoContext(ctx, "注文を保存する",
		"order_id", orderID,
		"trace_id", span.SpanContext().TraceID().String(),
	)

	if err := writeToDB(ctx); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func writeToDB(ctx context.Context) error {
	_ = ctx
	return nil
}
