package user

import (
	"context"
	"errors"
	"log/slog"
)

// Actor は操作する人。ユーザ管理のルールは、この人のロールと所属グループで決める。
type Actor struct {
	Email  string
	Role   Role
	Groups []string
}

// hasGroup は、指定したグループに所属しているかを返す。
func (a Actor) hasGroup(group string) bool {
	for _, g := range a.Groups {
		if g == group {
			return true
		}
	}
	return false
}

// ユーザ管理のルールに反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrForbidden は、その人のロールでは操作できないことを表す。
	ErrForbidden = errors.New("権限がない")
	// ErrSelfRoleChange は、自分自身のロールを変更しようとしたことを表す。
	ErrSelfRoleChange = errors.New("自分自身のロールは変更できない")
	// ErrSelfRemoveFromGroup は、自分自身を除籍しようとしたことを表す。
	ErrSelfRemoveFromGroup = errors.New("自分自身をグループから除籍することはできない")
	// ErrLastAdmin は、最後の admin を削除しようとしたことを表す。
	ErrLastAdmin = errors.New("最後の admin は削除できない")
	// ErrNotMember は、所属していないグループから除籍しようとしたことを表す。
	ErrNotMember = errors.New("グループに所属していない")
	// ErrMailFailed は、招待メールを送れなかったことを表す。
	ErrMailFailed = errors.New("招待メールを送信できなかった")
)

// Service は、ユーザとグループの操作のルールを持つ。
// 保存先(UserStore)と招待メール(InviteMailer)は差し替えられ、テストではメモリとフェイクを使う。
type Service struct {
	store  UserStore
	mailer InviteMailer
}

// NewService は、保存先と招待メールの送り方から Service を作る。
func NewService(store UserStore, mailer InviteMailer) *Service {
	return &Service{store: store, mailer: mailer}
}

// sharesGroup は、2 人のグループが 1 つでも重なるかを返す。
func sharesGroup(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

// ListVisible は、actor が見てよいユーザを返す。
// admin は全ユーザ、それ以外(manager)は自分とグループを共有するユーザだけを返す。
func (s *Service) ListVisible(ctx context.Context, actor Actor) ([]User, error) {
	users, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]User, 0, len(users))
	for _, u := range users {
		if actor.Role != RoleAdmin && !sharesGroup(actor.Groups, u.Groups) {
			continue
		}
		out = append(out, u)
	}
	return out, nil
}

// UpsertResult は、Upsert の結果。InviteSent は新規登録のときだけ入る。
type UpsertResult struct {
	User       User
	OldRole    Role
	Created    bool
	InviteSent *bool
}

// Upsert はユーザの登録・ロール変更をする。
// admin は全ユーザのロールを変更でき、未登録の email は登録する。
// manager は共有グループのある viewer / operator だけを viewer / operator に変更できる。
func (s *Service) Upsert(ctx context.Context, actor Actor, email string, role Role) (UpsertResult, error) {
	// 自分自身のロールは誰も変更できない。
	if email == actor.Email {
		return UpsertResult{}, ErrSelfRoleChange
	}

	existing, err := s.store.Get(ctx, email)
	found := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return UpsertResult{}, err
	}

	switch actor.Role {
	case RoleAdmin:
		// admin は全ユーザのロールを変更できる。自分自身は上で弾いているので、
		// 最後の admin が自分を降格することはない。
	case RoleManager:
		// manager は未登録のユーザを登録できない。
		if !found {
			return UpsertResult{}, ErrForbidden
		}
		// 共有グループがなければ変更できない。
		if !sharesGroup(actor.Groups, existing.Groups) {
			return UpsertResult{}, ErrForbidden
		}
		// 変更できるのは viewer と operator だけ。admin / manager には触れない。
		if existing.Role != RoleViewer && existing.Role != RoleOperator {
			return UpsertResult{}, ErrForbidden
		}
		// 付与できるのも viewer と operator だけ。
		if role != RoleViewer && role != RoleOperator {
			return UpsertResult{}, ErrForbidden
		}
	default:
		return UpsertResult{}, ErrForbidden
	}

	res := UpsertResult{User: User{Email: email, Role: role, Groups: []string{}}, Created: !found}
	if found {
		res.OldRole = existing.Role
		res.User.Groups = existing.Groups
	}
	if err := s.store.Upsert(ctx, email, role); err != nil {
		return UpsertResult{}, err
	}

	// 新しく登録したときだけ招待メールを送る。ロール変更では送らない。
	// メールが送れなくても登録はできているので、エラーにはせず、成否を InviteSent で返す。
	if !found {
		sent := false
		if s.mailer != nil {
			if err := s.mailer.SendInvite(ctx, email, role); err != nil {
				slog.ErrorContext(ctx, "招待メールの送信に失敗した", "actor_email", actor.Email, "target_email", email, "error", err)
			} else {
				sent = true
				slog.InfoContext(ctx, "招待メールを送信した", "actor_email", actor.Email, "target_email", email, "role", string(role))
			}
		}
		res.InviteSent = &sent
	}
	return res, nil
}

