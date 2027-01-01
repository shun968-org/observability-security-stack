package user

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

func TestInviteText(t *testing.T) {
	t.Run("件名と本文に招待されたメール、ロール、ログイン URL が入る", func(t *testing.T) {
		// Arrange
		to := "viewer@example.com"
		role := RoleViewer
		loginURL := "https://example.link/"

		// Act
		subject, body := inviteText(to, role, loginURL)

		// Assert
		if subject != "[注文・ユーザ管理] アカウントの招待" {
			t.Fatalf("件名が違う: %q", subject)
		}
		for _, want := range []string{to, "viewer", "https://example.link"} {
			if !strings.Contains(body, want) {
				t.Fatalf("本文に %q が入っていない: %s", want, body)
			}
		}
		if strings.Contains(body, "https://example.link/\n") {
			t.Fatalf("URL の末尾の / が残っている: %s", body)
		}
	})
}

// fakeSES は SendEmail の引数を記録する偽の sesAPI。
type fakeSES struct {
	mu    sync.Mutex
	input *sesv2.SendEmailInput
	err   error
}

func (f *fakeSES) SendEmail(_ context.Context, params *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.input = params
	if f.err != nil {
		return nil, f.err
	}
	return &sesv2.SendEmailOutput{}, nil
}

func TestSESInviteMailer(t *testing.T) {
	t.Run("SES の SendEmail に送信元、宛先、件名、本文を渡す", func(t *testing.T) {
		// Arrange
		client := &fakeSES{}
		mailer := &SESInviteMailer{client: client, from: "noreply@example.link", loginURL: "https://example.link"}

		// Act
		err := mailer.SendInvite(context.Background(), "viewer@example.link", RoleViewer)

		// Assert
		if err != nil {
			t.Fatalf("エラーは返らないはず: %v", err)
		}
		in := client.input
		if in == nil {
			t.Fatal("SendEmail が呼ばれていない")
		}
		if *in.FromEmailAddress != "noreply@example.link" {
			t.Fatalf("送信元が違う: %s", *in.FromEmailAddress)
		}
		if len(in.Destination.ToAddresses) != 1 || in.Destination.ToAddresses[0] != "viewer@example.link" {
			t.Fatalf("宛先が違う: %v", in.Destination.ToAddresses)
		}
		simple := in.Content.Simple
		if !strings.Contains(*simple.Body.Text.Data, "https://example.link") {
			t.Fatalf("本文にログイン URL が入っていない: %s", *simple.Body.Text.Data)
		}
		if simple.Subject.Charset == nil || *simple.Subject.Charset != "UTF-8" {
			t.Fatalf("件名の文字コードが UTF-8 でない")
		}
		if simple.Body.Text.Charset == nil || *simple.Body.Text.Charset != "UTF-8" {
			t.Fatalf("本文の文字コードが UTF-8 でない")
		}
		if simple.Subject.Data == nil || !strings.Contains(*simple.Subject.Data, "招待") {
			t.Fatalf("件名が違う")
		}
		var _ types.Destination // 型の利用を明示
	})

	t.Run("SES がエラーを返したらエラーを返す", func(t *testing.T) {
		// Arrange
		client := &fakeSES{err: errors.New("throttled")}
		mailer := &SESInviteMailer{client: client, from: "noreply@example.link", loginURL: "https://example.link"}

		// Act
		err := mailer.SendInvite(context.Background(), "viewer@example.link", RoleViewer)

		// Assert
		if err == nil || !strings.Contains(err.Error(), "SES") {
			t.Fatalf("SES のエラーを返すはず: %v", err)
		}
	})
}

// startFakeSMTP は、DATA で受け取った本文を channel に流す最小限の SMTP サーバーを立てる。
func startFakeSMTP(t *testing.T) (string, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("テスト用の SMTP サーバーを立てられない: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	received := make(chan string, 1)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				c.Write([]byte("220 localhost ESMTP\r\n"))
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					upper := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
						c.Write([]byte("250 localhost\r\n"))
					case strings.HasPrefix(upper, "MAIL FROM"), strings.HasPrefix(upper, "RCPT TO"):
						c.Write([]byte("250 OK\r\n"))
					case strings.HasPrefix(upper, "DATA"):
						c.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
						var data strings.Builder
						for {
							dl, err := r.ReadString('\n')
							if err != nil {
								return
							}
							if strings.TrimRight(dl, "\r\n") == "." {
								break
							}
							data.WriteString(dl)
						}
						received <- data.String()
						c.Write([]byte("250 OK\r\n"))
					case strings.HasPrefix(upper, "QUIT"):
						c.Write([]byte("221 Bye\r\n"))
						return
					default:
						c.Write([]byte("250 OK\r\n"))
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), received
}

