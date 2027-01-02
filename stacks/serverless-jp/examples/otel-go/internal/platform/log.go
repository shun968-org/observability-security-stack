package platform

import (
	"context"
	"io"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler は、トレースの中で出したログに trace_id を付ける。
// エラーのログから、同じリクエストのトレースを X-Ray で引けるようにする。
type traceHandler struct{ slog.Handler }

// NewLogHandler は、JSON でログを出し、trace_id を付ける slog.Handler を返す。
func NewLogHandler(w io.Writer) slog.Handler {
	return traceHandler{slog.NewJSONHandler(w, nil)}
}

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r = r.Clone()
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}
