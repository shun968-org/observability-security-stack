// Package static は、非公開の S3 に置いた SPA のファイルを API Gateway の応答に変える(ADR-0006)。
package static

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

const (
	// indexKey は画面の入口のファイル。
	indexKey = "index.html"
	// maxBytes は返すファイルの上限。Lambda の同期の応答は 6 MB までで、
	// base64 にすると 4/3 倍になるので、その手前で止める。
	maxBytes = 4 << 20
	// minGzipBytes より小さいファイルは、圧縮しても減らないのでそのまま返す。
	minGzipBytes = 1024
	// maxKeyBytes は S3 のキーの長さの上限。超えるキーを送ると、S3 は 400 を返す。
	maxKeyBytes = 1024
)

// ErrNotFound は、ファイルがないことを表す。
var ErrNotFound = errors.New("ファイルがない")

// errKeyTooLong は、パスが S3 のキーの上限より長いことを表す。
var errKeyTooLong = errors.New("キーが長すぎる")

// Object は保存先から読んだファイル。
type Object struct {
	Body []byte
	ETag string
}

// Store はファイルの保存先。本番は S3、テストはメモリ。
type Store interface {
	// Get はキーのファイルを返す。なければ ErrNotFound。
	Get(ctx context.Context, key string) (Object, error)
}

// Handler は静的配信の Lambda のハンドラ。
type Handler struct {
	store Store
	csp   string
}

// NewHandler は Handler を作る。cognitoOrigin は SPA がサインインで呼ぶ Cognito のオリジン。
func NewHandler(store Store, cognitoOrigin string) *Handler {
	return &Handler{store: store, csp: strings.Join([]string{
		"default-src 'none'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src 'self' data:",
		"connect-src 'self' " + cognitoOrigin,
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
	}, "; ")}
}

// contentTypes は、配信する拡張子と Content-Type。圧縮が効くものだけ gzip にする。
var contentTypes = map[string]struct {
	mime string
	gzip bool
}{
	".html":  {"text/html; charset=utf-8", true},
	".js":    {"text/javascript; charset=utf-8", true},
	".css":   {"text/css; charset=utf-8", true},
	".json":  {"application/json; charset=utf-8", true},
	".svg":   {"image/svg+xml", true},
	".txt":   {"text/plain; charset=utf-8", true},
	".png":   {"image/png", false},
	".ico":   {"image/x-icon", false},
	".woff2": {"font/woff2", false},
}

// Handle は GET / と GET /{proxy+} を処理する。
// SPA はハッシュルーティングで、画面のパスはサーバーに届かない。ないファイルは 404 にし、
// index.html に置き換えない(ADR-0013)。
func (h *Handler) Handle(ctx context.Context, event events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	key, err := objectKey(event.Path)
	if err != nil {
		return h.text(http.StatusNotFound, "見つかりません"), nil
	}
	obj, err := h.store.Get(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return h.text(http.StatusNotFound, "見つかりません"), nil
	}
	if err != nil {
		slog.ErrorContext(ctx, "ファイルの取得に失敗した", "error", err)
		return h.text(http.StatusInternalServerError, "サーバーエラー"), nil
	}
	if len(obj.Body) > maxBytes {
		slog.ErrorContext(ctx, "ファイルが大きすぎて返せない", "key", key, "bytes", len(obj.Body))
		return h.text(http.StatusInternalServerError, "サーバーエラー"), nil
	}

	headers := h.headers()
	headers["Cache-Control"] = cacheControl(key)
	headers["Vary"] = "Accept-Encoding"
	if obj.ETag != "" {
		// gzip にしたものとしないものに同じ値を付けるので、弱い ETag にする。
		etag := "W/" + strings.TrimPrefix(obj.ETag, "W/")
		headers["ETag"] = etag
		if etagMatches(header(event, "If-None-Match"), etag) {
			return events.APIGatewayProxyResponse{StatusCode: http.StatusNotModified, Headers: headers}, nil
		}
	}

	ct, known := contentTypes[strings.ToLower(path.Ext(key))]
	if !known {
		ct.mime = "application/octet-stream"
	}
	headers["Content-Type"] = ct.mime
	body := obj.Body
	if ct.gzip && len(body) >= minGzipBytes && acceptsGzip(header(event, "Accept-Encoding")) {
		if body, err = compress(body); err != nil {
			return events.APIGatewayProxyResponse{}, err
		}
		headers["Content-Encoding"] = "gzip"
	}
	return events.APIGatewayProxyResponse{
		StatusCode:      http.StatusOK,
		Headers:         headers,
		Body:            base64.StdEncoding.EncodeToString(body),
		IsBase64Encoded: true,
	}, nil
}

// objectKey は、リクエストのパスを S3 のキーに変える。
func objectKey(rawPath string) (string, error) {
	p, err := url.PathUnescape(rawPath)
	if err != nil {
		return "", err
	}
	key := strings.TrimPrefix(path.Clean("/"+p), "/")
	if key == "" {
		return indexKey, nil
	}
	if len(key) > maxKeyBytes {
		return "", errKeyTooLong
	}
	return key, nil
}

// cacheControl は、ビルドごとに名前が変わる assets/ だけを長く持たせる。
func cacheControl(key string) string {
	if strings.HasPrefix(key, "assets/") {
		return "public, max-age=31536000, immutable"
	}
	return "no-cache"
}

// headers は、すべての応答に付けるセキュリティのヘッダ。
func (h *Handler) headers() map[string]string {
	return map[string]string{
		"Content-Security-Policy":   h.csp,
		"Strict-Transport-Security": "max-age=31536000",
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
	}
}

// text は、短い文だけの応答を作る。
func (h *Handler) text(status int, body string) events.APIGatewayProxyResponse {
	headers := h.headers()
	headers["Content-Type"] = "text/plain; charset=utf-8"
	headers["Cache-Control"] = "no-store"
	return events.APIGatewayProxyResponse{StatusCode: status, Headers: headers, Body: body}
}

// header は、大文字と小文字を区別せずにヘッダを読む。複数あれば「,」でつなぐ。
func header(event events.APIGatewayProxyRequest, name string) string {
	for k, v := range event.MultiValueHeaders {
		if strings.EqualFold(k, name) {
			return strings.Join(v, ",")
		}
	}
	for k, v := range event.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// etagMatches は、If-None-Match の値のどれかが etag と同じかを返す。
func etagMatches(ifNoneMatch, etag string) bool {
	for v := range strings.SplitSeq(ifNoneMatch, ",") {
		v = strings.TrimSpace(v)
		if v == "*" || "W/"+strings.TrimPrefix(v, "W/") == etag {
			return true
		}
	}
	return false
}

// acceptsGzip は、Accept-Encoding が gzip を受け付けるかを返す。
func acceptsGzip(acceptEncoding string) bool {
	for v := range strings.SplitSeq(acceptEncoding, ",") {
		name, q, _ := strings.Cut(v, ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q = strings.TrimRight(strings.ReplaceAll(q, " ", ""), "0")
			return q != "q=" && q != "q=."
		}
	}
	return false
}

func compress(body []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
