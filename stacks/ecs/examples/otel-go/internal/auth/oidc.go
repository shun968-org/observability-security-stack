package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"example.com/orders-api/internal/user"
)

var errInvalidOIDC = errors.New("x-amzn-oidc-data を解釈できない")

// emailFromOIDCHeader は、ALB が OIDC 認証のあとに付ける x-amzn-oidc-data(JWT)から
// ペイロードの email クレームを取り出す。署名の検証はしない。タスクは ALB の
// セキュリティグループからしか 8080 を受けないので、クライアントが偽装したヘッダは届かない。
func emailFromOIDCHeader(header string) (string, error) {
	if header == "" {
		return "", errInvalidOIDC
	}
	// JWT は header.payload.signature の 3 つをドットで区切ったもの。
	parts := strings.Split(header, ".")
	if len(parts) != 3 {
		return "", errInvalidOIDC
	}
	// ペイロードは base64url。パディングは付いていても付いていなくてもよい。
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", errInvalidOIDC
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", errInvalidOIDC
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if email == "" {
		return "", errInvalidOIDC
	}
	return email, nil
}

// resolveEmail は、リクエストの email を決める。
// x-amzn-oidc-data ヘッダがあればヘッダを優先する。ヘッダがなく AUTH_DEV_EMAIL が
// 設定されていれば、ローカル開発用にその email で認証されたものとして扱う。
// AUTH_DEV_EMAIL はローカル開発専用なので、本番の Terraform には設定しない。
func resolveEmail(header, devEmail string) (string, error) {
	if header != "" {
		return emailFromOIDCHeader(header)
	}
	if devEmail = user.NormalizeEmail(devEmail); devEmail != "" {
		return devEmail, nil
	}
	return "", errInvalidOIDC
}

// authzMiddleware は、ALB の OIDC ヘッダから email を取り出し、UserStore でロールを引いて
// ルートごとの必要ロールと比べる。結果は slog で出す。
