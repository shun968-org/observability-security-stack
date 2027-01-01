// Package auth は、リクエストのユーザの特定(認証)と、ロールによるルートの制限(認可)を行う。
//
// serverless 構成には ALB の OIDC 認証がないため、検証用に X-User-Email ヘッダの email を使う。
// ヘッダがないときは環境変数 AUTH_DEFAULT_EMAIL の email を使う。
// Function URL は IAM 認証で CloudFront の OAC からしか呼べず、CloudFront が
// ヘッダをそのまま転送するので、検証の範囲では成り立つ。本番で使う場合は
// Cognito や ALB の OIDC など、署名を検証できる認証に置き換える。
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/trace"

	"example.com/orders-api/internal/user"
)

// UserHeader は、検証用にユーザの email を渡すヘッダの名前。
const UserHeader = "X-User-Email"

// UserGetter は、認可のときにユーザのロールとグループを引くための境界。
// auth が使う分だけを定義する(保存先の実装は user パッケージにある)。
type UserGetter interface {
	Get(ctx context.Context, email string) (user.User, error)
}

// Identity は、認証済みのリクエストのユーザ。Groups は所属グループの一覧。
type Identity struct {
	Email  string
	Role   user.Role
	Groups []string
}

// identityKey は、context に Identity を入れるときのキー。
type identityKey struct{}

// IdentityFromContext は、ミドルウェアが入れた Identity を取り出す。
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// Middleware は、リクエストから email を取り出し、UserGetter でロールを引いて
// ルートごとの必要ロールと比べる。結果は Debug レベルの slog でのみ出す。
// リクエストごとの info ログは出さない(ログの量を抑える。ADR-0008)。
// defaultEmail はヘッダがないときだけ使う(AUTH_DEFAULT_EMAIL。検証用)。
func Middleware(store UserGetter, defaultEmail string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ヘルスチェックは認証・認可なしで通す。
		if isPublic(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		email := user.NormalizeEmail(r.Header.Get(UserHeader))
		if email == "" {
			email = user.NormalizeEmail(defaultEmail)
		}
		if email == "" {
			logAuthz(ctx, "", "", r, false, "unauthenticated")
			http.Error(w, "認証されていない", http.StatusUnauthorized)
			return
		}

		required, ok := requiredRole(r.Method, r.URL.Path)
		if !ok {
			logAuthz(ctx, email, "", r, false, "no rule")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}

		u, err := store.Get(ctx, email)
		if errors.Is(err, user.ErrNotFound) {
			logAuthz(ctx, email, "", r, false, "unregistered")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		if err != nil {
			slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
			http.Error(w, "サーバーエラー", http.StatusInternalServerError)
			return
		}

		if !u.Role.AtLeast(required) {
			logAuthz(ctx, email, u.Role, r, false, "insufficient role")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}

		logAuthz(ctx, email, u.Role, r, true, "")
		ctx = context.WithValue(ctx, identityKey{}, Identity{
			Email:  email,
			Role:   u.Role,
			Groups: u.Groups,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// logAuthz は認可の結果を Debug レベルで出す。既定のログレベル(Info)では出力しない。
// パスワードやトークン、DB の中身は出さない。
func logAuthz(ctx context.Context, email string, role user.Role, r *http.Request, allowed bool, reason string) {
	attrs := []any{
		"email", email,
		"role", string(role),
		"method", r.Method,
		"path", r.URL.Path,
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
