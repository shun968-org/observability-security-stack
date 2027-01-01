# 要件が緩い場合の構成(S3、CloudFront、Lambda、Aurora DSQL)

要件が緩い場合の構成を決める。
ecs 構成(stacks/ecs/docs/design.md)は、
国内限定、実行環境を VPC のプライベートサブネットに置き外への通信を VPC エンドポイントだけにする、という条件の下で作った。
serverless 構成は、その条件がない場合に、費用と運用をできるだけ軽くする。

このページは索引である。詳細は「ページ一覧」のサブページにある。

## 前提

ecs 構成との違いは次のとおりである。

| 条件 | ecs | serverless |
| --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある。CloudFront を使わない(ecs 構成の ADR-0006) | **ない。** CloudFront とパブリックエンドポイントを使う |
| 実行環境の置き場所と外への通信 | VPC のプライベートサブネットに置き、外への通信は VPC エンドポイントだけ(ecs 構成の ADR-0004) | **VPC を置かない。** Lambda は VPC の外に置き、AWS のパブリックエンドポイントへインターネット経由で通信する |
| テレメトリをリージョンの外に出さない | 守る(ecs 構成の ADR-0003) | 守る。AWS のマネージドサービスだけを使う |
| 本番の DB の中身をログに残さない | 守る(ecs 構成の ADR-0009) | 守る。SQL と結果を CloudWatch Logs に出さない |
| 実行基盤 | ECS Fargate(ecs 構成の ADR-0007) | Lambda |
| データベース | RDS for PostgreSQL(ecs 構成の ADR-0008) | Aurora DSQL |
| 費用の目標 | 本番を想定し、固定費を受け入れる | 使わないときは 0 に近づける |

- 対象は、Lambda で動く Go の API と、S3 に置く静的のフロントエンドである。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

ecs 構成と同じ 6 つを使う(ecs 構成の docs/design.md の「判断の基準」)。
serverless 構成では、基準 4(検証の費用を抑え、`destroy` で消せる)を特に重く見る。

### 譲れない条件

ecs 構成の 4 つのうち、次の 2 つは serverless 構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 外部の SaaS に送ると、量に比例してデータ転送料がかかる(基準 2) |

国内限定と、実行環境を VPC の外に出さない条件は、serverless 構成では条件にしない。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| フロントエンドの配信 | Amazon S3 + Amazon CloudFront(OAC) | 計算資源を持たない。固定費がほぼない。[ADR-0002](adr/0002-serve-frontend-from-s3-and-cloudfront.md) |
| API | AWS Lambda(Function URL)+ CloudFront の OAC | VPC が要らない。使った分だけ。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| データベース | Amazon Aurora DSQL(パブリックエンドポイント) | 時間課金がない。IAM のトークンだけで認証し、Secrets Manager が要らない。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| 計測(アプリ側) | OpenTelemetry SDK | 送り先に依存しない標準(基準 1) |
| 収集と振り分け | ADOT の Lambda レイヤー | Lambda にはサイドカーを置けない。[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) |
| トレース | AWS X-Ray | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| アプリのメトリクス | Amazon Managed Service for Prometheus(AMP) | PromQL で集計できる。最初の 40M サンプルと 10 GB の保存が無料 |
| AWS のサービスのメトリクスとログ | CloudWatch | 最初からここに出る(基準 3) |
| 可視化 | Amazon Managed Grafana(AMG) | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| アラート | CloudWatch アラーム、SNS、Amazon Q Developer、Slack | ecs 構成と同じ仕組みを使い回す |
| 脅威検知 | Amazon GuardDuty(Lambda Protection) | Lambda のネットワーク活動を分析する |
| 費用の上限 | AWS WAF のマネージドルール(CommonRuleSet・IP reputation・Bot Control)とレートベースルール、Lambda の予約同時実行、CloudWatch アラーム、AWS Budgets、CloudFront の定額プラン(Pro)、ログの最小化(WAF は BLOCK のみ、Lambda はリクエストごとの info ログなし、保持 7 日) | 悪用・大量アクセス時の費用を抑える。完全な上限ではないことを明記する。[ADR-0007](adr/0007-add-abuse-protection-and-cost-cap.md)、[ADR-0008](adr/0008-add-bot-control-ip-reputation-and-log-minimization.md) |

選定の理由と外した候補は [selection.md](selection.md)、費用の上限の詳細は [abuse-and-cost.md](abuse-and-cost.md) にある。

## 構成

![S3 と CloudFront のフロントエンド、Lambda の API、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](images/observability-security-stack-serverless.png)

図の元は [observability-security-stack-serverless.drawio](images/observability-security-stack-serverless.drawio) である。

VPC を置かない。Lambda は VPC の外で動き、DSQL のパブリックエンドポイントへ TLS と IAM のトークンで接続する。
インターネットから届くのは CloudFront だけで、S3 と Lambda の Function URL は OAC で非公開にする。
VPC エンドポイントも NAT Gateway もセキュリティグループも要らない。

