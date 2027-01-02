// Package auth は、ALB が付ける OIDC ヘッダの検証(認証)と、ロールによるルートの制限(認可)を行う。
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/trace"

	"example.com/orders-api/internal/user"
)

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

// hasGroup は、指定したグループに所属しているかを返す。
func (id Identity) hasGroup(group string) bool {
	for _, g := range id.Groups {
		if g == group {
			return true
		}
	}
	return false
}

// identityKey は、context に Identity を入れるときのキー。
type identityKey struct{}

// IdentityFromContext は、ミドルウェアが入れた Identity を取り出す。
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// Middleware は、ALB の OIDC ヘッダから email を取り出し、UserGetter でロールを引いて
// ルートごとの必要ロールと比べる。結果は slog で出す。
// devEmail は AUTH_DEV_EMAIL の値で、ヘッダがないときだけ使う(ローカル開発専用)。
// verifier が nil なら署名を検証しない(ローカル開発)。本番では必ず検証器を渡す。
func Middleware(store UserGetter, devEmail string, verifier *Verifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ヘルスチェックは認証・認可なしで通す。
		if isPublic(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		header := r.Header.Get("x-amzn-oidc-data")
		var email string
		var err error
		if header != "" && verifier != nil {
			email, err = verifier.Email(ctx, header)
		} else {
			email, err = resolveEmail(header, devEmail)
		}
		if err != nil {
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
			slog.ErrorContext(ctx, "ユーザの取得に失敗した", append([]any{"error", err}, traceAttrs(ctx)...)...)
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

// logAuthz は認可の結果を出す。パスワードやトークン、DB の中身は出さない。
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
	slog.InfoContext(ctx, "認可の結果", append(attrs, traceAttrs(ctx)...)...)
}

// traceAttrs は、ログとトレースを突き合わせるための trace_id を返す。トレースがなければ空を返す。
func traceAttrs(ctx context.Context) []any {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []any{"trace_id", sc.TraceID().String()}
}
