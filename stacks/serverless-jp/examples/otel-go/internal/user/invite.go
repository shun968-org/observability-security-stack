package user

import (
	"context"
	"errors"
)

// InviteMailer は、新しく登録したユーザに招待メールを送る。
// serverless-jp 構成にはメールの送信手段(SES の検証など)を置かないため、常に何も送らない実装を使う。
// テストでは偽の実装に差し替える。
type InviteMailer interface {
	SendInvite(ctx context.Context, to string, role Role) error
}

// errInviteDisabled は、招待メールの送り方が設定されていないことを表す。
var errInviteDisabled = errors.New("招待メールの送信が設定されていない")

// NoopInviteMailer は何も送らない。送信できなかったことを応答で伝えられるよう、エラーを返す。
type NoopInviteMailer struct{}

func (NoopInviteMailer) SendInvite(context.Context, string, Role) error {
	return errInviteDisabled
}
