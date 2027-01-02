package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orders-api/internal/user"
)

// fakeStore は UserGetter のテスト用の実装。
type fakeStore struct {
	users map[string]user.User
	err   error
}

func (s fakeStore) Get(_ context.Context, email string) (user.User, error) {
	if s.err != nil {
		return user.User{}, s.err
	}
	u, ok := s.users[user.NormalizeEmail(email)]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

// verified は、確認済みの email を持つ ID トークンのクレームを入れたリクエストを返す。
func verified(r *http.Request, email string) *http.Request {
	return r.WithContext(WithClaims(r.Context(), Claims{Subject: "sub-1", Email: email, EmailVerified: true, TokenUse: "id"}))
}

func TestMiddlewareAuthenticatesWithClaims(t *testing.T) {
	// Arrange
	store := fakeStore{users: map[string]user.User{
		"viewer@example.com": {Email: "viewer@example.com", Role: user.RoleViewer},
	}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := IdentityFromContext(r.Context())
		if !ok {
			t.Fatal("Identity が context に入っていない")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(id.Email))
	})
	h := Middleware(store, next)

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req = verified(req, "Viewer@Example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	if rec.Body.String() != "viewer@example.com" {
		t.Fatalf("小文字にそろえた email が context に入るはず: %q", rec.Body.String())
	}
}

func TestMiddlewareRejectsUntrustedIdentity(t *testing.T) {
	store := fakeStore{users: map[string]user.User{
		"admin@example.com": {Email: "admin@example.com", Role: user.RoleAdmin},
	}}
	cases := []struct {
		name  string
		setup func(*http.Request) *http.Request
	}{
		{"クレームがない", func(r *http.Request) *http.Request { return r }},
		{"ヘッダで email を名乗る", func(r *http.Request) *http.Request {
			r.Header.Set("X-User-Email", "admin@example.com")
			return r
		}},
		{"email が確認されていない", func(r *http.Request) *http.Request {
			return r.WithContext(WithClaims(r.Context(), Claims{Email: "admin@example.com", TokenUse: "id"}))
		}},
		{"アクセストークン", func(r *http.Request) *http.Request {
			return r.WithContext(WithClaims(r.Context(), Claims{Email: "admin@example.com", EmailVerified: true, TokenUse: "access"}))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			h := Middleware(store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("ハンドラを呼んではいけない")
			}))
			rec := httptest.NewRecorder()

			// Act
			h.ServeHTTP(rec, tc.setup(httptest.NewRequest(http.MethodGet, "/api/orders", nil)))

			// Assert
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("401 のはず: got %d", rec.Code)
			}
		})
	}
}

func TestClaimsFromAuthorizer(t *testing.T) {
	// Arrange
	authorizer := map[string]any{"claims": map[string]any{
		"sub": "sub-1", "email": "a@example.com", "email_verified": "true", "token_use": "id",
	}}

	// Act
	got := ClaimsFromAuthorizer(authorizer)
	empty := ClaimsFromAuthorizer(nil)

	// Assert
	want := Claims{Subject: "sub-1", Email: "a@example.com", EmailVerified: true, TokenUse: "id"}
	if got != want {
		t.Fatalf("クレームが違う: %+v", got)
	}
	if empty != (Claims{}) {
		t.Fatalf("オーサライザーの情報がなければ空のはず: %+v", empty)
	}
}

// %2F を含む email のパスで、除籍(manager)の権限でユーザの削除(admin)を通さない。
func TestMiddlewareMatchesEscapedPath(t *testing.T) {
	// Arrange
	store := fakeStore{users: map[string]user.User{
		"manager@example.com": {Email: "manager@example.com", Role: user.RoleManager},
	}}
	h := Middleware(store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("ハンドラを呼んではいけない")
	}))
	rec := httptest.NewRecorder()

	// Act
	h.ServeHTTP(rec, verified(httptest.NewRequest(http.MethodDelete, "/api/users/x%2Fgroups%2Fy", nil), "manager@example.com"))

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Fatalf("403 のはず: got %d", rec.Code)
	}
}

