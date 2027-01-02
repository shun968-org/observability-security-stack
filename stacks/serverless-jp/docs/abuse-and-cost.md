# 悪用・大量アクセスへの備えと費用の上限

## 案 A(Lambda Function URL に一本化)を採らない理由

入口を Lambda の Function URL だけにして、静的配信も API も Function URL で受ける案(案 A)を検討したが、採らない([ADR-0011](adr/0011-reject-function-url-only-entry.md))。
費用は API Gateway のリクエスト料($1.29〜$4.25/100 万リクエスト)より安く、Lambda の予約同時実行で費用の上限も固く作れる。しかし、入口の防御層と可用性を失う分、削減できるコストに見合わない。

| 観点 | 案 A で生じる脆弱性・問題 |
| --- | --- |
| 入口の防御(WAF なし) | L7 攻撃パターン(SQLi、XSS、パストラバーサル、悪性入力)を遮断するマネージドルール(OWASP 系)がない。ボット・既知の悪性 IP を遮断する IP reputation、Anonymous IP リスト、Bot Control、Challenge/CAPTCHA が使えない。IP 単位のレート制限・拒否リストもない |
| リクエストの検査 | Function URL には本文検査とサイズ制限がない。同期の上限 6 MB まで Lambda に届き、巨大なペイロードで実行時間と同時実行を消費する |
| 認証を Lambda 内で行う | 未認証のリクエストも Lambda を起動する(API Gateway のオーサライザーのような Lambda 前の `401` がない)。JWT の検証(RS256 署名、JWKS の取得とキャッシュ、`iss`・`aud`・`exp`、アルゴリズム混乱)をアプリで実装する責任が生まれ、検証漏れが全 API の露出につながる。パスごとの認可の掛け分け漏れが認証バイパスになり、トークンの即時失効もしにくい |
| 拒否するリクエストも課金・消費 | `AuthType: NONE` の Function URL には WAF も IP 制限もない。拒否するリクエストでも Lambda が起動して同時実行を消費する |
| 可用性(予約同時実行の枯渇) | 予約同時実行 5 を遅いリクエスト 5 本で埋めるだけで、正規の利用者が全員 `429` になる。費用はほぼ $0 で攻撃側のコストが低く、費用は上限内でも可用性は守れない。静的配信と API で同時実行を共有すると、静的ファイルの連打で API を枯渇させられる |
| キャッシュとルート制御 | 静的ファイルも毎回 Lambda を起動するので、連打が同時実行と実行時間を消費する。ルート単位のスロットリングがなく、同時実行が唯一の制御になる。CloudFront や Shield Advanced のような L7 DDoS の吸収もない |
| 独自ドメインと証明書 | Function URL のホスト名は `*.lambda-url.ap-northeast-1.on.aws` に固定で、独自ドメインと ACM 証明書を使えない。ドメインの評判を持てず、HSTS などのヘッダは Lambda 側で返す必要がある |
| 監視・監査・運用 | API Gateway のメトリクス(`Count`、`4XXError`、`5XXError`、レイテンシ)とアクセスログがない。WAF の `BlockedRequests` と WAF ログがなく、IP 単位の分析や IP セットへの自動登録の材料が取れない。アプリでアクセスログを出すと CloudWatch Logs の費用が増え、出さなければ監査が残らない |

案 A を選ぶ場合の緩和策(静的配信と API の関数を分けて予約同時実行も分ける、JWT 検証を 1 か所に集約する、ペイロードとタイムアウトを制限する、アプリ内に簡易なレート制限を置く、同時実行 0 のサーキットブレーカーを用意する)は考えられる。しかし、これらを入れても WAF のマネージドルールや Bot Control、IP 単位のレート制限、オーサライザーによる Lambda 前の拒否という入口の防御層は戻らない。アプリで攻撃を防ぐのは現実的でなく、防御層が薄く、bot 対策や IP 拒否リストを自作せねばならず、全体として削減コストに見合わないため、案 A は採らない。

## ルートごとの攻撃面と対策

入口は API Gateway の REST API 1 つ(リージョナル WAF 付き)だが、ルートによって攻撃者が到達できる先と費用が違う。分けて書く。

| ルート | 認証 | 攻撃者が到達できる先 | かかる費用 | 主な対策 |
| --- | --- | --- | --- | --- |
| 静的配信 `GET /`・`GET /{proxy+}` | なし(未認証) | WAF → API Gateway → 静的配信 Lambda → S3 の `GetObject` → インターネットへの転送 | WAF のリクエスト料、API Gateway のリクエスト料、Lambda、S3 GET、データ転送 | WAF のレートベース(1 IP あたり 5 分で 200 回)、マネージドルール、Bot Control common、Deny IP セット、ルート単位スロットリング(rate 5 rps・burst 20)、予約同時実行 5、配信ファイルのサイズ制限(平均 100 KB 以下、1 ファイル 1 MB 目安。同期の上限は 6 MB)、gzip 圧縮、Count アラーム、Budgets |
| API `ANY /api/{proxy+}` | Cognito ユーザープールオーサライザー | WAF → API Gateway のオーサライザー(`COGNITO_USER_POOLS`)で無効なトークンは `401`/`403`。有効なトークンだけが Lambda → Aurora DSQL に届く | WAF のリクエスト料、無効なトークン: API Gateway のリクエスト料だけ。有効: Lambda、DSQL の DPU、データ転送 | WAF のレートベース、マネージドルール、Bot Control common、Deny IP セット、ルート単位スロットリング(rate 5 rps・burst 10)、予約同時実行 5(DSQL の接続は 5〜15 本)、オーサライザー、Throttles・ConcurrentExecutions・TotalDPU のアラーム |
| Cognito(サインアップ・サインイン) | なし(公開の API) | Cognito のユーザープール API(ホストされた UI は作らない。ADR-0012) | MAU($0.015/MAU、10,000 MAU まで無料)、確認メールの送信 | セルフサインアップを無効化(管理者作成のみ)。要件があればユーザープールに WAF のレートベースルールと Pre Sign-up トリガー |

