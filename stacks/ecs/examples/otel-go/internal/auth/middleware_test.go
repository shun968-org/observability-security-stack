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

// foundStore は、いつも同じユーザを返す保存先の代わり。
type foundStore struct{ u user.User }

func (s foundStore) Get(context.Context, string) (user.User, error) { return s.u, nil }

func TestMiddlewareAuthzLogTraceID(t *testing.T) {
	traceID := trace.TraceID{4, 5, 6}
	tests := []struct {
		name string
		ctx  context.Context
		want any
	}{
		{
			name: "トレースがあれば trace_id を付ける",
			ctx: trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
				TraceID: traceID,
				SpanID:  trace.SpanID{1},
			})),
			want: traceID.String(),
		},
		{name: "トレースがなければ trace_id を付けない", ctx: context.Background(), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })
			store := foundStore{u: user.User{Email: "admin@example.com", Role: user.RoleAdmin}}
			h := Middleware(store, "admin@example.com", nil, http.NotFoundHandler())

			// Act
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/me", nil).WithContext(tt.ctx))

			// Assert
			var entry map[string]any
			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("ログを読めない: %v (%s)", err, buf.String())
			}
			if entry["msg"] != "認可の結果" || entry["trace_id"] != tt.want {
				t.Fatalf("msg = %v, trace_id = %v, want %v", entry["msg"], entry["trace_id"], tt.want)
			}
		})
	}
}
