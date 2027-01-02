# ecs 構成・serverless 構成との比較

| 観点 | ecs | serverless | serverless-jp |
| --- | --- | --- | --- |
| VPC | プライベートサブネットと VPC エンドポイント(10 種、月 $204.4) | なし | なし |
| 実行基盤 | ECS Fargate(最低月 $11.25/タスク) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の REST API(SPA と API の共通の入口)+ リージョナル AWS WAF |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | 非公開 S3 を API Gateway + Lambda で配信 |
| WAF | ALB に関連付け | CloudFront に関連付け | REST API に関連付け(レートベース、マネージドルール、Bot Control common、IP セット、動的 IP 拒否) |
| DB | RDS for PostgreSQL(月 $21.0〜) | Aurora DSQL | Aurora DSQL(20 GB で月 $7.60〜) |
| DB の認証 | Secrets Manager のパスワード | IAM のトークン | IAM のトークン |
| フロントエンドと API のオリジン | 同じ(ALB) | 同じ(CloudFront) | 同じ(API Gateway)。CORS は要らない |
| サイドカー | ADOT Collector と GuardDuty のエージェント | なし(レイヤーと Lambda Protection) | なし(レイヤーと Lambda Protection) |
| 常時かかる費用 | 月 $341 程度 | 月 $35〜45 程度 | 月 $33〜37 程度(下の表) |
| 悪用時の費用の上限 | 固定費として把握できる | CloudFront と WAF は Pro の定額、Lambda は予約同時実行 5 で約 $188/月(2027-01-31 までは約 $317/月)。完全な上限ではない | WAF のレートベースと IP 拒否、スロットリングで約 $457/月(データ転送 100 KB・1 DPU/req 前提。完全な上限ではない) |
| 国内限定 | 満たす | 満たさない | 満たす |
| 独自ドメインの HTTPS | 持てる(ACM 東京) | 持てる(ACM us-east-1) | 持てる(ACM 東京。API Gateway のリージョナルカスタムドメインで両方に使える) |

## 費用の目安(東京、2027-01-01 確認)

単価は東京リージョン(`ap-northeast-1`)の [AWS Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/index.json)(各サービスの `current/ap-northeast-1/index.json`。公開日は 2026-09〜2026-12)と、各サービスの料金ページで確認した。検証の規模(月 100 万リクエスト(静的 80 万 + API 20 万)、Lambda は 256 MB・100 ms、DB 20 GB、ログ 1 GB/月、データ転送 10 GB/月)を想定する。

| 項目 | 単価(東京) | 月額の目安 | 出典 |
| --- | --- | --- | --- |
| Lambda(API と静的配信) | $0.0000002/リクエスト、$0.0000166667/GB 秒 | 無料枠(月 100 万リクエスト、40 万 GB 秒)内で $0 | [料金ページ](https://aws.amazon.com/lambda/pricing/)、Price List `AWSLambda`(2026-12-10) |
| API Gateway(REST API) | $4.25/100 万リクエスト | $4.25(静的 80 万 + API 20 万) | [料金ページ](https://aws.amazon.com/api-gateway/pricing/)、Price List `AmazonApiGateway`(2026-12-10) |
| Cognito | Essentials は月 10,000 アクティブユーザーまで無料(超えると $0.015/MAU) | $0 | [料金ページ](https://aws.amazon.com/cognito/pricing/)(2027-01-01 確認) |
| Aurora DSQL | DPU $0.00001、ストレージ $0.40/GB・月 | $8.60(ストレージ 19 GB で $7.60、DPU は 20 万のうち 10 万が無料枠で残り 10 万 × $0.00001 = $1.00。1 リクエスト 1 DPU と仮定) | [料金ページ](https://aws.amazon.com/rds/aurora/dsql/pricing/)、Price List `AuroraDSQL`(2026-12-10) |
| S3 | ストレージ $0.025/GB・月、GET $0.0037/10,000 | 約 $0.32(1 GB、静的配信の GET 80 万回) | [料金ページ](https://aws.amazon.com/s3/pricing/)、Price List `AmazonS3`(2026-12-14) |
| データ転送(API Gateway からインターネット) | EC2 のデータ転送料と同じ。$0.114/GB(東京、最初の 10 TB) | 約 $1.14(10 GB) | [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、Price List `AWSDataTransfer` |
| AWS Budgets | 最初の 2 つ(アクション付き)は無料。通知は無料 | $0(月額 $50 と日額 $5 の予算で通知) | [料金ページ](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/) |
| WAF | 2027-02-01 以降: $0.01/時間/リソース(約 $7.30/月) + $0.60/100 万リクエスト(ルール・IP セット・Bot Control common を含む)。2027-01-31 まで: $5/WebACL + $1/ルール・マネージドルールグループ + $0.60/100 万リクエスト、Bot Control common は $10/WebACL/月 + $1/100 万リクエスト | $7.90(固定費 $7.30 + 100 万リクエスト $0.60) | [料金ページ](https://aws.amazon.com/waf/pricing/)、Price List `awswaf`(2026-12-03) |
| X-Ray | $5/100 万トレースの保存(10 万トレースまで無料) | $0 | [料金ページ](https://aws.amazon.com/xray/pricing/)、Price List `AWSXRay`(2026-12-10) |
| AMP | 最初の 40M サンプルと 10 GB の保存が無料 | $0 | [料金ページ](https://aws.amazon.com/prometheus/pricing/)、Price List `AmazonPrometheus`(2026-10-14) |
| AMG | Editor $9/月、Viewer $5/月 | $9 | [料金ページ](https://aws.amazon.com/grafana/pricing/)、Price List `AmazonGrafana`(2026-09-11) |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月 | 約 $0.80 | [料金ページ](https://aws.amazon.com/cloudwatch/pricing/)、Price List `AmazonCloudWatch`(2026-12-17) |
| CloudWatch アラーム | $0.10/アラーム・月 | 約 $1.40(13 本、14 メトリクス) | 同上 |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル | [料金ページ](https://aws.amazon.com/guardduty/pricing/)、Price List `AmazonGuardDuty`(2026-12-16) |
| 合計 | | 月 $33〜37 程度(GuardDuty の数ドルを含む) | |

固定費の大半は AMG、DSQL のストレージ、WAF である。悪用・大量アクセス時の 4 ケース(正常時・単一 IP・分散 IP・未使用時)と WAF を付けた場合の比較は、[abuse-and-cost.md](abuse-and-cost.md) の「費用の上限」にある。
serverless 構成との差は、CloudFront(Pro 定額 $15。WAF の料金を含む)が API Gateway(REST API、$4.25)・S3 の GET(約 $0.32)・WAF($7.90)に替わることである。静的配信を Lambda に通す分のリクエストと実行時間は、検証の規模では無料枠に収まる。
AMG を外して CloudWatch ダッシュボード(3 つまで無料)だけにすると、合計は月 $24〜28 程度に下がる。
環境を数日だけ作る場合の見込みは、[abuse-and-cost.md](abuse-and-cost.md) の「短期間の検証にかかる費用の見込み」にある。
