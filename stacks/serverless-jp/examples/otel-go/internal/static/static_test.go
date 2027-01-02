package static

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

// memStore は Store のテスト用の実装。
type memStore struct {
	objects map[string]Object
	err     error
}

func (s memStore) Get(_ context.Context, key string) (Object, error) {
	if s.err != nil {
		return Object{}, s.err
	}
	obj, ok := s.objects[key]
	if !ok {
		return Object{}, ErrNotFound
	}
	return obj, nil
}

func get(t *testing.T, store Store, path string, headers map[string]string) events.APIGatewayProxyResponse {
	t.Helper()
	multi := map[string][]string{}
	for k, v := range headers {
		multi[k] = []string{v}
	}
	res, err := NewHandler(store, "https://cognito-idp.ap-northeast-1.amazonaws.com").Handle(context.Background(),
		events.APIGatewayProxyRequest{HTTPMethod: http.MethodGet, Path: path, MultiValueHeaders: multi})
	if err != nil {
		t.Fatalf("エラーにならないはず: %v", err)
	}
	return res
}

func decode(t *testing.T, res events.APIGatewayProxyResponse) string {
	t.Helper()
	body, err := base64.StdEncoding.DecodeString(res.Body)
	if err != nil || !res.IsBase64Encoded {
		t.Fatalf("base64 で返すはず: %v", err)
	}
	if res.Headers["Content-Encoding"] == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("gzip を読めない: %v", err)
		}
		if body, err = io.ReadAll(zr); err != nil {
			t.Fatalf("gzip を読めない: %v", err)
		}
	}
	return string(body)
}

func TestHandleServesIndex(t *testing.T) {
	// Arrange
	store := memStore{objects: map[string]Object{"index.html": {Body: []byte("<html>"), ETag: `"e1"`}}}

	// Act
	res := get(t, store, "/", nil)

	// Assert
	if res.StatusCode != http.StatusOK || decode(t, res) != "<html>" {
		t.Fatalf("index.html を返すはず: %+v", res)
	}
	if res.Headers["Content-Type"] != "text/html; charset=utf-8" || res.Headers["Cache-Control"] != "no-cache" {
		t.Fatalf("ヘッダが違う: %v", res.Headers)
	}
	if !strings.Contains(res.Headers["Content-Security-Policy"], "connect-src 'self' https://cognito-idp.ap-northeast-1.amazonaws.com;") {
		t.Fatalf("CSP が Cognito への接続だけを許すはず: %v", res.Headers)
	}
}

func TestHandleCompressesText(t *testing.T) {
	// Arrange
	script := strings.Repeat("console.log(1);", 1000)
	store := memStore{objects: map[string]Object{
		"assets/app.js": {Body: []byte(script)},
		"a.png":         {Body: []byte(script)},
	}}
	accept := map[string]string{"accept-encoding": "br, gzip"}

	// Act
	js := get(t, store, "/assets/app.js", accept)
	plain := get(t, store, "/assets/app.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	png := get(t, store, "/a.png", accept)

	// Assert
	if js.Headers["Content-Encoding"] != "gzip" || decode(t, js) != script || len(js.Body) >= len(script) {
		t.Fatalf("JS は gzip で返すはず: %v", js.Headers)
	}
	if js.Headers["Cache-Control"] != "public, max-age=31536000, immutable" {
		t.Fatalf("assets/ は長くキャッシュさせるはず: %v", js.Headers)
	}
	if plain.Headers["Content-Encoding"] != "" || decode(t, plain) != script {
		t.Fatalf("gzip を受け付けなければそのまま返すはず: %v", plain.Headers)
	}
	if png.Headers["Content-Encoding"] != "" {
		t.Fatalf("画像は圧縮しないはず: %v", png.Headers)
	}
}

func TestHandleReturnsNotModified(t *testing.T) {
	// Arrange
	store := memStore{objects: map[string]Object{"index.html": {Body: []byte("<html>"), ETag: `"e1"`}}}

	// Act
	same := get(t, store, "/", map[string]string{"If-None-Match": `"x", W/"e1"`})
	changed := get(t, store, "/", map[string]string{"If-None-Match": `W/"old"`})

	// Assert
	if same.StatusCode != http.StatusNotModified || same.Body != "" {
		t.Fatalf("304 のはず: %+v", same)
	}
	if changed.StatusCode != http.StatusOK {
		t.Fatalf("200 のはず: %d", changed.StatusCode)
	}
}

func TestHandleErrors(t *testing.T) {
	big := memStore{objects: map[string]Object{"index.html": {Body: make([]byte, maxBytes+1)}}}
	cases := []struct {
		name  string
		store Store
		path  string
		want  int
	}{
		{"ないファイルは index.html にせず 404", memStore{}, "/orders", http.StatusNotFound},
		{"壊れたパス", memStore{}, "/%zz", http.StatusNotFound},
		{"S3 のキーの上限を超えるパスは、S3 に送らず 404", memStore{err: errors.New("KeyTooLong")}, "/" + strings.Repeat("a", 1025), http.StatusNotFound},
		{"保存先の失敗", memStore{err: errors.New("boom")}, "/", http.StatusInternalServerError},
		{"大きすぎるファイル", big, "/", http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			res := get(t, tc.store, tc.path, nil)

			// Assert
			if res.StatusCode != tc.want || res.Headers["X-Content-Type-Options"] != "nosniff" {
				t.Fatalf("%d とセキュリティのヘッダのはず: %+v", tc.want, res)
			}
		})
	}
}

func TestObjectKey(t *testing.T) {
	for in, want := range map[string]string{
		"/": "index.html", "": "index.html", "/assets/a.js": "assets/a.js",
		"/a%20b.txt": "a b.txt", "/../../x": "x", "//assets//a.js": "assets/a.js",
	} {
		// Act
		got, err := objectKey(in)

		// Assert
		if err != nil || got != want {
			t.Errorf("objectKey(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}
