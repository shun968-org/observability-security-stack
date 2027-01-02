package auth

import (
	"net/http"
	"strings"

	"example.com/orders-api/internal/user"
)

// permission は、1 つのルートに必要な最低限のロール。
// /users の各操作はロールやグループごとに細かい条件があるので、ここでは入口の判定だけを行い、
// 詳しい判定は user パッケージの Service が行う。
type permission struct {
	method  string
	pattern string
	role    user.Role
}

// permissions は、ルートごとの必要ロールの表。ここにないルートは 403 にする(デフォルト拒否)。
// API Gateway は ANY /api/{proxy+} だけを API の Lambda に渡すので、すべて /api 配下に置く。
var permissions = []permission{
	{http.MethodGet, "/api/me", user.RoleViewer},
	{http.MethodGet, "/api/orders", user.RoleViewer},
	{http.MethodPost, "/api/orders", user.RoleOperator},
	{http.MethodGet, "/api/users", user.RoleManager},
	{http.MethodPut, "/api/users/{email}", user.RoleManager},
	{http.MethodPost, "/api/users/{email}/invite", user.RoleAdmin},
	{http.MethodPut, "/api/users/{email}/groups/{group}", user.RoleAdmin},
	{http.MethodDelete, "/api/users/{email}/groups/{group}", user.RoleManager},
	{http.MethodDelete, "/api/users/{email}", user.RoleAdmin},
}

// requiredRole は、メソッドとパスに必要なロールを表から引く。見つからなければ ok が false。
// パスはエスケープされたまま渡す。http.ServeMux もエスケープされたパスをセグメントに分けるので、
// 復号したパスで判定すると、%2F を含むパスで別のルートの権限を当ててしまう。
func requiredRole(method, escapedPath string) (role user.Role, ok bool) {
	for _, p := range permissions {
		if p.method == method && matchPath(p.pattern, escapedPath) {
			return p.role, true
		}
	}
	return "", false
}

// RoutePattern は、リクエストのパスに合うルートの型(例: /api/users/{email})を返す。
// ログとトレースに、email を含むパスの代わりに使う。
func RoutePattern(r *http.Request) string {
	for _, p := range permissions {
		if matchPath(p.pattern, r.URL.EscapedPath()) {
			return p.pattern
		}
	}
	return "/api/*"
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