- **静的配信は未認証なので、誰でも叩ける。** 回数は WAF のレートベースとスロットリングで抑えられるが、バイト数は「レスポンスサイズ × 回数」で決まり、完全な上限はない。レスポンスを小さく保つこと(gzip 圧縮、画像・フォントの削減、平均 100 KB 以下)が最も効く。REST API にはキャッシュがないので(使うなら時間課金のキャッシュを別に払う)、キャッシュで費用を下げることはできない。
- **API は無効な JWT だと Lambda に届かない。** 無効なトークンの連打でかかるのは WAF のリクエスト料($0.60/100 万)と API Gateway のリクエスト料($4.25/100 万)だけで、5 rps に抑えれば最大 12.96M リクエスト/月 = WAF $7.78 + API Gateway $55.08/月である。有効なトークンにはアカウントが要る。セルフサインアップを閉じているので、攻撃者はアカウントを作れない。
- **Cognito の組み込みのクォータ** (公式ドキュメント、2027-01-01 確認):
  - `UserCreation`(`SignUp`・`ConfirmSignUp` など)は 50 rps(アカウント・リージョン単位、調整可)。
  - `UserAuthentication`(`InitiateAuth` など)は 120 rps(調整可)。`UserAccountRecovery` は 30 rps(調整不可)。
  - 1 ユーザーあたり 10 rps。ホストされた UI は送信元 IP あたり 300 rps、アプリクライアントあたり 300 rps、ドメイン全体で 500 rps(いずれも調整不可)。
  - セルフサインアップを開くと、50 rps で成功するサインアップが 1 か月続いて最大 129.6M MAU になり、Essentials の $0.015/MAU を一律に当てると約 $194 万/月になり得る。**このため、serverless-jp 構成ではセルフサインアップを無効(`AllowAdminCreateUserOnly: true`)にし、利用者は管理者が作る。** サインアップが必要な要件なら、ユーザープールに WAF のレートベースルールを関連付ける(Cognito ユーザープールはリージョナル WAF の保護対象。ADR-0008)。
- アプリクライアントの認証フローは `ALLOW_USER_SRP_AUTH` と `ALLOW_REFRESH_TOKEN_AUTH` だけにする(平文パスワードのフローを許さない)。ID プールは作らない。
- Cognito の脅威保護(Plus プラン)はレート制限を行わないと公式ドキュメントにある("Threat protection doesn't apply rate limits ... To implement defenses against volumetric attacks in your user pools, add AWS WAF web ACLs.")。Plus プラン($0.020/MAU)にはせず、サインアップを閉じることと、必要なら WAF で備える。
- Function URL の扱い、証明書の置き場所、CloudFront がないことによる DDoS の吸収の差は、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) の「結果」と「受け入れた不利益」にある。

## 費用の上限(悪用・大量アクセスへの備え)

公開の入口を置くので、回数と転送量に上限を作る。入口の制御(ADR-0008、ADR-0009、ADR-0010)と、費用の見張り(アラームと予算)を分けて示す。

### 仕組みと設定値

| 仕組み | 設定 | 何を抑えるか |
| --- | --- | --- |
| AWS WAF の Allow IP セット | `AllowIpSet`(IPv4 と IPv6 で別セット)、ルール優先度 0、アクション Allow | 管理用の IP などを WAF のルールから外す。Allow は終了アクションなので、後続の Deny・レートベース・マネージドルールを評価しない。最小限の IP だけを入れる |
| AWS WAF の Deny IP セット(動的 IP 拒否リスト) | `DenyIpSet`、ルール優先度 1、アクション Block。期限付き(24 時間)で Lambda が更新する | レートベースの評価ウィンドウをまたいで繰り返し上限を超える IP を、まとめて 24 時間止める(ADR-0010) |
| AWS WAF のレートベースルール | 送信元 IP ごとに 300 秒で 200 リクエストを超えたら Block(優先度 2) | 1 つの IP からの集中アクセス(HTTP flood)。超えた分は API Gateway に届く前に `403` になる |
| AWS WAF のマネージドルール `AWSManagedRulesCommonRuleSet` | Block(優先度 3) | 既知の脆弱性を突くパターン(XSS、LFI、RFI、EC2 メタデータ SSRF、サイズ超過など)。リクエストボディは 8 KB を超えると `SizeRestrictions_BODY` でブロックされるので、大きいボディの API があればこのルールを Count に上書きする |
| AWS WAF のマネージドルール `AWSManagedRulesAmazonIpReputationList` | Block(優先度 4) | Amazon の脅威情報で悪意図の疑いがある IP(ボット、スキャン、DDoS) |
| AWS WAF のマネージドルール `AWSManagedRulesAnonymousIpList` | Block(優先度 5) | Tor、プロキシ、VPN、ホスティング事業者の IP(AWS の IP は含まない)。VPN を使う正当な利用者がいる場合は `HostingProviderIPList` などを Count に上書きする |
| AWS WAF の Bot Control(`AWSManagedRulesBotControlRuleSet`、common レベル) | Block(優先度 6)。検証済みのボット(検索エンジンなど)は通す | 自己申告するボット、スクレイピングフレームワーク、自動ブラウザ |
| AWS WAF のログ | CloudWatch Logs の `aws-waf-logs-` で始まるロググループ(東京)に、Block になったリクエストだけを出力(それ以外は破棄)。`Authorization` ヘッダー、Cookie、URI のパス、クエリは伏せる(ユーザ管理の API はパスに email が入る)。保持は 7 日 | ログの取り込みと保存の費用を抑え、トークンと Cookie をログに残さない |
| API Gateway のステージ既定スロットリング | rate 5 rps、burst 10 | ルート個別の設定を忘れたときの既定値。アカウント既定の 10,000 rps に依存しない |
| ルート単位スロットリング(静的配信 `GET /`・`GET /{proxy+}`) | rate 5 rps、burst 20 | 1 秒あたりの回数。SPA の初回読み込みは複数ファイルを同時に取るので、burst は 20 に上げた。超えると `429` を返す |
| ルート単位スロットリング(API `ANY /api/{proxy+}`) | rate 5 rps、burst 10 | 同上。無効な JWT は Lambda に届く前に `401`/`403` になる |
| Lambda の予約同時実行数 | 静的配信: 5。API: 5 | 同時に動く実行環境の数。API は DSQL の接続(5 × 1〜3 本 = 5〜15 本)も抑える |
| Cognito のサインアップ | セルフサインアップを無効(管理者作成のみ)。認証フローは SRP とリフレッシュのみ | 大量のアカウント作成(MAU 課金)とパスワードの総当たり |
| 静的ファイルのサイズ | 平均 100 KB 以下、1 ファイル 1 MB を目安(同期の上限は 6 MB)。gzip で返す | データ転送量(回数 × サイズ) |
| CloudWatch アラーム | 下の表の 13 本 | 異常と費用の増加に気づく |
| AWS Budgets | 月額 $50 と日額 $5。通知は 50%・80%・100%(実績)と 100%(予測)を SNS とメール | 月額・日額の見込みを超えたときに通知する |
| Shield Standard | 既定で有効(追加料金なし) | ネットワーク層(L3/L4)とアプリケーション層(L7)の DDoS |

