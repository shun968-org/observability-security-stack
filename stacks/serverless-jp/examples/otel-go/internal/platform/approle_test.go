package platform

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

const testRoleARN = "arn:aws:iam::123456789012:role/obs-sec-jp-api-abc"

// fakeAppRoleDB は AppRoleDB のテスト用の実装。実行した文を記録する。
type fakeAppRoleDB struct {
	exists, mapped bool
	execErr        error
	executed       []string
}

func (f *fakeAppRoleDB) RoleExists(context.Context, string) (bool, error) { return f.exists, nil }
func (f *fakeAppRoleDB) RoleMapped(context.Context, string, string) (bool, error) {
	return f.mapped, nil
}
func (f *fakeAppRoleDB) Exec(_ context.Context, sql string) error {
	f.executed = append(f.executed, sql)
	return f.execErr
}

func TestEnsureAppRoleCreatesRoleAndGrants(t *testing.T) {
	// Arrange
	db := &fakeAppRoleDB{}

	// Act
	err := EnsureAppRole(context.Background(), db, testRoleARN)

	// Assert
	if err != nil {
		t.Fatalf("準備できるはず: %v", err)
	}
	want := []string{
		"CREATE ROLE orders_api WITH LOGIN",
		"AWS IAM GRANT orders_api TO '" + testRoleARN + "'",
		"GRANT USAGE ON SCHEMA app TO orders_api",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA app TO orders_api",
	}
	if !slices.Equal(db.executed, want) {
		t.Fatalf("実行した文が違う: %q", db.executed)
	}
}

func TestEnsureAppRoleSkipsExisting(t *testing.T) {
	// Arrange
	db := &fakeAppRoleDB{exists: true, mapped: true}

	// Act
	err := EnsureAppRole(context.Background(), db, testRoleARN)

	// Assert: 権限の付与だけをやり直す(あとから増えた表にも効かせる)。
	if err != nil || len(db.executed) != 2 {
		t.Fatalf("GRANT だけのはず: err=%v executed=%q", err, db.executed)
	}
}

func TestEnsureAppRoleRejectsBadARN(t *testing.T) {
	for _, arn := range []string{
		"",
		"arn:aws:iam::123456789012:user/alice",
		"arn:aws:iam::123456789012:role/x'; DROP SCHEMA app; --",
	} {
		// Arrange
		db := &fakeAppRoleDB{}

		// Act
		err := EnsureAppRole(context.Background(), db, arn)

		// Assert
		if err == nil || len(db.executed) != 0 {
			t.Errorf("%q は実行前に拒否されるはず: err=%v executed=%q", arn, err, db.executed)
		}
	}
}

func TestEnsureAppRoleReturnsExecError(t *testing.T) {
	// Arrange
	boom := errors.New("テスト用のエラー")
	db := &fakeAppRoleDB{execErr: boom}

	// Act
	err := EnsureAppRole(context.Background(), db, testRoleARN)

	// Assert
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "作成に失敗") {
		t.Fatalf("元のエラーを包んで返すはず: %v", err)
	}
}
