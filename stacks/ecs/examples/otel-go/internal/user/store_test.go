package user

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOpenUserStoreRequiresSecretARNWhenHostIsSet(t *testing.T) {
	// Arrange
	t.Setenv("DATABASE_DSN", "")
	t.Setenv("DB_HOST", "db.example.com")
	t.Setenv("DB_SECRET_ARN", "")

	// Act
	_, closeStore, err := OpenStore(context.Background(), false)

	// Assert
	if err == nil {
		closeStore()
		t.Fatal("DB_HOST があるのに DB_SECRET_ARN が無ければエラーになるはず")
	}
	if !strings.Contains(err.Error(), "DB_SECRET_ARN") {
		t.Fatalf("DB_SECRET_ARN のエラーのはず: got %v", err)
	}
}

func TestOpenUserStoreDatabaseDSNError(t *testing.T) {
	// Arrange: DATABASE_DSN が DB_HOST より優先されることを、DB_HOST が空でも試す。
	t.Setenv("DATABASE_DSN", "postgres://postgres:postgres@127.0.0.1:1/postgres?sslmode=disable")
	t.Setenv("DB_HOST", "")

	// Act
	_, _, err := OpenStore(context.Background(), false)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "DB への接続に失敗した") {
		t.Fatalf("DATABASE_DSN で接続を試みて失敗するはず: got %v", err)
	}
}

func TestOpenUserStoreUsesDatabaseDSN(t *testing.T) {
	// Arrange: TEST_DATABASE_DSN があるときだけ実行する。
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	// DB_HOST は使われないポートにして、DATABASE_DSN が優先されることを確かめる。
	t.Setenv("DATABASE_DSN", dsn)
	t.Setenv("DB_HOST", "127.0.0.1:1")
	t.Setenv("DB_SECRET_ARN", "")
	t.Setenv("INITIAL_ADMIN_EMAIL", "")

	// Act
	store, closeStore, err := OpenStore(context.Background(), false)
	if err != nil {
		t.Fatalf("DATABASE_DSN で接続できるはず: %v", err)
	}
	defer closeStore()

	// Assert: Postgres 実装が使われ、読み書きできる。
	ctx := context.Background()
	email := fmt.Sprintf("dsn-test-%d@example.com", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = store.Delete(context.Background(), email)
	})
	if err := store.Upsert(ctx, email, RoleViewer); err != nil {
		t.Fatalf("Postgres 実装に Upsert できない: %v", err)
	}
	u, err := store.Get(ctx, email)
	if err != nil || u.Role != RoleViewer {
		t.Fatalf("Postgres 実装から Get できるはず: u=%+v err=%v", u, err)
	}
}

func TestOpenStoreFallsBackToMemory(t *testing.T) {
	// Arrange
	t.Setenv("DATABASE_DSN", "")
	t.Setenv("DB_HOST", "")
	t.Setenv("INITIAL_ADMIN_EMAIL", "First@Example.com")

	// Act
	store, closeStore, err := OpenStore(context.Background(), false)
	if err != nil {
		t.Fatalf("メモリ実装で初期化できるはず: %v", err)
	}
	defer closeStore()
	u, err := store.Get(context.Background(), "first@example.com")

	// Assert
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
