package user

import "testing"

func TestRoleLevelAndOIDCHeader(t *testing.T) {
	// 未定義のロールは 0 で、どのロールにも足りない。
	if Role("owner").level() != 0 {
		t.Fatal("未定義のロールの level は 0 のはず")
	}
	if Role("owner").AtLeast(RoleViewer) {
		t.Fatal("未定義のロールは viewer にも足りないはず")
	}
}
