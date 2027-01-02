# 国内限定を VPC なしで守る構成(API Gateway REST API + リージョナル AWS WAF、Lambda、非公開 S3、Aurora DSQL)

国内限定を守りつつ、VPC も常時費用も置かない構成を決める。
ecs 構成(stacks/ecs)は国内限定のために VPC と 10 種の VPC エンドポイント(月 $204.4)を置き、
serverless 構成は費用を 0 に近づけるために国内限定を外して CloudFront を使った。
serverless-jp 構成は、CloudFront を外して東京リージョンのエンドポイントだけで配信・処理することで、両方を同時に狙う。

フロントエンドの S3 は非公開にし、SPA も API も API Gateway(REST API、東京、リージョナルエンドポイント)の 1 つの入口から配信する。
入口にはリージョナル AWS WAF(Web ACL)を関連付け、レートベースルール、マネージドルール、Bot Control、IP セットで悪用を抑える(ADR-0009、ADR-0010)。
あわせて、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム、AWS Budgets で費用の上限を作る(ADR-0006、ADR-0008)。

## 前提

2 つの既存の構成との違いは次のとおりである。

| 条件 | ecs | serverless | serverless-jp |
| --- | --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある | **ない。** CloudFront を使う | **ある。** CloudFront を使わない |
| 実行環境の置き場所 | VPC のプライベートサブネット | VPC の外 | VPC の外 |
| VPC | あり(エンドポイント 10 種、月 $204.4) | なし | なし |
| 実行基盤 | ECS Fargate(月 $11.25/タスク〜) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の REST API(東京、リージョナルエンドポイント。SPA と API の共通の入口)+ リージョナル AWS WAF |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | **非公開の S3 を API Gateway + Lambda で配信** |
| WAF | ALB に関連付け | CloudFront に関連付け(マネージドルール、レートベース、IP reputation、Bot Control) | **API Gateway の REST API に関連付け(マネージドルール、レートベース、IP reputation、Anonymous IP、Bot Control common、IP セット、動的 IP 拒否)** |
| 費用の上限 | 固定費として把握できる | CloudFront の Pro 定額、Lambda の予約同時実行、予算で上限を作る(完全な上限ではない) | WAF のレートベースと IP 拒否、スロットリング、予約同時実行、サインアップ制限、予算で上限を作る(データ転送は完全な上限なし) |
| DB | RDS for PostgreSQL | Aurora DSQL | Aurora DSQL |
| 証明書 | ACM 東京 | ACM us-east-1(CloudFront 用) | ACM 東京。us-east-1 には証明書を置かない(請求メトリクスのアラームだけ例外) |
| DB の中身をログに残さない | 守る | 守る | 守る |
| テレメトリをリージョンの外に出さない | 守る | 守る | 守る |
| 費用の目標 | 固定費を受け入れる | 使わないときは 0 に近づける | 使わないときは 0 に近づける(WAF の固定費 約 $7.30/月はかかる) |

- 対象は、Lambda で動く Go の API と、S3 に置いて Lambda 経由で配信する静的の SPA である。
- Terraform は [terraform/](../terraform/README.md)、アプリは [examples/](../examples/) にある。実装は終わったが、AWS へのデプロイと検証はまだである。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

ecs 構成と同じ 6 つを使う(ecs 構成の docs/design.md の「判断の基準」)。
serverless-jp 構成では、基準 4(検証の費用を抑え、`destroy` で消せる)と国内限定の要件を同時に満たすことを目指す。

### 譲れない条件

ecs 構成の 4 つのうち、次の 3 つは serverless-jp 構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 通信の経路と処理の場所を国内に限定する | serverless-jp 構成の存在理由である。国内限定のために払していた固定費を、VPC なしで守る |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 東京リージョンのマネージドサービスだけを使えば守れる |
| 悪用されても費用が青天井にならない | 公開の入口を置くので、WAF、スロットリング、予約同時実行、サインアップ制限、予算で上限を決める(ADR-0006、ADR-0008、ADR-0009、ADR-0010) |

