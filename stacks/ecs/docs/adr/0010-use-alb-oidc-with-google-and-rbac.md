# ADR-0010: ALB の OIDC 認証で Google と連携し、ロールで操作を制限する

- ステータス: 採用
- 日付: 2026-12-31
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0008](0008-use-rds-for-postgresql-in-private-subnets.md)、[design.md](../design.md)(構成)

## コンテキスト

サービスにユーザ管理と権限管理を入れたい。認証は Google を IdP にし、将来他の IdP を足す可能性はある。ユーザごとにロールを 1 つ割り当て、ロールごとにできる操作を制限する(RBAC)。割り当てたロールは admin だけでなく、グループを共有する部下のロールを変える manager のようなユーザ自身も変更できるようにする。グループからの除籍(メンバーシップの削除)もできるようにする。1 人は複数のグループに所属できる。

働く制約は次の 2 つである。

- タスクはプライベートサブネットにあり、インターネットへ出られない(ADR-0004、NAT Gateway なし)。そのため、アプリ自身が Google のトークン検証(JWKS の取得など)をすることができない。
- ALB はパブリックサブネットにあり、Google と通信できる。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| ALB の OIDC 認証(Google に直接)+ アプリの RBAC | 採用 | 部品が増えず、タスクに外への経路が要らない |
| ALB + Cognito User Pool(Google フェデレーション) | 却下 | 今回は Google のみなので、部品と MAU の費用が増える。IdP を増やすときに検討する |
| アプリ内で OIDC を実装 | 却下 | タスクから Google へ出る経路(NAT など)が必要になり、ADR-0004 に反する |
| ロールを SSM パラメータに置く | 却下 | DB は要らないが、ユーザ管理の API が作りにくい |

## 決定

**認証は ALB の HTTPS リスナーの OIDC 認証(authenticate-oidc)で Google に直接行い、認可はアプリが RDS の `users` テーブルのロールと `user_groups` テーブルのグループで行う。ロールは admin / manager / operator / viewer の 4 つで 1 人 1 つとし、ロールごとにできる操作をアプリのコードの定数で決める。ロールは admin に加え、manager がグループを共有する部下のロールを変更し、グループから除籍できる。**

決定の内容:

1. 認証は ALB の HTTPS リスナーの default action を `authenticate-oidc` にして Google に直接リダイレクトする。認可コードフローを使い、Google Cloud で OAuth クライアント(Web アプリケーション、承認済みリダイレクト URI は `https://<ドメイン>/oauth2/idpresponse`)を作る。`client_id` と `client_secret` は Secrets Manager のシークレット `obs-sec-stack/google-oauth`(JSON: `{"client_id":"...","client_secret":"..."}`)に置き、Terraform はそれを読んでリスナーに渡す。
2. 認証後のリクエストには、ALB が `x-amzn-oidc-data`(email などのクレームを含む JWT)と `x-amzn-oidc-identity`(sub)のヘッダを付ける。アプリは `x-amzn-oidc-data` の email を使う。タスクは ALB のセキュリティグループからしか 443 の 8080 を受けないので、クライアントが偽装したヘッダは届かない。
3. ユーザとグループは RDS の 2 つのテーブルで管理する。
   - `users`(`email` 主キー、`role` 1 列、`created_at`、`updated_at`。`role` は admin / manager / operator / viewer の CHECK 制約)
   - `user_groups`(`email` は `users(email)` への外部キーで `ON DELETE CASCADE`、`group_name TEXT`、主キーは `(email, group_name)`)

   1 人 1 ロールは `role` 1 列で表す。1 人は 0 個以上のグループに所属できる(多対多)。未登録の email はログインはできるが 403 にする(登録は admin のみ)。
4. ロールと許可の対応はアプリのコードに定数で持つ(デフォルト拒否)。ルートごとに必要なロールを宣言し、宣言のないルートは拒否する。

   | ロール | できること |
   | --- | --- |
   | viewer | 閲覧(GET /orders) |
   | operator | viewer の操作 + 注文の作成(POST /orders) |
   | manager | operator の操作 + 自分が所属するグループを共有するユーザに対してだけ、GET /users(共有グループのユーザのみ)、PUT /users/{email} で viewer / operator の範囲のロール変更、DELETE /users/{email}/groups/{group} で自分も所属するグループからの除籍(対象が viewer / operator のときのみ) |
   | admin | 全操作 + 全ユーザの一覧・ロール変更(admin / manager の付与も可)・未登録ユーザの登録、PUT /users/{email}/groups/{group} でグループに追加、DELETE /users/{email}/groups/{group} で任意のグループから除籍、DELETE /users/{email} でユーザ削除 |

   manager は admin / manager や自分とグループを共有しないユーザを変更できず、admin への昇格もできない。admin / manager と自分自身は除籍できない。自分自身のロールは誰も変更できない。最後の admin は削除できない。除籍はグループのメンバーシップを消すだけで、ユーザ自体は消さない。
