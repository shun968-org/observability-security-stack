# ADR-0008: 悪用・大量アクセスへの備えを入口の上限・サインアップ制限・予算の多層で作る

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0006](0006-serve-spa-through-api-gateway-and-lambda.md)、[ADR-0007](0007-do-not-use-waf-on-http-api.md)、[ADR-0009](0009-use-rest-api-and-regional-waf.md)、[ADR-0010](0010-dynamic-ip-deny-list.md)、[ADR-0011](0011-reject-function-url-only-entry.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

ADR-0006 と ADR-0007 で、公開の入口を API Gateway の HTTP API(東京)に集約し、WAF を付けずにルート単位スロットリング(rate 5 rps・burst 10)、Lambda の予約同時実行(各 5)、CloudWatch アラーム、AWS Budgets(月 $50)で費用の上限を作る決定をした。
そのあと悪用・大量アクセスの観点で点検し、次の弱点が見つかった。

1. **静的配信の burst 10 は通常の利用でも足りないことがある。** SPA の初回読み込みは HTML・JS・CSS・画像などを同時に取りに行くので、burst 10 では 429 になり得る。
2. **Cognito のセルフサインアップを開くと費用が青天井になる。** `UserCreation`(`SignUp` など)の既定クォータは 50 rps で、成功したサインアップは MAU に数えられる。50 rps が 1 か月続くと 129.6M MAU になり、Essentials の $0.015/MAU を一律に当てると約 $194 万/月になり得る。Cognito の脅威保護(Plus プラン)はレート制限を行わない("Threat protection doesn't apply rate limits ... To implement defenses against volumetric attacks in your user pools, add AWS WAF web ACLs.")。
3. **静的配信は未認証で、転送量に完全な上限がない。** 回数はスロットリングで抑えられるが、バイト数はレスポンスサイズ × 回数で決まる。
4. **最悪月額の概算に計算誤りがあった。** DSQL の DPU は 12.96M × $0.00001 = $128.60 であり、ADR-0006 の $0.13 は 1,000 倍小さい。最悪月額は約 $228/月ではなく約 $357/月(静的 100 KB・1 DPU/req 前提)である。
5. **Budgets の更新は遅い。** "AWS Budgets information is updated up to three times a day. Updates typically occur 8–12 hours after the previous update." とあり、短時間の攻撃は予算だけでは間に合わない。
6. **`429` の課金有無が公式ドキュメントに明記されていない。** API Gateway の料金ページは「受け取った API 呼び出しに対して課金する」とあり、スロットリングで返した `429` が課金対象かは書かれていない。
7. **WAF の選択肢。** HTTP API には WAF を付けられないが、Cognito のユーザープールにはリージョナル WAF を関連付けられる。API Gateway を REST API に替える場合の費用は、通常時 +$10.86/月、最悪時 +$99.58/月(2027-02-01 以降の WAF 料金)。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| 入口の上限を強化し、Cognito のサインアップを閉じ、予算とアラームを足す(採用) | 採用 | 費用を増やさずに、悪用時の費用の主な要因(転送、DSQL、MAU)を抑えられる |
| REST API + リージョナル WAF に替える | 外す | 通常時 +$10.86/月、最悪時 +$99.58/月。分散 IP には IP レートベースルールが効きにくく、回数の制限はスロットリングで既に担えている |
| Cognito を Plus プランにして脅威保護を有効にする | 外す | レート制限を行わない。MAU 単価が $0.020 に上がる |
| セルフサインアップを開いたまま、ユーザープールに WAF を付ける | 予備 | サインアップが必要になったら候補。約 $7.30/月 + $0.60/100 万リクエスト。Pre Sign-up トリガーと組み合わせる |

## 決定

**WAF は付けない(ADR-0007 を維持し)、次の多層で悪用・大量アクセスの費用を抑える。**

1. **スロットリング**
   - API Gateway のステージ既定: rate 5 rps、burst 10(ルート個別の設定を忘れたときの既定値。アカウント既定の 10,000 rps に依存しない)。
   - 静的配信(`GET /`・`GET /{proxy+}`): rate 5 rps、burst 20(SPA の初回読み込みのため)。
   - API(`ANY /api/{proxy+}`): rate 5 rps、burst 10。
2. **Lambda の予約同時実行**: 静的配信 5、API 5。5 rps × 0.1 秒 = 0.5 なので 10 倍の余裕がある。API の DSQL 接続は 5 × 1〜3 本 = 5〜15 本で、DSQL の最大接続数 10,000・接続レート 100 接続/秒(バースト 1,000)に整合する。
3. **Cognito**: セルフサインアップを無効(`AllowAdminCreateUserOnly: true`)にし、利用者は管理者が作る。アプリクライアントの認証フローは `ALLOW_USER_SRP_AUTH` と `ALLOW_REFRESH_TOKEN_AUTH` だけにする。ID プールは作らない。セルフサインアップが要件になったら、Cognito ユーザープールに WAF のレートベースルールを関連付ける(約 $7.30/月 + $0.60/100 万リクエスト)か、Pre Sign-up トリガーで制限する。
4. **監視と予算**
   - CloudWatch アラーム 9 本: API Gateway の `Count` > 1,200/5 分、`4XXError` > 100/5 分、`5XXError` > 5/5 分、静的配信 Lambda の `Throttles` > 0/5 分、API Lambda の `Throttles` > 0/5 分、API Lambda の `ConcurrentExecutions` >= 5/1 分、DSQL の `TotalDPU` > 1,000/時間、Cognito の `ThrottleCount` > 0/5 分、`EstimatedCharges` > $20/6 時間(us-east-1)。
   - AWS Budgets: 月額 $50(50%・80%・100% の実績と 100% の予測)と日額 $5。通知は SNS(Slack)とメール。
   - Budgets のアクションは IAM ポリシー・SCP の適用と EC2/RDS の停止だけで、API Gateway や Lambda を直接止められない。止めるときはアラームから人が判断し、ルートの rate か Lambda の予約同時実行を 0 にする。
5. **データ転送**: 静的ファイルは平均 100 KB 以下、1 ファイル 1 MB を目安(同期の上限 6 MB)にし、gzip で返す。回数ではなくサイズで抑える。
6. **us-east-1 の例外**: `AWS/Billing` のメトリクスは us-east-1 にしかないので、`EstimatedCharges` のアラーム 1 本だけ us-east-1 に置く。利用者の通信やテレメトリは通らない。

## 結果

- 4 ケースの月額概算(東京、静的 100 KB・API 10 KB・1 DPU/req、アラーム 9 本):
  - 正常時(月 100 万リクエスト、転送 10 GB): 約 $22(GuardDuty 込みで $22〜26)
  - 単一 IP からの集中アクセス(各ルート 100 rps を 1 日): 約 $28
  - 分散 IP からの大量アクセス(両ルート 5 rps を 1 か月): 約 $357(静的 1 MB なら約 $1,686、6 MB なら約 $9,074、0.1 DPU/req なら約 $241)
  - 未使用時: 約 $17.5
- WAF を付ける場合(REST API + リージョナル WAF のレートベースルール 1 本): 正常時 $12.15(差 +$10.86)、最悪時 $133.01(差 +$99.58)、最悪時の合計は約 $456/月。
- ADR-0006 の「受け入れた不利益」に書いた最悪月額 約 $228/月 は DSQL の DPU の計算誤りを含んでいた。正しくは約 $357/月 である。ADR-0006 のコンテキストと決定は書き換えず、この結果で正す。
- 受け入れた不利益:
  - 分散 IP からの大量アクセスと、大きな静的ファイルの転送には、依然として完全な上限がない。
  - セルフサインアップを無効にするので、利用者は管理者が作る。
  - HTTP API には IP 単位のブロックがない。単一 IP を止めるには REST API + WAF が要る。
  - `429` の課金有無は未確認で、課金される場合は API Gateway のリクエスト料に上限がなくなる(検証 R12 で請求を確かめる)。
  - 静的配信の burst を 20 に上げたが、月の上限(rate 5 rps)は変わらない。
- 検証は R12(スロットリングと費用の上限)、R13(静的ファイルのサイズと gzip)、R14(Cognito のサインアップ制限)、R15(予算とアラームのしきい値)で確かめる。
- 2027-01-01 追記: 入口を API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF に替えた([ADR-0009](0009-use-rest-api-and-regional-waf.md))。この決定のうち「WAF は付けない(ADR-0007 を維持し)」の部分は置き換え、WAF のレートベースルール(1 IP あたり 5 分で 200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP)、Bot Control common、Allow/Deny の IP セット、Block のみの WAF ログ、動的 IP 拒否リスト([ADR-0010](0010-dynamic-ip-deny-list.md))を加える。スロットリング(静的 5 rps・burst 20、API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、Cognito のサインアップ無効化、CloudWatch アラーム(10 本に増やし、WAF の `BlockedRequests` を追加)、AWS Budgets(月 $50・日 $5)、データ転送の抑制は維持する。4 ケースの月額概算(新料金)は、正常時 約 $33、単一 IP 約 $36、分散 IP 約 $456、未使用時 約 $25 になる。案 A(Lambda Function URL に一本化)を採らない理由は [ADR-0011](0011-reject-function-url-only-entry.md) にある。
- 2027-01-02 追記: Cognito のアラームは `ThrottleCount` ではなく、`AWS/Cognito` の `SignInThrottles` と `SignUpThrottles` の合計で作る。`ThrottleCount` は `AWS/Usage` にあり、アカウント全体の値だからである([公式ドキュメント](https://docs.aws.amazon.com/cognito/latest/developerguide/metrics-for-cognito-user-pools.html))。
- 2027-01-02 追記: 概算料金のアラームの通知先として、us-east-1 にも SNS トピックを 1 つ置く。通るのは金額の通知だけである。概算料金のアラームと AWS Budgets はアカウント全体の費用を見るので、同じ月に使ったほかの構成の費用でも鳴る。しきい値は Terraform の変数で変えられる。
- 参考:[Quotas in Amazon Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)、[Associate an AWS WAF web ACL with a user pool](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-waf.html)、[Advanced security with threat protection](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pool-settings-threat-protection.html)、[Managing your costs with AWS Budgets](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html)、[Configuring budget actions](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-controls.html)、[Cluster quotas and database limits in Amazon Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/CHAP_quotas.html)、[Throttle requests to your HTTP APIs](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-throttling.html)、[Configuring reserved concurrency](https://docs.aws.amazon.com/lambda/latest/dg/configuration-concurrency.html)、[Rate-based rule high-level settings](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)、[How AWS Shield and Shield Advanced work](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)、[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- 2027-01-02 追記: 動的 IP 拒否リストの Lambda の失敗(2 本)と同期の停止(1 本)を足し、アラームは 13 本になった。費用は約 $1.40/月(14 メトリクス)で、分散 IP の最悪時の概算は約 $457/月になる。
