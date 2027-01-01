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

// setupPGPool は、TEST_DATABASE_DSN があれば実際の Postgres に接続してプールを返す。
// 無ければ統合テストを飛ばす。
func setupPGPool(t *testing.T) *pgxpool.Pool {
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
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Postgres に ping できない: %v", err)
	}
	return pool
}

// setupPGTest は、TEST_DATABASE_DSN があれば実際の Postgres に接続してテスト用のストアを返す。
// 無ければ統合テストを飛ばす。テストで作った行は終了時に消す。
func setupPGTest(t *testing.T) (*pgUserStore, *pgxpool.Pool, string) {
	t.Helper()
	pool := setupPGPool(t)
	ctx := context.Background()
	// マイグレーションでテーブルを用意する(すでに適用済みなら何もしない)。
	if err := platform.ApplyMigrations(ctx, platform.NewPGMigrationDB(pool)); err != nil {
		t.Fatalf("マイグレーションを適用できない: %v", err)
	}
	// TEST_DATABASE_DSN はテスト専用の DB を指す前提で、毎回空にしてから始める。
	// user_groups は ON DELETE CASCADE なので users を空にすれば所属も消える。
	if _, err := pool.Exec(ctx, `TRUNCATE users CASCADE`); err != nil {
		t.Fatalf("users を空にできない: %v", err)
	}

	// ほかのテストとぶつからないよう、実行ごとに違う接頭辞を使う。
	prefix := fmt.Sprintf("pgtest-%d-", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email LIKE $1`, prefix+"%")
	})
	return &pgUserStore{pool: pool}, pool, prefix
}

func TestInitPostgresStoreSeedsInitialAdmin(t *testing.T) {
	_, pool, _ := setupPGTest(t)
	ctx := context.Background()

	// users が 0 件なら、最初の admin がグループなしで入る。
	store, err := initPostgresStore(ctx, pool, "first@example.com", false)
	if err != nil {
		t.Fatalf("初期化できない: %v", err)
	}
	u, err := store.Get(ctx, "first@example.com")
	if err != nil {
		t.Fatalf("初期 admin が入っているはず: %v", err)
	}
	if u.Role != RoleAdmin {
		t.Fatalf("初期ユーザは admin のはず: got %s", u.Role)
	}
	if len(u.Groups) != 0 {
		t.Fatalf("初期 admin はグループなしのはず: %+v", u.Groups)
	}

	// users が 1 件以上あるときは、別の INITIAL_ADMIN_EMAIL は入らない。
	store, err = initPostgresStore(ctx, pool, "second@example.com", false)
	if err != nil {
		t.Fatalf("初期化できない: %v", err)
	}
	if _, err := store.Get(ctx, "second@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("users が空でないときは初期 admin を足さないはず: got %v", err)
	}
	// 空の initialAdmin でもエラーにならない。
	if _, err := initPostgresStore(ctx, pool, "", false); err != nil {
		t.Fatalf("initialAdmin が空でも初期化できるはず: %v", err)
	}
}

func TestInitPostgresStoreWithSeed(t *testing.T) {
	_, pool, _ := setupPGTest(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE users CASCADE`); err != nil {
		t.Fatalf("users を空にできない: %v", err)
	}

	// seed を指定すると seed.sql が適用される。users が空でないので初期 admin は入らない。
	store, err := initPostgresStore(ctx, pool, "first@example.com", true)
	if err != nil {
		t.Fatalf("初期化できない: %v", err)
	}
	if _, err := store.Get(ctx, "admin@example.com"); err != nil {
		t.Fatalf("seed の admin が入っているはず: %v", err)
	}
	if _, err := store.Get(ctx, "first@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("seed で users が空でないので初期 admin は入らないはず: got %v", err)
	}
}

