package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"example.com/orders-api/internal/user"
)

// Verifier は、ALB が付ける x-amzn-oidc-data の署名とクレームを検証する。
// ALB はクレームを ES256 で署名し、公開鍵を kid ごとに配る。アプリは kid の鍵を
// 取ってきて署名を確かめ、signer が自分の ALB の ARN であることと、有効期限を見る。
type Verifier struct {
	// keysURL は公開鍵を配る場所。末尾に / を付け、kid を続けて GET する。
	keysURL string
	// signerARN は x-amzn-oidc-data のヘッダに入っているべき ALB の ARN。
	signerARN string
	client    *http.Client
	// now は現在時刻。テストで差し替える。
	now func() time.Time

	mu   sync.Mutex
	keys map[string]*ecdsa.PublicKey
}

// NewVerifier は、公開鍵を配る場所と ALB の ARN を指定して検証器を作る。テストで使う。
func NewVerifier(keysURL, signerARN string, client *http.Client) *Verifier {
	return &Verifier{
		keysURL:   strings.TrimRight(keysURL, "/") + "/",
		signerARN: signerARN,
		client:    client,
		now:       time.Now,
		keys:      map[string]*ecdsa.PublicKey{},
	}
}

var errInvalidOIDCSignature = errors.New("x-amzn-oidc-data の署名を検証できない")

// NewVerifierFromEnv は環境変数から検証器を作る。
// ALB_ARN が空なら検証器を返さない(ローカル開発)。そのときは署名を検証しない。
// OIDC_KEYS_URL は公開鍵を配る場所で、ALB のリージョンに合わせて Terraform が渡す。
func NewVerifierFromEnv() *Verifier {
	signerARN := strings.TrimSpace(os.Getenv("ALB_ARN"))
	if signerARN == "" {
		return nil
	}
	keysURL := strings.TrimRight(strings.TrimSpace(os.Getenv("OIDC_KEYS_URL")), "/") + "/"
	client := &http.Client{Timeout: 5 * time.Second}
	// タスクはインターネットへ直接出られないので、公開鍵の取得だけ許可した宛先を通す
	// プロキシ(OIDC_KEYS_PROXY)を使う。ほかの通信(Secrets Manager など)に影響させないため、
	// 環境変数の HTTPS_PROXY ではなく、このクライアントにだけプロキシを設定する。
	if raw := strings.TrimSpace(os.Getenv("OIDC_KEYS_PROXY")); raw != "" {
		proxyURL, err := url.Parse(raw)
		if err != nil {
			slog.Error("OIDC_KEYS_PROXY を解釈できない。プロキシを使わずに公開鍵を取りに行く", "error", err)
		} else {
			client.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		}
	}
	return &Verifier{
		keysURL:   keysURL,
		signerARN: signerARN,
		client:    client,
		now:       time.Now,
		keys:      map[string]*ecdsa.PublicKey{},
	}
}

// email は x-amzn-oidc-data を検証し、ペイロードの email クレームを返す。
// 署名・signer・有効期限のどれかが合わなければエラーにする。
func (v *Verifier) Email(ctx context.Context, header string) (string, error) {
	parts := strings.Split(header, ".")
	if len(parts) != 3 {
		return "", errInvalidOIDCSignature
	}

	var h struct {
		Alg    string `json:"alg"`
		Kid    string `json:"kid"`
		Signer string `json:"signer"`
	}
	if err := decodeJWTPart(parts[0], &h); err != nil {
		return "", errInvalidOIDCSignature
	}
	if h.Alg != "ES256" || !validKid(h.Kid) || h.Signer != v.signerARN {
		return "", errInvalidOIDCSignature
	}

	var claims struct {
		Email string `json:"email"`
		Exp   int64  `json:"exp"`
	}
	if err := decodeJWTPart(parts[1], &claims); err != nil {
		return "", errInvalidOIDCSignature
	}
	email := user.NormalizeEmail(claims.Email)
	if email == "" {
		return "", errInvalidOIDCSignature
	}
	// 有効期限のないヘッダと、期限切れのヘッダは受け付けない。
	if claims.Exp == 0 || !v.now().Before(time.Unix(claims.Exp, 0)) {
		return "", errInvalidOIDCSignature
	}

	sig, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[2], "="))
	if err != nil || len(sig) != 64 {
		return "", errInvalidOIDCSignature
	}

	key, err := v.key(ctx, h.Kid)
	if err != nil {
		slog.ErrorContext(ctx, "x-amzn-oidc-data の公開鍵を取得できない", "kid", h.Kid, "error", err)
		return "", errInvalidOIDCSignature
	}

	// JWS の署名対象は "ヘッダ.ペイロード" の ASCII 列である。ES256 は P-256 と SHA-256 を使い、
	// 署名は r と s をそれぞれ 32 バイトで並べた 64 バイトである。
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(key, sum[:], r, s) {
		return "", errInvalidOIDCSignature
	}
	return email, nil
}

// decodeJWTPart は、JWT の 1 区画(base64url の JSON)を構造体に読む。
func decodeJWTPart(part string, out any) error {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(part, "="))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// validKid は、kid が URL のパスにそのまま置いてよい文字だけかを返す。
func validKid(kid string) bool {
	if kid == "" || len(kid) > 128 {
		return false
	}
	for i := 0; i < len(kid); i++ {
		c := kid[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// key は kid に対応する公開鍵を返す。知らない kid なら鍵の配布先から取ってきて覚える。
func (v *Verifier) key(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	v.mu.Lock()
	key, ok := v.keys[kid]
	v.mu.Unlock()
	if ok {
		return key, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.keysURL+kid, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("公開鍵の取得に失敗した: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	parsed, err := parseECPublicKey(body)
	if err != nil {
		return nil, err
	}

	v.mu.Lock()
	v.keys[kid] = parsed
	v.mu.Unlock()
	return parsed, nil
}

// parseECPublicKey は、PEM の公開鍵(PKIX)を P-256 の ECDSA の公開鍵にする。
func parseECPublicKey(pemText []byte) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode(pemText)
	if block == nil {
		return nil, errors.New("公開鍵が PEM ではない")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("公開鍵が P-256 の ECDSA の鍵ではない")
	}
	return ec, nil
}
