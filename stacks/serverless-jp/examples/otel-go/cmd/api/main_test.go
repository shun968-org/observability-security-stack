package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

const adminEmail = "admin@example.com"

// newTestApp は、メモリの保存先で動く app を作る。テレメトリは送らない。
func newTestApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("DSQL_ENDPOINT", "")
	t.Setenv("INITIAL_ADMIN_EMAIL", adminEmail)
	a, err := newApp(context.Background())
	if err != nil {
		t.Fatalf("初期化できるはず: %v", err)
	}
	a.flush = func(context.Context) error { return nil }
	return a
}

// newEvent は、オーサライザーを通ったプロキシ統合のイベントを作る。本文は base64 で届く。
func newEvent(method, path, body string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{
		HTTPMethod:        method,
		Path:              path,
		Body:              base64.StdEncoding.EncodeToString([]byte(body)),
		IsBase64Encoded:   true,
		MultiValueHeaders: map[string][]string{"Content-Type": {"application/json"}, "authorization": {"token"}},
		RequestContext: events.APIGatewayProxyRequestContext{
			DomainName: "jp.example.link",
			Authorizer: map[string]any{"claims": map[string]any{
				"sub": "sub-1", "email": adminEmail, "email_verified": "true", "token_use": "id",
			}},
		},
	}
}

func TestNewHTTPRequestConvertsEvent(t *testing.T) {
	// Arrange
	event := newEvent(http.MethodPost, "/api/users/a%40example.com/groups/x%2Fy", `{"item":"りんご"}`)
	event.MultiValueQueryStringParameters = map[string][]string{"q": {"a b", "c"}}

	// Act
	req, err := newHTTPRequest(context.Background(), event)

	// Assert
	if err != nil {
		t.Fatalf("変換できるはず: %v", err)
	}
	if req.Method != http.MethodPost || req.Host != "jp.example.link" || req.URL.RawQuery != "q=a+b&q=c" {
		t.Fatalf("メソッド、ホスト、クエリが違う: %s %s", req.Method, req.URL)
	}
	if req.URL.Path != "/api/users/a@example.com/groups/x/y" || req.URL.EscapedPath() != "/api/users/a%40example.com/groups/x%2Fy" {
		t.Fatalf("パスが違う: %q %q", req.URL.Path, req.URL.EscapedPath())
	}
	if req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Authorization") != "" {
		t.Fatalf("トークン以外のヘッダだけを引き継ぐはず: %v", req.Header)
	}
	body, _ := io.ReadAll(req.Body)
	if string(body) != `{"item":"りんご"}` {
		t.Fatalf("本文が違う: %s", body)
	}
}

func TestHandleServesAPI(t *testing.T) {
	// Arrange
	a := newTestApp(t)

	// Act
	put, err := a.handle(context.Background(), newEvent(http.MethodPut, "/api/users/bob%40example.com", `{"role":"viewer"}`))

	// Assert
	if err != nil || put.StatusCode != http.StatusOK {
		t.Fatalf("200 のはず: %d %s %v", put.StatusCode, put.Body, err)
	}
	var body struct{ Email string }
	if err := json.Unmarshal([]byte(put.Body), &body); err != nil || body.Email != "bob@example.com" {
		t.Fatalf("%%40 を復号した email で登録されるはず: %s", put.Body)
	}
	if got := put.MultiValueHeaders["Cache-Control"]; len(got) != 1 || got[0] != "no-store" {
		t.Fatalf("API の応答はキャッシュさせないはず: %v", put.MultiValueHeaders)
	}
}

func TestHandleRejectsWithoutClaims(t *testing.T) {
	// Arrange: オーサライザーの情報がなく、ヘッダで email を名乗る。
	a := newTestApp(t)
	event := newEvent(http.MethodGet, "/api/me", "")
	event.RequestContext.Authorizer = nil
	event.MultiValueHeaders["X-User-Email"] = []string{adminEmail}

	// Act
	res, err := a.handle(context.Background(), event)

	// Assert
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("401 のはず: %d %v", res.StatusCode, err)
	}
}

func TestHandleRejectsBrokenEvent(t *testing.T) {
	a := newTestApp(t)
	badPath := newEvent(http.MethodGet, "/api/%zz", "")
	badBody := newEvent(http.MethodPost, "/api/orders", "")
	badBody.Body = "***"
	for name, event := range map[string]events.APIGatewayProxyRequest{"パス": badPath, "本文": badBody} {
		// Act
		res, err := a.handle(context.Background(), event)

		// Assert
		if err != nil || res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s が壊れていれば 400 のはず: %d %v", name, res.StatusCode, err)
		}
	}
}
