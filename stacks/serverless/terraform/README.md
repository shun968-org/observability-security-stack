# terraform: 要件が緩い場合の監視と脅威検知の構成を Terraform で作る

## 何の練習か

[design.md](../docs/design.md) で決めた構成を、1 つのルートモジュールで作る。
国内限定と VPC の条件を外し、VPC を置かずに S3 と CloudFront でフロントエンドを配り、
Lambda(Function URL)と Aurora DSQL で API を動かす。

- インターネットから届くのは CloudFront だけにし、S3 と Lambda の Function URL は OAC で非公開にする。
- アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーから X-Ray、AMP、CloudWatch へ送る。
- GuardDuty の Lambda Protection で脅威を検知し、検知結果とアラームを Slack に通知する。
- 悪用・大量アクセスへの対策として、WAF のマネージドルール(IP reputation・Bot Control)とレートベースルール、
  Lambda の予約同時実行、CloudFront と WAF のアラーム、AWS Budgets、CloudFront の定額プラン(Pro)で費用の上限を作る(ADR-0007、ADR-0008)。
- 費用が膨らむ CloudWatch Logs を抑えるため、WAF ログは BLOCK だけを残し、Lambda のリクエストごとの info ログをやめ、保持期間を 7 日にする(ADR-0008)。
- 使わないときの固定費を、CloudFront の Pro 定額・AMG・DSQL のストレージ程度に抑える。

## 作るもの

- S3 バケット 2 つ
  - フロントエンド用(パブリックアクセスをブロック、SSE-S3、CloudFront の OAC からの読み取りだけを許可)
  - Lambda のパッケージ(zip)と Collector の設定を置く用(パブリックアクセスをブロック、SSE-S3)
- CloudFront のディストリビューション 1 つ
  - デフォルトのオリジン: S3(フロントエンド)。OAC(`s3`)で署名する
  - `/api/*` のオリジン: Lambda の Function URL。OAC(`lambda`)で署名する。キャッシュしない(`Managed-CachingDisabled`)、
    オリジンリクエストポリシーは `Managed-AllViewerExceptHostHeader`
  - セキュリティヘッダーのレスポンスヘッダーポリシー(HSTS、`X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`)
  - `PriceClass_200`、証明書は ACM(us-east-1)、WAF を関連付ける
- Lambda 関数(`provided.al2023`、arm64、`bootstrap`、512 MB、タイムアウト 30 秒、予約同時実行 5)
  - パッケージは S3 の zip を読む(ADR-0004)。ADOT の Lambda レイヤー `aws-otel-collector-arm64-ver-1-166-0:1` を付ける
  - 環境変数: `DSQL_ENDPOINT`、`DSQL_REGION`、`DSQL_MAX_CONNS`、`INITIAL_ADMIN_EMAIL`、`AUTH_DEFAULT_EMAIL`、
    `OPENTELEMETRY_COLLECTOR_CONFIG_URI`(S3 の `collector.yaml`)、`OTEL_SERVICE_NAME`
  - Function URL(`AWS_IAM`、`BUFFERED`)と、CloudFront からの呼び出しを許可する `aws_lambda_permission` 2 つ
- Lambda の実行ロール
  - `dsql:DbConnect` と `dsql:DbConnectAdmin`(クラスタの ARN に絞る)
  - `AmazonPrometheusRemoteWriteAccess`(`aps:RemoteWrite`)、`AWSXRayDaemonWriteAccess`
  - CloudWatch Logs への書き込み、S3 のパッケージと `collector.yaml` の読み取り
- Aurora DSQL のクラスタ(パブリックエンドポイント、削除保護は無効。検証後に `destroy` で消せるようにする)
- ACM の証明書(us-east-1、DNS 検証)、検証用の CNAME、Route 53 のエイリアス A と AAAA レコード
- AWS WAF の Web ACL(scope は `CLOUDFRONT`、us-east-1)
  - マネージドルール `AWSManagedRulesCommonRuleSet`(優先度 1)
  - マネージドルール `AWSManagedRulesAmazonIpReputationList`(優先度 2)
  - マネージドルール `AWSManagedRulesBotControlRuleSet`(common-level、`inspection_level = "COMMON"`、優先度 3)
  - レートベースルール(送信元 IP ごとに 300 秒で 200 リクエストを超えたらブロック、優先度 4)
  - CloudWatch Logs(`aws-waf-logs-` で始まる名前)へのログ出力。`logging_filter` で BLOCK だけを残し、ALLOW・COUNT・CAPTCHA・CHALLENGE は送らない
  - `AWSManagedRulesAnonymousIpList` は入れない(VPN やプロキシの正規利用者を止めるため)
