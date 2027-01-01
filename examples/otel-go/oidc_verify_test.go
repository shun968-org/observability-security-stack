package main

import (
	"context"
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
	"sync/atomic"
	"testing"
	"time"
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
// 返したカウンタは、サーバーが鍵を返した回数である。
func newKeysServer(t *testing.T, keys map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kid := strings.TrimPrefix(r.URL.Path, "/")
		pemText, ok := keys[kid]
		if !ok {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = w.Write([]byte(pemText))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// newTestVerifier は、指定した鍵サーバーと固定した現在時刻で検証器を作る。
func newTestVerifier(srv *httptest.Server, now time.Time) *oidcVerifier {
	return &oidcVerifier{
		keysURL:   srv.URL + "/",
		signerARN: testSignerARN,
		client:    srv.Client(),
		now:       func() time.Time { return now },
		keys:      map[string]*ecdsa.PublicKey{},
	}
}

func TestVerifyAcceptsValidES256Header(t *testing.T) {
	// 正しい署名・kid・signer・期限内のヘッダは通る。
	key := newTestKey(t)
	srv, hits := newKeysServer(t, map[string]string{"kid-1": key.pem})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	header := key.signJWT(t,
		map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN},
		map[string]any{"email": "User@Example.com", "exp": now.Add(time.Minute).Unix()},
	)

	email, err := v.email(context.Background(), header)
	if err != nil {
		t.Fatalf("検証に通るはず: %v", err)
	}
	if email != "user@example.com" {
		t.Fatalf("email は小文字にそろえるはず: got %q", email)
	}

	// 同じ kid はキャッシュから引き、鍵サーバーへはもう聞かない。
	if _, err := v.email(context.Background(), header); err != nil {
		t.Fatalf("2 回目も通るはず: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("鍵の取得は 1 回のはず: got %d", hits.Load())
	}
}

func TestVerifyFetchesKeyForEachKid(t *testing.T) {
	// 知らない kid が来たら、その kid の鍵を取りに行く。
	key1 := newTestKey(t)
	key2 := newTestKey(t)
	srv, hits := newKeysServer(t, map[string]string{"kid-1": key1.pem, "kid-2": key2.pem})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	claims := map[string]any{"email": "a@example.com", "exp": now.Add(time.Minute).Unix()}

	for _, tc := range []struct {
		kid string
		key testKey
	}{{"kid-1", key1}, {"kid-2", key2}} {
		header := tc.key.signJWT(t, map[string]any{"alg": "ES256", "kid": tc.kid, "signer": testSignerARN}, claims)
		if _, err := v.email(context.Background(), header); err != nil {
			t.Fatalf("%s の検証に通るはず: %v", tc.kid, err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("kid ごとに 1 回ずつ取得するはず: got %d", hits.Load())
	}
}

func TestVerifyRejectsBadHeaders(t *testing.T) {
	key := newTestKey(t)
	other := newTestKey(t)
	srv, _ := newKeysServer(t, map[string]string{"kid-1": key.pem})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	valid := map[string]any{"email": "a@example.com", "exp": now.Add(time.Minute).Unix()}
	signed := key.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN}, valid)

	// 署名のないヘッダ(ローカルの疑似 ALB が作る形)は拒否する。
	payload, _ := json.Marshal(valid)
	algNone := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"kid-1","signer":"`+testSignerARN+`"}`)) +
		"." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"

	parts := strings.Split(signed, ".")
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"attacker@example.com","exp":1800000060}`)) + "." + parts[2]

	cases := []struct {
		name   string
		header string
	}{
		{"alg none", algNone},
		{"署名が別の鍵", other.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN}, valid)},
		{"署名なし", parts[0] + "." + parts[1] + "."},
		{"署名の長さが違う", parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString([]byte("short"))},
		{"ペイロードの改ざん", tampered},
		{"signer が別の ALB", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": "arn:aws:elasticloadbalancing:ap-northeast-1:123456789012:loadbalancer/app/other/ffff"}, valid)},
		{"期限切れ", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN}, map[string]any{"email": "a@example.com", "exp": now.Add(-time.Second).Unix()})},
		{"exp がない", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN}, map[string]any{"email": "a@example.com"})},
		{"email がない", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN}, map[string]any{"exp": now.Add(time.Minute).Unix()})},
		{"kid が空", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "", "signer": testSignerARN}, valid)},
		{"kid に / が入っている", key.signJWT(t, map[string]any{"alg": "ES256", "kid": "../kid-1", "signer": testSignerARN}, valid)},
		{"ドットで区切られていない", "not-a-jwt"},
		{"空", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if email, err := v.email(context.Background(), tc.header); err == nil {
				t.Fatalf("拒否するはず: got email %q", email)
			}
		})
	}
}

