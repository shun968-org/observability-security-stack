package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// oidcHeader は、ALB が付ける x-amzn-oidc-data と同じ形の JWT を作る。
// 署名は検証しないので、中身は適当でよい。
func oidcHeader(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

// newTestHandler は、指定したユーザとグループ所属を入れたメモリ実装でハンドラを作る。
func newTestHandler(t *testing.T, users map[string]Role, groups map[string][]string) http.Handler {
	t.Helper()
	store := newMemoryUserStore("")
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
	counter, err := meter.Int64Counter("orders.created")
	if err != nil {
		t.Fatalf("メトリクスを作れない: %v", err)
	}
	return newHandler(store, counter)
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
	rec := do(t, h, http.MethodGet, "/users", email, "")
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
	h := newTestHandler(t, map[string]Role{"admin@example.com": RoleAdmin}, nil)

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
			req := httptest.NewRequest(http.MethodGet, "/orders", nil)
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
	h := newTestHandler(t, map[string]Role{"admin@example.com": RoleAdmin}, nil)
	if rec := do(t, h, http.MethodGet, "/orders", "stranger@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("未登録の email は 403 のはず: got %d", rec.Code)
	}
}

func TestRoutePermissions(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"viewer@example.com":   RoleViewer,
		"operator@example.com": RoleOperator,
		"manager@example.com":  RoleManager,
		"admin@example.com":    RoleAdmin,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
	})

	cases := []struct {
		name   string
		method string
		path   string
		email  string
		want   int
	}{
		{"viewer は GET /orders", http.MethodGet, "/orders", "viewer@example.com", http.StatusOK},
		{"viewer は POST /orders 不可", http.MethodPost, "/orders", "viewer@example.com", http.StatusForbidden},
		{"viewer は GET /users 不可", http.MethodGet, "/users", "viewer@example.com", http.StatusForbidden},
		{"viewer は DELETE /users/{email} 不可", http.MethodDelete, "/users/operator@example.com", "viewer@example.com", http.StatusForbidden},
		{"operator は GET /orders", http.MethodGet, "/orders", "operator@example.com", http.StatusOK},
		{"operator は POST /orders 可", http.MethodPost, "/orders", "operator@example.com", http.StatusCreated},
		{"operator は GET /users 不可", http.MethodGet, "/users", "operator@example.com", http.StatusForbidden},
		{"manager は GET /users 可", http.MethodGet, "/users", "manager@example.com", http.StatusOK},
		{"manager は POST /orders 可", http.MethodPost, "/orders", "manager@example.com", http.StatusCreated},
		{"manager は DELETE /users/{email} 不可", http.MethodDelete, "/users/viewer@example.com", "manager@example.com", http.StatusForbidden},
		{"manager はグループ追加不可", http.MethodPut, "/users/viewer@example.com/groups/team-a", "manager@example.com", http.StatusForbidden},
		{"admin は GET /users 可", http.MethodGet, "/users", "admin@example.com", http.StatusOK},
		{"admin は POST /orders 可", http.MethodPost, "/orders", "admin@example.com", http.StatusCreated},
		{"表にないルートは admin でも 403", http.MethodGet, "/unknown", "admin@example.com", http.StatusForbidden},
		{"表にないメソッドは 403", http.MethodDelete, "/orders", "admin@example.com", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, h, tc.method, tc.path, tc.email, "")
			if rec.Code != tc.want {
				t.Fatalf("%s %s は %d のはず: got %d (%s)", tc.method, tc.path, tc.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAdminUpsertAndChangeRole(t *testing.T) {
	h := newTestHandler(t, map[string]Role{"admin@example.com": RoleAdmin}, nil)

	// 未登録の email は admin が登録できる。
	rec := do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("登録は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/orders", "bob@example.com", ""); rec.Code != http.StatusCreated {
		t.Fatalf("operator になった bob は POST /orders できるはず: got %d", rec.Code)
	}

	// ロール変更: viewer に下げる。
	rec = do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":"viewer"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ロール変更は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/orders", "bob@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer に下げた bob は POST /orders できないはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/orders", "bob@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("viewer に下げた bob は GET /orders できるはず: got %d", rec.Code)
	}

	// admin は manager / admin も付与できる。
	if rec := do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":"manager"}`); rec.Code != http.StatusOK {
		t.Fatalf("manager への変更は 200 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":"admin"}`); rec.Code != http.StatusOK {
		t.Fatalf("admin への変更は 200 のはず: got %d", rec.Code)
	}

	// 不正なロールと不正な JSON は 400。
	if rec := do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":"owner"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("未定義のロールは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/users/bob@example.com", "admin@example.com", `{"role":`); rec.Code != http.StatusBadRequest {
		t.Fatalf("壊れた JSON は 400 のはず: got %d", rec.Code)
	}
}

func TestAdminListUsersWithGroups(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a", "team-b"},
	})

	users := listUsers(t, h, "admin@example.com")
	if len(users) != 2 {
		t.Fatalf("2 人のはず: got %d", len(users))
	}
	byEmail := map[string]userResponse{}
	for _, u := range users {
		byEmail[u.Email] = u
	}
	v := byEmail["viewer@example.com"]
	if v.Role != RoleViewer {
		t.Fatalf("viewer のロールが違う: %+v", v)
	}
	if len(v.Groups) != 2 || v.Groups[0] != "team-a" || v.Groups[1] != "team-b" {
		t.Fatalf("複数グループが返るはず: %+v", v.Groups)
	}
	if a := byEmail["admin@example.com"]; a.Role != RoleAdmin || len(a.Groups) != 0 {
		t.Fatalf("admin はグループなしのはず: %+v", a)
	}
}

func TestManagerListUsersOnlySharedGroups(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":     RoleAdmin,
		"manager@example.com":   RoleManager,
		"shared@example.com":    RoleViewer,
		"unrelated@example.com": RoleOperator,
		"manager2@example.com":  RoleManager,
	}, map[string][]string{
		"manager@example.com":   {"team-a"},
		"shared@example.com":    {"team-a", "team-x"},
		"unrelated@example.com": {"team-b"},
		"manager2@example.com":  {"team-b"},
	})

	users := listUsers(t, h, "manager@example.com")
	got := map[string]bool{}
	for _, u := range users {
		got[u.Email] = true
		if u.Email == "shared@example.com" {
			if len(u.Groups) != 2 {
				t.Fatalf("shared は 2 グループのはず: %+v", u.Groups)
			}
		}
	}
	if !got["shared@example.com"] {
		t.Fatalf("共有グループのある shared は返るはず: %+v", users)
	}
	if got["unrelated@example.com"] || got["manager2@example.com"] || got["admin@example.com"] {
		t.Fatalf("共有グループのないユーザは返らないはず: %+v", users)
	}
}

func TestManagerCanChangeSharedViewerToOperator(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"target@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"target@example.com":  {"team-a"},
	})

	rec := do(t, h, http.MethodPut, "/users/target@example.com", "manager@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("共有グループの viewer は operator に変更できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/orders", "target@example.com", ""); rec.Code != http.StatusCreated {
		t.Fatalf("operator になった target は POST /orders できるはず: got %d", rec.Code)
	}
	// operator を viewer に戻すこともできる。
	rec = do(t, h, http.MethodPut, "/users/target@example.com", "manager@example.com", `{"role":"viewer"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("共有グループの operator は viewer に変更できるはず: got %d", rec.Code)
	}
}

func TestManagerCannotChangeUnrelatedUser(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"target@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"target@example.com":  {"team-b"},
	})
	if rec := do(t, h, http.MethodPut, "/users/target@example.com", "manager@example.com", `{"role":"operator"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("他所属のユーザの変更は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotChangeAdminOrManager(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"admin@example.com":   RoleAdmin,
		"boss@example.com":    RoleManager,
		"viewer@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"admin@example.com":   {"team-a"},
		"boss@example.com":    {"team-a"},
		"viewer@example.com":  {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/users/admin@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("admin の変更は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/users/boss@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager の変更は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotPromoteToAdminOrManager(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"viewer@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com", "manager@example.com", `{"role":"admin"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("admin への昇格は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com", "manager@example.com", `{"role":"manager"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager への昇格は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotRegisterNewUser(t *testing.T) {
	h := newTestHandler(t, map[string]Role{"manager@example.com": RoleManager},
		map[string][]string{"manager@example.com": {"team-a"}})
	if rec := do(t, h, http.MethodPut, "/users/new@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager は未登録ユーザを登録できないはず: got %d", rec.Code)
	}
}

func TestSelfRoleChangeIs400(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":   RoleAdmin,
		"manager@example.com": RoleManager,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/users/admin@example.com", "admin@example.com", `{"role":"viewer"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin が自分自身のロールを変更するのは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/users/manager@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("manager が自分自身のロールを変更するのは 400 のはず: got %d", rec.Code)
	}
}

func TestManagerCanRemoveSharedViewerFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"viewer@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-a", "team-x"},
	})

	rec := do(t, h, http.MethodDelete, "/users/viewer@example.com/groups/team-a", "manager@example.com", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("共有グループから viewer を除籍できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	// ユーザ自体は残る。
	if rec := do(t, h, http.MethodGet, "/orders", "viewer@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("除籍してもユーザ自体は残るはず: got %d", rec.Code)
	}
	// team-a の所属が消え、team-x は残る。
	users := listUsers(t, h, "manager@example.com")
	for _, u := range users {
		if u.Email == "viewer@example.com" {
			t.Fatalf("共有グループがなくなったので一覧に出ないはず: %+v", u)
		}
	}
	// もう共有グループがないので、manager はロールを変更できない。
	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com", "manager@example.com", `{"role":"operator"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("除籍後はロール変更できないはず: got %d", rec.Code)
	}
}

func TestManagerCannotRemoveFromGroupNotMember(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"viewer@example.com":  RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-b"},
	})
	if rec := do(t, h, http.MethodDelete, "/users/viewer@example.com/groups/team-b", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("自分が所属しないグループからの除籍は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotRemoveAdminOrManagerFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"admin@example.com":   RoleAdmin,
		"boss@example.com":    RoleManager,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"admin@example.com":   {"team-a"},
		"boss@example.com":    {"team-a"},
	})
	if rec := do(t, h, http.MethodDelete, "/users/admin@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("admin の除籍は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/boss@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("manager の除籍は 403 のはず: got %d", rec.Code)
	}
}

func TestCannotRemoveSelfFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":   RoleAdmin,
		"manager@example.com": RoleManager,
	}, map[string][]string{
		"admin@example.com":   {"team-a"},
		"manager@example.com": {"team-a"},
	})
	if rec := do(t, h, http.MethodDelete, "/users/manager@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("manager が自分自身を除籍するのは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/admin@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin が自分自身を除籍するのは 400 のはず: got %d", rec.Code)
	}
}

func TestAdminAddAndRemoveGroup(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, nil)

	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin はグループに追加できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com/groups/team-b", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin はグループに追加できるはず: got %d", rec.Code)
	}
	users := listUsers(t, h, "admin@example.com")
	found := false
	for _, u := range users {
		if u.Email == "viewer@example.com" {
			found = true
			if len(u.Groups) != 2 {
				t.Fatalf("2 グループのはず: %+v", u.Groups)
			}
		}
	}
	if !found {
		t.Fatal("viewer が一覧にいるはず")
	}

	if rec := do(t, h, http.MethodDelete, "/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin は任意のグループから除籍できるはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("所属していないグループからの除籍は 404 のはず: got %d", rec.Code)
	}
}

func TestAdminDeleteUser(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"admin2@example.com": RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})

	if rec := do(t, h, http.MethodDelete, "/users/admin2@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("2 人目の admin は削除できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodDelete, "/users/viewer@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("viewer は削除できるはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/orders", "viewer@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("削除したユーザは未登録扱いで 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/nobody@example.com", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("いないユーザの削除は 404 のはず: got %d", rec.Code)
	}
}

