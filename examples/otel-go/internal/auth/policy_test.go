package auth

import "testing"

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
