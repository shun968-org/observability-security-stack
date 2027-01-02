package httpapi

import (
	"context"
	"net/http"
	"net/url"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"example.com/orders-api/internal/auth"
)

// originalKey は、計測の外側から元のリクエストを渡すときの context のキー。
type originalKey struct{}

// Instrument は、HTTP のスパンとメトリクスを取る。
// otelhttp はパス、送信元 IP、User-Agent をスパンの属性に載せる。/api/users/{email} の
// パスには email が入るので、otelhttp にはルートの型だけを持つリクエストを見せ、
// 中のハンドラには元のリクエストを渡す。
func Instrument(next http.Handler) http.Handler {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		original := r.Context().Value(originalKey{}).(*http.Request)
		next.ServeHTTP(w, original.WithContext(r.Context()))
	})
	traced := otelhttp.NewHandler(inner, "orders-api",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return r.Method + " " + r.URL.Path
		}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := auth.RoutePattern(r)
		masked := &http.Request{
			Method:     r.Method,
			URL:        &url.URL{Path: route},
			Host:       r.Host,
			Proto:      r.Proto,
			ProtoMajor: r.ProtoMajor,
			ProtoMinor: r.ProtoMinor,
			Header:     http.Header{},
			Body:       http.NoBody,
			Pattern:    route,
		}
		traced.ServeHTTP(w, masked.WithContext(context.WithValue(r.Context(), originalKey{}, r)))
	})
}