5. ユーザ管理 API は次のとおり。新規の登録は admin のみ行う。
   - `GET /users`(一覧。admin は全ユーザ、manager は共有グループのユーザ)
   - `PUT /users/{email}`(body `{"role":"viewer"}` でロール変更。admin は admin / manager も付与でき、未登録の email なら登録する。manager は共有グループの viewer / operator の範囲のみ)
   - `PUT /users/{email}/groups/{group}`(グループに追加。admin のみ)
   - `DELETE /users/{email}/groups/{group}`(除籍。admin は任意、manager は自分も所属するグループで対象が viewer / operator のときのみ)
   - `DELETE /users/{email}`(ユーザ削除。admin のみ。最後の admin は不可)

   最初の admin はタスクの環境変数 `INITIAL_ADMIN_EMAIL` で投入する(`users` が空のときだけ)。
6. ログアウトは ALB の `/logout` でセッション Cookie を消す。セッションの有効期限は ALB の `session_timeout` で決める。
7. 操作の記録は CloudWatch Logs に email とロールを残す。DB の中身は残さない(ADR-0009 の条件)。

判断の根拠:

1. **部品が増えず、タスクに外への経路が要らない。** ALB はパブリックサブネットにあり Google と通信できる。トークンの検証も ALB が行うので、タスクは Google へ出なくてよい(ADR-0004)。
2. **クレームの偽装を防げる。** タスクへ届くのは ALB のセキュリティグループからの 443 だけである。ALB が付けたヘッダは、クライアントから届かない。
3. **1 人 1 ロールと複数グループは、2 テーブルで表せる。** ロールの割り当ては `users` の 1 列、グループは `user_groups` の多対多で表し、既存の DB(ADR-0008)を使える。
4. **デフォルト拒否で、宣言の漏れが穴にならない。** ルートごとに必要なロールを宣言し、宣言のないルートは拒否する。

## 結果

- ログインの導線は 4〜5 ステップである。利用者が開く → Google へリダイレクト → `/oauth2/idpresponse` → ALB がセッション Cookie を発行して転送 → アプリが email でロールを引く。
- 通信の経路と処理の場所を国内に限定する要件について、利用者のブラウザが Google のログイン画面(国外)へ直接アクセスする部分は、本構成の経路・処理の場所の要件の対象外と整理する。サービス側の処理と経路は東京のままである。
- 受け入れた不利益: Google のアカウント基盤に依存する。Google 側のクライアント作成は手作業である。Secrets Manager のシークレットが増え、月 $0.40 増える。
- 将来 IdP を増やすなら、Cognito を挟む判断をする。今回 Cognito を却下した理由(部品と MAU の費用)が、IdP を増やすときに反転しうる。
- 未登録の email はログインできるが 403 になる。登録は admin のみ行うため、admin が登録するまで操作できない。
- ロールの変更は、admin が全ユーザ、manager が自分が所属するグループを共有する viewer / operator の範囲で行える。manager は admin / manager や共有しないグループのユーザを変更できず、admin への昇格もできない。自分自身のロールは誰も変更できない。
- 除籍は `user_groups` の行を消すだけで、`users` の行とロールは残る。除籍されたユーザはそのグループの共有による manager の権限から外れる。再びグループに入れるのは admin が行う。
- グループの追加と、任意のグループからの除籍は admin が行う。manager は自分も所属するグループで、対象が viewer / operator のときだけ除籍できる。admin / manager と自分自身は除籍できない。
- ユーザ自体の削除(`DELETE /users/{email}`)は admin のみ行える。削除されたユーザは、次回以降のログインで未登録として 403 になる。再び使うには admin が登録し直す。最後の admin は削除できない。
- 1 人は複数のグループに所属できる。manager の権限は、共有するグループのユーザに及ぶ。
- 最初の admin は `INITIAL_ADMIN_EMAIL` で、`users` が空のときだけ投入する。
- ログアウトは ALB の `/logout` で行う。セッションの有効期限は ALB の `session_timeout` に従う。
- 操作の記録は CloudWatch Logs に email とロールを残す。DB の中身は残さない(ADR-0009)。
- 2027-01-01 追記:AWS のドキュメントは `x-amzn-oidc-data` の署名検証を must としているため、セキュリティグループを根拠に検証しない判断を改め、署名を検証するようにした。ALB の公開鍵を取得するプロキシを置き、アプリが ES256 の署名と `signer` を確かめる(ADR-0013)。ローカル開発では `ALB_ARN` を設定しないので、これまでどおり検証しない。
- 2027-01-01 追記:「トークンの検証も ALB が行う」は、ALB のドキュメントに記述が見つからない。書かれているのは、ALB がアクセストークンをユーザー情報のエンドポイントに送ってクレームを受け取り、署名して `x-amzn-oidc-data` で渡すことである。認証を ALB に任せる決定は変わらない。
- 2027-01-02 追記:ALB に `/logout` を処理する機能はない。AWS のドキュメントは、認証セッション Cookie の失効をアプリの仕事としている。ログアウトは Web の nginx で行うように改めた(ADR-0016)。セッションの有効期限を `session_timeout` で決めることは変わらない。
- 参考:[OpenID Connect | Authentication | Google for Developers](https://developers.google.com/identity/openid-connect/openid-connect)、[Authenticate users using an Application Load Balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html)