func TestInitPostgresStoreSeedError(t *testing.T) {
	// Arrange
	_, pool, _ := setupPGTest(t)
	boom := errors.New("テスト用のエラー")

	// Act: seed の適用が失敗したらエラーを返す。
	_, err := initPostgresStoreWith(context.Background(), pool, "", true, func(context.Context, platform.SQLExecutor) error {
		return boom
	})

	// Assert
	if !errors.Is(err, boom) {
		t.Fatalf("seed の適用エラーを返すはず: got %v", err)
	}
}

func TestInitPostgresStoreError(t *testing.T) {
	_ = setupPGPool(t)
	dsn := os.Getenv("TEST_DATABASE_DSN")
	closed, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("Postgres に接続できない: %v", err)
	}
	closed.Close()
	// 閉じたプールにマイグレーションを実行するとエラーになる。
	if _, err := initPostgresStore(context.Background(), closed, "first@example.com", false); err == nil {
		t.Fatal("閉じたプールではエラーになるはず")
	}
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
	if u.Email != emailA || u.Role != RoleAdmin {
		t.Fatalf("登録した内容が違う: %+v", u)
	}
	if len(u.Groups) != 0 {
		t.Fatalf("グループは空のはず: %+v", u.Groups)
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

	// CountAdmins は admin の人数を返す。
	before, err := store.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("CountAdmins できない: %v", err)
	}
	if err := store.Upsert(ctx, emailA, RoleAdmin); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	if err := store.Upsert(ctx, emailB, RoleAdmin); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	got, err := store.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("CountAdmins できない: %v", err)
	}
	if got != before+2 {
		t.Fatalf("admin が 2 人増えるはず: before=%d got=%d", before, got)
	}
	if err := store.Upsert(ctx, emailB, RoleViewer); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	got, err = store.CountAdmins(ctx)
	if err != nil {
		t.Fatalf("CountAdmins できない: %v", err)
	}
	if got != before+1 {
		t.Fatalf("admin が 1 人に戻るはず: before=%d got=%d", before, got)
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
	ok, err = store.IsMember(ctx, emailA, "g3")
	if err != nil || ok {
		t.Fatalf("g3 には所属していないはず: ok=%v err=%v", ok, err)
	}
	u, err = store.Get(ctx, emailA)
	if err != nil {
		t.Fatalf("Get できない: %v", err)
	}
	if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
		t.Fatalf("所属グループが並んで返るはず: %+v", u.Groups)
	}

	// 未登録のユーザは外部キーで拒否される。
	if err := store.AddToGroup(ctx, unknown, "g1"); err == nil {
		t.Fatal("未登録のユーザのグループ追加はエラーになるはず")
	}

	// List は email 順に、所属グループつきで返す。
	users, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List できない: %v", err)
	}
	if !sortedByEmail(users) {
		t.Fatalf("email 順で返るはず: %+v", users)
	}
	var foundA, foundB bool
	for _, u := range users {
		switch u.Email {
		case emailA:
			foundA = true
			if len(u.Groups) != 2 || u.Groups[0] != "g1" || u.Groups[1] != "g2" {
				t.Fatalf("emailA の所属グループが違う: %+v", u.Groups)
			}
		case emailB:
			foundB = true
			if u.Role != RoleViewer {
				t.Fatalf("emailB のロールが違う: %s", u.Role)
			}
			if len(u.Groups) != 0 {
				t.Fatalf("emailB のグループは空のはず: %+v", u.Groups)
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("作ったユーザが一覧にいるはず: foundA=%v foundB=%v", foundA, foundB)
	}

	// RemoveFromGroup は所属を消す。もう一度呼ぶと ErrNotFound。
	if err := store.RemoveFromGroup(ctx, emailA, "g1"); err != nil {
		t.Fatalf("RemoveFromGroup できない: %v", err)
	}
	ok, err = store.IsMember(ctx, emailA, "g1")
	if err != nil || ok {
		t.Fatalf("g1 から抜けているはず: ok=%v err=%v", ok, err)
	}
	if err := store.RemoveFromGroup(ctx, emailA, "g1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("所属していないグループの削除は ErrNotFound のはず: got %v", err)
	}

	// ON DELETE CASCADE: ユーザを消すと所属も消える。
	if err := store.AddToGroup(ctx, emailB, "cascade-group"); err != nil {
		t.Fatalf("AddToGroup できない: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM user_groups WHERE email = $1`, emailB).Scan(&n); err != nil {
		t.Fatalf("user_groups を数えられない: %v", err)
	}
	if n != 1 {
		t.Fatalf("emailB は 1 グループに所属するはず: got %d", n)
	}
	if err := store.Delete(ctx, emailB); err != nil {
		t.Fatalf("Delete できない: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM user_groups WHERE email = $1`, emailB).Scan(&n); err != nil {
		t.Fatalf("user_groups を数えられない: %v", err)
	}
	if n != 0 {
		t.Fatalf("ユーザを消すと所属も消えるはず: got %d", n)
	}
	if _, err := store.Get(ctx, emailB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("削除したユーザの取得は ErrNotFound のはず: got %v", err)
	}
	if err := store.Delete(ctx, emailB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("削除済みのユーザの削除は ErrNotFound のはず: got %v", err)
	}

	// emailA を消して、所属が残っていないことも確かめる。
	if err := store.Delete(ctx, emailA); err != nil {
		t.Fatalf("Delete できない: %v", err)
	}
	ok, err = store.IsMember(ctx, emailA, "g2")
	if err != nil || ok {
		t.Fatalf("ユーザを消すと所属も消えるはず: ok=%v err=%v", ok, err)
	}
}

// sortedByEmail は、email が昇順に並んでいるかを返す。
func sortedByEmail(users []User) bool {
	for i := 1; i < len(users); i++ {
		if users[i-1].Email > users[i].Email {
			return false
		}
	}
	return true
}

// users.updated_at は、DB のトリガーで UPDATE のたびに自動で更新される。
// アプリを通さない直接の UPDATE(DBeaver など)でも更新されることを確かめる。
func TestPGUsersUpdatedAtTriggeredByDB(t *testing.T) {
	// Arrange: ユーザを 1 人登録し、登録直後の created_at と updated_at を控える。
	store, pool, prefix := setupPGTest(t)
	ctx := context.Background()
	email := prefix + "trigger@example.com"
	if err := store.Upsert(ctx, email, RoleViewer); err != nil {
		t.Fatalf("Upsert できない: %v", err)
	}
	var createdAt, updatedAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT created_at, updated_at FROM users WHERE email = $1`, email,
	).Scan(&createdAt, &updatedAt); err != nil {
		t.Fatalf("登録直後の時刻を取れない: %v", err)
	}
	// now() はマイクロ秒の精度なので、別のトランザクションになるよう少し待つ。
	time.Sleep(20 * time.Millisecond)

	// Act: アプリを通さず、role だけを直接 UPDATE する(updated_at は指定しない)。
	if _, err := pool.Exec(ctx,
		`UPDATE users SET role = 'operator' WHERE email = $1`, email); err != nil {
		t.Fatalf("直接の UPDATE ができない: %v", err)
	}

	// Assert: role が変わり、updated_at が進み、created_at は変わらない。
	var role string
	var newCreatedAt, newUpdatedAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT role, created_at, updated_at FROM users WHERE email = $1`, email,
	).Scan(&role, &newCreatedAt, &newUpdatedAt); err != nil {
		t.Fatalf("更新後の行を取れない: %v", err)
	}
	if role != string(RoleOperator) {
		t.Fatalf("role が operator になっていない: got %s", role)
	}
	if !newUpdatedAt.After(updatedAt) {
		t.Fatalf("updated_at が自動で更新されていない: before=%s after=%s", updatedAt, newUpdatedAt)
	}
	if !newCreatedAt.Equal(createdAt) {
		t.Fatalf("created_at が変わってはいけない: before=%s after=%s", createdAt, newCreatedAt)
	}
}
