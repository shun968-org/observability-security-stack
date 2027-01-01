package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

func TestMiddlewareAuthenticatesWithHeader(t *testing.T) {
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
	h := Middleware(store, "", next)

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set(UserHeader, "Viewer@Example.com")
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

func TestMiddlewareUsesDefaultEmailWhenHeaderMissing(t *testing.T) {
	// Arrange
	store := fakeStore{users: map[string]user.User{
		"admin@example.com": {Email: "admin@example.com", Role: user.RoleAdmin},
	}}
	h := Middleware(store, "Admin@Example.com", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("既定の email で 200 のはず: got %d", rec.Code)
	}
}

func TestMiddlewareRejectsUnauthenticated(t *testing.T) {
	// Arrange
	h := Middleware(fakeStore{}, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("ハンドラを呼んではいけない")
	}))

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("401 のはず: got %d", rec.Code)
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
		{"healthz は認証なしで通る", "", http.MethodGet, "/healthz", http.StatusOK},
		{"未登録のユーザは 403", "stranger@example.com", http.MethodGet, "/api/orders", http.StatusForbidden},
		{"viewer は GET /api/orders 可", "viewer@example.com", http.MethodGet, "/api/orders", http.StatusOK},
		{"viewer は POST /api/orders 不可", "viewer@example.com", http.MethodPost, "/api/orders", http.StatusForbidden},
		{"表にないルートは 403", "admin@example.com", http.MethodGet, "/api/unknown", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			h := Middleware(store, "", ok)
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.email != "" {
				req.Header.Set(UserHeader, tc.email)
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
	h := Middleware(fakeStore{err: errors.New("boom")}, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("ハンドラを呼んではいけない")
	}))

	// Act
	req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	req.Header.Set(UserHeader, "admin@example.com")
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
	h := Middleware(store, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Act: 許可されるリクエストと拒否されるリクエストを 1 回ずつ送る。
	allowed := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
	allowed.Header.Set(UserHeader, "viewer@example.com")
	h.ServeHTTP(httptest.NewRecorder(), allowed)

	denied := httptest.NewRequest(http.MethodPost, "/api/orders", nil)
	denied.Header.Set(UserHeader, "viewer@example.com")
	h.ServeHTTP(httptest.NewRecorder(), denied)

	// Assert
	if buf.Len() != 0 {
		t.Fatalf("Info レベルではリクエストごとのログを出さないはず: %s", buf.String())
	}
}
