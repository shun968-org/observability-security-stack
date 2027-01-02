# ADR-0016: ログアウトは Web の nginx で ALB の認証セッション Cookie を失効させる

- ステータス: 採用
- 日付: 2027-01-02
- 関連: [ADR-0005](0005-split-api-and-web-into-separate-ecs-services.md)、[ADR-0010](0010-use-alb-oidc-with-google-and-rbac.md)(決定の 6 のうち、ログアウトの処理を担う場所をこの ADR で改める)、Issue #51

## コンテキスト

ADR-0010 は「ログアウトは ALB の `/logout` でセッション Cookie を消す」とした。実際には ALB にその機能はなく、`/logout` は Web の nginx まで届き、ローカル開発用の固定ページが返っていた。

AWS のドキュメントは、ログアウトをアプリの仕事としている([Authenticate users using an Application Load Balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html) の「Authentication logout」)。

> When an application needs to log out an authenticated user, it should set the expiration time of the authentication session cookie to -1 and redirect the client to the IdP logout endpoint (if the IdP supports one).

> Client logout landing pages are unauthenticated. This means that they cannot be behind an Application Load Balancer rule that requires authentication.

> When a request is sent to the target, the application must set the expiry to -1 for all authentication cookies. Application Load Balancers support cookies up to 16K in size and can therefore create up to 4 shards to send to the client.

働く制約は次のとおりである。

- Google には IdP のログアウトのエンドポイントがない。[ディスカバリドキュメント](https://accounts.google.com/.well-known/openid-configuration)に `end_session_endpoint` がない(2027-01-02 に確認)。
- Cookie を消しても Google のセッションは残る。認証必須のパスへ戻すと、ALB が Google へリダイレクトし、操作なしで再ログインされうる。
- ALB の認証セッション Cookie は `SameSite=None` になる場合があり、Cookie の属性では別のサイトからのリクエストを防げない。`/logout` を GET で受けると、別のサイトのリンクや画像からログアウトさせられる。
- 分割された Cookie の名前の付け方は、AWS のドキュメントに記述が見つからない。sandbox での検証では `<session_cookie_name>-0` だった([cli-log.txt](../verification/cli-log.txt))。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| Web の nginx が Cookie を失効させ、認証なしの画面へ移す | 採用 | AWS のドキュメントの手順に沿う。部品が増えず、利用者の情報も要らない |
| API(Go)で Cookie を失効させる | 却下 | 認証と認可の外に出すルートが API に増える。DB も利用者の情報も使わない処理なので、Web で足りる |
| Cookie を消して `/` へ移す | 却下 | Google のセッションが残っていると、すぐに再ログインされ、ログアウトできたように見えない |
| Google 全体からログアウトさせる | 却下 | Gmail など、利用者が使っているほかの Google サービスからもログアウトさせてしまう。OIDC のログアウトのエンドポイントとして公開された URL もない |
| ログインのたびにアカウントを選ばせる(`prompt=select_account`) | 却下 | セッションが切れる 1 時間ごとに操作が増える。選び直しにパスワードは要らないので、共用の端末の保護にもならない |

## 決定

**Web の nginx が、自分のサイトからの `POST /logout` に対して ALB の認証セッション Cookie を分割分も含めてすべて失効させ、認証なしで開ける `/signed-out` へ移す。**

決定の内容:

1. ALB のリスナーに、`/logout` と `/signed-out` だけを認証なしで Web へ転送するルールを足す。ワイルドカードは使わない。
2. `POST /logout` は、`session_cookie_name` の名前と、末尾に `-0` から `-3` を付けた名前の Cookie を失効させ、303 で `/signed-out` へ移す。名前は Terraform がリスナーと同じ値を環境変数 `AUTH_SESSION_COOKIE_NAME` で渡す。
3. CSRF 対策として、`Sec-Fetch-Site` が `same-origin` の POST だけを通す。このヘッダを送らないブラウザでは、`Origin` のホストが `Host` と一致するときだけ通す。それ以外は 403 にし、Cookie を消さない。
4. `GET /logout` は確認の画面を返すだけで、Cookie を消さない。URL を直接開いた利用者は、画面のボタンからログアウトする。
5. `/signed-out` は、Google アカウントにはログインしたままであることを伝える。再ログインは、利用者がリンクを押したときだけ始まる。
6. `/logout`、`/signed-out`、SPA の入口の `index.html` に `Cache-Control: no-store` を付ける。`index.html` がブラウザに残っていると、ログアウト後に `/` を開いても ALB まで届かず、ログインへ移れない。

判断の根拠:

1. **ALB の仕様に合う。** Cookie の失効はターゲットの仕事で、ログアウト後の画面は認証なしでなければならない。
2. **影響をこのアプリに留められる。** Google のほかのサービスのセッションには触れない。

## 結果

- セッションは ALB のサーバー側では無効にならない。ログアウト前に Cookie の値を写し取られていると、`session_timeout`(3600 秒)まで使える。AWS は有効期限を短くすることを勧めている。
- Google のセッションが残っていれば、`/signed-out` のリンクからパスワードなしで再ログインできる。共用の端末では、Google アカウントからもログアウトする必要がある。
- 認証なしで届くパスが 2 つ増える。どちらも固定の画面と Cookie の失効だけで、利用者の情報は返さない。
- 分割された Cookie の名前は観測に基づく。AWS が変えると消し残りが出るので、AWS 上の確認で `Set-Cookie` とブラウザの Cookie を見比べる。
- ローカル開発では疑似 ALB(`dev/local-alb`)が先に `/logout` を処理し、これまでどおり `/dev/login` へ戻す。Web の nginx の `/logout` には届かない。
- nginx の応答は `scripts/check-web-logout.sh` で検査し、CI でも走らせる。ALB を通した動きは未確認で、AWS 上での確認が残る。
- 2027-01-02 追記:AWS 上で、ログアウトするとセッションの Cookie が消え、直後の `/api/me` が Google への 302 になることを確かめた。デプロイの直後は、ブラウザに残った古い画面のボタンでは失敗した。画面を読み直すと直る。