func TestCannotDeleteLastAdmin(t *testing.T) {
	h := newTestHandler(t, map[string]Role{"admin@example.com": RoleAdmin}, nil)
	if rec := do(t, h, http.MethodDelete, "/users/admin@example.com", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("最後の admin の削除は 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/users", "admin@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("admin は残っているはず: got %d", rec.Code)
	}
}

func TestOpenUserStoreFallsBackToMemory(t *testing.T) {
	t.Setenv("DB_HOST", "")
	t.Setenv("INITIAL_ADMIN_EMAIL", "First@Example.com")
	store, closeStore, err := openUserStore(context.Background())
	if err != nil {
		t.Fatalf("メモリ実装で初期化できるはず: %v", err)
	}
	defer closeStore()

	u, err := store.Get(context.Background(), "first@example.com")
	if err != nil {
		t.Fatalf("初期 admin が入っているはず: %v", err)
	}
	if u.Role != RoleAdmin {
		t.Fatalf("初期ユーザは admin のはず: got %s", u.Role)
	}
	if len(u.Groups) != 0 {
		t.Fatalf("初期 admin はグループなしのはず: %+v", u.Groups)
	}
}

func TestMatchPath(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"/users/{email}", "/users/a@example.com", true},
		{"/users/{email}", "/users/", false},
		{"/users/{email}", "/users", false},
		{"/users/{email}", "/users/a/b", false},
		{"/users/{email}/groups/{group}", "/users/a@example.com/groups/team-a", true},
		{"/users/{email}/groups/{group}", "/users/a@example.com/groups", false},
		{"/users/{email}/groups/{group}", "/users/a@example.com/groups/", false},
		{"/orders", "/orders", true},
		{"/orders", "/orders/1", false},
	}
	for _, tc := range cases {
		if got := matchPath(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matchPath(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

// failingUserStore は、指定したメソッドだけエラーを返す UserStore。500 の分岐を試すのに使う。
type failingUserStore struct {
	*memoryUserStore
	getErr    error
	getErrFor string // 空ならすべての email でエラー、値があればその email だけエラー
	listErr   error
	upsertErr error
	deleteErr error
	countErr  error
	addErr    error
	removeErr error
}

func (s *failingUserStore) Get(ctx context.Context, email string) (User, error) {
	if s.getErr != nil && (s.getErrFor == "" || normalizeEmail(email) == s.getErrFor) {
		return User{}, s.getErr
	}
	return s.memoryUserStore.Get(ctx, email)
}

func (s *failingUserStore) List(ctx context.Context) ([]User, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.memoryUserStore.List(ctx)
}

func (s *failingUserStore) Upsert(ctx context.Context, email string, role Role) error {
	if s.upsertErr != nil {
		return s.upsertErr
	}
	return s.memoryUserStore.Upsert(ctx, email, role)
}

func (s *failingUserStore) Delete(ctx context.Context, email string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	return s.memoryUserStore.Delete(ctx, email)
}

func (s *failingUserStore) CountAdmins(ctx context.Context) (int, error) {
	if s.countErr != nil {
		return 0, s.countErr
	}
	return s.memoryUserStore.CountAdmins(ctx)
}

func (s *failingUserStore) AddToGroup(ctx context.Context, email, group string) error {
	if s.addErr != nil {
		return s.addErr
	}
	return s.memoryUserStore.AddToGroup(ctx, email, group)
}

func (s *failingUserStore) RemoveFromGroup(ctx context.Context, email, group string) error {
	if s.removeErr != nil {
		return s.removeErr
	}
	return s.memoryUserStore.RemoveFromGroup(ctx, email, group)
}

// newFailingHandler は、ベースのメモリ実装に admin と viewer を入れたエラー注入用のハンドラを作る。
func newFailingHandler(t *testing.T, configure func(s *failingUserStore)) (http.Handler, *failingUserStore) {
	t.Helper()
	base := newMemoryUserStore("")
	ctx := context.Background()
	_ = base.Upsert(ctx, "admin@example.com", RoleAdmin)
	_ = base.Upsert(ctx, "viewer@example.com", RoleViewer)
	_ = base.AddToGroup(ctx, "viewer@example.com", "team-a")
	store := &failingUserStore{memoryUserStore: base}
	if configure != nil {
		configure(store)
	}
	counter, err := meter.Int64Counter("orders.created")
	if err != nil {
		t.Fatalf("メトリクスを作れない: %v", err)
	}
	return newHandler(store, counter), store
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
			method:    http.MethodGet, path: "/orders", email: "admin@example.com",
		},
		{
			name:      "一覧の取得に失敗する",
			configure: func(s *failingUserStore) { s.listErr = boom },
			method:    http.MethodGet, path: "/users", email: "admin@example.com",
		},
		{
			name:      "対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodPut, path: "/users/viewer@example.com", email: "admin@example.com",
			body: `{"role":"operator"}`,
		},
		{
			name:      "ロールの保存に失敗する",
			configure: func(s *failingUserStore) { s.upsertErr = boom },
			method:    http.MethodPut, path: "/users/viewer@example.com", email: "admin@example.com",
			body: `{"role":"operator"}`,
		},
		{
			name:      "削除するユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodDelete, path: "/users/viewer@example.com", email: "admin@example.com",
		},
		{
			name:      "admin の人数の取得に失敗する",
			configure: func(s *failingUserStore) { s.countErr = boom },
			method:    http.MethodDelete, path: "/users/admin@example.com", email: "admin@example.com",
		},
		{
			name:      "ユーザの削除に失敗する",
			configure: func(s *failingUserStore) { s.deleteErr = boom },
			method:    http.MethodDelete, path: "/users/viewer@example.com", email: "admin@example.com",
		},
		{
			name:      "グループへの追加に失敗する",
			configure: func(s *failingUserStore) { s.addErr = boom },
			method:    http.MethodPut, path: "/users/viewer@example.com/groups/team-b", email: "admin@example.com",
		},
		{
			name:      "グループからの除籍に失敗する",
			configure: func(s *failingUserStore) { s.removeErr = boom },
			method:    http.MethodDelete, path: "/users/viewer@example.com/groups/team-a", email: "admin@example.com",
		},
		{
			name:      "グループ追加の対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodPut, path: "/users/viewer@example.com/groups/team-b", email: "admin@example.com",
		},
		{
			name:      "グループ除籍の対象ユーザの取得に失敗する",
			configure: func(s *failingUserStore) { s.getErr = boom; s.getErrFor = "viewer@example.com" },
			method:    http.MethodDelete, path: "/users/viewer@example.com/groups/team-a", email: "admin@example.com",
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

func TestAddToGroupUnknownUserIs404(t *testing.T) {
	h := newTestHandler(t, map[string]Role{"admin@example.com": RoleAdmin}, nil)
	if rec := do(t, h, http.MethodPut, "/users/nobody@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("存在しないユーザのグループ追加は 404 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/nobody@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("存在しないユーザの除籍は 404 のはず: got %d", rec.Code)
	}
}

func TestUpsertKeepsGroupsInResponse(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})
	rec := do(t, h, http.MethodPut, "/users/viewer@example.com", "admin@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ロール変更は 200 のはず: got %d", rec.Code)
	}
	var body userResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if body.Email != "viewer@example.com" || body.Role != RoleOperator {
		t.Fatalf("返却内容が違う: %+v", body)
	}
	if len(body.Groups) != 1 || body.Groups[0] != "team-a" {
		t.Fatalf("所属グループが保たれるはず: %+v", body.Groups)
	}
}

func TestUpsertUnknownFieldIs400(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, nil)
	rec := do(t, h, http.MethodPut, "/users/viewer@example.com", "admin@example.com", `{"role":"operator","extra":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("知らない項目を含む JSON は 400 のはず: got %d", rec.Code)
	}
}

func TestOrdersListReturnsCreatedOrder(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"operator@example.com": RoleOperator,
		"viewer@example.com":   RoleViewer,
	}, nil)
	if rec := do(t, h, http.MethodGet, "/orders", "viewer@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("注文が無くても GET /orders は 200 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPost, "/orders", "operator@example.com", ""); rec.Code != http.StatusCreated {
		t.Fatalf("POST /orders は 201 のはず: got %d", rec.Code)
	}
	rec := do(t, h, http.MethodGet, "/orders", "viewer@example.com", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /orders は 200 のはず: got %d", rec.Code)
	}
	var orders []order
	if err := json.Unmarshal(rec.Body.Bytes(), &orders); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if len(orders) != 1 || orders[0].ID != "A-001" {
		t.Fatalf("作成した注文が返るはず: %+v", orders)
	}
}

func TestAdminCanDeleteSelfWhenAnotherAdminExists(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"admin2@example.com": RoleAdmin,
	}, nil)
	if rec := do(t, h, http.MethodDelete, "/users/admin@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("別の admin がいれば自分を削除できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodGet, "/orders", "admin@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("削除した admin は未登録扱いで 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/users", "admin2@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("残った admin は使えるはず: got %d", rec.Code)
	}
}

func TestManagerWithoutGroupsSeesEmptyList(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"manager@example.com": RoleManager,
		"viewer@example.com":  RoleViewer,
	}, nil)
	if users := listUsers(t, h, "manager@example.com"); len(users) != 0 {
		t.Fatalf("グループのない manager には誰も見えないはず: %+v", users)
	}
}

func TestGroupNameBlankIs400(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})
	// 空白だけのグループ名は空として 400 にする。
	if rec := do(t, h, http.MethodPut, "/users/viewer@example.com/groups/%20", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("空白だけのグループ名での追加は 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/users/viewer@example.com/groups/%20", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("空白だけのグループ名での除籍は 400 のはず: got %d", rec.Code)
	}
}

func TestRoleLevelAndOIDCHeader(t *testing.T) {
	// 未定義のロールは 0 で、どのロールにも足りない。
	if Role("owner").level() != 0 {
		t.Fatal("未定義のロールの level は 0 のはず")
	}
	if Role("owner").atLeast(RoleViewer) {
		t.Fatal("未定義のロールは viewer にも足りないはず")
	}

	// パディング付きの base64url でもペイロードを読める。
	payload := base64.URLEncoding.EncodeToString([]byte(`{"email":"User@Example.com"}`))
	email, err := emailFromOIDCHeader("aaa." + payload + ".ccc")
	if err != nil {
		t.Fatalf("パディング付きでも読めるはず: %v", err)
	}
	if email != "user@example.com" {
		t.Fatalf("email は小文字にそろえるはず: got %q", email)
	}
}

func TestShowsGroupNamesInList(t *testing.T) {
	h := newTestHandler(t, map[string]Role{
		"admin@example.com":  RoleAdmin,
		"viewer@example.com": RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a", "team-b"},
	})
	users := listUsers(t, h, "admin@example.com")
	for _, u := range users {
		if u.Email == "viewer@example.com" {
			if len(u.Groups) != 2 || u.Groups[0] != "team-a" || u.Groups[1] != "team-b" {
				t.Fatalf("グループ名が並んで返るはず: %+v", u.Groups)
			}
			return
		}
	}
	t.Fatal("viewer が一覧にいるはず")
}