実行環境を VPC の中に置く条件は、serverless-jp 構成では条件にしない。
国内限定の本体は「経路と処理の場所」であり、VPC はその手段の 1 つでしかない(ADR-0001)。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| フロントエンドの配信 | Amazon API Gateway(REST API、東京)+ Lambda(静的配信)。S3 は非公開 | 公開バケットをやめ、費用と攻撃面を入口に集約する。フロントエンドと API が同一オリジンになる。[ADR-0006](adr/0006-serve-spa-through-api-gateway-and-lambda.md)、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) |
| API の入口 | Amazon API Gateway(REST API、東京、リージョナル)+ Cognito ユーザープールオーサライザー | 独自ドメインと ACM 東京が使える。静的配信・認証・スロットリングを入口に集約でき、リージョナル AWS WAF を関連付けられる。[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) |
| ログイン画面 | SPA に自作し、東京の Cognito を SRP で直接呼ぶ | Cognito のホストされた画面は、独自ドメインが CloudFront を通る。[ADR-0012](adr/0012-build-login-page-in-spa.md) |
| WAF | 付ける(リージョナル AWS WAF)。レートベース(1 IP あたり 5 分で 200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP、Bot Control common)、Allow/Deny の IP セット、動的 IP 拒否リスト、Block のみのログ | HTTP API には付けられず、`429` の課金有無も不明で費用上限を固めないため、REST API に替えて WAF を付ける。IP 拒否とボット対策を要件にできる。[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md)、[ADR-0010](adr/0010-dynamic-ip-deny-list.md) |
| 費用の上限 | WAF のルールと IP 拒否、ルート単位スロットリング(静的 5 rps・burst 20 / API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、Cognito のサインアップ制限、CloudWatch アラーム 13 本、AWS Budgets(月 $50・日 $5) | 悪用時の費用を抑える。WAF のレートベースで 1 IP からの集中を入口で止め、動的 IP 拒否で継続的な超過を 24 時間止める。データ転送量には完全な上限がないことを明記する。[ADR-0008](adr/0008-abuse-and-cost-guardrails.md)、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md)、[ADR-0010](adr/0010-dynamic-ip-deny-list.md) |
| API | AWS Lambda | VPC が要らない。使った分だけ。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| データベース | Amazon Aurora DSQL(パブリックエンドポイント、東京) | 時間課金がない。IAM のトークンだけで認証し、Secrets Manager が要らない。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| 計測(アプリ側) | OpenTelemetry SDK | 送り先に依存しない標準(基準 1) |
| 収集と振り分け | ADOT の Lambda レイヤー | Lambda にはサイドカーを置けない。[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) |
| トレース | AWS X-Ray | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| アプリのメトリクス | Amazon Managed Service for Prometheus(AMP) | PromQL で集計できる。最初の 40M サンプルと 10 GB の保存が無料 |
| AWS のサービスのメトリクスとログ | CloudWatch | 最初からここに出る(基準 3) |
| 可視化 | Amazon Managed Grafana(AMG) | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| アラート | CloudWatch アラーム、SNS、Amazon Q Developer、Slack | ecs 構成と同じ仕組みを使い回す。Amazon Q Developer は東京リージョンの外で処理される(ADR-0005) |
| 脅威検知 | Amazon GuardDuty(Lambda Protection) | Lambda のネットワーク活動を分析する |

## 構成

![リージョナル AWS WAF と API Gateway の REST API 経由で非公開 S3 の SPA と Lambda の API を配信し、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内完結のサーバーレス構成](images/observability-security-stack-serverless-jp.png)

図の元は [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) である。

VPC を置かない。CloudFront も置かない。
利用者は、東京リージョンの API Gateway(REST API、リージョナルエンドポイント)の 1 つの入口にアクセスする。
入口にはリージョナル AWS WAF の Web ACL が関連付けられ、WAF のルールをすべて通過したリクエストだけが API Gateway に届く(ADR-0009)。
入口のルートは 2 つに分ける。

- 静的配信(`GET /` と `GET /{proxy+}`、オーサライザーなし): Lambda が非公開の S3(東京)からオブジェクトを `GetObject` で取得して返す。
  画面は URL のハッシュで切り替え、存在しないパスは 404 にする(ADR-0013)。
- API(`ANY /api/{proxy+}`、Cognito ユーザープールオーサライザーあり): Lambda(Go)がリクエストを処理し、DSQL の東京のパブリックエンドポイントへ TLS と IAM のトークンで接続する。

S3 は Block Public Access を 4 つとも有効にし、バケットポリシーでも公開しない(ADR-0006)。
TLS の終端は API Gateway で東京リージョンに行われ、経路と処理の場所は国内で完結する。
VPC エンドポイントも NAT Gateway もセキュリティグループも、us-east-1 の証明書も要らない。
利用者は SPA のログイン画面から東京の Cognito に SRP でサインインし、ID トークンを付けて API を呼ぶ(ADR-0012)。
MFA を付けないこと、サインインが WAF を通らないこと、サインアウト後も ID トークンが最長 1 時間使えることは、受け入れた制約である。理由は ADR-0012 の「結果」にある。
API が返す 403 と WAF の 403 は、本文のコードで見分ける。画面は、未登録のときだけ管理者への登録の依頼を案内する。

フロントエンドと API は同じ API Gateway のオリジンなので、CORS は要らない(ADR-0006)。
WAF のレートベースルールと IP 拒否リスト、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム 13 本、AWS Budgets で費用の上限を作る(ADR-0008、ADR-0009、ADR-0010)。