func TestSMTPInviteMailer(t *testing.T) {
	t.Run("SMTP で招待メールを送り、宛先と本文が届く", func(t *testing.T) {
		// Arrange
		addr, received := startFakeSMTP(t)
		mailer := &SMTPInviteMailer{addr: addr, from: "noreply@example.link", loginURL: "https://example.link"}

		// Act
		err := mailer.SendInvite(context.Background(), "viewer@example.link", RoleViewer)

		// Assert
		if err != nil {
			t.Fatalf("エラーは返らないはず: %v", err)
		}
		msg := <-received
		for _, want := range []string{"From: noreply@example.link", "To: viewer@example.link", "https://example.link", "viewer"} {
			if !strings.Contains(msg, want) {
				t.Fatalf("メールに %q が入っていない:\n%s", want, msg)
			}
		}
	})

	t.Run("SMTP に接続できなければエラーを返す", func(t *testing.T) {
		// Arrange: 閉じたポートのアドレスを使う。
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("ポートを確保できない: %v", err)
		}
		addr := ln.Addr().String()
		ln.Close()
		mailer := &SMTPInviteMailer{addr: addr, from: "noreply@example.link", loginURL: "https://example.link"}

		// Act
		err = mailer.SendInvite(context.Background(), "viewer@example.link", RoleViewer)

		// Assert
		if err == nil || !strings.Contains(err.Error(), "SMTP") {
			t.Fatalf("SMTP のエラーを返すはず: %v", err)
		}
	})
}

func TestNewInviteMailer(t *testing.T) {
	t.Run("MAIL_FROM が空なら何も送らない", func(t *testing.T) {
		// Arrange
		t.Setenv("MAIL_FROM", "")
		t.Setenv("SMTP_ADDR", "mailpit:1025")

		// Act
		mailer, err := NewInviteMailer(context.Background())

		// Assert
		if err != nil {
			t.Fatalf("エラーは返らないはず: %v", err)
		}
		if _, ok := mailer.(NoopInviteMailer); !ok {
			t.Fatalf("noop のはず: %T", mailer)
		}
	})

	t.Run("SMTP_ADDR があれば SMTP で送り、APP_BASE_URL が空ならローカルの URL を使う", func(t *testing.T) {
		// Arrange
		t.Setenv("MAIL_FROM", "noreply@example.link")
		t.Setenv("SMTP_ADDR", "mailpit:1025")
		t.Setenv("APP_BASE_URL", "")

		// Act
		mailer, err := NewInviteMailer(context.Background())

		// Assert
		if err != nil {
			t.Fatalf("エラーは返らないはず: %v", err)
		}
		smtpMailer, ok := mailer.(*SMTPInviteMailer)
		if !ok {
			t.Fatalf("SMTP のはず: %T", mailer)
		}
		if smtpMailer.addr != "mailpit:1025" || smtpMailer.from != "noreply@example.link" {
			t.Fatalf("設定が違う: %+v", smtpMailer)
		}
		if smtpMailer.loginURL != "http://localhost:3000" {
			t.Fatalf("ログイン URL が違う: %s", smtpMailer.loginURL)
		}
	})

	t.Run("SMTP_ADDR が空なら SES で送る", func(t *testing.T) {
		// Arrange
		t.Setenv("MAIL_FROM", "noreply@example.link")
		t.Setenv("SMTP_ADDR", "")
		t.Setenv("APP_BASE_URL", "https://example.link")
		t.Setenv("AWS_REGION", "ap-northeast-1")
		t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

		// Act
		mailer, err := NewInviteMailer(context.Background())

		// Assert
		if err != nil {
			t.Fatalf("エラーは返らないはず: %v", err)
		}
		sesMailer, ok := mailer.(*SESInviteMailer)
		if !ok {
			t.Fatalf("SES のはず: %T", mailer)
		}
		if sesMailer.from != "noreply@example.link" || sesMailer.loginURL != "https://example.link" {
			t.Fatalf("設定が違う: %+v", sesMailer)
		}
	})
}