### 集める、保存する、見る

| データ | 集める経路 | 保存先 | 見る場所 |
| --- | --- | --- | --- |
| トレース | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| アプリのメトリクス | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AMP | Grafana |
| DB のスパン | アプリの OpenTelemetry SDK(`pgx` の計装)から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| ログ | アプリが標準出力に書き、Lambda が送る | CloudWatch Logs | Grafana |
| AWS のサービスのメトリクス(Lambda、CloudFront、API Gateway、DSQL) | AWS が自動で出す | CloudWatch | Grafana |

- トレースとメトリクスは、同じレイヤーが保存先ごとに振り分ける。送り先は Collector の設定で替えられる。
- ログは OpenTelemetry を通さない。ログに書いたトレース ID でトレースと結び付ける。
- DSQL のメトリクスは DPU 中心(ComputeDPU、ReadDPU、WriteDPU)である。
- アラートは Grafana ではなく、CloudWatch アラームで出す。

## ページ一覧

| ページ | 内容 |
| --- | --- |
| [selection.md](selection.md) | 領域ごとの選定。実行基盤(Lambda)、フロントエンドと入口、データベース、計測と収集、保存先と画面、ログ、脅威検知の候補と理由 |
| [abuse-and-cost.md](abuse-and-cost.md) | 費用の上限。悪用・大量アクセスへの備え、CloudFront の料金の比較、悪用時の費用の見積もり |
| [comparison.md](comparison.md) | ecs 構成との比較と、検証規模での費用の目安 |
| [verification.md](verification.md) | 検証項目(R1〜R13)の方法と合格の基準 |
| [implementation-notes.md](implementation-notes.md) | 実装の結果。Terraform で作るもの、実装で分かったこと、検証したこと |

## 検証項目の一覧

方法と合格の基準は [verification.md](verification.md) にある。

| # | 確かめること | 結果 |
| --- | --- | --- |
| R1 | S3 と Function URL が CloudFront からだけ届く | 未検証 |
| R2 | POST と PUT が OAC を通る | 未検証 |
| R3 | Lambda から DSQL に接続できる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | 未検証 |
| R5 | 脅威の検知が届く | 未検証 |
| R6 | 使わない月の費用が 0 に近い | 未検証 |
| R7 | DB の中身がログに残らない | 未検証 |
| R8 | 国内限定を満たさないことの確認 | 未検証 |
| R9 | WAF のレートベースルールで集中アクセスがブロックされる | 未検証 |
| R10 | 予約同時実行で Lambda がスロットルされる | 未検証 |
| R11 | AWS Budgets の通知が届く | 未検証 |
| R12 | Bot Control と IP reputation でボット・悪意ある IP がブロックされる | 未検証 |
| R13 | ログが最小化されている | 未検証 |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 にフロントエンドを置き、CloudFront の OAC で配信する。`/api/*` を Function URL に向ける | R1、R2 |
| 3 | WAF のマネージドルール(IP reputation・Bot Control)とレートベースルール、WAF ログのフィルタ、Lambda の予約同時実行とログ最小化、CloudWatch アラーム、AWS Budgets を設定する。CloudFront の定額プラン(Pro)をコンソールで選ぶ | R9、R10、R11、R12、R13 |
| 4 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 5 | AMP と AMG を作り、メトリクスと画面を足す | R4、R6 |
| 6 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 7 | 何も呼ばない月の費用を測る | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。
- CloudFront の OAC を Lambda の Function URL に使ったとき、POST と PUT がフロントエンドから通るかは R2 で確かめる。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- WAF のレートベースルールの値(1 IP あたり 5 分で 200 回)と予約同時実行数(5)は仮の値である。検証 R9・R10 の結果と通常時の利用量で調整する。レートベースルールは厳密な上限ではなく、検知までに数分かかることがある。
- WAF のログは BLOCK だけにフィルタし、保持期間を 7 日にした(ADR-0008)。それでもブロックされたリクエストの量に比例して保存料は増える(1,000 万件あたり約 $0.15)。Lambda のログも保持期間を 7 日にし、リクエストごとの info ログをやめた。Lambda のプラットフォームのログ(START / END / REPORT)が 1 呼び出しあたり何 KB になるかは、検証 R13 で実測して見積もりを見直す。
- Bot Control(common-level)はブラウザ以外の User-Agent(HTTP ライブラリや `curl`)や自動化ブラウザをブロックする。検証の API 呼び出しが 403 になる可能性があるので、R12 で確かめる。
- CloudFront の定額プラン Pro に Bot Control(common-level)の購読料が含まれるかは、公式ドキュメント上明確でない(機能表では Business と Premium にだけ印がある)。2027-01-31 までは別途として見積もっている。
- CloudFront の定額プランは Terraform では設定できない。`apply` のあとにコンソールで Pro を選ぶ。プランを変えると WAF の Web ACL を外せなくなるので、WAF を残す前提で選ぶ。
- CloudFront の定額プランの使用量の枠は厳密な上限ではない。大きく超え続けると配信が調整されることがあるが、超過課金はない。
- AWS Budgets は通知の仕組みで、課金を止める上限ではない。予算のアクション(SCP や IAM ポリシーで止めるなど)は必要になったら足す。
- WAF の料金は 2027-02-01 に変わる。定額プランを使わない場合は、構築前に料金ページで確かめる。