## ページ一覧

| ページ | 内容 |
| --- | --- |
| [domestic-only.md](domestic-only.md) | 国内限定の根拠(公式ドキュメントの原文表)と、集める・保存する・見るの対応表 |
| [selection.md](selection.md) | 領域ごとの選定(実行基盤、フロントエンド、入口、データベース、計測と収集、保存先と画面、ログ、脅威検知) |
| [abuse-and-cost.md](abuse-and-cost.md) | 悪用・大量アクセスへの備えと費用の上限(ルールと設定値、アラームと Budgets、4 ケースの見積もり、短期間の検証の費用、WAF を付けた場合の比較、動的 IP 拒否リスト、案 A を採らない理由、ルートごとの攻撃面と対策) |
| [comparison.md](comparison.md) | ecs 構成・serverless 構成との比較と、費用の目安 |
| [verification.md](verification.md) | 検証項目(R1〜R18)、構築の順番、未確認の点 |
| [adr/](adr/) | 設計判断の記録(ADR) |
| [images/observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless-jp.png](images/observability-security-stack-serverless-jp.png) |

## 検証項目の一覧

詳細(方法、合格の基準、結果)は [verification.md](verification.md) の「検証項目」にある。2027-01-02 に 1 回検証した。

| # | 確かめること |
| --- | --- |
| R1 | 経路と処理の場所が国内に固定される |
| R2 | SPA が API Gateway 経由で開き、S3 は非公開である |
| R3 | Lambda から DSQL に接続できる |
| R4 | レイヤーから 3 つの保存先へ送れる |
| R5 | 脅威の検知が届く |
| R6 | 使わない月の費用が 0 に近い(短期間の実績からの見積もり) |
| R7 | DB の中身がログに残らない |
| R8 | WAF を API Gateway の REST API に関連付けられる |
| R9 | 未認証のリクエストが拒否される |
| R10 | SPA のパスルーティングが動く |
| R11 | 東京以外のリージョンのエンドポイントを使っていない |
| R12 | 悪用されても WAF・スロットリング・費用の上限が効く |
| R13 | 静的配信のレスポンスサイズを抑えられている |
| R14 | Cognito のサインアップ悪用を防げる |
| R15 | 予算とアラームのしきい値が実際の請求と合う |
| R16 | WAF のレートベースとマネージドルールが動く |
| R17 | 動的 IP 拒否リストの登録と解除が動く |
| R18 | WAF のログが最小化され、費用が抑えられている |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 を非公開(Block Public Access 全有効)で作り、SPA を置く | R1、R2、R11 |
| 3 | API Gateway の REST API を `endpointConfiguration.types = REGIONAL` で作り、静的配信の Lambda(`GET /`・`GET /{proxy+}`)と API の Lambda(`ANY /api/{proxy+}`)を Lambda プロキシ統合でつなぐ。Cognito はセルフサインアップを無効にして、`COGNITO_USER_POOLS` オーサライザーを API に付ける。リージョナルカスタムドメイン(ACM 東京)を設定する | R1、R2、R8、R9、R10、R11、R14 |
| 4 | リージョナル WAF の Web ACL(東京、スコープ `REGIONAL`)を作り、Allow IP セット、Deny IP セット、レートベースルール(300 秒・200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP)、Bot Control common を優先度順に置く。最初は Count で誤検知を確かめてから Block に切り替える。REST API のステージに関連付ける。WAF ログを Block のみ・保持 7 日・`Authorization` と Cookie を伏せて出力する | R8、R16、R18 |
| 5 | ステージ既定とルート単位のスロットリング(静的 5 rps・burst 20、API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、CloudWatch アラーム 13 本、AWS Budgets(月 $50・日 $5)を設定する | R12、R15 |
| 6 | 動的 IP 拒否リスト(DynamoDB の TTL、`record-blocked` と `sync-ipset` の Lambda、EventBridge の 5 分ごとのルール、CloudWatch Logs のサブスクリプションフィルタ)を作る | R17 |
| 7 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 8 | AMP と AMG を作り、メトリクスと画面を足す | R4 |
| 9 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 10 | 負荷をかけない 24 時間を置き、短期間の実績から使わない月の費用を見積もる | R6 |

## 未確認の点

料金と WAF の料金改定(2027-02-01)、`429` の課金有無、WAF のルールの誤検知、動的 IP 拒否リストの閾値、スロットリングと予約同時実行の値、データ転送量に完全な上限がないこと、Slack 通知が東京以外で処理されることなどが未確認である。詳細は [verification.md](verification.md) の「未確認の点」にある。

## 参考

- stacks/ecs(ecs 構成。docs/design.md がある)
- stacks/serverless(serverless 構成。国内限定の条件を外している)
- [Amazon Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)
- [Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)
- [Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)
- [Aurora DSQL の接続プールの戦略(AWS のブログ)](https://aws.amazon.com/blogs/database/connection-pooling-strategies-in-amazon-aurora-dsql/)
- [Aurora DSQL の Go 向けコネクタ](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)
- [Aurora DSQL の Go 向けの手順](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_program-with-go.html)
- [AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
- [Amazon S3 の料金](https://aws.amazon.com/s3/pricing/)
- [S3 の REST エンドポイントと静的ウェブサイトホスティングの違い](https://docs.aws.amazon.com/AmazonS3/latest/userguide/WebsiteEndpoints.html)
- [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)
- [REST API の Cognito ユーザープールオーサライザー](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-integrate-with-cognito.html)
- [REST API の JWT オーサライザー](https://docs.aws.amazon.com/apigateway/latest/developerguide/rest-api-jwt-authorizer.html)
- [REST API を AWS WAF で保護する](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-control-access-aws-waf.html)
- [REST API のスロットリング](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-request-throttling.html)
- [AWS WAF のマネージドルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-list.html)
- [AWS WAF の Bot Control ルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)
- [AWS WAF の IP セットマッチルール](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-ipset-match.html)
- [AWS WAF のルールアクション](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-action.html)
- [AWS WAF のログを CloudWatch Logs に送る](https://docs.aws.amazon.com/waf/latest/developerguide/logging-cw-logs.html)
- [AWS WAF のクォータ](https://docs.aws.amazon.com/waf/latest/developerguide/limits.html)
- [Amazon Cognito の料金](https://aws.amazon.com/cognito/pricing/)
- [AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- [ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
- [ADOT Lambda の Go 向けの手順](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)
- [aws-otel-lambda の README](https://github.com/aws-observability/aws-otel-lambda/blob/main/README.md)
- [GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
- [Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)
- [Amazon Managed Grafana](https://aws.amazon.com/grafana/)
- [AWS Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/index.json)(東京の単価は `current/ap-northeast-1/index.json`。2027-01-01 確認)
- [API endpoint types for REST APIs in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-api-endpoint-types.html)
- [Set up a Regional custom domain name in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-regional-api-custom-domain-create.html)
- [Working with Lambda environment variables](https://docs.aws.amazon.com/lambda/latest/dg/configuration-envvars.html)
- [Giving Lambda Event Functions access to resources in an Amazon VPC](https://docs.aws.amazon.com/lambda/latest/dg/foundation-networking.html)
- [Region availability for Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/what-is-aurora-dsql.html#region-availability)
- [Blocking public access with resource-based policies in Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/rbp-block-public-access.html)
- [Virtual hosting of general purpose buckets](https://docs.aws.amazon.com/AmazonS3/latest/userguide/VirtualHosting.html)
- [Blocking public access to your Amazon S3 storage](https://docs.aws.amazon.com/AmazonS3/latest/userguide/access-control-block-public-access.html)
- [Throttle requests to your REST APIs for better throughput in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-request-throttling.html)
- [Configuring reserved concurrency for an Event Function](https://docs.aws.amazon.com/lambda/latest/dg/configuration-concurrency.html)
- [Lambda quotas](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)(同期のリクエストとレスポンスは 6 MB)
- [AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)
- [Managing your costs with AWS Budgets](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html)
- [Configuring budget actions](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-controls.html)
- [Quotas in Amazon Cognito](https://docs.aws.amazon.com/cognito/latest/developerguide/quotas.html)
- [Associate an AWS WAF web ACL with a user pool](https://docs.aws.amazon.com/cognito/latest/developerguide/user-pool-waf.html)
- [Advanced security with threat protection](https://docs.aws.amazon.com/cognito/latest/developerguide/cognito-user-pool-settings-threat-protection.html)
- [How AWS Shield and Shield Advanced work](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)
- [Cluster quotas and database limits in Amazon Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/CHAP_quotas.html)
- [Rate-based rule high-level settings in AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)
- [Amazon API Gateway quotas](https://docs.aws.amazon.com/apigateway/latest/developerguide/limits.html)
- [Using rate-based rule statements in AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html)
- [Amazon DynamoDB の料金](https://aws.amazon.com/dynamodb/pricing/)
- [Resources that you can protect with AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/how-aws-waf-works-resources.html)
- [What is Amazon CloudFront?](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Introduction.html)
- [Amazon Q Developer in chat applications の Administrator Guide](https://docs.aws.amazon.com/pdfs/chatbot/latest/adminguide/qdev-in-chat-applications-ag.pdf)
- [Amazon Q Developer in chat applications endpoints and quotas](https://docs.aws.amazon.com/general/latest/gr/chatbot.html)
