package platform

import (
	"testing"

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
