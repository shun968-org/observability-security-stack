# OAuth 2.0 の認可コードフロー

## 一言で

認可サーバー(IdP)が発行する一度きりの**認可コード**を、クライアントのサーバーが**トークン**に引き換える流れである。
認可コードはブラウザ経由で運ばれるが、トークンはサーバー間だけでやり取りする。
OAuth 2.0(RFC 6749)の基本のフローで、OpenID Connect もこの流れの上に乗る。

## 流れの図

![OAuth 2.0 の認可コードフロー。利用者(ブラウザ)、ALB(authenticate-oidc)、Google(IdP)、アプリ(ECS タスク)の間で、認可コードをブラウザ経由で運び、ALB と Google のサーバー間でトークンに交換する](images/oauth-authorization-code-flow.png)

図の元は [oauth-authorization-code-flow.drawio](images/oauth-authorization-code-flow.drawio) である。番号は図の矢印の番号である。

| チャネル | 何が通るか | 番号 |
| --- | --- | --- |
| フロントチャネル | ブラウザ(リダイレクトとフォーム)を通る。認可コードはここを通る | 1〜5、10〜11 |
| バックチャネル | クライアントのサーバーと認可サーバーの間の HTTPS。ブラウザを通らない | 6〜9 |

### 4 つの場面

| 場面 | 矢印 | 起きること |
| --- | --- | --- |
| 認可の依頼 | 1〜2 | 未認証のリクエストを受けた ALB が、ブラウザを Google の `authorization_endpoint` へリダイレクトする |
| ログインと認可コード | 3〜5 | 利用者が Google でログインして同意すると、Google がリダイレクト URI に認可コードを付けて返し、ブラウザが ALB に届ける |
| トークンへの交換 | 6〜9 | ALB が認可コードと `client_secret` を `token_endpoint` に送り、トークンを受け取る。そのアクセストークンで `user_info_endpoint` を呼び、email などを得る |
| セッション | 10〜12 | ALB がセッション Cookie を発行し、認証済みのリクエストをアプリへ転送する |

## 用語

| 用語 | 意味 |
| --- | --- |
| 認可サーバー(IdP) | ユーザーを認証し、認可コードやトークンを発行するサーバー。ecs 構成では Google |
| クライアント | 認可を求めるアプリ。ecs 構成では ALB(`authenticate-oidc`) |
| リソースオーナー | 認可を与える人。利用者 |
| 認可コード | ログインと同意の後、認可サーバーが発行する一度きりの短命な引換券。これだけではユーザー情報は取れない |
| リダイレクト URI | 認可サーバーが認可コードを返す先。ecs 構成では `https://<ドメイン>/oauth2/idpresponse` |
| authorization_endpoint | ブラウザをログイン画面へリダイレクトする先。Google では `https://accounts.google.com/o/oauth2/v2/auth` |
| token_endpoint | 認可コードをトークンに交換する API。Google では `https://oauth2.googleapis.com/token` |
| user_info_endpoint | アクセストークンでユーザー情報を取る API。Google では `https://openidconnect.googleapis.com/v1/userinfo` |
| client_id、client_secret | クライアントを認可サーバーに示す ID とパスワード。secret はサーバーだけが持つ |
| アクセストークン | 保護された API を呼ぶための鍵。`user_info_endpoint` に付けて送る。形式は仕様で決まっておらず、Google は JWT ではない不透明な文字列を返す |
| ID トークン | ユーザーの `sub` や `email` などのクレームが入った署名付きトークン(OpenID Connect)。JWT と定められており、Google は RS256 で署名する |
| scope | 何の情報への認可を求めるか。ecs 構成では `openid email profile`。`openid` は OpenID Connect を使う合図(必須)、`email` はメールアドレス、`profile` は名前などのプロフィール情報を求める |
| state | リダイレクトの往復でリクエストを対応づける値。CSRF 対策に使う |
| PKCE | 認可コードの横取りを防ぐ仕組み(RFC 7636)。認可リクエストに付けた `code_challenge` と、トークン交換で送る元の `code_verifier` が対応するかを認可サーバーが確かめる。`client_secret` を安全に持てないクライアント(SPA、モバイルアプリ、CLI)で使う |
| フロントチャネル | ブラウザを通る経路。リダイレクトの URL に値が載る |
| バックチャネル | サーバー間の HTTPS の経路。ブラウザを通らない |

## なぜ認可コードを直接トークンにしないか

- 認可コードはブラウザのリダイレクト URL に載るため、履歴や Referer などに残りうる。外に漏れうる場所を通る。
- 認可コードは短時間で失効し、1 回しか使えない。漏れても悪用しにくい。
- トークンに交換するには `client_secret` が要る。secret を持つサーバーだけがトークンを得られる。
- トークンはブラウザに渡らず、サーバー間(バックチャネル)だけを流れる。

## PKCE(Proof Key for Code Exchange)

認可コードが横取りされた場合の対策である(RFC 7636)。