- AMP のワークスペース 1 つ、AMG のワークスペース 1 つ、AMG のロール
- CloudWatch Logs のロググループ(Lambda `/aws/lambda/<名前>` と WAF。保持期間は 7 日)
- Lambda のアプリはリクエストごとの info ログを出さない(認可の結果と注文の保存は Debug レベル)。エラーと起動時のログだけ残す
- SNS トピック 2 つ(アラーム用、脅威検知用)と、Amazon Q Developer in chat applications の Slack チャンネル設定(ap-southeast-1)
- CloudWatch アラーム 7 つ
  - Lambda の Errors、Lambda の Throttles、Aurora DSQL の TotalDPU(既存)
  - CloudFront の Requests(5 分で 10 万)、4xxErrorRate(10%)、5xxErrorRate(5%)(us-east-1 のメトリクス)
  - WAF の BlockedRequests(5 分で 1,000、us-east-1 のメトリクス)
- AWS Budgets(月 $50。実績 80%・100%、予測 100% で SNS に通知)
- GuardDuty の検知器と Lambda Protection(`LAMBDA_NETWORK_LOGS`)、EventBridge のルール(検知結果を SNS に渡す)

CloudFront の定額プラン(Pro)は、provider v6.75.0 の `aws_cloudfront_distribution` に引数がないため Terraform では設定しない。
`apply` のあとにコンソールで選ぶ(下の「AWS コンソールでの設定手順」の 15)。

このモジュールに含めていないものは次のとおりである。

- スキーマの作成とマイグレーション。`examples/otel-go/cmd/migrate` を手元から実行する(ルートの README を参照)
- 招待メールの送信(SES のドメイン検証)。serverless 構成の API は `NoopInviteMailer` を使い、招待メールを送らない
- フロントエンドの配置(`examples/web` の `dist/` を S3 に sync する)

通信の流れは次のとおりである。

```text
利用者 --(HTTPS 443)--> CloudFront(WAF: マネージドルール(IP reputation・Bot Control) + レートベース)
                           |-- / ------------> S3(フロントエンド、OAC で署名)
                           |-- /api/* -------> Lambda の Function URL(AWS_IAM、OAC で署名)
                                                        |
                                                        |--(TLS、IAM トークン)--> Aurora DSQL(パブリックエンドポイント)
                                                        |--(OTLP localhost:4317)--> ADOT の Lambda レイヤー
                                                                                     |-- awsxray --> X-Ray
                                                                                     |-- SigV4 ----> AMP
                                                        +-- 標準出力 --> CloudWatch Logs
```

## 構成図

構成図は [docs/images/observability-security-stack-serverless.png](../docs/images/observability-security-stack-serverless.png) にある
(元は [docs/images/observability-security-stack-serverless.drawio](../docs/images/observability-security-stack-serverless.drawio))。

## ファイル構成

