package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"example.com/orders-api/internal/user"
)

var meter = otel.Meter("example.com/orders-api")

// oidcHeader は、ALB が付ける x-amzn-oidc-data と同じ形の JWT を作る。
// 署名は検証しないので、中身は適当でよい。
func oidcHeader(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

// newTestStore は、指定したユーザとグループ所属を入れたメモリ実装を作る。
func newTestStore(t *testing.T, users map[string]user.Role, groups map[string][]string) *user.MemoryStore {
	t.Helper()
	store := user.NewMemoryStore("")
	ctx := context.Background()
	for email, role := range users {
		if err := store.Upsert(ctx, email, role); err != nil {
			t.Fatalf("テストのユーザを入れられない: %v", err)
		}
	}
	for email, gs := range groups {
		for _, g := range gs {
			if err := store.AddToGroup(ctx, email, g); err != nil {
				t.Fatalf("テストのグループ所属を入れられない: %v", err)
			}
		}
	}
	return store
}

// newTestCounter は、テスト用の orders.created メトリクスを作る。
func newTestCounter(t *testing.T) metric.Int64Counter {
	t.Helper()
	counter, err := meter.Int64Counter("orders.created")
	if err != nil {
		t.Fatalf("メトリクスを作れない: %v", err)
	}
	return counter
}

// newTestHandler は、指定したユーザとグループ所属を入れたメモリ実装でハンドラを作る。
func newTestHandler(t *testing.T, users map[string]user.Role, groups map[string][]string) http.Handler {
	t.Helper()
	return NewHandler(newTestStore(t, users, groups), newTestCounter(t), "", user.NoopInviteMailer{}, nil)
}

// do はリクエストを送り、レスポンスの記録を返す。email が空なら OIDC ヘッダを付けない。
func do(t *testing.T, h http.Handler, method, path, email, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if email != "" {
		req.Header.Set("x-amzn-oidc-data", oidcHeader(email))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// listUsers は GET /users の結果を返す。
func listUsers(t *testing.T, h http.Handler, email string) []userResponse {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/api/users", email, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Users []userResponse `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	return body.Users
}

func TestHealthzWithoutAuth(t *testing.T) {
	h := newTestHandler(t, nil, nil)
	if rec := do(t, h, http.MethodGet, "/healthz", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("ヘルスチェックは認証なしで 200 のはず: got %d", rec.Code)
	}
}

func TestMissingOrBrokenOIDCHeaderIs401(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)

	cases := []struct {
		name   string
		header string
	}{
		{"ヘッダなし", ""},
		{"JWT の形でない", "not-a-jwt"},
		{"ペイロードが base64 でない", "aaa.!!!.ccc"},
		{"email クレームがない", "aaa." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"x"}`)) + ".ccc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
			if tc.header != "" {
				req.Header.Set("x-amzn-oidc-data", tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("401 のはず: got %d", rec.Code)
			}
		})
	}
}

func TestUnregisteredUserIs403(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
	if rec := do(t, h, http.MethodGet, "/api/orders", "stranger@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("未登録の email は 403 のはず: got %d", rec.Code)
	}
}

func TestRoutePermissions(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"viewer@example.com":   user.RoleViewer,
		"operator@example.com": user.RoleOperator,
		"manager@example.com":  user.RoleManager,
		"admin@example.com":    user.RoleAdmin,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
	})

	orderBody := `{"item":"りんご"}`
	cases := []struct {
		name   string
		method string
		path   string
		email  string
		body   string
		want   int
	}{
		{"viewer は GET /api/me", http.MethodGet, "/api/me", "viewer@example.com", "", http.StatusOK},
		{"operator は GET /api/me", http.MethodGet, "/api/me", "operator@example.com", "", http.StatusOK},
		{"manager は GET /api/me", http.MethodGet, "/api/me", "manager@example.com", "", http.StatusOK},
		{"admin は GET /api/me", http.MethodGet, "/api/me", "admin@example.com", "", http.StatusOK},
		{"viewer は GET /orders", http.MethodGet, "/api/orders", "viewer@example.com", "", http.StatusOK},
		{"viewer は POST /orders 不可", http.MethodPost, "/api/orders", "viewer@example.com", orderBody, http.StatusForbidden},
		{"viewer は GET /users 不可", http.MethodGet, "/api/users", "viewer@example.com", "", http.StatusForbidden},
		{"viewer は DELETE /users/{email} 不可", http.MethodDelete, "/api/users/operator@example.com", "viewer@example.com", "", http.StatusForbidden},
		{"operator は GET /orders", http.MethodGet, "/api/orders", "operator@example.com", "", http.StatusOK},
		{"operator は POST /orders 可", http.MethodPost, "/api/orders", "operator@example.com", orderBody, http.StatusCreated},
		{"operator は GET /users 不可", http.MethodGet, "/api/users", "operator@example.com", "", http.StatusForbidden},
		{"manager は GET /users 可", http.MethodGet, "/api/users", "manager@example.com", "", http.StatusOK},
		{"manager は POST /orders 可", http.MethodPost, "/api/orders", "manager@example.com", orderBody, http.StatusCreated},
		{"manager は DELETE /users/{email} 不可", http.MethodDelete, "/api/users/viewer@example.com", "manager@example.com", "", http.StatusForbidden},
		{"manager はグループ追加不可", http.MethodPut, "/api/users/viewer@example.com/groups/team-a", "manager@example.com", "", http.StatusForbidden},
		{"admin は GET /users 可", http.MethodGet, "/api/users", "admin@example.com", "", http.StatusOK},
		{"admin は POST /orders 可", http.MethodPost, "/api/orders", "admin@example.com", orderBody, http.StatusCreated},
		{"表にないルートは admin でも 403", http.MethodGet, "/api/unknown", "admin@example.com", "", http.StatusForbidden},
		{"表にないルートは admin でも 403", http.MethodGet, "/unknown", "admin@example.com", "", http.StatusForbidden},
		{"表にないメソッドは 403", http.MethodDelete, "/api/orders", "admin@example.com", "", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, h, tc.method, tc.path, tc.email, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("%s %s は %d のはず: got %d (%s)", tc.method, tc.path, tc.want, rec.Code, rec.Body.String())
			}
		})
	}
}

// failingUserStore は、指定したメソッドだけエラーを返す UserStore。500 の分岐を試すのに使う。
type failingUserStore struct {
	*user.MemoryStore
	getErr    error
	getErrFor string // 空ならすべての email でエラー、値があればその email だけエラー
	listErr   error
	upsertErr error
	deleteErr error
	countErr  error
	addErr    error
	removeErr error
}

func (s *failingUserStore) Get(ctx context.Context, email string) (user.User, error) {
	if s.getErr != nil && (s.getErrFor == "" || user.NormalizeEmail(email) == s.getErrFor) {
		return user.User{}, s.getErr
	}
	return s.MemoryStore.Get(ctx, email)
}

func (s *failingUserStore) List(ctx context.Context) ([]user.User, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.MemoryStore.List(ctx)
}

func (s *failingUserStore) Upsert(ctx context.Context, email string, role user.Role) error {
	if s.upsertErr != nil {
		return s.upsertErr
	}
	return s.MemoryStore.Upsert(ctx, email, role)
}

func (s *failingUserStore) Delete(ctx context.Context, email string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	return s.MemoryStore.Delete(ctx, email)
}

func (s *failingUserStore) CountAdmins(ctx context.Context) (int, error) {
	if s.countErr != nil {
		return 0, s.countErr
	}
	return s.MemoryStore.CountAdmins(ctx)
}

func (s *failingUserStore) AddToGroup(ctx context.Context, email, group string) error {
	if s.addErr != nil {
		return s.addErr
	}
	return s.MemoryStore.AddToGroup(ctx, email, group)
}

func (s *failingUserStore) RemoveFromGroup(ctx context.Context, email, group string) error {
	if s.removeErr != nil {
		return s.removeErr
	}
	return s.MemoryStore.RemoveFromGroup(ctx, email, group)
}

// newFailingHandler は、ベースのメモリ実装に admin と viewer を入れたエラー注入用のハンドラを作る。
func newFailingHandler(t *testing.T, configure func(s *failingUserStore)) (http.Handler, *failingUserStore) {
	t.Helper()
	base := user.NewMemoryStore("")
	ctx := context.Background()
	_ = base.Upsert(ctx, "admin@example.com", user.RoleAdmin)
	_ = base.Upsert(ctx, "viewer@example.com", user.RoleViewer)
	_ = base.AddToGroup(ctx, "viewer@example.com", "team-a")
	store := &failingUserStore{MemoryStore: base}
	if configure != nil {
		configure(store)
	}
	counter, err := meter.Int64Counter("orders.created")
	if err != nil {
		t.Fatalf("メトリクスを作れない: %v", err)
	}
	return NewHandler(store, counter, "", user.NoopInviteMailer{}, nil), store
}

func TestStoreErrorsReturn500(t *testing.T) {
	boom := errors.New("テスト用のエラー")

	cases := []struct {
		name      string
		configure func(s *failingUserStore)
		method    string
		path      string
		email     string
		body      string
	}{
		{
			name:      "認可のユーザ取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom },
			method:    http.MethodGet, path: "/api/orders", email: "admin@example.com",
		},
		{
			name:      "一覧の取得に失敗する",
			configure: func(s *failingUserStore) { s.listErr = boom },
			method:    http.MethodGet, path: "/api/users", email: "admin@example.com",
		},
		{
			name:      "対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodPut, path: "/api/users/viewer@example.com", email: "admin@example.com",
			body: `{"role":"operator"}`,
		},
		{
			name:      "ロールの保存に失敗する",
			configure: func(s *failingUserStore) { s.upsertErr = boom },
			method:    http.MethodPut, path: "/api/users/viewer@example.com", email: "admin@example.com",
			body: `{"role":"operator"}`,
		},
		{
			name:      "削除するユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodDelete, path: "/api/users/viewer@example.com", email: "admin@example.com",
		},
		{
			name:      "admin の人数の取得に失敗する",
			configure: func(s *failingUserStore) { s.countErr = boom },
			method:    http.MethodDelete, path: "/api/users/admin@example.com", email: "admin@example.com",
		},
		{
			name:      "ユーザの削除に失敗する",
			configure: func(s *failingUserStore) { s.deleteErr = boom },
			method:    http.MethodDelete, path: "/api/users/viewer@example.com", email: "admin@example.com",
		},
		{
			name:      "グループへの追加に失敗する",
			configure: func(s *failingUserStore) { s.addErr = boom },
			method:    http.MethodPut, path: "/api/users/viewer@example.com/groups/team-b", email: "admin@example.com",
		},
		{
			name:      "グループからの除籍に失敗する",
			configure: func(s *failingUserStore) { s.removeErr = boom },
			method:    http.MethodDelete, path: "/api/users/viewer@example.com/groups/team-a", email: "admin@example.com",
		},
		{
			name:      "グループ追加の対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodPut, path: "/api/users/viewer@example.com/groups/team-b", email: "admin@example.com",
		},
		{
			name:      "グループ除籍の対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodDelete, path: "/api/users/viewer@example.com/groups/team-a", email: "admin@example.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newFailingHandler(t, tc.configure)
			rec := do(t, h, tc.method, tc.path, tc.email, tc.body)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("500 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestMeReturnsIdentity(t *testing.T) {
	// Arrange
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":   user.RoleAdmin,
		"viewer@example.com":  user.RoleViewer,
		"manager@example.com": user.RoleManager,
	}, map[string][]string{
		"viewer@example.com":  {"support", "sales"},
		"manager@example.com": {"sales"},
	})
	cases := []struct {
		name       string
		email      string
		wantRole   user.Role
		wantGroups []string
	}{
		{"グループなしの admin", "admin@example.com", user.RoleAdmin, []string{}},
		{"複数グループの viewer は昇順", "viewer@example.com", user.RoleViewer, []string{"sales", "support"}},
		{"1 グループの manager", "manager@example.com", user.RoleManager, []string{"sales"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			rec := do(t, h, http.MethodGet, "/api/me", tc.email, "")

			// Assert
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/me は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			var body struct {
				Email  string    `json:"email"`
				Role   user.Role `json:"role"`
				Groups []string  `json:"groups"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("JSON を解釈できない: %v", err)
			}
			if body.Email != tc.email || body.Role != tc.wantRole {
				t.Fatalf("email と role が違う: %+v", body)
			}
			if body.Groups == nil || len(body.Groups) != len(tc.wantGroups) {
				t.Fatalf("groups が違う: got %v want %v", body.Groups, tc.wantGroups)
			}
			for i := range tc.wantGroups {
				if body.Groups[i] != tc.wantGroups[i] {
					t.Fatalf("groups が違う: got %v want %v", body.Groups, tc.wantGroups)
				}
			}
		})
	}

	// グループなしは null ではなく空配列 [] で返す。
	rec := do(t, h, http.MethodGet, "/api/me", "admin@example.com", "")
	if !strings.Contains(rec.Body.String(), `"groups":[]`) {
		t.Fatalf("groups は空配列で返すはず: %s", rec.Body.String())
	}
}

