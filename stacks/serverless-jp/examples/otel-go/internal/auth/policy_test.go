package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMatchPath(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"/api/users/{email}", "/api/users/a@example.com", true},
		{"/api/users/{email}", "/api/users/", false},
		{"/api/users/{email}", "/api/users", false},
		{"/api/users/{email}", "/api/users/a/b", false},
		{"/api/users/{email}/groups/{group}", "/api/users/a@example.com/groups/team-a", true},
		{"/api/users/{email}/groups/{group}", "/api/users/a@example.com/groups", false},
		{"/api/users/{email}/groups/{group}", "/api/users/a@example.com/groups/", false},
		{"/api/orders", "/api/orders", true},
		{"/api/orders", "/api/orders/1", false},
		{"/api/me", "/api/me", true},
		{"/api/me", "/api/me/1", false},
	}
	for _, tc := range cases {
		if got := matchPath(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matchPath(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestRoutePatternHidesEmail(t *testing.T) {
	cases := map[string]string{
		"/api/users/a@example.com":            "/api/users/{email}",
		"/api/users/a%40example.com/groups/g": "/api/users/{email}/groups/{group}",
		"/api/unknown/a@example.com":          "/api/*",
	}
	for target, want := range cases {
		// Act
		got := RoutePattern(httptest.NewRequest(http.MethodGet, target, nil))

		// Assert
		if got != want {
			t.Errorf("RoutePattern(%q) = %q, want %q", target, got, want)
		}
	}
}
