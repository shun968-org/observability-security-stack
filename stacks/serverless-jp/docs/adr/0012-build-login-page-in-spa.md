# ADR-0012: Cognito のホストされた画面を使わず、ログイン画面を SPA に作る

- ステータス: 採用
- 日付: 2027-01-02
- 関連: [ADR-0006](0006-serve-spa-through-api-gateway-and-lambda.md)、[ADR-0008](0008-abuse-and-cost-guardrails.md)、[ADR-0009](0009-use-rest-api-and-regional-waf.md)、[domestic-only.md](../domestic-only.md)、R1、R9、R11、R14

## コンテキスト

API の認証には Cognito のユーザープールを使う(ADR-0009)。ログイン画面は、Cognito が用意する画面(マネージドログイン)を使うか、自分で作るかを決めていなかった。
この構成は、利用者の通信の経路と TLS の終端を国内に限定する。ログイン画面にはパスワードを入力するので、対象から外せない。

公式ドキュメントで、Cognito の画面を配るドメインを調べた(2027-01-02 確認)。

| ドメイン | 原文 | 国内限定 |
| --- | --- | --- |
| 独自ドメイン | "Amazon Cognito creates a Amazon CloudFront distribution, secured in transit with your ACM certificate." / "The certificate must be in us-east-1 because the certificate is associated with a distribution in CloudFront"([Using your own domain for managed login](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-add-custom-domain.html)) | 満たさない。CloudFront を通る |
| プレフィックスドメイン | "The prefix domain has a prefix of your choosing and is a subdomain of the regional `amazoncognito.com` authentication domain."([Using the Amazon Cognito prefix domain for managed login](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pools-assign-domain-prefix.html)) | **確認できない。** リージョンのドメインとあるが、CloudFront を通らないとは書かれていない |
| ユーザープール API | 東京のエンドポイントは `cognito-idp.ap-northeast-1.amazonaws.com`([Amazon Cognito Identity endpoints and quotas](https://docs.aws.amazon.com/general/latest/gr/cognito_identity.html)) | 満たす。東京のエンドポイントを直接呼ぶ |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| マネージドログイン + 独自ドメイン | CloudFront を通るので、国内限定に反する |
| マネージドログイン + プレフィックスドメイン | CloudFront を通らないことを公式ドキュメントで確認できない。画面のホスト名も自分のドメインにならない |
| 自作の画面から `USER_PASSWORD_AUTH` でサインインする | 実装は簡単だが、パスワードそのものを Cognito に送る |
| 自作の画面を `aws-amplify` で作る | 使うのは認証だけなのに、API、ストレージ、通知などの依存も入る |

## 決定

**ログイン画面を SPA に作り、東京のユーザープール API を SRP で直接呼ぶ。ユーザープールのドメインは作らない。**

- SDK は、AWS 公式の `amazon-cognito-identity-js`(バージョン 10)を使う。AWS SDK にも Amplify にも依存しない。
- 画面が扱うのは、メールアドレスとパスワードでのサインイン、初回の仮パスワードの変更、トークンの更新、サインアウトの 4 つである。
- トークンは `sessionStorage` に置く。タブを閉じると消え、タブの間で共有しない。
- API には ID トークンを `Authorization` ヘッダで送る。オーサライザーにスコープを設定しないので、"API Gateway treats the supplied token as an identity token."([公式ドキュメント](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-enable-cognito-user-pool.html))の扱いになる。
- 静的配信の Lambda が付ける CSP で、スクリプトを自分のオリジンに、通信先を自分のオリジンと東京の Cognito に限る。

判断の根拠:

1. **国内限定を、確認できる事実だけで守れる。** 通信先は、API Gateway と Cognito の東京のエンドポイントの 2 つになる。
2. **パスワードを送らない。** SRP は、パスワードを知っていることだけを証明する。
3. **画面が小さくて済む。** サインアップは閉じている(ADR-0008)ので、登録やメールの確認の画面は要らない。

## 結果

- us-east-1 の証明書と CloudFront が要らないままになる。通信先は R1 と R11 で確かめる。
- 利用者は、管理者が Cognito と DB の両方に登録する。手順は [terraform/README.md](../../terraform/README.md) にある。
- **パスワードを忘れたときは、管理者が再設定する。** 利用者が自分で再設定する画面はない。必要になったら、確認メールの送信元も含めて決める。
- **多要素認証(MFA)は設定しない。** 短期間の検証が目的で、利用者は管理者が作る数人に限り、扱うのは検証用のデータだからである。パスワードが漏れれば、それだけでサインインされることを受け入れる。本番で使うなら、TOTP の登録と入力の画面を足して必須にする。
- **トークンは JavaScript から読める。** 自分のオリジンでスクリプトを実行されると盗まれる。CSP、外部スクリプトを使わないこと、1 時間の有効期限で影響を抑える。
- **サインアウトしても、発行済みの ID トークンは期限(1 時間)まで API で通る。** 公式ドキュメントに "revoked tokens will still be valid if they are verified using any JWT library that verifies the signature and expiration of the token."([Ending user sessions with token revocation](https://docs.aws.amazon.com/cognito/latest/developerguide/token-revocation.html))とあり、API Gateway のオーサライザーが失効を確かめるとは書かれていないので、確かめない前提に立つ。失効まで見るには呼び出しごとに Cognito へ問い合わせる処理が要り、この検証には見合わない。期限を短くすると更新が増えるので、1 時間を受け入れる。すぐに止めるときは、DB のユーザを消す。API は呼び出しごとに DB のロールを見る。
- **サインインは、API Gateway に付けた WAF を通らない。** ユーザープール API を直接呼ぶためである。ユーザープールにも WAF を付けられるが、固定費がもう 1 リソース分(2027-02-01 以降 約 $7.30/月)増える。サインアップは閉じてあり、利用者は数人なので、MAU の課金が膨らむこともない。このため付けない。パスワードの総当たりは WAF では止まらないことを受け入れ、Cognito の組み込みのクォータと、スロットリングのアラームで見張る(ADR-0008)。
- SDK のバージョン 10 は 2026-12 に出た作り直しである。サインインの流れは、単体テストで送信内容とエラーの変換までを、R9 と R14 で本物のユーザープールとのやり取りを確かめる。
- メールアドレスは API がユーザを見分ける鍵なので、利用者自身には書き換えさせない。アプリクライアントの書き込み属性から `email` を外す。省略すると "the app client has write access to all standard and custom attributes."([公式ドキュメント](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-settings-attributes.html))になるためである。
- 2027-01-02 追記: 「決定」の根拠 2 の「パスワードを送らない」は、通常のサインインに限る。仮パスワードで入ったあとの新しいパスワードは、`NEW_PASSWORD_REQUIRED` の応答に入れて、TLS で Cognito に送る(自分たちの API には送らない)。