- `terraform.tf`: Terraform 本体と AWS provider のバージョン制約を定義する。
- `backend.tf`: state の保存先(S3 backend、`use_lockfile` によるロック)を定義する。バケット名は `init` の引数で渡す。
- `providers.tf`: AWS provider の設定(リージョン、`default_tags`)を定義する。us-east-1(ACM と WAF)と ap-southeast-1(Chatbot)の別名 provider も置く。
- `main.tf`: アカウント ID、リージョン、CloudFront のマネージドポリシーの data source を定義する。
- `locals.tf`: 名前の接頭辞、バケット名、DSQL のエンドポイント、Function URL のホスト、Collector の設定を定義する。
- `variables.tf`: ドメイン名、Slack の ID、Lambda の設定(予約同時実行を含む)、DSQL の最大接続数、WAF のレートベースルール、アラームのしきい値、月額予算などを定義する。
- `s3.tf`: フロントエンドと artifacts の S3 バケット、パブリックアクセスのブロック、暗号化、バケットポリシー、アップロードするオブジェクトを定義する。
- `cloudfront.tf`: OAC 2 つ、レスポンスヘッダーポリシー、ディストリビューション、Function URL を呼ぶ Lambda の許可を定義する。
- `lambda.tf`: Lambda 関数(予約同時実行数を含む)、Function URL、ロググループを定義する。
- `dsql.tf`: Aurora DSQL のクラスタを定義する。
- `iam.tf`: Lambda の実行ロールと AMG のロールを定義する。
- `certificate.tf`: ACM の証明書(us-east-1)、DNS 検証用の CNAME と検証を定義する。
- `dns.tf`: ホストゾーンの参照と、ドメインを CloudFront に向けるエイリアス A / AAAA レコードを定義する。
- `waf.tf`: WAF の Web ACL(us-east-1、`CLOUDFRONT`、マネージドルール 3 つとレートベースルール)、ロググループ(7 日)、ログ出力(BLOCK だけを残す `logging_filter`)を定義する。
- `observability.tf`: AMP と AMG のワークスペースを定義する。
- `sns.tf`: アラーム用と脅威検知用の SNS トピックとトピックポリシーを定義する(アラーム用は Budgets の発行も許す)。
- `chatbot.tf`: Slack チャンネル設定と、そのための IAM ロールを定義する。
- `alarms.tf`: CloudWatch アラーム 7 つを定義する。
- `budgets.tf`: AWS Budgets(月額予算と通知)を定義する。
- `guardduty.tf`: GuardDuty の検知器、Lambda Protection、EventBridge のルールとターゲットを定義する。
- `outputs.tf`: CloudFront のドメイン名、DSQL のエンドポイント、バケット名、AMP・AMG の URL などを出力する。
- `terraform.tfvars.example`: 渡す必要がある変数の見本。
- `.terraform.lock.hcl`: `init` が選んだ provider のバージョンとハッシュを記録する。
  - 自動生成されるファイルで、手では編集しない。コミットする。

## 費用の目安(東京、2027-01-01 確認の Price List と料金ページ)

検証の規模(月 100 万リクエスト、512 MB、100 ms、DB 20 GB、ログ 0.25 GB/月)を想定する。料金はリージョンと時期で変わるため、検証の前に料金ページで確かめる。

| 項目 | 単価 | 月額の目安 |
| --- | --- | --- |
| Lambda | $0.0000002/リクエスト、$0.0000166667/GB 秒 | 無料枠(月 100 万リクエスト、40 万 GB 秒)内で $0 |
| Function URL | 無料 | $0 |
| Aurora DSQL | DPU $0.00001、ストレージ $0.40/GB・月 | 20 GB で $7.60(DPU は無料枠の 10 万以内) |
| CloudFront | Pro 定額 $15/月(月 1,000 万リクエスト、50 TB。WAF の Web ACL・ルール・リクエスト料金と WAF ログの取り込みを含む)。Free は $0(月 100 万リクエスト、100 GB)。従量なら日本向け $0.114/GB、$0.012/1 万 HTTPS リクエスト | $15(Pro) |
| S3 | $0.025/GB・月 | 1 GB で $0.03 |
| WAF | Pro の定額に含まれる。従量なら $5/WebACL + $1/ルール + $0.60/100 万リクエスト(2027-02-01 以降は $0.01/時間/リソースで約 $7.30/月 + $0.60/100 万リクエスト) | $0 |
| Bot Control(common-level) | 2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)。2027-02-01 以降は基本リクエスト料金に含まれる | 2027-01-31 までは $10(Pro に含まれない場合)。2027-02-01 以降は $0 |
| X-Ray | $5/100 万トレースの保存(10 万トレースまで無料) | $0 |
| AMP | 最初の 40M サンプルと 10 GB の保存が無料 | $0 |
| AMG | Editor $9/月、Viewer $5/月 | $9 |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月。保持期間 7 日。WAF ログは BLOCK だけ | 約 $0.20(0.25 GB/月) |
| CloudWatch アラーム | $0.10/アラーム・月 | $0.70(7 本) |
| AWS Budgets | 通知のみは無料 | $0 |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル |
| 合計 | | 2027-01-31 までは月 $45 程度、2027-02-01 以降は月 $35 程度 |

