package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"example.com/orders-api/internal/user"
)

// fakeInviteMailer は送信内容を記録する偽の InviteMailer。
type fakeInviteMailer struct {
	mu      sync.Mutex
	sent    []fakeInvite
	sendErr error
}

type fakeInvite struct {
	to   string
	role user.Role
}

func (f *fakeInviteMailer) SendInvite(_ context.Context, to string, role user.Role) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, fakeInvite{to: to, role: role})
	return f.sendErr
}

func (f *fakeInviteMailer) calls() []fakeInvite {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeInvite(nil), f.sent...)
}

func TestUpsertUserInvite(t *testing.T) {
	t.Run("admin が新しいユーザを登録すると招待メールを 1 通送る", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "admin@example.com", `{"role":"viewer"}`)

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 を返すはず: got %d %s", rec.Code, rec.Body.String())
		}
		calls := mailer.calls()
		if len(calls) != 1 {
			t.Fatalf("招待メールは 1 通のはず: got %d", len(calls))
		}
		if calls[0].to != "viewer@example.com" || calls[0].role != user.RoleViewer {
			t.Fatalf("送信先かロールが違う: %+v", calls[0])
		}
		var body upsertUserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("応答を解釈できない: %v", err)
		}
		if body.InviteSent == nil || !*body.InviteSent {
			t.Fatalf("invite_sent が true のはず: %s", rec.Body.String())
		}
	})

	t.Run("既存ユーザのロール変更では招待メールを送らない", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{
			"admin@example.com":  user.RoleAdmin,
			"viewer@example.com": user.RoleViewer,
		}, nil)
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "admin@example.com", `{"role":"operator"}`)

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 を返すはず: got %d %s", rec.Code, rec.Body.String())
		}
		if calls := mailer.calls(); len(calls) != 0 {
			t.Fatalf("招待メールは送らないはず: got %+v", calls)
		}
		var body upsertUserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("応答を解釈できない: %v", err)
		}
		if body.InviteSent != nil {
			t.Fatalf("既存ユーザの更新では invite_sent は入らないはず: %s", rec.Body.String())
		}
	})

	t.Run("招待メールが送れなくても登録は成功し、invite_sent が false になる", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
		mailer := &fakeInviteMailer{sendErr: errors.New("送信に失敗")}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPut, "/api/users/viewer@example.com", "admin@example.com", `{"role":"viewer"}`)

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 を返すはず: got %d %s", rec.Code, rec.Body.String())
		}
		if _, err := store.Get(context.Background(), "viewer@example.com"); err != nil {
			t.Fatalf("登録は残るはず: %v", err)
		}
		var body upsertUserResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("応答を解釈できない: %v", err)
		}
		if body.InviteSent == nil || *body.InviteSent {
			t.Fatalf("invite_sent が false のはず: %s", rec.Body.String())
		}
	})

	t.Run("権限がない登録では招待メールを送らない", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{"manager@example.com": user.RoleManager}, map[string][]string{"manager@example.com": {"sales"}})
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPut, "/api/users/new@example.com", "manager@example.com", `{"role":"viewer"}`)

		// Assert
		if rec.Code != http.StatusForbidden {
			t.Fatalf("403 を返すはず: got %d", rec.Code)
		}
		if calls := mailer.calls(); len(calls) != 0 {
			t.Fatalf("招待メールは送らないはず: got %+v", calls)
		}
	})
}

func TestResendInvite(t *testing.T) {
	t.Run("admin は登録済みユーザに招待メールを送り直せる", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{
			"admin@example.com":  user.RoleAdmin,
			"viewer@example.com": user.RoleViewer,
		}, nil)
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPost, "/api/users/viewer@example.com/invite", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 を返すはず: got %d %s", rec.Code, rec.Body.String())
		}
		calls := mailer.calls()
		if len(calls) != 1 || calls[0].to != "viewer@example.com" || calls[0].role != user.RoleViewer {
			t.Fatalf("登録済みのロールで 1 通送るはず: got %+v", calls)
		}
	})

	t.Run("admin 以外は送り直せない", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{
			"manager@example.com": user.RoleManager,
			"viewer@example.com":  user.RoleViewer,
		}, map[string][]string{"manager@example.com": {"sales"}, "viewer@example.com": {"sales"}})
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPost, "/api/users/viewer@example.com/invite", "manager@example.com", "")

		// Assert
		if rec.Code != http.StatusForbidden {
			t.Fatalf("403 を返すはず: got %d", rec.Code)
		}
		if calls := mailer.calls(); len(calls) != 0 {
			t.Fatalf("招待メールは送らないはず: got %+v", calls)
		}
	})

	t.Run("登録されていないユーザには送れない", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{"admin@example.com": user.RoleAdmin}, nil)
		mailer := &fakeInviteMailer{}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPost, "/api/users/nobody@example.com/invite", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusNotFound {
			t.Fatalf("404 を返すはず: got %d", rec.Code)
		}
		if calls := mailer.calls(); len(calls) != 0 {
			t.Fatalf("招待メールは送らないはず: got %+v", calls)
		}
	})

	t.Run("送信に失敗したら 502 を返す", func(t *testing.T) {
		// Arrange
		store := newTestStore(t, map[string]user.Role{
			"admin@example.com":  user.RoleAdmin,
			"viewer@example.com": user.RoleViewer,
		}, nil)
		mailer := &fakeInviteMailer{sendErr: errors.New("送信に失敗")}
		h := NewHandler(store, newTestCounter(t), "", mailer, nil)

		// Act
		rec := do(t, h, http.MethodPost, "/api/users/viewer@example.com/invite", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("502 を返すはず: got %d %s", rec.Code, rec.Body.String())
		}
	})
}
