# ADR-0012: ユーザの招待を Amazon SES のメールで知らせる

- ステータス: 採用
- 日付: 2026-12-31
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0010](0010-use-alb-oidc-with-google-and-rbac.md)、[ADR-0011](0011-frontend-with-react-and-local-dev-environment.md)、[local-development.md](../local-development.md)

## コンテキスト

ADR-0010 で、ユーザは admin がメールアドレスとロールを事前登録し、本人が Google アカウントでログインする仕組みにした。登録されたことはアプリの画面にしか出ないため、招待された本人は自分が登録されたことも、どのロールかを知るすべがない。招待されたことをメールで知らせる必要がある。

働く制約は次のとおりである。

- API のタスクはプライベートサブネットにあり、外への通信は VPC エンドポイントだけ(ADR-0004)。NAT ゲートウェイは置かない。
- 通信の経路と処理の場所は国内に限定する(ADR-0004)。メールの送信先は外部のメールサーバーになる。
- 認証情報は IAM のロールで渡し、長期のアクセスキーは置かない(SSM のポート転送を使う ADR-0009 でも長期キーを持たない方針)。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| Amazon SES の API を VPC エンドポイント(`email`)経由で呼ぶ | 採用 | 既存の VPC エンドポイントの方式にそのまま乗る。タスクロールの IAM で送れる。東京リージョン内で完結する |
| SES の SMTP エンドポイント(`email-smtp`)を使う | 却下 | SMTP の認証情報(IAM ユーザーの SMTP パスワード)を Secrets Manager で持つ必要があり、ロールで完結しない |
| SendGrid などの外部 SMTP サービス | 却下 | 外部への外向き通信が必要になり、VPC エンドポイントだけの構成とぶつかる。認証情報も外部に置く |
| Cognito の招待メール | 却下 | 認証は ALB の OIDC(Google)で行っており、Cognito を挟む判断は ADR-0010 で却下した |
| メールを送らず、画面の案内だけにする | 却下 | 招待された本人に届かない |

## 決定

**新しくユーザを登録したときだけ、Amazon SES で招待メールを送る。API は VPC エンドポイント(`email`)経由で SES の SendEmail を呼び、タスクロールに検証済みドメインからの送信だけを許す。ローカルは Mailpit(SMTP)で受信を確認する。**

決定の内容:

1. 招待メールは、admin が新しい email を登録したとき(`PUT /api/users/{email}` で未登録だったとき)だけ送る。ロールの変更では送らない。
2. メールには、招待されたこと、ロール、ログイン画面の URL(`APP_BASE_URL`)、その Google アカウントでログインする手順を載せる。送信元は `MAIL_FROM`(`noreply@<ドメイン>`)とする。
3. 本番は Amazon SES の API を使う。`terraform/email.tf` でドメインの検証(TXT)と DKIM(CNAME)のレコードを Route 53 に置き、タスクロールに `ses:SendEmail` を検証済みドメインの ARN に対してだけ付ける。SES の VPC エンドポイント(`email`)をインターフェース型で追加する。
4. ローカルは Mailpit を compose に足し、API は `SMTP_ADDR=mailpit:1025` で SMTP 送信する。受信したメールは http://localhost:8025 で確認できる。
5. メールの送信に失敗しても、ユーザの登録は成功として返す。失敗は CloudWatch Logs に残す(メールの本文や DB の中身は残さない)。
6. 送信の実装は `InviteMailer` インターフェースにし、SES、SMTP、何もしない実装を切り替える。テストは偽の実装を渡す。

判断の根拠:

1. **既存の経路の決め方に乗る。** タスクは VPC エンドポイント経由でしか外の AWS サービスに出ないので、SES もインターフェース型 VPC エンドポイントを 1 つ足すだけでよい。
2. **長期の認証情報が要らない。** タスクロールの IAM ポリシーで、検証済みドメインからの送信だけを許す。
3. **東京リージョン内で完結する。** SES の API 呼び出しは東京の VPC エンドポイントで完結する。メールの配送先は外部になるが、送信の処理は国内にある。
4. **登録はメールに依存しない。** メールが送れなくてもユーザは登録され、admin が画面でロールを伝えられる。

## 結果

- SES のサンドボックスを解除するまで、送信先は SES で検証済みのアドレスに限られる。任意の Google アカウントへ送るには、AWS のコンソールから本番アクセスを申請する。
- ドメインの検証と DKIM のレコードは Terraform で Route 53 に置く。ホストゾーンが Terraform を実行するアカウントと別のアカウントにある場合は、レコードを手で置くか、ホストゾーンを同じアカウントに寄せる。
- SES の費用は送信 1,000 通あたり $0.10 程度で、招待の頻度ではほぼ無視できる。
- 送信に失敗しても登録は成功する。admin が失敗に気づけるよう、登録の応答に `invite_sent`(新規登録のときだけ。送れたか)を含め、画面では「招待メールを送信できませんでした」と表示する。ユーザ管理画面には「招待メールを再送」ボタン(`POST /api/users/{email}/invite`、admin のみ)を置き、再送の失敗は 502 で返す。失敗は CloudWatch Logs の「招待メールの送信に失敗した」にも残る。
- ローカルでは Mailpit(http://localhost:8025)で受信したメールを確認できる。`MAIL_FROM` が空のときは招待メールを送らない。
- 参考:[Amazon SES の VPC エンドポイント](https://docs.aws.amazon.com/ses/latest/dg/send-email-set-up-vpc-endpoints.html)、[Amazon SES の料金](https://aws.amazon.com/ses/pricing/)、[Mailpit](https://mailpit.axllent.org/)