固定費の大半は CloudFront の Pro 定額、AMG、DSQL のストレージである。Free プランのままなら、2027-02-01 以降は月 $20〜25 程度になる。
VPC エンドポイント($184.0)と常時起動のタスク($44.98〜)がない。

参考:[Amazon Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)、[CloudFront の料金](https://aws.amazon.com/cloudfront/pricing/)、[AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)、[Amazon Managed Grafana](https://aws.amazon.com/grafana/)、[GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)、[AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)

### 悪用時の費用の見積もり

前提: 30 日 = 2,592,000 秒、Lambda は 512 MB・平均 100 ms(無料枠は月 100 万リクエストと 40 万 GB 秒)、予約同時実行 5 と rps 上限 50 で最大 129.6M リクエスト/月・6.48M GB 秒/月、レスポンス平均 10 KB、WAF のログは BLOCK だけ残し 1 リクエスト 2 KB、Lambda のログはプラットフォームのログ(START / END / REPORT)の 1 呼び出し 0.25 KB(アプリのリクエストごとの info ログは出さない)、CloudWatch Logs の保持期間は 7 日なので保存量は 1 か月分の 7/30、DSQL は 1 リクエスト 1 DPU(無料枠 10 万)、固定費は AMG $9.00・DSQL ストレージ $7.60・S3 $0.03・アラーム $0.70・GuardDuty 約 $2。Bot Control(common-level)は 2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)、2027-02-01 以降は基本リクエスト料金に含まれる(Pro の定額の対象と見込む)。

| 場面 | 前提 | 月額 |
| --- | --- | --- |
| ① 正常時 | 月 100 万リクエスト、データ転送 10 GB、ログ 0.25 GB | 2027-01-31 までは月 $45 程度、2027-02-01 以降は月 $35 程度(Pro)。Free なら 2027-02-01 以降は月 $20〜25 程度 |
| ② 単一 IP(短時間) | 5 分で 10,000 リクエスト。約 200 回を超えた分は WAF がブロック | 追加はほぼ $0(ブロック分は Pro の枠に数えない。WAF ログは約 19.6 MB が 7 日残る) |
| ② 単一 IP(1 か月張り付き) | 200 回/5 分 × 30 日 = 1.728M リクエストが通り、84.672M がブロックされる | 約 $34/月(2027-02-01 以降)、約 $44/月(2027-01-31 まで。Bot Control の購読料 $10 を含む)。内訳: Lambda $0.15、DSQL $0.02、CloudWatch Logs $0.33、WAF ログ保存 $1.30 |
| ③ 分散 IP(最大) | レートベースルールをすり抜け、50 rps × 30 日 = 129.6M リクエスト。Lambda の予約同時実行が上限 | 約 $188/月(2027-02-01 以降)、約 $317/月(2027-01-31 まで。Bot Control のリクエスト料 $129.60 を含む)。内訳(以降): CloudFront $15、Lambda $127.05、DSQL $1.30、CloudWatch Logs $24.87、WAF ログ $0〜$2.00、固定費 $19.33 |
| ④ 何も使わない月 | 固定費のみ | 2027-01-31 までは約 $42/月(Bot Control の購読料 $10 を含む)、2027-02-01 以降は約 $32/月(Pro)。Free なら 2027-02-01 以降は約 $17/月 |

- ③ の最大の費用は Lambda($127.05)と、2027-01-31 までは Bot Control のリクエスト料($129.60)である。2027-02-01 以降は Bot Control の common-level が基本リクエスト料金に含まれるので、最大の費用は Lambda になる。CloudWatch Logs は $102.78 から $24.87 に下がった。
- CloudFront の定額プラン Pro に Bot Control(common-level)が含まれるかは公式ドキュメント上明確でない(機能表では Business と Premium にだけ印がある)。2027-01-31 までは別途として見積もっている。
- CloudFront の定額プランは超過課金がない。③ の 129.6M リクエストは Pro の枠(1,000 万)を大きく超えるが、費用は $15 のままで、代わりに配信が調整されることがある。
- WAF のレートベースルールと予約同時実行は厳密な上限ではない。詳細と原文は [docs/abuse-and-cost.md](../docs/abuse-and-cost.md) の「費用の上限」にある。

