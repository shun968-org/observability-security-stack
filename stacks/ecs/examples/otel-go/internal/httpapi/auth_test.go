package httpapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/orders-api/internal/auth"
	"example.com/orders-api/internal/user"
)

const testSignerARN = "arn:aws:elasticloadbalancing:ap-northeast-1:123456789012:loadbalancer/app/obs-sec-stack/0123456789abcdef"

// testKey は、テスト用の P-256 の鍵と、その公開鍵を PEM にしたもの。
type testKey struct {
	priv *ecdsa.PrivateKey
	pem  string
}

// newTestKey は、テスト用の P-256 の鍵を作る。
func newTestKey(t *testing.T) testKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("鍵を作れない: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("公開鍵を変換できない: %v", err)
	}
	return testKey{priv: priv, pem: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
}

// signJWT は、指定したヘッダとクレームを ES256 で署名した JWT を作る。
func (k testKey) signJWT(t *testing.T, header, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(header)
	c, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	sum := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		t.Fatalf("署名できない: %v", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// newKeysServer は、kid ごとに PEM の公開鍵を返すサーバーを作る。
func newKeysServer(t *testing.T, keys map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kid := strings.TrimPrefix(r.URL.Path, "/")
		pemText, ok := keys[kid]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(pemText))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMiddlewareVerifiesSignedHeader(t *testing.T) {
	// 検証器があるときは、署名のないヘッダは 401 で、正しく署名されたヘッダだけ通る。
	key := newTestKey(t)
	srv := newKeysServer(t, map[string]string{"kid-1": key.pem})
	now := time.Now()
	v := auth.NewVerifier(srv.URL+"/", testSignerARN, srv.Client())
	store := newTestStore(t, map[string]user.Role{"viewer@example.com": user.RoleViewer}, nil)
	h := NewHandler(store, newTestCounter(t), "", user.NoopInviteMailer{}, v)

	// 署名のないヘッダ(oidcHeader が作る alg none の JWT)は拒否する。
	rec := do(t, h, http.MethodGet, "/api/me", "viewer@example.com", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("署名のないヘッダは 401 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}

	// 正しく署名されたヘッダなら通る。
	signed := key.signJWT(t,
		map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN},
		map[string]any{"email": "viewer@example.com", "exp": now.Add(time.Minute).Unix()},
	)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("x-amzn-oidc-data", signed)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("正しく署名されたヘッダは 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
}
