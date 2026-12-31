package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/smtp"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// InviteMailer は、新しく登録したユーザに招待メールを送る。
// 本番は SES、ローカルは Mailpit(SMTP)、テストは偽の実装を使う。
type InviteMailer interface {
	SendInvite(ctx context.Context, to string, role Role) error
}

// inviteText は招待メールの件名と本文を作る。loginURL はログイン画面の URL(APP_BASE_URL)。
func inviteText(to string, role Role, loginURL string) (subject, body string) {
	subject = "[注文・ユーザ管理] アカウントの招待"
	body = fmt.Sprintf(`%s さん

「注文・ユーザ管理」に招待されました。あなたのロールは %s です。

次の URL を開き、「Google でログイン」からこの Google アカウント(%s)でログインしてください。
%s

このメールに心当たりがない場合は、破棄してください。
`, to, role, to, strings.TrimRight(loginURL, "/"))
	return subject, body
}

// errInviteDisabled は、招待メールの送り方が設定されていないことを表す。
var errInviteDisabled = errors.New("招待メールの送信が設定されていない(MAIL_FROM が空)")

// noopInviteMailer は何も送らない。MAIL_FROM が空のときとテストで使う。
// 送信できなかったことを応答で伝えられるよう、エラーを返す。
type noopInviteMailer struct{}

func (noopInviteMailer) SendInvite(context.Context, string, Role) error {
	return errInviteDisabled
}

// smtpInviteMailer は SMTP で招待メールを送る。ローカルの Mailpit で使う。
type smtpInviteMailer struct {
	addr     string
	from     string
	loginURL string
}

func (m *smtpInviteMailer) SendInvite(_ context.Context, to string, role Role) error {
	subject, body := inviteText(to, role, m.loginURL)
	msg := buildMIMEMessage(m.from, to, subject, body)
	// ローカルの Mailpit は認証なしなので、auth は nil を渡す。
	if err := smtp.SendMail(m.addr, nil, m.from, []string{to}, msg); err != nil {
		return fmt.Errorf("SMTP で招待メールを送れなかった: %w", err)
	}
	return nil
}

// buildMIMEMessage は SMTP で送る本文を組み立てる。行末は CRLF にする。
func buildMIMEMessage(from, to, subject, body string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("UTF-8", subject))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return []byte(b.String())
}

// sesAPI は sesInviteMailer が使う SES の操作。テストでは偽の実装を渡す。
type sesAPI interface {
	SendEmail(ctx context.Context, params *sesv2.SendEmailInput, optFns ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

// sesInviteMailer は Amazon SES の API で招待メールを送る。本番で使う。
type sesInviteMailer struct {
	client   sesAPI
	from     string
	loginURL string
}

func (m *sesInviteMailer) SendInvite(ctx context.Context, to string, role Role) error {
	subject, body := inviteText(to, role, m.loginURL)
	_, err := m.client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(m.from),
		Destination:      &types.Destination{ToAddresses: []string{to}},
		Content: &types.EmailContent{
			Simple: &types.Message{
				Subject: &types.Content{Data: aws.String(subject), Charset: aws.String("UTF-8")},
				Body: &types.Body{
					Text: &types.Content{Data: aws.String(body), Charset: aws.String("UTF-8")},
				},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("SES で招待メールを送れなかった: %w", err)
	}
	return nil
}

// newInviteMailer は環境変数から招待メールの送り方を決める。
//   - MAIL_FROM が空: 送らない(noop)
//   - SMTP_ADDR がある: SMTP(Mailpit など)。認証なし
//   - それ以外: Amazon SES(タスクロールの権限で送る)
func newInviteMailer(ctx context.Context) (InviteMailer, error) {
	from := strings.TrimSpace(os.Getenv("MAIL_FROM"))
	if from == "" {
		slog.Info("MAIL_FROM が空なので、招待メールは送らない")
		return noopInviteMailer{}, nil
	}
	loginURL := strings.TrimSpace(os.Getenv("APP_BASE_URL"))
	if loginURL == "" {
		loginURL = "http://localhost:3000"
	}
	if addr := strings.TrimSpace(os.Getenv("SMTP_ADDR")); addr != "" {
		return &smtpInviteMailer{addr: addr, from: from, loginURL: loginURL}, nil
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("AWS の設定を読めなかった: %w", err)
	}
	return &sesInviteMailer{client: sesv2.NewFromConfig(cfg), from: from, loginURL: loginURL}, nil
}
