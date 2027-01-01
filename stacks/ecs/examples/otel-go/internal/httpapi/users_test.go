package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"example.com/orders-api/internal/user"
)

func TestAdminUpsertAndChangeRole(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)

	// 未登録の email は admin が登録できる。
	rec := do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("登録は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/api/orders", "bob@example.com", `{"item":"りんご"}`); rec.Code != http.StatusCreated {
		t.Fatalf("operator になった bob は POST /orders できるはず: got %d", rec.Code)
	}

	// ロール変更: viewer に下げる。
	rec = do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":"viewer"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ロール変更は 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/api/orders", "bob@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer に下げた bob は POST /orders できないはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/orders", "bob@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("viewer に下げた bob は GET /orders できるはず: got %d", rec.Code)
	}

	// admin は manager / admin も付与できる。
	if rec := do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":"manager"}`); rec.Code != http.StatusOK {
		t.Fatalf("manager への変更は 200 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":"admin"}`); rec.Code != http.StatusOK {
		t.Fatalf("admin への変更は 200 のはず: got %d", rec.Code)
	}

	// 不正なロールと不正な JSON は 400。
	if rec := do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":"owner"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("未定義のロールは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/api/users/bob@example.com", "admin@example.com", `{"role":`); rec.Code != http.StatusBadRequest {
		t.Fatalf("壊れた JSON は 400 のはず: got %d", rec.Code)
	}
}

func TestAdminListUsersWithGroups(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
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
	if v.Role != user.RoleViewer {
		t.Fatalf("viewer のロールが違う: %+v", v)
	}
	if len(v.Groups) != 2 || v.Groups[0] != "team-a" || v.Groups[1] != "team-b" {
		t.Fatalf("複数グループが返るはず: %+v", v.Groups)
	}
	if a := byEmail["admin@example.com"]; a.Role != user.RoleAdmin || len(a.Groups) != 0 {
		t.Fatalf("admin はグループなしのはず: %+v", a)
	}
}

func TestManagerListUsersOnlySharedGroups(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":     user.RoleAdmin,
		"manager@example.com":   user.RoleManager,
		"shared@example.com":    user.RoleViewer,
		"unrelated@example.com": user.RoleOperator,
		"manager2@example.com":  user.RoleManager,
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
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"target@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"target@example.com":  {"team-a"},
	})

	rec := do(t, h, http.MethodPut, "/api/users/target@example.com", "manager@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("共有グループの viewer は operator に変更できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/api/orders", "target@example.com", `{"item":"りんご"}`); rec.Code != http.StatusCreated {
		t.Fatalf("operator になった target は POST /orders できるはず: got %d", rec.Code)
	}
	// operator を viewer に戻すこともできる。
	rec = do(t, h, http.MethodPut, "/api/users/target@example.com", "manager@example.com", `{"role":"viewer"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("共有グループの operator は viewer に変更できるはず: got %d", rec.Code)
	}
}

func TestManagerCannotChangeUnrelatedUser(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"target@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"target@example.com":  {"team-b"},
	})
	if rec := do(t, h, http.MethodPut, "/api/users/target@example.com", "manager@example.com", `{"role":"operator"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("他所属のユーザの変更は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotChangeAdminOrManager(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"admin@example.com":   user.RoleAdmin,
		"boss@example.com":    user.RoleManager,
		"viewer@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"admin@example.com":   {"team-a"},
		"boss@example.com":    {"team-a"},
		"viewer@example.com":  {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/api/users/admin@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("admin の変更は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/api/users/boss@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager の変更は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotPromoteToAdminOrManager(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"viewer@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "manager@example.com", `{"role":"admin"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("admin への昇格は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "manager@example.com", `{"role":"manager"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager への昇格は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotRegisterNewUser(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"manager@example.com": user.RoleManager},
		map[string][]string{"manager@example.com": {"team-a"}})
	if rec := do(t, h, http.MethodPut, "/api/users/new@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("manager は未登録ユーザを登録できないはず: got %d", rec.Code)
	}
}

func TestSelfRoleChangeIs400(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":   user.RoleAdmin,
		"manager@example.com": user.RoleManager,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
	})
	if rec := do(t, h, http.MethodPut, "/api/users/admin@example.com", "admin@example.com", `{"role":"viewer"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin が自分自身のロールを変更するのは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodPut, "/api/users/manager@example.com", "manager@example.com", `{"role":"viewer"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("manager が自分自身のロールを変更するのは 400 のはず: got %d", rec.Code)
	}
}

func TestManagerCanRemoveSharedViewerFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"viewer@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-a", "team-x"},
	})

	rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com/groups/team-a", "manager@example.com", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("共有グループから viewer を除籍できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	// ユーザ自体は残る。
	if rec := do(t, h, http.MethodGet, "/api/orders", "viewer@example.com", ""); rec.Code != http.StatusOK {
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
	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "manager@example.com", `{"role":"operator"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("除籍後はロール変更できないはず: got %d", rec.Code)
	}
}

func TestManagerCannotRemoveFromGroupNotMember(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"viewer@example.com":  user.RoleViewer,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"viewer@example.com":  {"team-b"},
	})
	if rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com/groups/team-b", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("自分が所属しないグループからの除籍は 403 のはず: got %d", rec.Code)
	}
}

func TestManagerCannotRemoveAdminOrManagerFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"admin@example.com":   user.RoleAdmin,
		"boss@example.com":    user.RoleManager,
	}, map[string][]string{
		"manager@example.com": {"team-a"},
		"admin@example.com":   {"team-a"},
		"boss@example.com":    {"team-a"},
	})
	if rec := do(t, h, http.MethodDelete, "/api/users/admin@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("admin の除籍は 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/boss@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("manager の除籍は 403 のはず: got %d", rec.Code)
	}
}

func TestCannotRemoveSelfFromGroup(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":   user.RoleAdmin,
		"manager@example.com": user.RoleManager,
	}, map[string][]string{
		"admin@example.com":   {"team-a"},
		"manager@example.com": {"team-a"},
	})
	if rec := do(t, h, http.MethodDelete, "/api/users/manager@example.com/groups/team-a", "manager@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("manager が自分自身を除籍するのは 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/admin@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin が自分自身を除籍するのは 400 のはず: got %d", rec.Code)
	}
}

func TestAdminAddAndRemoveGroup(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
	}, nil)

	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin はグループに追加できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com/groups/team-b", "admin@example.com", ""); rec.Code != http.StatusNoContent {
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

	if rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("admin は任意のグループから除籍できるはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("所属していないグループからの除籍は 404 のはず: got %d", rec.Code)
	}
}

func TestAdminDeleteUser(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"admin2@example.com": user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})

	if rec := do(t, h, http.MethodDelete, "/api/users/admin2@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("2 人目の admin は削除できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("viewer は削除できるはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/orders", "viewer@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("削除したユーザは未登録扱いで 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/nobody@example.com", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("いないユーザの削除は 404 のはず: got %d", rec.Code)
	}
}

func TestCannotDeleteLastAdmin(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
	if rec := do(t, h, http.MethodDelete, "/api/users/admin@example.com", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("最後の admin の削除は 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/users", "admin@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("admin は残っているはず: got %d", rec.Code)
	}
}

func TestAddToGroupUnknownUserIs404(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
	if rec := do(t, h, http.MethodPut, "/api/users/nobody@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("存在しないユーザのグループ追加は 404 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/nobody@example.com/groups/team-a", "admin@example.com", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("存在しないユーザの除籍は 404 のはず: got %d", rec.Code)
	}
}

func TestUpsertKeepsGroupsInResponse(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})
	rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "admin@example.com", `{"role":"operator"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ロール変更は 200 のはず: got %d", rec.Code)
	}
	var body userResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if body.Email != "viewer@example.com" || body.Role != user.RoleOperator {
		t.Fatalf("返却内容が違う: %+v", body)
	}
	if len(body.Groups) != 1 || body.Groups[0] != "team-a" {
		t.Fatalf("所属グループが保たれるはず: %+v", body.Groups)
	}
}

func TestUpsertUnknownFieldIs400(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
	}, nil)
	rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "admin@example.com", `{"role":"operator","extra":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("知らない項目を含む JSON は 400 のはず: got %d", rec.Code)
	}
}

func TestAdminCanDeleteSelfWhenAnotherAdminExists(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"admin2@example.com": user.RoleAdmin,
	}, nil)
	if rec := do(t, h, http.MethodDelete, "/api/users/admin@example.com", "admin@example.com", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("別の admin がいれば自分を削除できるはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodGet, "/api/orders", "admin@example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("削除した admin は未登録扱いで 403 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/users", "admin2@example.com", ""); rec.Code != http.StatusOK {
		t.Fatalf("残った admin は使えるはず: got %d", rec.Code)
	}
}

func TestManagerWithoutGroupsSeesEmptyList(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"manager@example.com": user.RoleManager,
		"viewer@example.com":  user.RoleViewer,
	}, nil)
	if users := listUsers(t, h, "manager@example.com"); len(users) != 0 {
		t.Fatalf("グループのない manager には誰も見えないはず: %+v", users)
	}
}

func TestGroupNameBlankIs400(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
	}, map[string][]string{
		"viewer@example.com": {"team-a"},
	})
	// 空白だけのグループ名は空として 400 にする。
	if rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com/groups/%20", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("空白だけのグループ名での追加は 400 のはず: got %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/api/users/viewer@example.com/groups/%20", "admin@example.com", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("空白だけのグループ名での除籍は 400 のはず: got %d", rec.Code)
	}
}

func TestShowsGroupNamesInList(t *testing.T) {
	h := newTestHandler(t, map[string]user.Role{
		"admin@example.com":  user.RoleAdmin,
		"viewer@example.com": user.RoleViewer,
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