func TestDevEmailAuth(t *testing.T) {
	users := map[string]user.Role{
		"dev@example.com":    user.RoleOperator,
		"header@example.com": user.RoleViewer,
		"other@example.com":  user.RoleAdmin,
	}

	t.Run("AUTH_DEV_EMAIL が設定されていてヘッダがなければその email で認証される", func(t *testing.T) {
		// Arrange
		t.Setenv("AUTH_DEV_EMAIL", "Dev@Example.com")
		h := NewHandlerFromEnv(newTestStore(t, users, nil), newTestCounter(t))

		// Act
		rec := do(t, h, http.MethodGet, "/api/me", "", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"email":"dev@example.com"`) {
			t.Fatalf("AUTH_DEV_EMAIL の email で認証されるはず: %s", rec.Body.String())
		}
	})

	t.Run("ヘッダがあるときはヘッダを優先する", func(t *testing.T) {
		// Arrange
		t.Setenv("AUTH_DEV_EMAIL", "dev@example.com")
		h := NewHandlerFromEnv(newTestStore(t, users, nil), newTestCounter(t))

		// Act
		rec := do(t, h, http.MethodGet, "/api/me", "header@example.com", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 のはず: got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"email":"header@example.com"`) {
			t.Fatalf("ヘッダの email が優先されるはず: %s", rec.Body.String())
		}
	})

	t.Run("ヘッダが壊れていれば AUTH_DEV_EMAIL があっても 401", func(t *testing.T) {
		// Arrange
		t.Setenv("AUTH_DEV_EMAIL", "dev@example.com")
		h := NewHandlerFromEnv(newTestStore(t, users, nil), newTestCounter(t))
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("x-amzn-oidc-data", "not-a-jwt")

		// Act
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		// Assert
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("ヘッダを優先して 401 のはず: got %d", rec.Code)
		}
	})

	t.Run("AUTH_DEV_EMAIL が未設定でヘッダもなければ 401", func(t *testing.T) {
		// Arrange
		t.Setenv("AUTH_DEV_EMAIL", "")
		h := NewHandlerFromEnv(newTestStore(t, users, nil), newTestCounter(t))

		// Act
		rec := do(t, h, http.MethodGet, "/api/me", "", "")

		// Assert
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("401 のはず: got %d", rec.Code)
		}
	})
}