値の根拠:

- **通常時の平均との比較。** 月 100 万リクエスト(静的 80 万 + API 20 万)の平均は 0.39 rps(静的 0.31 rps、API 0.08 rps)である。rate 5 rps は平均の約 13 倍で、ページ読み込み時の集中は burst 20 で受ける。
- **WAF のレートベースの値。** 評価ウィンドウは 60・120・300・600 秒から選べ、既定は 300 秒である。レートの最小値は 10 リクエストである("The lowest limit setting allowed is 10.")。SPA の 1 回の表示で静的ファイル 4 本と API 2〜3 回の約 6〜7 リクエストが発生するので、200 回/5 分は初回表示 30 回分程度に当たり、1 人の利用には十分な余裕がある。NAT や携帯の CGNAT で複数人が同じ IP を共有する場合を考えて 200 を既定にした(変数 `waf_rate_limit` で変えられる)。
- **WAF のレートベースは厳密な上限ではない。** 公式ドキュメントに "AWS WAF applies rate limiting near the limit that you set, but does not guarantee an exact limit match." とある。集計は既定で送信元 IP であり、プロキシやロードバランサーを経由すると最後のプロキシのアドレスになる。
- **WAF の WCU。** Web ACL の容量は、Allow IP 1 + Deny IP 1 + レートベース 2 + CommonRuleSet 700 + Amazon IP reputation 25 + Anonymous IP 50 + Bot Control common 50 = 829 WCU である。旧料金の既定枠 1,500 WCU、新料金で基本料に含まれる 2,500 WCU のどちらにも収まる。
- **Lambda の同時実行。** 同時実行数 = 平均 rps × 平均実行時間。5 rps × 0.1 秒 = 0.5 なので、予約同時実行 5 は 10 倍の余裕がある。
- **DSQL の上限との整合。** DSQL は 1 クラスタあたり最大接続数 10,000、接続レート 100 接続/秒(バースト 1,000)。予約同時実行 5 × プール 1〜3 本 = 5〜15 本、新規接続も最大 5/秒なので、DSQL の上限の 0.15% 程度に収まり、整合する。
- 予約同時実行は上限と下限の両方になる("Reserved concurrency – This sets both the maximum and minimum number of concurrent instances allocated to your Event Function.")。設定に追加料金はかからない。意図的に関数を止めるなら 0 にする("To intentionally throttle an Event Function, set its reserved concurrency to 0.")。
- スロットリングは厳密な上限ではない。公式ドキュメントに "Throttles are applied on a best-effort basis and should be thought of as targets rather than guaranteed request ceilings." とある。

### CloudWatch アラームと AWS Budgets の具体値

