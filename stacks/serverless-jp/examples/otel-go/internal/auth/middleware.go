// Package auth は、リクエストのユーザの特定(認証)と、ロールによるルートの制限(認可)を行う。
//
// トークンの署名・発行元・期限は API Gateway の Cognito ユーザープールオーサライザーが検証し、
// 検証済みのクレームを Lambda のイベント(requestContext.authorizer.claims)で渡す。
// cmd/api がそのクレームを WithClaims で context に入れる。
// HTTP のヘッダは利用者が自由に書けるので、ユーザの特定には使わない。
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/trace"

	"example.com/orders-api/internal/user"
)

// Claims は、API Gateway のオーサライザーが検証した ID トークンのクレームのうち、使う分。
type Claims struct {
	// Subject は Cognito のユーザの ID(sub)。個人情報を含まないので、ログの操作者に使う。
	Subject string
	// Email はユーザの email。
	Email string
	// EmailVerified は、email が本人のものと確かめられているか。
	EmailVerified bool
	// TokenUse はトークンの種類("id" か "access")。
	TokenUse string
}

// claimsKey は、context に Claims を入れるときのキー。
type claimsKey struct{}

// WithClaims は、検証済みのクレームを context に入れる。
func WithClaims(ctx context.Context, c Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, c)
}

// ClaimsFromAuthorizer は、プロキシ統合のイベントの requestContext.authorizer からクレームを取り出す。
// クレームの値は文字列で届く(email_verified も "true" / "false")。
func ClaimsFromAuthorizer(authorizer map[string]any) Claims {
	raw, _ := authorizer["claims"].(map[string]any)
	str := func(key string) string {
		v, _ := raw[key].(string)
		return v
	}
	verified, isBool := raw["email_verified"].(bool)
	if !isBool {
		verified = str("email_verified") == "true"
	}
	return Claims{
		Subject:       str("sub"),
		Email:         str("email"),
		EmailVerified: verified,
		TokenUse:      str("token_use"),
	}
}

// verifiedEmail は、ユーザの特定に使ってよい email を返す。使えなければ空文字。
// 利用者は自分の email を変えられるので、確認の済んでいない email は他人のものとして扱う。
func verifiedEmail(ctx context.Context) (email, subject string) {
	c, ok := ctx.Value(claimsKey{}).(Claims)
	if !ok || c.TokenUse != "id" || !c.EmailVerified {
		return "", ""
	}
	return user.NormalizeEmail(c.Email), c.Subject
}

// UserGetter は、認可のときにユーザのロールとグループを引くための境界。
// auth が使う分だけを定義する(保存先の実装は user パッケージにある)。
type UserGetter interface {
	Get(ctx context.Context, email string) (user.User, error)
}

// Identity は、認証済みのリクエストのユーザ。Groups は所属グループの一覧。
type Identity struct {
	Subject string
	Email   string
	Role    user.Role
	Groups  []string
}

// identityKey は、context に Identity を入れるときのキー。
type identityKey struct{}

// IdentityFromContext は、ミドルウェアが入れた Identity を取り出す。
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// CodeUserNotRegistered は、ログインはできたが DB に登録がないことを表すエラーのコード。
// 403 は WAF や API Gateway も返すので、画面はステータスではなくこのコードで見分ける。
const CodeUserNotRegistered = "USER_NOT_REGISTERED"

// writeNotRegistered は、未登録のユーザへの 403 を返す。
func writeNotRegistered(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"code":    CodeUserNotRegistered,
		"message": "このアカウントは登録されていません",
	})
}

// Middleware は、context のクレームの email で UserGetter からロールを引き、
// ルートごとの必要ロールと比べる。結果は Debug レベルの slog でのみ出す。
// リクエストごとの info ログは出さない(ログの量を抑える)。
func Middleware(store UserGetter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		email, subject := verifiedEmail(ctx)
		if email == "" {
			logAuthz(ctx, "", "", r, false, "unauthenticated")
			http.Error(w, "認証されていない", http.StatusUnauthorized)
			return
		}

		required, ok := requiredRole(r.Method, r.URL.EscapedPath())
		if !ok {
			logAuthz(ctx, subject, "", r, false, "no rule")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}

		u, err := store.Get(ctx, email)
		if errors.Is(err, user.ErrNotFound) {
			logAuthz(ctx, subject, "", r, false, "unregistered")
			writeNotRegistered(w)
			return
		}
		if err != nil {
			slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
			http.Error(w, "サーバーエラー", http.StatusInternalServerError)
			return
		}

		if !u.Role.AtLeast(required) {
			logAuthz(ctx, subject, u.Role, r, false, "insufficient role")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}

		logAuthz(ctx, subject, u.Role, r, true, "")
		ctx = context.WithValue(ctx, identityKey{}, Identity{
			Subject: subject,
			Email:   email,
			Role:    u.Role,
			Groups:  u.Groups,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// logAuthz は認可の結果を Debug レベルで出す。既定のログレベル(Info)では出力しない。
// トークン、email、DB の中身は出さない。パスには email が入るので、ルートの型だけを出す。
func logAuthz(ctx context.Context, subject string, role user.Role, r *http.Request, allowed bool, reason string) {
	attrs := []any{
		"actor_sub", subject,
		"role", string(role),
		"method", r.Method,
		"route", RoutePattern(r),
		"allowed", allowed,
	}
	if reason != "" {
		attrs = append(attrs, "reason", reason)
	}
	// トレースがあれば trace_id も付けて、ログとトレースを突き合わせられるようにする。
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		attrs = append(attrs, "trace_id", sc.TraceID().String())
	}
	slog.DebugContext(ctx, "認可の結果", attrs...)
}