// ResendInvite は、登録済みのユーザに招待メールを送り直す。呼べるのは admin だけ(ルートの権限表で決める)。
func (s *Service) ResendInvite(ctx context.Context, email string) (User, error) {
	u, err := s.store.Get(ctx, email)
	if err != nil {
		return User{}, err
	}
	if s.mailer == nil {
		return User{}, ErrMailFailed
	}
	if err := s.mailer.SendInvite(ctx, u.Email, u.Role); err != nil {
		return User{}, errors.Join(ErrMailFailed, err)
	}
	return u, nil
}

// AddToGroup はユーザをグループに追加する。呼べるのは admin だけ(ルートの権限表で決める)。
func (s *Service) AddToGroup(ctx context.Context, email, group string) error {
	if _, err := s.store.Get(ctx, email); err != nil {
		return err
	}
	return s.store.AddToGroup(ctx, email, group)
}

// RemoveFromGroup はユーザをグループから除籍する(ユーザ自体は消さない)。
// admin は任意のグループから、manager は自分も所属するグループから viewer / operator だけを
// 除籍できる。自分自身は除籍できない。
func (s *Service) RemoveFromGroup(ctx context.Context, actor Actor, email, group string) (User, error) {
	// 自分自身の除籍は誰もできない。
	if email == actor.Email {
		return User{}, ErrSelfRemoveFromGroup
	}

	target, err := s.store.Get(ctx, email)
	if err != nil {
		return User{}, err
	}

	switch actor.Role {
	case RoleAdmin:
		// admin は任意のグループから除籍できる。
	case RoleManager:
		// manager は自分も所属するグループからだけ除籍できる。
		if !actor.hasGroup(group) {
			return User{}, ErrForbidden
		}
		// 除籍できるのは viewer と operator だけ。admin / manager には触れない。
		if target.Role != RoleViewer && target.Role != RoleOperator {
			return User{}, ErrForbidden
		}
	default:
		return User{}, ErrForbidden
	}

	if err := s.store.RemoveFromGroup(ctx, email, group); err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, ErrNotMember
		}
		return User{}, err
	}
	return target, nil
}

// Delete はユーザ自体を削除する。呼べるのは admin だけ(ルートの権限表で決める)。
// 最後の admin は削除できない。
func (s *Service) Delete(ctx context.Context, email string) (User, error) {
	u, err := s.store.Get(ctx, email)
	if err != nil {
		return User{}, err
	}
	if u.Role == RoleAdmin {
		n, err := s.store.CountAdmins(ctx)
		if err != nil {
			return User{}, err
		}
		if n <= 1 {
			return User{}, ErrLastAdmin
		}
	}
	if err := s.store.Delete(ctx, email); err != nil {
		return User{}, err
	}
	return u, nil
}
