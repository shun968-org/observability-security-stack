package user

import (
	"context"
	"errors"
	"testing"
)

func TestMemoryUserStore(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore("Initial@Example.com")

	// 初期 admin はグループなしで入る。
	u, err := s.Get(ctx, "initial@example.com")
	if err != nil {
		t.Fatalf("初期 admin が入っているはず: %v", err)
	}
	if u.Role != RoleAdmin || len(u.Groups) != 0 {
		t.Fatalf("初期 admin の内容が違う: %+v", u)
	}
	if _, err := s.Get(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録の取得は ErrNotFound のはず: got %v", err)
	}

	// Upsert と List(メール順)。
	if err := s.Upsert(ctx, "bob@example.com", RoleOperator); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	users, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List できない: %v", err)
	}
	if len(users) != 2 || users[0].Email != "bob@example.com" || users[1].Email != "initial@example.com" {
		t.Fatalf("email 順に 2 人返るはず: %+v", users)
	}

	// グループの追加・重複・確認・削除。
	if err := s.AddToGroup(ctx, "nobody@example.com", "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録ユーザのグループ追加は ErrNotFound のはず: got %v", err)
	}
	for _, g := range []string{"g2", "g1", "g1"} {
		if err := s.AddToGroup(ctx, "bob@example.com", g); err != nil {
			t.Fatalf("AddToGroup(%q) できない: %v", g, err)
		}
	}
	if ok, err := s.IsMember(ctx, "bob@example.com", "g1"); err != nil || !ok {
		t.Fatalf("g1 に所属しているはず: ok=%v err=%v", ok, err)
	}
	if ok, err := s.IsMember(ctx, "bob@example.com", "g3"); err != nil || ok {
		t.Fatalf("g3 には所属していないはず: ok=%v err=%v", ok, err)
	}
	u, err = s.Get(ctx, "bob@example.com")
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
		t.Fatalf("所属グループが並んで返るはず: %+v", u.Groups)
	}
	if err := s.RemoveFromGroup(ctx, "bob@example.com", "g3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("所属していないグループの削除は ErrNotFound のはず: got %v", err)
	}
	if err := s.RemoveFromGroup(ctx, "bob@example.com", "g1"); err != nil {
		t.Fatalf("RemoveFromGroup できない: %v", err)
	}
	if ok, _ := s.IsMember(ctx, "bob@example.com", "g1"); ok {
		t.Fatal("g1 から抜けているはず")
	}

	// admin の人数と削除(所属も一緒に消える)。
	if n, err := s.CountAdmins(ctx); err != nil || n != 1 {
		t.Fatalf("admin は 1 人のはず: n=%d err=%v", n, err)
	}
	if err := s.Delete(ctx, "nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録ユーザの削除は ErrNotFound のはず: got %v", err)
	}
	if err := s.Delete(ctx, "bob@example.com"); err != nil {
		t.Fatalf("Delete できない: %v", err)
	}
	if ok, _ := s.IsMember(ctx, "bob@example.com", "g2"); ok {
		t.Fatal("ユーザを消すと所属も消えるはず")
	}
	if _, err := s.Get(ctx, "bob@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("削除したユーザの取得は ErrNotFound のはず: got %v", err)
	}
	if n, _ := s.CountAdmins(ctx); n != 1 {
		t.Fatalf("admin は 1 人のままのはず: n=%d", n)
	}
}