## 公式ドキュメントで確かめたこと

| 挙動 | 公式ドキュメントの原文(抜粋) |
| --- | --- |
| Lambda の Function URL に OAC を付けるときの POST / PUT の制約 | 「For POST and PUT requests, you must include the `x-amz-content-sha256` header with the SHA-256 hash of the request body.」([Restrict access to Lambda function URLs](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-lambda.html)) |
| CloudFront に付ける WAF の Web ACL は us-east-1 | 「For CloudFront distributions, you must create the web ACL in the US East (N. Virginia) Region (`us-east-1`).」([AWS WAF のドキュメント](https://docs.aws.amazon.com/waf/latest/developerguide/waf-chapter.html)) |
| CloudFront 用の ACM 証明書は us-east-1 | 「If you want to use an ACM certificate with CloudFront, you must request or import the certificate in the US East (N. Virginia) Region (`us-east-1`).」([ACM の証明書](https://docs.aws.amazon.com/acm/latest/userguide/acm-regions.html)) |
| Aurora DSQL のメトリクス | 「Aurora DSQL publishes … metrics in the `AWS/AuroraDSQL` namespace. These metrics use the `ClusterId` dimension.」`TotalDPU`、`ReadDPU`、`WriteDPU`、`ComputeDPU` がある([Monitoring Aurora DSQL with Amazon CloudWatch](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/cloudwatch-monitoring.html)) |
| GuardDuty の Lambda Protection の機能名 | `LAMBDA_NETWORK_LOGS`([GuardDuty の検知器の機能](https://docs.aws.amazon.com/guardduty/latest/APIReference/API_DetectorFeatureConfiguration.html)) |
| ADOT の Lambda レイヤー(Go は Collector の拡張機能) | 「Build the function as bootstrap and package it with the collector configuration. For arm64, set `GOARCH=arm64`.」レイヤーの ARN は `arn:aws:lambda:<region>:901920570463:layer:aws-otel-collector-arm64-ver-1-166-0:1`([ADOT Lambda Support For Go](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)) |
| Collector の設定は S3 からも読める | 「The OpenTelemetry Collector Lambda layer may be configured through HTTP or S3 URIs provided in the `OPENTELEMETRY_COLLECTOR_CONFIG_URI` environment variable.」([opentelemetry-lambda の collector](https://github.com/open-telemetry/opentelemetry-lambda/blob/main/collector/README.md)) |
| Aurora DSQL の接続プールの既定 | 「When omitted, the connector applies DSQL-specific defaults: `MaxConnLifetime`: 55 minutes (connections timeout after 60 minutes)」([aurora-dsql-connectors go/pgx](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)) |
| WAF のレートベースルールの評価ウィンドウと上限 | 「Valid settings are 60 (1 minute), 120 (2 minutes), 300 (5 minutes), and 600 (10 minutes), and 300 (5 minutes) is the default.」「The lowest limit setting allowed is 10.」([Rate-based rule high-level settings](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)) |
| WAF のレートベースルールは厳密な上限ではない | 「AWS WAF will apply rate limiting near the limit that you set, but does not guarantee an exact limit match.」「it's possible for requests to be coming in at too high a rate for up to several minutes before AWS WAF detects and rate limits them」([Rate-based rule caveats](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-caveats.html)) |
| CloudFront の定額プランは超過課金がない | 「Most importantly: you will not incur overage charges, regardless of how much you exceed your allowance.」「Usage allowances are not hard limits」「Blocked DDoS attacks and requests blocked by AWS WAF never count against your usage allowance.」([CloudFront flat-rate pricing plans](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)) |
| CloudFront の定額プランは WAF の料金を含む | 「The AWS WAF web ACL, custom rules, AWS Managed Rules, and request fees for the web ACL associated with your distribution」([Costs covered by your plan](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)) |
| CloudFront のメトリクスは us-east-1 に出る | 「Because CloudFront is a global service, metrics for the service are sent to US East (N. Virginia).」「Each CloudFront metric has the following dimensions: `DistributionId` … `Region` … always `Global`」([CloudFront の CloudWatch による監視](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/monitoring-using-cloudwatch.html)、[Types of metrics for CloudFront](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/programming-cloudwatch-metrics.html)) |
| WAF の BlockedRequests とディメンション | `BlockedRequests` は「The number of blocked web requests.」、ディメンションは `WebACL` と `Rule`(「ALL, which represents all rules within a WebACL」)。CloudFront では `Region` は不要([AWS WAF metrics and dimensions](https://docs.aws.amazon.com/waf/latest/developerguide/waf-metrics.html)) |
| Lambda の予約同時実行 | 「Reserved concurrency sets the maximum and minimum number of concurrent instances that you want to allocate to your Event Function.」「There is no charge for configuring reserved concurrency for an Event Function.」「Lambda also enforces a requests per second limit of equal to 10 times the corresponding concurrency quota.」([Lambda の同時実行](https://docs.aws.amazon.com/lambda/latest/dg/lambda-concurrency.html)) |
| AWS Budgets の無料枠 | 「You can monitor and receive notifications on your budgets free of charge.」「Your first two action-enabled budgets are free ... Additional action-enabled budgets cost $0.10 daily.」([AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)) |
| AWS Budgets の SNS トピックのポリシー | `budgets.amazonaws.com` に `sns:Publish` を許し、条件は `aws:SourceAccount` と `arn:aws:budgets::<account-id>:*` の `ArnLike`([AWS Budgets の SNS トピック](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-sns-policy.html)) |
| Shield Standard | 「Shield Standard is provided automatically and at no extra charge when you use AWS.」([AWS Shield](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)) |
| Amazon IP reputation list | 「The Amazon IP reputation list rule group contains rules that are based on Amazon internal threat intelligence.」「Inspects for IP addresses that have been identified as actively engaging in malicious activities」([IP reputation rule groups](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-ip-rep.html)) |
| Bot Control の protection level と設定 | 「The Bot Control managed rule group provides two levels of protection that you can choose from: Common … Targeted」。Terraform では `managed_rule_group_configs` の `aws_managed_rules_bot_control_rule_set { inspection_level = "COMMON" }` で指定する([Bot Control rule group](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)、[Terraform aws_wafv2_web_acl](https://registry.terraform.io/providers/hashicorp/aws/6.75.0/docs/resources/wafv2_web_acl)) |
| Bot Control の料金 | 2027-01-31 まで: Common は購読 $10/WebACL/月、リクエスト $1.00/100 万(最初の 1,000 万は無料)。2027-02-01 以降:「Bot Control common-level protection is included in the base request charge.」([AWS WAF の料金](https://aws.amazon.com/waf/pricing/)) |
| CloudFront の定額プラン Pro と Bot Control | 機能表の「Bot management and analytics (+AI bots)」は Business と Premium に Yes、Pro は空欄。未対応機能に「Targeted Bots | Use common bots or pay-as-you-go pricing」とある。「Costs covered by your plan」には「The AWS WAF web ACL, custom rules, AWS Managed Rules, and request fees」とある。Pro に common-level が含まれるかは明確でない([CloudFront flat-rate pricing plans](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)) |
| WAF ログのフィルタ | `logging_filter` の `default_behavior` は `KEEP` か `DROP`、`filter` は `behavior`、`condition`(`action_condition { action = "BLOCK" }` など)、`requirement`(`MEETS_ALL` / `MEETS_ANY`)。フィルタで落としたログは CloudWatch Logs に送られず、取り込みと保存の課金対象にならない([Terraform aws_wafv2_web_acl_logging_configuration](https://registry.terraform.io/providers/hashicorp/aws/6.75.0/docs/resources/wafv2_web_acl_logging_configuration)) |
| CloudWatch Logs の料金 | 取り込み $0.76/GB、保存 $0.033/GB・月([CloudWatch の料金](https://aws.amazon.com/cloudwatch/pricing/)) |

## AWS コンソールでの設定手順

同じものをコンソールで作る場合の手順である。リージョンは「東京」にする(us-east-1 と書いたものは米国東部(バージニア北部))。

1. Route 53 でドメインを登録する(例: `example.link`)。
2. ACM(us-east-1)でドメインの証明書をリクエストし(DNS 検証)、ホストゾーンに検証用の CNAME を登録して発行する。
3. S3 でバケットを 2 つ作る(フロントエンド用と artifacts 用)。パブリックアクセスをすべてブロックし、SSE-S3 で暗号化する。
4. IAM で Lambda の実行ロールを作る(信頼されたエンティティは `lambda.amazonaws.com`)。
   - `dsql:DbConnect` と `dsql:DbConnectAdmin`
   - `AmazonPrometheusRemoteWriteAccess`、`AWSXRayDaemonWriteAccess`
   - CloudWatch Logs への書き込み、artifacts バケットの `s3:GetObject`
5. Aurora DSQL でクラスタを作る。パブリックエンドポイントのホスト名(`<クラスタ ID>.dsql.ap-northeast-1.on.aws`)を控える。
6. Lambda で関数を作る(提供済みのランタイム `provided.al2023`、アーキテクチャ arm64、ハンドラ `bootstrap`)。
   パッケージは `scripts/build-lambda.sh` で作った zip を S3 に置いて指定する。ADOT の Lambda レイヤー(arm64)を付け、
   環境変数(`DSQL_ENDPOINT` など)とアクティブトレースを設定する。Collector の設定を `collector.yaml` として artifacts バケットに置き、
   `OPENTELEMETRY_COLLECTOR_CONFIG_URI` に S3 の URL を渡す。予約同時実行数を 5 にする。
7. Lambda の Function URL を作り、認証タイプを `AWS_IAM` にする。
8. CloudFront でディストリビューションを作る。
   - オリジン 1: S3 のフロントエンド用バケット。OAC(`s3`)を作って付ける
   - オリジン 2: Lambda の Function URL のホスト。OAC(`lambda`)を作って付ける
   - ビヘイビア: 既定はオリジン 1、`/api/*` はオリジン 2(キャッシュしない、`Managed-AllViewerExceptHostHeader`)
   - 代替ドメイン名、ACM 証明書(us-east-1)、WAF の Web ACL(us-east-1)
9. Route 53 でドメインのエイリアス A / AAAA レコードを CloudFront に向ける。
10. S3 のフロントエンド用バケットに `examples/web` の `dist/` を配置する。
11. AMP と AMG のワークスペースを作る。AMG のログインには IAM Identity Center を使う。
12. SNS トピックを 2 つ作り、CloudWatch・EventBridge・AWS Budgets から発行できるトピックポリシーを付ける。
    Amazon Q Developer in chat applications で Slack チャンネルを設定し(コンソールは `us-east-2`)、2 つのトピックを購読させる。
13. CloudWatch アラームを 7 つ作る(Lambda の Errors、Throttles、Aurora DSQL の TotalDPU、CloudFront の Requests・4xxErrorRate・5xxErrorRate、WAF の BlockedRequests)。
    CloudFront と WAF のアラームは us-east-1 で作る。WAF の Web ACL には 4 つのルール(CommonRuleSet、Amazon IP reputation list、Bot Control の common-level、レートベースルール)を入れ、
    WAF のログはログフィルタで BLOCK だけを残す。WAF と Lambda の CloudWatch Logs のロググループの保持期間は 7 日にする。
14. GuardDuty を有効にし、Lambda Protection を有効にする。EventBridge のルール(`source = aws.guardduty`)で検知結果を SNS に渡す。
15. CloudFront のディストリビューションで定額プランを選ぶ。
    - CloudFront のコンソールで対象のディストリビューションを開き、「Edit」または「Manage plan」から Pricing plan を **Pro** にする
    - Pro は月 $15 で、1,000 万リクエスト、50 TB、WAF 25 ルール、WAF の料金と WAF ログの取り込みを含む
    - プランを選ぶには WAF の Web ACL が関連付いている必要がある。プランを選ぶと、ペイアズユーゴーに戻すまで Web ACL を外せなくなる
16. AWS Budgets で月 $50 の予算(COST、MONTHLY)を作り、通知を 3 つ付ける(実績 80%、実績 100%、予測 100%)。
    通知先は SNS トピック(アラーム用)にする。Budgets は通知の仕組みで、課金は止めない。

## Terraform での実行手順

### state を置く S3 バケットを用意する

バケットはこのモジュールの外で先に作る。名前は全世界で一意にする。手順は ecs 構成(`stacks/ecs/terraform/README.md`)と同じである。

```bash
STATE_BUCKET="obs-sec-sl-tfstate-<任意の文字列>"

aws s3api create-bucket --bucket "$STATE_BUCKET" --region ap-northeast-1 \
  --create-bucket-configuration LocationConstraint=ap-northeast-1
aws s3api put-bucket-versioning --bucket "$STATE_BUCKET" \
  --versioning-configuration Status=Enabled
```

(バージョニング、SSE-S3、パブリックアクセスのブロック、HTTPS 以外の拒否は ecs 構成と同じ手順で設定する)

### 事前準備(Slack の認可)

Amazon Q Developer in chat applications の Slack ワークスペースは、コンソール(`us-east-2`)で「Configure new client」から先に認可しておく。
この操作はコンソール専用である。Terraform は `ap-southeast-1` の別名 provider でチャンネル設定を作る。

### 実行する

AWS の認証情報を設定したうえで、このディレクトリで実行する。

```bash
# Lambda のパッケージを作る(リポジトリのルートで)
../scripts/build-lambda.sh

export TF_VAR_domain_name="example.link"
export TF_VAR_initial_admin_email="admin@example.com"
export TF_VAR_slack_team_id="T<ワークスペース ID>"
export TF_VAR_slack_channel_id="C<チャンネル ID>"

terraform init -backend-config="bucket=${STATE_BUCKET}"
terraform plan
terraform apply
```

- 値は `TF_VAR_<変数名>` の環境変数で渡す(`terraform.tfvars` に書く場合はコミットしない。`.gitignore` で除外済み)。
- zip がないと `filemd5` / `filebase64sha256` でエラーになる。先に `scripts/build-lambda.sh` を実行する。
- Route 53 で登録したドメイン(同じ名前のパブリックホストゾーンがあること)と、Slack のワークスペース・チャンネルの ID が必要である。
- 証明書は ACM(us-east-1)で DNS 検証で発行し、検証用の CNAME と CloudFront へのエイリアス A / AAAA レコードも Terraform が作る。
- `apply` のあとに、CloudFront のコンソールで定額プランを **Pro** に変える(Terraform では設定できない。上の「AWS コンソールでの設定手順」の 15)。
- 予算、WAF のレート上限、予約同時実行、アラームのしきい値は変数で変えられる(`monthly_budget_usd`、`waf_rate_limit`、`waf_rate_limit_evaluation_window_sec`、`lambda_reserved_concurrency`、`cloudfront_requests_alarm_threshold`、`cloudfront_4xx_error_rate_threshold`、`cloudfront_5xx_error_rate_threshold`、`waf_blocked_requests_alarm_threshold`)。
- `apply` のあとに、DB のマイグレーションとフロントエンドの配置を行う(ルートの README の手順 4 と 5)。

### 更新するとき

- Go のコードを変えたら `scripts/build-lambda.sh` で zip を作り直して `apply` する。
- Web を変えたら `npm run build` して S3 に sync する。
- ADOT の Lambda レイヤーを新しくするときは `adot_collector_layer_arn` を新しい ARN に変えて `apply` する。
- **Dependabot**(`.github/dependabot.yml`)が、週 1 回、Go、npm、Terraform の provider、GitHub Actions の更新の PR を作る。

### 検証のあと

```bash
terraform destroy
```

Aurora DSQL のクラスタは削除保護を無効にしている(`deletion_protection_enabled = false`)。S3 バケットは `force_destroy = true` なので、中身が残っていても消える。

## 注意

- このモジュールは `terraform validate` までを確かめており、AWS への `apply` はまだ行っていない(verification.md の「検証項目」は未実施)。
- 検証用の認証(`X-User-Email` と `AUTH_DEFAULT_EMAIL`)は、任意の email になりすませる。検証の範囲の外に公開しない(ADR-0005)。
- CloudFront の定額プランは Terraform で管理できない。`destroy` の前に、コンソールでペイアズユーゴーに戻すか、ディストリビューションごと削除する。
- WAF のレートベースルールと予約同時実行は厳密な上限ではない。レート上限は検証 R9、予約同時実行は R10、Budgets の通知は R11、Bot Control と IP reputation は R12、ログの最小化は R13 で確かめる(verification.md)。
- Bot Control(common-level)はブラウザ以外の User-Agent(HTTP ライブラリや `curl`)をブロックする。検証の API 呼び出しが 403 になる可能性がある。
