package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"example.com/orders-api/internal/user"
)

// failingStore は、DB に届かないときの保存先の代わり。
type failingStore struct{}

func (failingStore) Get(context.Context, string) (user.User, error) {
	return user.User{}, errors.New("DB に接続できない")
}

func TestMiddlewareLogsTraceIDOnStoreError(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	traceID := trace.TraceID{1, 2, 3}
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  trace.SpanID{1},
	}))
	h := Middleware(failingStore{}, "viewer@example.com", nil, http.NotFoundHandler())
	rec := httptest.NewRecorder()

	// Act
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil).WithContext(ctx))

	// Assert
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("保存先のエラーは 500 のはず: got %d", rec.Code)
	}
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("ログを読めない: %v (%s)", err, buf.String())
	}
	if entry["trace_id"] != traceID.String() {
		t.Fatalf("500 のログからトレースをたどれるよう trace_id が要る: got %v", entry["trace_id"])
	}
}
