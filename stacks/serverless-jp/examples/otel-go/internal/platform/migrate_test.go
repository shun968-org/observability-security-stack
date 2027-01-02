package platform

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeMigrationDB は MigrationDB のテスト用の実装。適用した順番と内容を記録する。
type fakeMigrationDB struct {
	applied      map[string]bool
	appliedOrder []string
	appliedSQL   map[string]string
	ensureErr    error
	versionsErr  error
	applyErr     error
	applyErrFor  string
}

func newFakeMigrationDB() *fakeMigrationDB {
	return &fakeMigrationDB{applied: map[string]bool{}, appliedSQL: map[string]string{}}
}

func (f *fakeMigrationDB) EnsureSchemaMigrations(context.Context) error {
	return f.ensureErr
}

func (f *fakeMigrationDB) AppliedVersions(context.Context) (map[string]bool, error) {
	if f.versionsErr != nil {
		return nil, f.versionsErr
	}
	out := map[string]bool{}
	for k, v := range f.applied {
		out[k] = v
	}
	return out, nil
}

func (f *fakeMigrationDB) ApplyMigration(_ context.Context, version, sql string) error {
	if f.applyErr != nil && (f.applyErrFor == "" || f.applyErrFor == version) {
		return f.applyErr
	}
	f.applied[version] = true
	f.appliedOrder = append(f.appliedOrder, version)
	f.appliedSQL[version] = sql
	return nil
}

func TestApplyMigrationsAppliesInOrder(t *testing.T) {
	// Arrange
	db := newFakeMigrationDB()

	// Act
	err := ApplyMigrations(context.Background(), db)

	// Assert
	if err != nil {
		t.Fatalf("適用できるはず: %v", err)
	}
	want := []string{"0001_app_schema", "0002_users", "0003_user_groups", "0004_orders"}
	if len(db.appliedOrder) != len(want) {
		t.Fatalf("適用した件数が違う: got %v", db.appliedOrder)
	}
	for i, v := range want {
		if db.appliedOrder[i] != v {
			t.Fatalf("ファイル名順に適用されるはず: got %v", db.appliedOrder)
		}
		if !strings.Contains(db.appliedSQL[v], "CREATE ") {
			t.Fatalf("%s は CREATE 文を含むはず", v)
		}
	}
}

func TestApplyMigrationsSkipsApplied(t *testing.T) {
	// Arrange
	db := newFakeMigrationDB()
	db.applied["0001_app_schema"] = true

	// Act
	err := ApplyMigrations(context.Background(), db)

	// Assert
	if err != nil {
		t.Fatalf("適用できるはず: %v", err)
	}
	if db.appliedSQL["0001_app_schema"] != "" {
		t.Fatal("適用済みのマイグレーションは実行しないはず")
	}
	if len(db.appliedOrder) != 3 {
		t.Fatalf("残りの 3 件だけ適用するはず: got %v", db.appliedOrder)
	}
}

func TestApplyMigrationsErrors(t *testing.T) {
	boom := errors.New("テスト用のエラー")
	cases := []struct {
		name    string
		setup   func(*fakeMigrationDB)
		wantErr string
	}{
		{
			name:    "schema_migrations の作成に失敗する",
			setup:   func(d *fakeMigrationDB) { d.ensureErr = boom },
			wantErr: "schema_migrations テーブルの作成に失敗した",
		},
		{
			name:    "適用済みの取得に失敗する",
			setup:   func(d *fakeMigrationDB) { d.versionsErr = boom },
			wantErr: "適用済みのマイグレーションの取得に失敗した",
		},
		{
			name:    "適用に失敗する",
			setup:   func(d *fakeMigrationDB) { d.applyErr = boom; d.applyErrFor = "0003_user_groups" },
			wantErr: "マイグレーション 0003_user_groups.sql の適用に失敗した",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			db := newFakeMigrationDB()
			tc.setup(db)

			// Act
			err := ApplyMigrations(context.Background(), db)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !errors.Is(err, boom) {
				t.Fatalf("%q を含むエラーのはず: got %v", tc.wantErr, err)
			}
		})
	}
}