| アラーム | メトリクス(統計・期間) | しきい値 | 目的 |
| --- | --- | --- | --- |
| API Gateway のリクエスト数 | `Count`(Sum・5 分) | > 1,200(5 rps × 300 秒 = 1,500 の 80%) | スロットリングの上限に近づいた。WAF が止めた分も数えるので、単一 IP の攻撃でも鳴る(R16 で実測) |
| API Gateway の 4XX | `4XXError`(Sum・5 分) | > 100 | `429`(スロットリング)と `401`/`403` の急増。WAF が止めた分も数える(R16 で実測) |
| API Gateway の 5XX | `5XXError`(Sum・5 分) | > 5 | Lambda のスロットリングや障害 |
| 静的配信 Lambda の Throttles | `Throttles`(Sum・5 分) | > 0 | 予約同時実行 5 に達した |
| API Lambda の Throttles | `Throttles`(Sum・5 分) | > 0 | 同上 |
| API Lambda の同時実行 | `ConcurrentExecutions`(Maximum・1 分) | >= 5 | 予約同時実行の上限(DSQL の接続の保護) |
| DSQL の DPU | `TotalDPU`(Sum・1 時間、`AWS/AuroraDSQL`) | > 1,000 | 通常(月 20 万 DPU ≈ 278/時間)の約 3.6 倍 |
| Cognito のスロットリング | `SignInThrottles` と `SignUpThrottles` の合計(Sum・5 分、`AWS/Cognito`、`UserPool` と `UserPoolClient`) | > 0 | サインイン・サインアップの急増 |
| WAF のブロック数 | `BlockedRequests`(Sum・5 分、`AWS/WAFV2`、`WebACL`・`Region`・`Rule = "ALL"`) | > 100 | レートベース・マネージドルール・Deny IP セットによるブロックの急増 |
| 拒否リストの Lambda の失敗(2 本: `record-blocked`、`sync-ipset`) | `Errors`(Sum・5 分、`AWS/Lambda`) | > 0 | 例外とタイムアウト。利用者のリクエストでは動かないので、`5XXError` には出ない |
| 拒否リストの同期の停止(`sync-ipset`) | `Invocations`(Sum・5 分 × 3 回、`AWS/Lambda`) | < 1(データなしも異常とみなす) | 起動しなければ `Errors` も出ない。止まると、期限の切れた IP が拒否されたままになる |
| 概算料金 | `EstimatedCharges`(Maximum・6 時間、`AWS/Billing`、us-east-1) | > $20 | 月額の早期警告(請求メトリクスで直接見る) |

