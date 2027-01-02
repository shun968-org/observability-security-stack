// Package platform は、DB 接続、マイグレーション、シークレットの取得、OpenTelemetry の初期化など、
// 業務に依存しない技術的な土台をまとめる。
package platform

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

// newResource は、どのサービスのどのタスクのデータかを表す属性を作る。
//
// service.instance.id は AMP で instance ラベルになる。付けないと、複数のタスクが同じ系列に
// 別々のカウンタの値を交互に書き込み、rate や increase がそれをリセットとみなして大きすぎる値になる。
func newResource() (*resource.Resource, error) {
	return resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("orders-api"),
			semconv.ServiceVersion("0.1.0"),
			semconv.ServiceInstanceID(uuid.NewString()),
		),
	)
}

// SetupOTel は、トレースとメトリクスの Provider を作り、グローバルに登録する。
// 戻り値の shutdown は、終了時にバッファに残ったデータを送り切るために呼ぶ。
func SetupOTel(ctx context.Context) (shutdown func(context.Context) error, err error) {
	res, err := newResource()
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
