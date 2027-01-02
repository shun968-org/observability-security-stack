# ADR-0013: ALB の公開鍵を取るプロキシを置き、x-amzn-oidc-data の署名を検証する

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0010](0010-use-alb-oidc-with-google-and-rbac.md)

## コンテキスト

ALB は認証後のリクエストに `x-amzn-oidc-data`(email などのクレームを入れた JWT)を付けてタスクへ渡す。ADR-0010 では、このヘッダの署名をアプリで検証せず、タスクが ALB のセキュリティグループからしか 8080 を受けないことを根拠にクレームの偽装を防いでいた。

しかし AWS のドキュメントは、署名の検証を任意ではなく必須としている。

> To ensure security, you must verify the signature of `x-amzn-oidc-data` and confirm that the `signer` field in the JWT header matches your Application Load Balancer's ARN.

検証には、ヘッダの `kid` に対応する公開鍵を `https://public-keys.auth.elb.<region>.amazonaws.com/<kid>` から取る必要がある。この URL はインターネット経由の CloudFront で配られており、VPC エンドポイントがない。タスクはインターネットへ出られない(ADR-0004)ため、そのままでは鍵を取得できない。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| パブリックサブネットにプロキシインスタンスを 1 台置き、公開鍵のホスト宛てだけを通す | 採用 | 費用が小さく、タスクのインターネットへの経路も増えない。宛先をホスト名で絞れる |
| NAT Gateway を置く | 却下 | 2 AZ で月約 $98 と高い。タスクから任意の宛先へ出られるようになり、ADR-0004 の方針を崩す |
| 検証しないまま、セキュリティグループを根拠に受け入れる | 却下 | AWS が must としている。設定の変更でセキュリティグループの絞り込みが崩れたときに、偽装したヘッダが届くようになる |
| 鍵をイメージに同梱する | 却下 | 鍵はローテーションする。古い鍵では新しい `kid` のヘッダを検証できず、ログインできなくなる |

## 決定

**パブリックサブネットに小さなインスタンス(`t4g.nano`)を 1 台置き、Squid で `public-keys.auth.elb.<region>.amazonaws.com:443` への CONNECT だけを許可するプロキシにする。API のタスクは `OIDC_KEYS_PROXY` でこのプロキシを通して公開鍵を取得し、`x-amzn-oidc-data` の ES256 の署名・`signer`・有効期限を検証する。**

決定の内容:

1. プロキシはパブリックサブネットに置き、パブリック IP を付ける。インバウンドは API のタスクのセキュリティグループからの 3128 番だけとし、アウトバウンドは 443 番への HTTPS だけとする。Squid の設定でも、宛先を公開鍵のホスト名に限る。
2. タスクのセキュリティグループに、プロキシのセキュリティグループへの 3128 番のアウトバウンドを足す。ルートテーブルは変えない(タスクからインターネットへの経路は増やさない)。
3. タスクの環境変数で `ALB_ARN`(ALB の ARN)、`OIDC_KEYS_URL`、`OIDC_KEYS_PROXY` を渡す。アプリは公開鍵の取得にだけプロキシを使い、Secrets Manager や SES などの通信は環境変数 `HTTPS_PROXY` を使わずに直接(VPC エンドポイント経由で)行う。
4. アプリ(`examples/otel-go/oidc_verify.go`)は `x-amzn-oidc-data` を次の順で検証し、どれかが合わなければ 401 にする。
   - ヘッダの `alg` が `ES256` で、`kid` が URL に置ける文字だけで、`signer` が `ALB_ARN` と一致すること
   - `exp` があり、現在時刻より先であること
   - `kid` の公開鍵(P-256 の ECDSA)を取得し、`ヘッダ.ペイロード` に対する ES256 の署名が正しいこと
   - 取得した鍵は `kid` ごとにメモリに覚え、知らない `kid` が来たときだけ取りに行く
5. `ALB_ARN` が空のときは検証しない。ローカル開発の疑似 ALB は署名なしの JWT を作るためで、本番の Terraform では必ず `ALB_ARN` を設定する。

判断の根拠:

1. **AWS の must の要件を満たせる。** セキュリティグループの絞り込みと二重に守り、設定ミスで絞り込みが崩れても偽装を検出できる。
2. **タスクのインターネットへの経路は増えない。** プロキシが通すのは公開鍵のホスト名だけで、タスクから直接外へは出られない(ADR-0004)。
3. **費用が小さい。** 追加はインスタンス 1 台とパブリック IPv4 で月約 $7 である。

## 結果

- 追加費用は、`t4g.nano` 約 $3.1、パブリック IPv4 約 $3.7、EBS(8 GB)約 $0.8 で、月約 $8 増える(東京、2027-01 の単価)。
- プロキシが止まるか、鍵の取得に失敗したとき、アプリは新しい `kid` のヘッダを検証できず 401 にする(fail closed)。既に取得した `kid` の鍵はメモリにあるので、その間もログイン済みのセッションは通る。
- プロキシは 1 台で 1 AZ に置く。冗長化はしない(鍵の取得は ALB の鍵が切り替わるときだけで、止まっていても既存の鍵で検証は続く)。
- ローカル開発では `ALB_ARN` を設定しないので、これまでどおり署名を検証しない。
- 2027-01-01 追記:パッケージ分割により、アプリの検証の実装は `examples/otel-go/oidc_verify.go` から `examples/otel-go/internal/auth/verify.go` に移った(機能は同じ)。
- 2027-01-01 追記:選択肢の「鍵はローテーションする」は、AWS のドキュメントに記述が見つからない。鍵が替わると同梱した鍵では検証できなくなるため、同梱しない判断は変わらない。
- 2027-01-02 追記:`t4g.nano` の単価を見直した。東京の Linux オンデマンドは $0.0054/時間(Price List API)で、月約 $3.9 である。追加費用は IPv4 と EBS を合わせて月約 $8.4 になる。
- 参考:[Authenticate users using an Application Load Balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html)
