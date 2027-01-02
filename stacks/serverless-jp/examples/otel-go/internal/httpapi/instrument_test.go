package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestInstrumentHidesPersonalData(t *testing.T) {
	// Arrange
	recorder := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	var gotPath, gotBody string
	h := Instrument(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.URL.Path, string(body)
		w.WriteHeader(http.StatusTeapot)
	}))
	req := httptest.NewRequest(http.MethodPut, "/api/users/bob@example.com", strings.NewReader("body"))
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	rec := httptest.NewRecorder()

	// Act
	h.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusTeapot || gotPath != "/api/users/bob@example.com" || gotBody != "body" {
		t.Fatalf("中のハンドラには元のリクエストが届くはず: %d %q %q", rec.Code, gotPath, gotBody)
	}
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "PUT /api/users/{email}" {
		t.Fatalf("ルートの型を名前に持つスパンが 1 つのはず: %v", spans)
	}
	dump := fmt.Sprint(spans[0].Attributes())
	for _, leaked := range []string{"bob", "203.0.113.9"} {
		if strings.Contains(dump, leaked) {
			t.Errorf("スパンの属性に %q が残っている: %s", leaked, dump)
		}
	}
}