## 実装の結果の要約(2027-01-01 追記)

この設計を、`terraform/`(ルートモジュール)と `examples/`(Go の API、React の SPA)に実装した。
設計書の決定を変えた箇所はない(悪用・大量アクセスへの対策は ADR-0007 と ADR-0008 で追加した)。
Terraform で作るもの、実装で分かったこと、検証したことは [implementation-notes.md](implementation-notes.md) にある。

| 決めたこと | 内容 | 記録 |
| --- | --- | --- |
| Lambda のパッケージ | zip にして S3 のバケットに置く。Collector の設定も Terraform が同じバケットに書き、`OPENTELEMETRY_COLLECTOR_CONFIG_URI` で読む | [ADR-0004](adr/0004-deploy-lambda-from-s3-zip.md) |
| 認証 | 検証用に `X-User-Email` ヘッダと `AUTH_DEFAULT_EMAIL` を使う。認可のルールは ecs 構成と同じ | [ADR-0005](adr/0005-verify-with-header-auth.md) |
| SPA の配信 | ハッシュルーティング(`#orders` / `#users`)のまま配信し、CloudFront のパスごとのフォールバックを置かない | [ADR-0006](adr/0006-serve-spa-with-hash-routing.md) |
| 悪用・大量アクセスへの対策と費用の上限 | WAF のレートベースルール(IP 単位 5 分 200 回)、Lambda の予約同時実行 5、CloudFront と WAF のアラーム、AWS Budgets(月 $50)、CloudFront の定額プラン(Pro) | [ADR-0007](adr/0007-add-abuse-protection-and-cost-cap.md) |
| ボット対策とログの最小化 | WAF に Amazon IP reputation list と Bot Control(common-level)を追加、WAF ログは BLOCK だけにフィルタ、Lambda のリクエストごとの info ログをやめて Debug、ログの保持期間を 7 日に短縮 | [ADR-0008](adr/0008-add-bot-control-ip-reputation-and-log-minimization.md) |

## 参考

- stacks/ecs(ecs 構成。docs/design.md がある)
- [Amazon Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)
- [Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)
- [Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)
- [Aurora DSQL の接続プールの戦略(AWS のブログ)](https://aws.amazon.com/blogs/database/connection-pooling-strategies-in-amazon-aurora-dsql/)
- [Aurora DSQL の Go 向けコネクタ](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)
- [Aurora DSQL の Go 向けの手順](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_program-with-go.html)
- [AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
- [CloudFront の料金](https://aws.amazon.com/cloudfront/pricing/)
- [Lambda の Function URL のオリジンに OAC を付ける](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-lambda.html)
- [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)
- [AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- [ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
- [ADOT Lambda の Go 向けの手順](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)
- [aws-otel-lambda の README](https://github.com/aws-observability/aws-otel-lambda/blob/main/README.md)
- [GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
- [Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)
- [Amazon Managed Grafana](https://aws.amazon.com/grafana/)
- [AWS WAF のレートベースルール](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html)
- [AWS WAF のレートベースルールの注意点](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-caveats.html)
- [AWS WAF のレートベースルールの設定](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)
- [AWS WAF Bot Control のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)
- [AWS WAF Bot Control の追加方法](https://docs.aws.amazon.com/waf/latest/developerguide/waf-bot-control-rg-using.html)
- [AWS WAF IP reputation のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-ip-rep.html)
- [AWS WAF のログのフィルタ](https://docs.aws.amazon.com/waf/latest/developerguide/logging-filtering.html)
- [AWS WAF のメトリクスとディメンション](https://docs.aws.amazon.com/waf/latest/developerguide/waf-metrics.html)
- [CloudFront の定額プラン](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)
- [CloudFront の CloudWatch メトリクス](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/programming-cloudwatch-metrics.html)
- [CloudFront の CloudWatch による監視](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/monitoring-using-cloudwatch.html)
- [AWS Shield と Shield Advanced](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)
- [Lambda の同時実行](https://docs.aws.amazon.com/lambda/latest/dg/lambda-concurrency.html)
- [AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)
- [AWS Budgets の SNS トピックのポリシー](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-sns-policy.html)
- [AWS Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/index.json)
