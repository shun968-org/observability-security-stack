package platform

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

// 同じサービスのタスクが 2 つ以上あっても、メトリクスの系列がタスクごとに分かれること。
func TestNewResource_プロセスごとに異なるインスタンスIDを付ける(t *testing.T) {
	// Arrange
	const wantService = "orders-api"

	// Act
	first, err1 := newResource()
	second, err2 := newResource()

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatalf("newResource のエラー = %v, %v", err1, err2)
	}
	if got, _ := first.Set().Value(semconv.ServiceNameKey); got.AsString() != wantService {
		t.Errorf("service.name = %q, want %q", got.AsString(), wantService)
	}
	id1, ok1 := first.Set().Value(semconv.ServiceInstanceIDKey)
	id2, ok2 := second.Set().Value(semconv.ServiceInstanceIDKey)
	if !ok1 || !ok2 || id1.AsString() == "" {
		t.Fatalf("service.instance.id がない: %v, %v", ok1, ok2)
	}
	if id1.AsString() == id2.AsString() {
		t.Errorf("service.instance.id が重複した: %q", id1.AsString())
	}
}

// SetupOTel の後に作ったスパンが、次のサービスへ traceparent で引き継がれること。
func TestSetupOTel_スパンをtraceparentで引き継ぐ(t *testing.T) {
	// Arrange
	prevTP, prevMP, prevProp := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		otel.SetTracerProvider(prevTP)
		otel.SetMeterProvider(prevMP)
		otel.SetTextMapPropagator(prevProp)
	})
	// 送り先はないポートにする。作るだけではつながらない。
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")

	// Act
	shutdown, err := SetupOTel(context.Background())
	if err != nil {
		t.Fatalf("SetupOTel のエラー = %v", err)
	}
	ctx, span := otel.Tracer("test").Start(context.Background(), "test")
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)

	// Assert
	want := "00-" + span.SpanContext().TraceID().String() + "-" + span.SpanContext().SpanID().String() + "-01"
	if got := carrier["traceparent"]; got != want {
		t.Errorf("traceparent = %q, want %q", got, want)
	}

	// 届かない送り先を待たないよう、終わったコンテキストで閉じる。
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_ = shutdown(canceled)
}