- `Errors` にはタイムアウトも入る("Function errors include exceptions that your code throws and exceptions that the Lambda runtime throws. The runtime returns errors for issues such as timeouts and configuration errors." [公式ドキュメント](https://docs.aws.amazon.com/lambda/latest/dg/monitoring-metrics-types.html))。スロットルされた呼び出しは `Invocations` にも `Errors` にも数えない。`record-blocked` はブロックがなければ動かないので、止まっていることまでは分からない。
- 同期の停止のアラームは、デプロイの直後、最初の同期(5 分以内)まで鳴ることがある。
- `AWS/Billing` のメトリクスは us-east-1 にしかない。このアラームだけは us-east-1 に置く(利用者の通信やテレメトリは通らない)。通知先の SNS トピックも us-east-1 に置く。事前に請求アラートの有効化が要る。
- 概算料金のアラームと Budgets は**アカウント全体**の費用を見る。同じ月にほかの構成を動かした費用でも鳴るので、しきい値を Terraform の変数で調整する。
- **AWS Budgets**: 月額 $50(50% = $25、80% = $40、100% = $50 の実績と 100% の予測)と、日額 $5(100%)。通知先は既存の SNS トピック(Slack)とメール。予算は最大 3 回/日、前回から 8〜12 時間遅れて更新される("AWS Budgets information is updated up to three times a day. Updates typically occur 8–12 hours after the previous update.")ので、短時間の攻撃は Budgets より CloudWatch アラームで先に気づく。
- Budgets のアクションで選べるのは、IAM ポリシー・SCP の適用と EC2/RDS インスタンスの停止である。API Gateway や Lambda を直接止めるアクションはない。止めたいときは、アラームから人が判断して、ルートの rate を 0 にするか、Lambda の予約同時実行を 0 にする。
- AWS Budgets の最初の 2 つ(アクション付き)は無料で、3 つ目からは 1 日 $0.10 である("Your first two action-enabled budgets are free ... Additional action-enabled budgets cost $0.10 daily.")。Budgets は通知とアクションの仕組みで、課金をその場で止める上限ではない。
- 参考:[AWS Budgets の管理](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html)、[予算アクションの設定](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-controls.html)

### 4 ケースのコスト見積もり(東京、2027-01-01 確認)

前提と単価を先に置く。単価は東京リージョン(`ap-northeast-1`)の Price List(各サービスの `current/ap-northeast-1/index.json`)と料金ページで確認した。

| 項目 | 単価(東京) | 出典(確認日) |
| --- | --- | --- |
| API Gateway REST API | $4.25/100 万リクエスト | [料金ページ](https://aws.amazon.com/api-gateway/pricing/)、Price List `AmazonApiGateway`(2026-12-10) |
| API Gateway HTTP API(比較用) | $1.29/100 万リクエスト | 同上 |
| Lambda | リクエスト $0.20/100 万(無料枠 100 万/月)、実行 $0.0000166667/GB 秒(無料枠 40 万 GB 秒/月) | [料金ページ](https://aws.amazon.com/lambda/pricing/)、Price List `AWSLambda`(2026-12-10) |
| S3 GET | $0.0037/10,000 | [料金ページ](https://aws.amazon.com/s3/pricing/)、Price List `AmazonS3`(2026-12-14) |
| データ転送(アウト、最初の 10 TB) | $0.114/GB | [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、Price List `AWSDataTransfer`(2026-12-16) |
| Aurora DSQL | DPU $0.00001(無料枠 10 万 DPU/月)、ストレージ $0.40/GB 月(1 GB 無料) | [料金ページ](https://aws.amazon.com/rds/aurora/dsql/pricing/)、Price List `AuroraDSQL`(2026-12-10) |
| AWS WAF(2027-02-01 以降) | $0.01/時間/リソース(約 $7.30/月)+ $0.60/100 万リクエスト。Web ACL・ルール・IP セット・非プレミアムのマネージドルール(Bot Control common を含む)は基本料に含まれる。ログは 100 万リクエストあたり 500 MB まで基本料に含まれる | [料金ページ](https://aws.amazon.com/waf/pricing/)(2027-01-01 確認) |
| AWS WAF(2027-01-31 まで) | $5/WebACL/月 + ルール・マネージドルールグループ $1/月 + $0.60/100 万リクエスト。Bot Control common は $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料) | 同上 |
| CloudWatch アラーム | $0.10/本・月 | [料金ページ](https://aws.amazon.com/cloudwatch/pricing/)、Price List `AmazonCloudWatch`(2026-12-17) |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月 | 同上 |
| Cognito(Essentials) | 10,000 MAU まで無料、超えると $0.015/MAU | [料金ページ](https://aws.amazon.com/cognito/pricing/) |
| AWS Budgets | 最初の 2 つ(アクション付き)は無料 | [料金ページ](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/) |
| Amazon Managed Grafana | Editor $9/月 | [料金ページ](https://aws.amazon.com/grafana/pricing/)、Price List `AmazonGrafana`(2026-09-11) |
| DynamoDB(動的 IP 拒否リスト) | オンデマンドで書き込み $0.715/100 万 WRU、読み $0.1425/100 万 RRU、保存 $0.285/GB・月 | [料金ページ](https://aws.amazon.com/dynamodb/pricing/) |

共通の前提: 30 日 = 2,592,000 秒、Lambda は 256 MB・100 ms、静的レスポンスは平均 100 KB、API レスポンスは平均 10 KB、API の 1 リクエスト = 1 DPU(保守的な仮定)、DB 20 GB、ログ 1 GB/月、AMG 1 人、アラーム 13 本(14 メトリクス。Cognito のアラームは 2 つのメトリクスを見る)、WAF は新料金(2027-02-01 以降)で計算する。固定費(WAF を除く)は AMG $9 + DSQL ストレージ 19 GB × $0.40 = $7.60 + CloudWatch Logs $0.80 + アラーム 14 × $0.10 = $1.40 = **$18.80/月**。WAF の固定費 約 $7.30/月 を加えると **$26.10/月**。動的 IP 拒否リスト(Lambda・DynamoDB・EventBridge)は月 $1 未満なので、固定費には含めず注記する。

#### 1. 正常時(月 100 万リクエスト: 静的 80 万 + API 20 万、データ転送 10 GB)

| 項目 | 前提 | 計算 | 月額 |
| --- | --- | --- | --- |
| Lambda | 1M リクエスト、25,000 GB 秒 | 無料枠内 | $0 |
| API Gateway(REST API) | 1M リクエスト | 1M × $4.25/M | $4.25 |
| AWS WAF | 1M リクエスト、固定費 | $7.30 + 1M × $0.60/M | $7.90 |
| Cognito | 10,000 MAU 以下 | 無料枠内 | $0 |
| Aurora DSQL | 200k DPU、20 GB | (200k - 100k) × $0.00001 + 19 GB × $0.40 | $8.60 |
| S3 | 1 GB、GET 80 万回 | $0.025 + 800k × $0.0037/10,000 | $0.32 |
| データ転送 | 10 GB | 10 × $0.114 | $1.14 |
| AMG・CloudWatch Logs・アラーム | 固定費 | $9 + $0.80 + $1.40 | $11.20 |
| 合計 | | | **約 $33**(GuardDuty の数ドルを含めると $33〜37) |

- WAF のログは Block のみ出力するので、正常時はほぼ 0(新料金では 100 万リクエストあたり 500 MB のログが基本料に含まれる)。動的 IP 拒否リストは月 $1 未満。
- HTTP API(WAF なし)のときの約 $22 から +$11 である(REST API の単価差 +$2.96、WAF +$7.90、アラームの追加 +$0.50)。

#### 2. 単一 IP からの集中アクセス(各ルートへ 100 rps を 1 日)

1 つの IP から静的配信と API の両方へ、それぞれ 100 rps(合計 200 rps)を 24 時間(86,400 秒)送り続ける。WAF のレートベースルール(1 IP あたり 300 秒で 200 リクエスト)が、最初の約 200 リクエストが通過したところでブロックを始める。送信が続く間は直近 300 秒のカウントが 200 を下回らないので、残りはすべて WAF の `403` になる。WAF を通過するのは各ルート約 200 リクエスト、合計約 400 リクエストである。WAF はブロックしたリクエストも評価するので、WAF のリクエスト料は送った 17.28M リクエスト分かかる。動的 IP 拒否リストは、最初のブロックが繰り返された時点でこの IP を 24 時間 Deny IP セットに入れるが、WAF のリクエスト料は変わらない。

| 項目 | 前提 | 計算 | 金額 |
| --- | --- | --- | --- |
| AWS WAF のリクエスト料 | 200 rps × 86,400 秒 = 17.28M リクエスト | 17.28M × $0.60/M | $10.37 |
| AWS WAF の固定費 | 1 か月分 | | $7.30 |
| AWS WAF のログの取り込み | ブロックした 17.28M 件 × 2 KB = 34.56 GB。8.64 GB(100 万件あたり 500 MB)までは基本料に含まれる | 25.92 GB × $0.76 | $19.70 |
| API Gateway(REST API) | WAF を通過した約 400 リクエスト | 0.0004M × $4.25/M | $0.00 |
| S3 GET(静的) | 約 200 回 | 200 × $0.0037/10,000 | $0.00 |
| データ転送 | 200 × 100 KB + 200 × 10 KB = 22 MB | 0.022 × $0.114 | $0.00 |
| DSQL の DPU | 約 200 DPU | 無料枠内 | $0 |
| Lambda | 約 400 リクエスト | 無料枠内 | $0 |
| 固定費(WAF を除く) | 1 か月分 | | $18.80 |
| 合計 | | | **約 $56**(GuardDuty を除く) |

- HTTP API + スロットリングだけのとき(約 $28)と比べると、WAF のリクエスト料、固定費、ログで約 $28 増えるが、通るリクエストは 864,000 件から約 400 件に減る。データ転送と DSQL の費用はほぼ 0 になる。
- 動的 IP 拒否リスト(ADR-0010)が入ると、同じ IP は次の 24 時間 Deny IP セットでブロックされる。ただし WAF は拒否したリクエストも評価するので、送り続けられる限り WAF のリクエスト料($0.60/100 万)はかかり続ける。
- **攻撃が 1 か月続けば約 $930 になる。** WAF のリクエスト料 $311(518.4M × $0.60/M)、ログ $591(777.6 GB × $0.76)、固定費 $26 の合計である。WAF の料金とログはスロットリングの手前でかかるので、送られた量に比例し、上限がない。下の 3 の約 $457 は、スロットリングを通る分だけの上限である。

#### 3. 分散 IP からの大量アクセス(スロットリング上限に張り付き)

両方のルートが 1 か月間ずっと上限の rate 5 rps に張り付いた場合。各ルート 12.96M リクエスト、合計 25.92M リクエストである。

| 項目 | 前提 | 計算 | 月額 |
| --- | --- | --- | --- |
| API Gateway(REST API) | 合計 25.92M リクエスト(静的 12.96M + API 12.96M) | 25.92M × $4.25/M | $110.16 |
| AWS WAF のリクエスト料 | 25.92M リクエスト | 25.92M × $0.60/M | $15.55 |
| AWS WAF の固定費 | 1 か月分 | | $7.30 |
| S3 の GET(静的) | 12.96M 回 | 12.96M × $0.0037/10,000 | $4.80 |
| データ転送(静的) | 12.96M × 100 KB = 1,296 GB | 1,296 × $0.114 | $147.74 |
| データ転送(API) | 12.96M × 10 KB = 129.6 GB | 129.6 × $0.114 | $14.77 |
| DSQL の DPU | 12.96M - 100k DPU | (12.96M - 100k) × $0.00001 | $128.60 |
| Lambda のリクエスト | 合計 25.92M、無料枠 1M を引く | 24.92M × $0.20/M | $4.98 |
| Lambda の実行時間 | 256 MB・100 ms、無料枠 40 万 GB 秒を引く | (25.92M × 0.025 - 400,000) × $0.0000166667 | $4.13 |
| 固定費(WAF を除く) | AMG・DSQL ストレージ・CloudWatch Logs・アラーム 13 本(14 メトリクス) | $9 + $7.60 + $0.80 + $1.40 | $18.80 |
| 合計 | | | **約 $457/月** |

- 分散 IP では 1 IP あたりの回数が少ないので、レートベースルールと動的 IP 拒否リストは効きにくい。マネージドルール(CommonRuleSet、IP reputation、Anonymous IP、Bot Control)で止まる分は減るが、正常な形のリクエストで押し切られれば、上限を作るのは API Gateway のスロットリングと Lambda の予約同時実行である。
- WAF のログは Block のみ出力する。25.92M リクエストのうち 100 万あたり 500 MB(合計 12.96 GB)までは新料金の基本料に含まれる。ブロックが多く全件 2 KB で出力された場合は、追加で 38.88 GB の取り込み($0.76/GB)が約 $29.55 かかる。ログの保持を 7 日にし、Block だけに絞って抑える。

感度(前提が変わったとき):

- 静的レスポンスの平均が **1 MB** なら、データ転送が $1,477.44 になり、合計は **約 $1,787/月**。**6 MB**(同期の上限)なら $8,864.64 になり、合計は **約 $9,174/月** になる。スロットリングは回数を抑えるが、バイト数を直接は抑えない。レスポンスサイズと rate の積で決まる。
- DSQL の消費が 1 リクエスト 0.1 DPU なら、DPU の費用は $11.96((1.296M - 100k) × $0.00001)になり、合計は **約 $340/月** になる。
- **`429` の課金の扱いは公式ドキュメントに明記が見つからない。** 上の計算は「スロットリングを通ったリクエストだけが課金される」と仮定している。仮に `429` も課金対象なら、API Gateway のリクエスト料はスロットリングでは抑えられず、アカウント既定のスロットル(10,000 rps)の範囲でも最大 約 $110,000/月(25.92B × $4.25/M)になり得る。検証 R12 で実際の請求を確かめる。
- **データ転送量には完全な上限がない。** 上の表でもデータ転送が約 36% を占める。スロットリングと WAF は回数を抑えるが、バイト数を直接は抑えない。

#### 4. 未使用時(何も呼ばない月)

| 項目 | 計算 | 月額 |
| --- | --- | --- |
| AMG | Editor 1 人 | $9.00 |
| DSQL ストレージ | 19 GB × $0.40 | $7.60 |
| CloudWatch アラーム | 13 本(14 メトリクス)× $0.10 | $1.40 |
| S3 の保存 | 1 GB × $0.025 | $0.03 |
| AWS WAF の固定費 | 1 リソース | $7.30 |
| 合計 | | **約 $25**(GuardDuty の数ドルを含めると $25〜28) |

### 4 ケースのまとめ

| ケース | 前提 | 月額(概算) |
| --- | --- | --- |
| 正常時 | 月 100 万リクエスト(静的 80 万 + API 20 万)、データ転送 10 GB | 約 $33(GuardDuty 込みで $33〜37) |
| 単一 IP からの集中アクセス | 各ルート 100 rps を 1 日(WAF のレートベースで約 400 件だけ通過) | 約 $56(1 日分 + 固定費。1 か月続くと約 $930) |
| 分散 IP からの大量アクセス | 両方のルートが 5 rps で 1 か月、静的 100 KB、1 DPU/req | 約 $457 |
| 未使用時 | リクエスト 0 | 約 $25 |

- スロットリングを通る分の上限は、正常時の約 14 倍($457 / $33)を目安に置いた。WAF でブロックした分(リクエスト料とログ)には上限がない。月 $50 の予算は正常時の約 1.5 倍、最悪時の約 11% に当たる。予算は通知が遅れるので、アラームで先に気づき、予算は月額の見張りに使う。
- より厳しく抑えるなら、WAF のレート制限を下げる、ルートの rate を下げる、Lambda の予約同時実行を下げる、データ転送が大きいファイルを置かない、の 4 つで調整する。
- **2027-01-31 までに構築する場合(旧料金)** は、WAF の固定費が WebACL $5 + ルール 6 本(Allow IP・Deny IP・レートベース・マネージドルール 3 本)× $1 + Bot Control common $10 = **$21.00/月(概算)** になり、Bot Control のリクエスト料 $1/100 万(最初の 1,000 万は無料)が加わる。4 ケースは次のようになる。

| ケース | 旧料金での WAF の月額 | 合計(概算) |
| --- | --- | --- |
| 正常時(1M) | $21.00 + $0.60 = $21.60 | 約 $47 |
| 単一 IP(17.28M) | $21.00 + $10.37 + $7.28 + ログ 34.56 GB × $0.76 = $64.92 | 約 $84 |
| 分散 IP(25.92M) | $21.00 + $15.55 + $15.92 = $52.47 | 約 $486 |
| 未使用時 | $21.00 | 約 $39 |

### 短期間の検証にかかる費用の見込み

環境を 3 日(72 時間)だけ作り、検証を終えたら消す場合の見込みである。**見積もりであり、実測ではない。** 単価は上の表、1 か月は 744 時間(1 月)で按分する。

| 項目 | 計算 | 2027-01-31 まで | 2027-02-01 以降 |
| --- | --- | --- | --- |
| AWS WAF の固定費 | $21.00 × 72/744、$0.01 × 72 | $2.03 | $0.72 |
| AWS WAF のリクエスト料 | 負荷試験 約 20 万件 × $0.60/100 万 | $0.12 | $0.12 |
| API Gateway | WAF を通過した約 5 万件 × $4.25/100 万 | $0.21 | $0.21 |
| データ転送 | 約 2.5 万件 × 100 KB = 2.5 GB × $0.114 | $0.29 | $0.29 |
| CloudWatch アラーム | 13 本(14 メトリクス)× $0.10 × 72/744 | $0.14 | $0.14 |
| CloudWatch Logs、S3、DynamoDB | 少量 | $0.10 未満 | $0.10 未満 |
| Lambda、Aurora DSQL、Cognito、X-Ray、AMP、Budgets | 無料枠の範囲 | $0 | $0 |
| GuardDuty | 初めて使うアカウントは 30 日の無料試用。試用が終わっていれば少額 | $0〜1 | $0〜1 |
| 小計 | | **約 $3〜4** | **約 $2〜3** |
| AMG(`enable_grafana = true`) | Editor 1 人。日割りにならない前提。無料試用の対象なら $0 | +$0〜9 | +$0〜9 |
| 合計 | | **約 $3〜13** | **約 $2〜12** |

- 7 日残すと、WAF の固定費が $4.74(2027-02-01 以降は $1.68)になり、小計は 約 $6〜7(同 約 $3〜4)になる。
- 負荷試験は、1 つの IP から毎秒 200 件を 10 分(12 万件)と、スロットリングの上限を超える毎秒 20 件を 1 時間(7.2 万件)で見込んだ。1 つの IP から 1 日続けると、WAF のリクエスト料だけで $10.37(2027-01-31 までは Bot Control の分を足して $17.65)かかるので、短くした(R12)。
- 無料枠はアカウント全体で数える。同じ月にほかの構成で使い切っていれば、その分がかかる。Route 53 のホストゾーンとドメインは既存のものを使うので含めない。

### WAF を付けた場合の比較(採用: REST API + リージョナル WAF)

当初は HTTP API + WAF なしを採用した(ADR-0007)。しかし HTTP API には WAF を付けられず、`429` の課金有無も公式に明記がなく、費用の上限を固められない。WAF の IP 拒否リストとボット対策を要件にできることを含めて、REST API + リージョナル WAF を採用した(ADR-0009)。WAF の料金は 2027-02-01 以降の新料金($0.01/時間/リソース ≈ $7.30/月 + $0.60/100 万リクエスト)で計算する。

| 構成 | 正常時(100 万リクエスト) | 最悪時(25.92M リクエスト) | 備考 |
| --- | --- | --- | --- |
| HTTP API(WAF なし、置き換え) | API Gateway $1.29 | API Gateway $33.44 | 最悪時の合計は約 $357/月。WAF が付けられず、1 IP を名指しで止められない |
| REST API + リージョナル WAF(採用) | REST $4.25 + WAF $7.90 = **$12.15**(HTTP API 比 +$10.86) | REST $110.16 + WAF $22.85 = **$133.01**(HTTP API 比 +$99.58) | 最悪時の合計は約 $457/月。レートベース、マネージドルール、Bot Control、IP セットで止められる。WAF の料金は Web ACL・ルール・IP セット・Bot Control common を含む |
| REST API + WAF + プレミアムな保護(Bot Control targeted、API Security など) | +$5/100 万リクエスト | +$129.60 | より強いボット対策や API セキュリティ。今回は採らない |
| Cognito ユーザープール + WAF(セルフサインアップを開く場合) | 約 $7.30/月 + $0.60/100 万リクエスト | 同左 | 採用案はセルフサインアップを閉じるので不要。サインアップが必要なら候補 |

- WAF のレートベースルールは評価ウィンドウが 60・120・300・600 秒(既定 300 秒)、レートの最小値は 10 リクエストである("The lowest limit setting allowed is 10.")。厳密な上限ではなく、"AWS WAF applies rate limiting near the limit that you set, but does not guarantee an exact limit match." とある。
- 分散 IP からの大量アクセスには、IP 単位のレートベースルールは効きにくい。分散攻撃の費用を下げるのは、どの案でもルート単位のスロットリングと予約同時実行である。
- WAF のリクエスト料は、ブロックしたリクエストにもかかる(DDoS 保護のマネージドルールグループでブロックしたリクエストは課金されない)。1 IP からの集中アクセスでは、WAF を通過する件数は減っても、送り続けられる限りリクエスト料は増える。
- WAF のマネージドルールと Bot Control の設定は、最初は Count で様子を見てから Block に切り替える。`AWSManagedRulesCommonRuleSet` の `SizeRestrictions_BODY`(8 KB 超のボディをブロック)と `AWSManagedRulesAnonymousIpList` の `HostingProviderIPList`(VPN・ホスティング事業者の IP をブロック)は、正当な利用者を止めないか検証で確かめる。

## 動的 IP 拒否リスト(継続的な超過を止める)

レートベースルールは評価ウィンドウ(300 秒)ごとに自動で解除されるので、同じ IP が何度も上限を超えてくる場合に、毎回ウィンドウの最初の数百リクエストを通してしまう。WAF が使えるようになったので、繰り返しブロックされた IP を IP セットに入れて 24 時間まとめて拒否する仕組みを置く(ADR-0010)。コアの決定は WAF のルール(ADR-0009)で、これは追加の対策である。

| 部品 | 役割 | 設定 |
| --- | --- | --- |
| WAF ログ(CloudWatch Logs) | ブロックされたリクエストの記録 | `aws-waf-logs-` で始まるロググループ。Block のみ出力、`Authorization` と Cookie は伏せる |
| CloudWatch Logs のサブスクリプションフィルタ | ログを Lambda に渡す | フィルタで Block のレコードだけを `record-blocked` Lambda に渡す |
| Lambda `record-blocked` | 送信元 IP ごとにブロック回数を数える | DynamoDB の項目(IP をキー)に直近のブロックの時刻を残す。5 分で 3 回、または 1 時間で 10 回に達したら `denied` を真、`expiresAt` を now + 24 時間にする。`DenyIpSet` 自身のブロックは数えず、拒否中は期限を延ばさない |
| DynamoDB テーブル `waf-deny` | 拒否対象の IP と期限を保存 | オンデマンド。TTL 属性に `expiresAt` を指定する。TTL の削除は遅延するので、同期 Lambda は `expiresAt > now` の項目だけを使う |
| EventBridge のスケジュールルール | 定期同期 | 5 分ごとに `sync-ipset` Lambda を起動する(スケジュールルールは無料) |
| Lambda `sync-ipset` | WAF の Deny IP セットを更新 | `denied` が真で `expiresAt > now` の IP を全部読み、`GetIPSet` の LockToken を使って `UpdateIPSet` で全置換する。期限切れの IP は自然に消える |
| WAF の Allow IP セット(`AllowIpSet`) | 許可リスト | WAF のルール優先度 0 で Allow。Allow は終了アクションなので、後続の Deny・レートベース・マネージドルールを評価しない。管理用の IP など最小限だけを入れる |
| WAF の Deny IP セット(`DenyIpSet`) | 動的拒否リスト | WAF のルール優先度 1 で Block。Allow に一致しない IP だけが評価される |

- **拒否は無期限にしない。** 期限付き(24 時間)にし、期限が切れれば自動で解除する。手動で解除するときは DynamoDB の項目の `expiresAt` を過去にする(または項目を消す)と、次の同期で IP セットから消える。誤検知で正当な利用者を永久に締め出さないためである。
- **Allow リストで上書きできる。** Allow のルールを最も高い優先度に置くので、Deny IP セットに入った IP でも Allow IP セットにあれば通る。Allow は WAF の他のルールもすべて飛ばすので、最小限に保ち、追加と削除を記録する。
- **IP セットの上限と更新レート。** IP セットは 1 セットあたり 10,000 CIDR まで(変更不可)。IPv4 と IPv6 は別のセットにする。`UpdateIPSet` は全置換で、WAF の更新系 API はアカウント・リージョンあたり 1 秒 1 回に制限される。1 IP ずつ更新せず、5 分ごとにまとめて 1 回だけ更新する。LockToken で競合を検出する。
- **費用。** Lambda 2 関数、DynamoDB(小さいテーブル)、EventBridge のスケジュールルール、CloudWatch Logs のサブスクリプションフィルタで **月 $1 未満** である。WAF の IP セット自体は 2027-02-01 以降は追加料金なし(基本料に含まれる)。2027-01-31 までは IP セットのルール 2 本がルール料 $1/本・月 に含まれる(上の旧料金のルール 6 本に含めて数えた)。
- **WAF のリクエスト料は減らない。** Deny IP セットでブロックしても、WAF はリクエストを評価するので $0.60/100 万のリクエスト料はかかる。この仕組みが減らすのは、API Gateway・Lambda・DSQL に届くリクエストと、その費用である。

