package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/trace"
)

// Role はユーザに 1 つだけ割り当てるロール。強さは viewer < operator < manager < admin。
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleManager  Role = "manager"
	RoleAdmin    Role = "admin"
)

// valid は、定義済みのロールかどうかを返す。
func (r Role) valid() bool {
	switch r {
	case RoleViewer, RoleOperator, RoleManager, RoleAdmin:
		return true
	}
	return false
}

// level はロールの強さを数値で表す。未定義のロールは 0 で、どのルートにも足りない。
func (r Role) level() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleManager:
		return 3
	case RoleAdmin:
		return 4
	}
	return 0
}

// atLeast は、r が必要なロール required 以上かどうかを返す。
func (r Role) atLeast(required Role) bool {
	return r.level() > 0 && r.level() >= required.level()
}

// identity は、認証済みのリクエストのユーザ。Groups は所属グループの一覧。
type identity struct {
	Email  string
	Role   Role
	Groups []string
}

// hasGroup は、指定したグループに所属しているかを返す。
func (id identity) hasGroup(group string) bool {
	for _, g := range id.Groups {
		if g == group {
			return true
		}
	}
	return false
}

// identityKey は、context に identity を入れるときのキー。
type identityKey struct{}

// identityFromContext は、ミドルウェアが入れた identity を取り出す。
func identityFromContext(ctx context.Context) (identity, bool) {
	id, ok := ctx.Value(identityKey{}).(identity)
	return id, ok
}

// permission は、1 つのルートに必要な最低限のロール。
// /users の各操作はロールやグループごとに細かい条件があるので、ここでは入口の判定だけを行い、
// 詳しい判定はハンドラで行う。
type permission struct {
	method  string
	pattern string
	role    Role
}

// permissions は、ルートごとの必要ロールの表。ここにないルートは 403 にする(デフォルト拒否)。
// API は ALB で /api/* に振り分けられる(ALB はパスを書き換えない)ので、すべて /api 配下に置く。
// GET /healthz は ALB のヘルスチェック用なので、この表ではなく isPublic で通す。
var permissions = []permission{
	{http.MethodGet, "/api/me", RoleViewer},
	{http.MethodGet, "/api/orders", RoleViewer},
	{http.MethodPost, "/api/orders", RoleOperator},
	{http.MethodGet, "/api/users", RoleManager},
	{http.MethodPut, "/api/users/{email}", RoleManager},
	{http.MethodPost, "/api/users/{email}/invite", RoleAdmin},
	{http.MethodPut, "/api/users/{email}/groups/{group}", RoleAdmin},
	{http.MethodDelete, "/api/users/{email}/groups/{group}", RoleManager},
	{http.MethodDelete, "/api/users/{email}", RoleAdmin},
}

// isPublic は、認証も認可もせずに通すルートかどうかを返す。
func isPublic(method, path string) bool {
	return method == http.MethodGet && path == "/healthz"
}

// requiredRole は、メソッドとパスに必要なロールを表から引く。見つからなければ ok が false。
func requiredRole(method, path string) (role Role, ok bool) {
	for _, p := range permissions {
		if p.method == method && matchPath(p.pattern, path) {
			return p.role, true
		}
	}
	return "", false
}

// matchPath は、"/users/{email}/groups/{group}" のようなパターンにパスが合うかを返す。
// "{...}" の 1 セグメントは空でない任意の文字列に合う。
func matchPath(pattern, path string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if strings.HasPrefix(ps[i], "{") && strings.HasSuffix(ps[i], "}") {
			if xs[i] == "" {
				return false
			}
			continue
		}
		if ps[i] != xs[i] {
			return false
		}
	}
	return true
}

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
	if devEmail = normalizeEmail(devEmail); devEmail != "" {
		return devEmail, nil
	}
	return "", errInvalidOIDC
}

// authzMiddleware は、ALB の OIDC ヘッダから email を取り出し、UserStore でロールを引いて
// ルートごとの必要ロールと比べる。結果は slog で出す。
// devEmail は AUTH_DEV_EMAIL の値で、ヘッダがないときだけ使う(ローカル開発専用)。
// verifier が nil なら署名を検証しない(ローカル開発)。本番では必ず検証器を渡す。
func authzMiddleware(store UserStore, devEmail string, verifier *oidcVerifier, next http.Handler) http.Handler {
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
			email, err = verifier.email(ctx, header)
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

		user, err := store.Get(ctx, email)
		if errors.Is(err, ErrNotFound) {
			logAuthz(ctx, email, "", r, false, "unregistered")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}
		if err != nil {
			slog.ErrorContext(ctx, "ユーザの取得に失敗した", "error", err)
			http.Error(w, "サーバーエラー", http.StatusInternalServerError)
			return
		}

		if !user.Role.atLeast(required) {
			logAuthz(ctx, email, user.Role, r, false, "insufficient role")
			http.Error(w, "権限がない", http.StatusForbidden)
			return
		}

		logAuthz(ctx, email, user.Role, r, true, "")
		ctx = context.WithValue(ctx, identityKey{}, identity{
			Email:  email,
			Role:   user.Role,
			Groups: user.Groups,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// logAuthz は認可の結果を出す。パスワードやトークン、DB の中身は出さない。
func logAuthz(ctx context.Context, email string, role Role, r *http.Request, allowed bool, reason string) {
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
	slog.InfoContext(ctx, "認可の結果", attrs...)
}

// sharesGroup は、2 人のグループが 1 つでも重なるかを返す。
func sharesGroup(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}
