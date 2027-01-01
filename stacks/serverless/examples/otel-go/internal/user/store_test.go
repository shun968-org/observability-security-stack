package user

import (
	"context"
	"testing"
)

func TestNewMemoryStoreFromEnvSeedsInitialAdmin(t *testing.T) {
	// Arrange & Act
	store := NewMemoryStoreFromEnv("First@Example.com")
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

func TestNoopInviteMailerReturnsError(t *testing.T) {
	// Arrange
	m := NoopInviteMailer{}

	// Act
	err := m.SendInvite(context.Background(), "viewer@example.com", RoleViewer)

	// Assert
	if err == nil {
		t.Fatal("招待メールを送れないことをエラーで返すはず")
	}
}