1. クライアントはトークン交換のたびに、推測できないランダムな値 `code_verifier` を作る。
2. そのハッシュ `code_challenge = BASE64URL(SHA-256(code_verifier))` を認可リクエストに付ける。
3. トークン交換で元の `code_verifier` を送る。
4. 認可サーバーは、認可リクエストで受け取った `code_challenge` と `code_verifier` が対応するかを確かめる。

認可コードだけを盗んでも、`code_verifier` を知らない攻撃者はトークンに交換できない。
`client_secret` を安全に持てないクライアント(ブラウザの SPA、モバイルアプリ、CLI)のための対策で、機密クライアントでも使うことが推奨されている。

ecs 構成では、ALB がサーバー側で `client_secret` を持つ機密クライアントであり、ALB の `authenticate-oidc` は PKCE を使わない。
認可コードをトークンに交換できるのは `client_secret` を持つ ALB だけなので、ecs 構成では PKCE がなくても認可コードの横取りは防げる。

## ecs 構成での位置づけ

- 認証は ALB の HTTPS リスナーの `authenticate-oidc` で行う。設計の背景は [ADR-0010](../adr/0010-use-alb-oidc-with-google-and-rbac.md) にある。
- `client_id` と `client_secret` は Secrets Manager のシークレット `obs-sec-stack/google-oauth` に置き、Terraform がリスナーに渡す([alb.tf](../../terraform/alb.tf))。
- Google Cloud の OAuth クライアントには、承認済みリダイレクト URI に `https://<ドメイン>/oauth2/idpresponse` を登録する。
- 認可(ロールとグループ)は OAuth の範囲の外で、アプリが RDS の `users` と `user_groups` で行う。
- ローカルでは、疑似 ALB の nginx と `oauth2-proxy` で同じ流れを再現する([local-development.md](../local-development.md))。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| ログイン後に `redirect_uri_mismatch` になる | Google Cloud の承認済みリダイレクト URI と `https://<ドメイン>/oauth2/idpresponse` が一致しない | スキーム・ホスト・パスを完全に一致させる |
| ログインのたびに毎回リダイレクトされる | セッション Cookie(`session_cookie_name`)が届いていない、または `session_timeout` を過ぎた | Cookie の属性とドメイン、有効期限(ecs 構成は 3600 秒)を確認する |
| 認可コードを再利用しようとして失敗する | 認可コードは 1 回しか使えない | 交換は 1 回だけ行う。リトライは新しいコードで行う |
| `client_secret` が漏れる | secret をブラウザ側やリポジトリに置いた | secret は Secrets Manager に置き、サーバー(ALB)だけに渡す |

## 参考にした公式ドキュメントの原文

ALB の OIDC 認証について、本文は次の公式ドキュメントを根拠にしている。

- URL: [Authenticate users using an Application Load Balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html)

認可コードをトークンに交換し、user info エンドポイントを呼ぶ流れ(「Authentication flow」の 4〜7):

> 4. The load balancer presents the authorization grant code to the IdP token endpoint.
> 5. Upon receiving a valid authorization grant code, the IdP provides the ID token and access token to the Application Load Balancer.
> 6. The Application Load Balancer then sends the access token to the user info endpoint.
> 7. The user info endpoint exchanges the access token for user claims.

ID トークンはアプリへ渡さず、クレームとアクセストークンを渡すこと(「User claims encoding and signature verification」):

> Access tokens and user claims are different from ID tokens. Access tokens and user claims only allow access to server resources, while ID tokens carry additional information to authenticate a user. The Application Load Balancer creates a new access token when authenticating a user and only passes the access tokens and claims to the backend, however it does not pass the ID token information.

`x-amzn-oidc-data` の中身と、署名の検証が必須であること(「User claims encoding and signature verification」):

> `x-amzn-oidc-data`
> The user claims, in JSON web tokens (JWT) format.
>
> To ensure security, you must verify the signature of `x-amzn-oidc-data` and confirm that the `signer` field in the JWT header matches your Application Load Balancer's ARN.

署名の方式が ES256 であること(同じ節):

> An Application Load Balancer uses ES256 (ECDSA using P-256 and SHA256) to generate the JWT signature.

公開鍵の取得先(同じ節):

> To get the public key, get the key ID from the JWT header and use it to look up the public key from the endpoint. The endpoint for each AWS Region is as follows:
>
> `https://public-keys.auth.elb.{{region}}.amazonaws.com/{{key-id}}`

## 参考

- [RFC 6749: The OAuth 2.0 Authorization Framework](https://www.rfc-editor.org/rfc/rfc6749)
- [RFC 6749 4.1: Authorization Code Grant](https://www.rfc-editor.org/rfc/rfc6749#section-4.1)
- [RFC 7636: Proof Key for Code Exchange by OAuth Public Clients](https://www.rfc-editor.org/rfc/rfc7636)
- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html)
- [Google Identity: OpenID Connect](https://developers.google.com/identity/openid-connect/openid-connect)
- [Application Load Balancer の OIDC 認証](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html)
