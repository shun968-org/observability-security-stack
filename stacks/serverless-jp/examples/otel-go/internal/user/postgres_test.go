package user

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/orders-api/internal/platform"
)

// setupPGTest は、TEST_DATABASE_DSN があれば実際の Postgres(DSQL 互換の SQL)に接続して
// テスト用のストアを返す。無ければ統合テストを飛ばす。テストで作った行は終了時に消す。
func setupPGTest(t *testing.T) (*pgUserStore, *pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("Postgres に接続できない: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		t.Fatalf("マイグレーションを適用できない: %v", err)
	}
	store := NewPostgresStore(pool)
	prefix := fmt.Sprintf("pgtest-%d-", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM app.user_groups WHERE email LIKE $1`, prefix+"%")
		_, _ = pool.Exec(context.Background(), `DELETE FROM app.users WHERE email LIKE $1`, prefix+"%")
	})
	return store.(*pgUserStore), pool, prefix
}

func TestInitPostgresStoreSeedsInitialAdmin(t *testing.T) {
	store, pool, prefix := setupPGTest(t)
	ctx := context.Background()
	// テスト用の接頭辞の行だけを消して、ほかのテストとぶつからないようにする。
	if _, err := pool.Exec(ctx, `DELETE FROM app.users WHERE email LIKE $1`, prefix+"%"); err != nil {
		t.Fatalf("users を消せない: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app.users`).Scan(&n); err != nil {
		t.Fatalf("人数を数えられない: %v", err)
	}
	if n > 0 {
		t.Skip("users が空でないので初期 admin のテストを飛ばす")
	}

	// Act: users が 0 件なら、最初の admin がグループなしで入る。
	created, err := SeedInitialAdmin(ctx, pool, "first@example.com")
	if err != nil || !created {
		t.Fatalf("初期 admin を登録できるはず: created=%v err=%v", created, err)
	}
	again, err := SeedInitialAdmin(ctx, pool, "second@example.com")
	if err != nil || again {
		t.Fatalf("ユーザがいれば登録しないはず: created=%v err=%v", again, err)
	}

	// Assert
	u, err := store.Get(ctx, "first@example.com")
	if err != nil {
		t.Fatalf("初期 admin が入っているはず: %v", err)
	}
	if u.Role != RoleAdmin || len(u.Groups) != 0 {
		t.Fatalf("初期 admin は admin でグループなしのはず: %+v", u)
	}
	t.Cleanup(func() { _ = store.Delete(context.Background(), "first@example.com") })
}

func TestPGUserStoreCRUD(t *testing.T) {
	store, pool, prefix := setupPGTest(t)
	ctx := context.Background()

	emailA := prefix + "a@example.com"
	emailB := prefix + "b@example.com"
	unknown := prefix + "nobody@example.com"

	// 未登録の取得は ErrNotFound。
	if _, err := store.Get(ctx, unknown); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録の取得は ErrNotFound のはず: got %v", err)
	}

	// Upsert で新規登録。大文字の email は小文字にそろえられる。
	if err := store.Upsert(ctx, strings.ToUpper(emailA), RoleAdmin); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	u, err := store.Get(ctx, emailA)
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if u.Email != emailA || u.Role != RoleAdmin || len(u.Groups) != 0 {
		t.Fatalf("登録した内容が違う: %+v", u)
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		t.Fatalf("時刻が入るはず: %+v", u)
	}

	// Upsert は既存ユーザのロールを変える。
	if err := store.Upsert(ctx, emailA, RoleOperator); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	u, err = store.Get(ctx, emailA)
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if u.Role != RoleOperator {
		t.Fatalf("ロールが operator に変わるはず: got %s", u.Role)
	}

	// CHECK 制約に合わないロールは拒否される。
	if err := store.Upsert(ctx, emailA, Role("owner")); err == nil {
		t.Fatal("未定義のロールはエラーになるはず")
	}

	// AddToGroup は追加でき、重複してもエラーにならない。
	for _, g := range []string{"g2", "g1", "g1"} {
		if err := store.AddToGroup(ctx, emailA, g); err != nil {
			t.Fatalf("AddToGroup(%q) できない: %v", g, err)
		}
	}
	ok, err := store.IsMember(ctx, emailA, "g1")
	if err != nil || !ok {
		t.Fatalf("g1 に所属しているはず: ok=%v err=%v", ok, err)
	}
	u, err = store.Get(ctx, emailA)
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
		t.Fatalf("所属グループが並んで返るはず: %+v", u.Groups)
	}

	// 未登録のユーザのグループ追加は ErrNotFound。
	if err := store.AddToGroup(ctx, unknown, "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未登録のユーザのグループ追加は ErrNotFound のはず: got %v", err)
	}

	// List は email 順に、所属グループつきで返す。
	users, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List できない: %v", err)
	}
	var foundA bool
	for _, u := range users {
		if u.Email == emailA {
			foundA = true
			if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
				t.Fatalf("emailA の所属グループが違う: %+v", u.Groups)
			}
		}
	}
	if !foundA {
		t.Fatalf("作ったユーザが一覧にいるはず")
	}

	// RemoveFromGroup は所属を消す。もう一度呼ぶと ErrNotFound。
	if err := store.RemoveFromGroup(ctx, emailA, "g1"); err != nil {
		t.Fatalf("RemoveFromGroup できない: %v", err)
	}
	if err := store.RemoveFromGroup(ctx, emailA, "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("所属していないグループの削除は ErrNotFound のはず: got %v", err)
	}

	// Delete はユーザと所属を消す。
	if err := store.Upsert(ctx, emailB, RoleViewer); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	if err := store.AddToGroup(ctx, emailB, "cascade-group"); err != nil {
		t.Fatalf("AddToGroup できない: %v", err)
	}
	if err := store.Delete(ctx, emailB); err != nil {
		t.Fatalf("Delete できない: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM app.user_groups WHERE email = $1`, emailB).Scan(&n); err != nil {
		t.Fatalf("user_groups を数えられない: %v", err)
	}
	if n != 0 {
		t.Fatalf("ユーザを消すと所属も消えるはず: got %d", n)
	}
	if err := store.Delete(ctx, emailB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("削除済みのユーザの削除は ErrNotFound のはず: got %v", err)
	}
}