// 未登録の 403 だけにコードを付ける。画面は、WAF の 403 やロール不足と区別して案内する。
func TestMiddlewareMarksOnlyUnregisteredUser(t *testing.T) {
	store := fakeStore{users: map[string]user.User{
		"viewer@example.com": {Email: "viewer@example.com", Role: user.RoleViewer},
	}}
	cases := []struct {
		name     string
		email    string
		method   string
		path     string
		wantCode bool
	}{
		{"未登録", "stranger@example.com", http.MethodGet, "/api/me", true},
		{"ロール不足", "viewer@example.com", http.MethodPost, "/api/orders", false},
		{"表にないルート", "stranger@example.com", http.MethodGet, "/api/unknown", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			h := Middleware(store, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("ハンドラを呼んではいけない")
			}))
			rec := httptest.NewRecorder()

			// Act
			h.ServeHTTP(rec, verified(httptest.NewRequest(tc.method, tc.path, nil), tc.email))

			// Assert
			if rec.Code != http.StatusForbidden {
				t.Fatalf("403 のはず: got %d", rec.Code)
			}
			var body struct{ Code string }
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if got := body.Code == CodeUserNotRegistered; got != tc.wantCode {
				t.Fatalf("コードの有無が違う: got %q, want %v", body.Code, tc.wantCode)
			}
			if isJSON := strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json"); isJSON != tc.wantCode {
				t.Fatalf("Content-Type が違う: %q", rec.Header().Get("Content-Type"))
			}
		})
	}
}

func TestMiddlewareAuthorization(t *testing.T) {
	store := fakeStore{users: map[string]user.User{
		"viewer@example.com": {Email: "viewer@example.com", Role: user.RoleViewer},
		"admin@example.com":  {Email: "admin@example.com", Role: user.RoleAdmin},
	}}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

	cases := []struct {
		name   string
		email  string
		method string
		path   string
		want   int
	}{
		{"healthz は API にない", "admin@example.com", http.MethodGet, "/healthz", http.StatusForbidden},
		{"未登録のユーザは 403", "stranger@example.com", http.MethodGet, "/api/orders", http.StatusForbidden},
		{"viewer は GET /api/orders 可", "viewer@example.com", http.MethodGet, "/api/orders", http.StatusOK},
		{"viewer は POST /api/orders 不可", "viewer@example.com", http.MethodPost, "/api/orders", http.StatusForbidden},
		{"表にないルートは 403", "admin@example.com", http.MethodGet, "/api/unknown", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			h := Middleware(store, ok)
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.email != "" {
				req = verified(req, tc.email)
			}
			rec := httptest.NewRecorder()

			// Act
			h.ServeHTTP(rec, req)

			// Assert
			if rec.Code != tc.want {
				t.Fatalf("%d のはず: got %d", tc.want, rec.Code)
			}
		})
	}
}

func TestMiddlewareStoreErrorIs500(t *testing.T) {
	// Arrange
	h := Middleware(fakeStore{err: errors.New("boom")}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("ハンドラを呼んではいけない")
	}))

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	req = verified(req, "admin@example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("500 のはず: got %d", rec.Code)
	}
}

func TestMiddlewareDoesNotLogPerRequestAtInfoLevel(t *testing.T) {
	// Arrange: 既定の Info レベルでは、許可・拒否のどちらのリクエストでもログを出さない。
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	store := fakeStore{users: map[string]user.User{
		"viewer@example.com": {Email: "viewer@example.com", Role: user.RoleViewer},
	}}
	h := Middleware(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Act: 許可されるリクエストと拒否されるリクエストを 1 回ずつ送る。
	allowed := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	allowed = verified(allowed, "viewer@example.com")
	h.ServeHTTP(httptest.NewRecorder(), allowed)

	denied := httptest.NewRequest(http.MethodPost, "/api/orders", nil)
	denied = verified(denied, "viewer@example.com")
	h.ServeHTTP(httptest.NewRecorder(), denied)

	// Assert
	if buf.Len() != 0 {
		t.Fatalf("Info レベルではリクエストごとのログを出さないはず: %s", buf.String())
	}
}