func TestVerifyRejectsWhenKeyFetchFails(t *testing.T) {
	// 鍵サーバーが鍵を返さなければ、検証できないので拒否する。
	key := newTestKey(t)
	srv, _ := newKeysServer(t, map[string]string{})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	header := key.signJWT(t,
		map[string]any{"alg": "ES256", "kid": "unknown", "signer": testSignerARN},
		map[string]any{"email": "a@example.com", "exp": now.Add(time.Minute).Unix()},
	)
	if email, err := v.email(context.Background(), header); err == nil {
		t.Fatalf("鍵が取れなければ拒否するはず: got email %q", email)
	}
}

func TestVerifyRejectsNonECDSAKey(t *testing.T) {
	// 鍵サーバーが P-256 の公開鍵でないものを返したら拒否する。
	der, err := x509.MarshalPKIXPublicKey(&newTestKey(t).priv.PublicKey)
	if err != nil {
		t.Fatalf("公開鍵を変換できない: %v", err)
	}
	srv, _ := newKeysServer(t, map[string]string{"kid-1": "not a pem"})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	header := newTestKey(t).signJWT(t,
		map[string]any{"alg": "ES256", "kid": "kid-1", "signer": testSignerARN},
		map[string]any{"email": "a@example.com", "exp": now.Add(time.Minute).Unix()},
	)
	if _, err := v.email(context.Background(), header); err == nil {
		t.Fatalf("PEM でなければ拒否するはず (der=%d bytes)", len(der))
	}
}

func TestMiddlewareVerifiesSignedHeader(t *testing.T) {
	// 検証器があるときは、署名のないヘッダは 401 で、正しく署名されたヘッダだけ通る。
	key := newTestKey(t)
	srv, _ := newKeysServer(t, map[string]string{"kid-1": key.pem})
	now := time.Unix(1_800_000_000, 0)
	v := newTestVerifier(srv, now)
	store := newTestStore(t, map[string]Role{"viewer@example.com": RoleViewer}, nil)
	h := newHandlerWithDeps(store, newTestCounter(t), "", noopInviteMailer{}, v)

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

func TestOIDCVerifierFromEnv(t *testing.T) {
	// ALB_ARN が空なら検証しない(ローカル開発)。設定すれば検証器を作る。
	t.Setenv("ALB_ARN", "")
	t.Setenv("OIDC_KEYS_URL", "")
	if v := oidcVerifierFromEnv(); v != nil {
		t.Fatal("ALB_ARN が空なら検証器は作らないはず")
	}

	t.Setenv("ALB_ARN", testSignerARN)
	t.Setenv("OIDC_KEYS_URL", "https://public-keys.auth.elb.ap-northeast-1.amazonaws.com")
	t.Setenv("OIDC_KEYS_PROXY", "http://10.20.0.10:3128")
	v := oidcVerifierFromEnv()
	if v == nil {
		t.Fatal("ALB_ARN があれば検証器を作るはず")
	}
	if v.signerARN != testSignerARN {
		t.Fatalf("signerARN が違う: got %q", v.signerARN)
	}
	if v.keysURL != "https://public-keys.auth.elb.ap-northeast-1.amazonaws.com/" {
		t.Fatalf("keysURL は末尾に / を付けるはず: got %q", v.keysURL)
	}

	// OIDC_KEYS_PROXY を設定すると、公開鍵の取得だけがプロキシを通る。
	tr, ok := v.client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("プロキシを設定した Transport になるはず: got %T", v.client.Transport)
	}
	req, _ := http.NewRequest(http.MethodGet, v.keysURL+"kid-1", nil)
	got, err := tr.Proxy(req)
	if err != nil || got == nil || got.String() != "http://10.20.0.10:3128" {
		t.Fatalf("プロキシの URL が違う: got %v (err=%v)", got, err)
	}
}
