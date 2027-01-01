// Package user は、ユーザとグループ、ロール、招待メールという業務のまとまりを持つ。
package user

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ErrNotFound は、ユーザやグループの所属が見つからないことを表す。
var ErrNotFound = errors.New("見つからない")

// User は users テーブルの 1 行と、所属グループの一覧。
type User struct {
	Email     string    `json:"email"`
	Role      Role      `json:"role"`
	Groups    []string  `json:"groups"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// UserStore はユーザとグループ所属の保存先。テストではメモリ実装、本番では Postgres 実装を使う。
type UserStore interface {
	// Get は email のユーザを所属グループつきで返す。なければ ErrNotFound。
	Get(ctx context.Context, email string) (User, error)
	// List はすべてのユーザを email 順で返す。
	List(ctx context.Context) ([]User, error)
	// Upsert は email がなければ登録し、あればロールを変更する。所属グループは変えない。
	Upsert(ctx context.Context, email string, role Role) error
	// Delete は email のユーザと所属を消す。なければ ErrNotFound。
	Delete(ctx context.Context, email string) error
	// CountAdmins は admin の人数を返す。最後の admin を守るのに使う。
	CountAdmins(ctx context.Context) (int, error)
	// AddToGroup はユーザをグループに追加する。すでに所属していてもエラーにしない。
	AddToGroup(ctx context.Context, email, group string) error
	// RemoveFromGroup はユーザをグループから外す。所属していなければ ErrNotFound。
	RemoveFromGroup(ctx context.Context, email, group string) error
	// IsMember はユーザがグループに所属しているかを返す。
	IsMember(ctx context.Context, email, group string) (bool, error)
}

// NormalizeEmail は、保存と検索で同じ表記になるようにそろえる。
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// Role はユーザに 1 つだけ割り当てるロール。強さは viewer < operator < manager < admin。
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleManager  Role = "manager"
	RoleAdmin    Role = "admin"
)

// valid は、定義済みのロールかどうかを返す。
func (r Role) Valid() bool {
	switch r {
	case RoleViewer, RoleOperator, RoleManager, RoleAdmin:
		return true
	}
	return false
}

// level はロールの強さを数値で表す。未定義のロールは 0 で、どのルートにも足りない。
func (r Role) level() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleManager:
		return 3
	case RoleAdmin:
		return 4
	}
	return 0
}

// atLeast は、r が必要なロール required 以上かどうかを返す。
func (r Role) AtLeast(required Role) bool {
	return r.level() > 0 && r.level() >= required.level()
}
