package platform

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestLogHandlerAddsTraceID(t *testing.T) {
	// Arrange
	var buf bytes.Buffer
	logger := slog.New(NewLogHandler(&buf)).With("service", "orders-api")
	traceID := trace.TraceID{1}
	ctx := trace.ContextWithSpanContext(context.Background(),
		trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: trace.SpanID{1}}))

	// Act
	logger.ErrorContext(ctx, "トレースの中")
	logger.Error("トレースの外")

	// Assert
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"trace_id":"`+traceID.String()+`"`) || strings.Contains(lines[1], "trace_id") {
		t.Fatalf("トレースの中のログだけに trace_id が付くはず: %s", buf.String())
	}
}
