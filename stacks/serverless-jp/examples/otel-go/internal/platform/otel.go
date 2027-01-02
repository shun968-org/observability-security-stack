// Package platform は、DB 接続、マイグレーション、OpenTelemetry の初期化など、
// 業務に依存しない技術的な土台をまとめる。
package platform

import (
	"context"
	"errors"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

// Telemetry は、OpenTelemetry の Provider をまとめたもの。
// Lambda は呼び出しが終わるたびに Flush を呼び、バッファに残ったデータを
// ADOT の Lambda レイヤー(localhost:4317)へ送り切る。
type Telemetry struct {
	tp *sdktrace.TracerProvider
	mp *sdkmetric.MeterProvider
}

// Flush は、たまっているトレースとメトリクスを送り切る。
func (t *Telemetry) Flush(ctx context.Context) error {
	return errors.Join(t.tp.ForceFlush(ctx), t.mp.ForceFlush(ctx))
}

// Shutdown は、Provider を止めて残りを送り切る。
func (t *Telemetry) Shutdown(ctx context.Context) error {
	return errors.Join(t.tp.Shutdown(ctx), t.mp.Shutdown(ctx))
}

// SetupOTel は、トレースとメトリクスの Provider を作り、グローバルに登録する。
// 送り先は環境変数 OTEL_EXPORTER_OTLP_ENDPOINT で決まる。既定は TLS 付きの localhost:4317 で、
// 平文で受ける Lambda レイヤーには届かないので、http:// から始まる値を必ず渡す(terraform/lambda.tf)。
// Lambda では同じ実行環境で動く ADOT の Lambda レイヤーの Collector に送るので、
// コードに送り先を書かない。送り先(X-Ray、AMP)は Collector の設定で決まる。
func SetupOTel(ctx context.Context) (*Telemetry, error) {
	// どのサービスのデータかを表す属性。service.name は必ず付ける。
	attrs := []attribute.KeyValue{
		semconv.ServiceName("orders-api"),
		semconv.ServiceVersion("0.1.0"),
	}
	// 実行環境ごとに別の系列にする。付けないと、同時に動く実行環境の累積値が
	// AMP で同じ系列に混ざり、値が前後する。ログストリームの名前は実行環境ごとに違う。
	if stream := os.Getenv("AWS_LAMBDA_LOG_STREAM_NAME"); stream != "" {
		attrs = append(attrs, semconv.ServiceInstanceID(stream))
	}
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(semconv.SchemaURL, attrs...),
	)
	if err != nil {
		return nil, err
	}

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
		// 一定の間隔で集計し、Collector に送る。Lambda では呼び出しの終わりに Flush もする。
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(30*time.Second))),
	)

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	// サービスをまたいでトレースをつなぐため、W3C Trace Context のヘッダーを使う。
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return &Telemetry{tp: tp, mp: mp}, nil
}
