# 監視と脅威検知の構成をどう選ぶか

ECS Fargate で動く API を対象に、監視(トレース、メトリクス、ログ)と
脅威検知の構成を決める。
採用したものだけでなく、判断の基準と、外した候補とその理由を残す。
結論は仮説であり、[検証項目](verification.md)の結果で確定させる。
通信の経路とセキュリティグループは [network.md](network.md)、DB の選定と調べる接続は [database.md](database.md)、フロントエンドの置き場所は [frontend.md](frontend.md) に書いた。

## 前提

- 対象は、ECS Fargate で動く Go の API である。このリポジトリで作る。実行基盤に Lambda ではなく ECS Fargate を使う理由は [selection.md](selection.md) に書いた(ADR-0007)。
- データベースは Amazon RDS for PostgreSQL をプライベートサブネットに置く(ADR-0008)。
- 基本の構成(S3、CloudFront、VPC、WAF、CloudWatch アラームの Slack 通知など)は、
  別のリポジトリ `practice-terraform` の演習で作ったものを前提にする。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。
- 検証用に留めず、本番を想定し、実務にそのまま持ち込める構成にする。
- コンテナはインターネットに露出させない(ADR-0004)。
- 通信の経路と処理の場所を国内に限定する要件がある前提とする。そのため CloudFront は使わない(ADR-0006)。
- AWS の外(GCP やオンプレミス)へ同じ構成を持ち込むことは、要件にしない。

## 判断の基準

上から順に優先する。

| # | 基準 | 理由 |
| --- | --- | --- |
| 1 | アプリのコードを、特定の監視サービスに依存させない | 計測のコードが監視サービス専用だと、サービスを替えるときにアプリの改修が要る。改修の余力がなければ、替えられなくなる |
| 2 | テレメトリをリージョンの外に出さない | 外部の SaaS に送ると、量に比例してデータ転送料がかかる |
| 3 | AWS のサービスが出すデータは、そのまま使う | ALB、ECS、Lambda のメトリクスとログは CloudWatch に出る。別の場所へ移すと、手間と費用が増える |
| 4 | 検証の費用を抑え、`destroy` で消せる | 個人のアカウントで繰り返し作り直す |
| 5 | 業務委託の案件で求められている | 身に付けた技能を実務で使える |
| 6 | 運用の手間が少ない | 人手が足りない現場でも続けられる |

基準 1 は、実際に見たよくある失敗から置いている。
API サーバーのコードに監視サービス専用の SDK が入り込み、
より安い構成を提案しても、改修の余力がなく移行できなかった。

### 譲れない条件

判断の基準(1〜6)とは別に、これに反する案は採らない条件を置く。

| 条件 | なぜ | 記録 |
| --- | --- | --- |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長く、消すのも難しい。一度出ると取り消せない | [ADR-0009](adr/0009-investigate-database-via-ssm-port-forwarding.md) |
| コンテナをインターネットに露出させない | 守りがセキュリティグループ 1 枚になる。Collector に偽のデータを送り込める | [ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) |
| 通信の経路と処理の場所を国内に限定する | CloudFront のエッジを日本国内に固定できない | [ADR-0006](adr/0006-serve-frontend-from-ecs-without-cloudfront.md) |
| テレメトリをリージョンの外に出さない | 外部の SaaS に送ると、量に比例してデータ転送料がかかる(基準 2) | [ADR-0003](adr/0003-use-managed-services-for-observability.md) |

手段を選ぶときは、次の順で確かめる。

1. 出力や記録がどこに保存されるかを、先に確かめる。たとえば、ECS Fargate のタスクの標準出力は CloudWatch Logs に書かれる。SSM Session Manager のポート転送はデータを記録しない(セッションの開始と終了は残る)。
2. 本番のデータが残る場所があれば、その手段は採らない。
3. 残らない手段のうちから、判断の基準で選ぶ。

実際に、DB の中身を調べる手段を選ぶときに、公開する面と費用だけを見て、出力が CloudWatch Logs に書かれることを見落とした。
この順で確かめていれば、一時的な ECS タスクの結果を CloudWatch Logs で見る案は最初から外れていた。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| 計測(アプリ側) | OpenTelemetry SDK | 送り先に依存しない標準。基準 1。[ADR-0001](adr/0001-use-opentelemetry-for-instrumentation.md) |
| 収集と振り分け | ADOT Collector(サイドカー) | AWS が配布する Collector。X-Ray、AMP への送信を含む |
| トレース | AWS X-Ray | マネージドで運用が要らない。基準 6。[ADR-0003](adr/0003-use-managed-services-for-observability.md) |
| アプリのメトリクス | Amazon Managed Service for Prometheus(AMP) | PromQL で集計できる。マネージド。基準 5、6 |
| AWS のサービスのメトリクスとログ | CloudWatch | 最初からここに出る。基準 3 |
| 可視化 | Amazon Managed Grafana(AMG) | X-Ray、AMP、CloudWatch を 1 つの画面で見られる。マネージド |
| アラート | CloudWatch アラーム、SNS、Slack | `practice-terraform` の演習 12 の仕組みを使い回す |
| 脅威検知 | Amazon GuardDuty | エージェントの管理が要らない。Fargate のランタイムも見られる |
| データベース | Amazon RDS for PostgreSQL(プライベートサブネット) | 本番で一般的。パスワードは Secrets Manager で管理し、ローテーションする。メトリクスは CloudWatch、DB のスパンは OpenTelemetry、ログは CloudWatch Logs。[ADR-0008](adr/0008-use-rds-for-postgresql-in-private-subnets.md) |

自分で運用する監視の部品はない。Collector だけは、アプリと同じタスクのサイドカーとして動かす。

候補の比較と選んだ理由は [selection.md](selection.md) に書いた。

### それぞれの役割

| サービス | 役割 | 答えられる問い |
| --- | --- | --- |
| AMP(Prometheus) | メトリクスを保存し、PromQL で集計する | どれくらいか(件数、エラー率、処理時間) |
| X-Ray | トレースを保存し、1 つのリクエストの中身を見せる | どこで時間がかかり、どこで失敗したか |
| AMG(Grafana) | データを持たず、AMP、X-Ray、CloudWatch をつないで 1 つの画面で見せる | まとめて見る |
| CloudWatch | AWS のサービスのメトリクスとログ、アラーム | ALB、ECS、RDS はどうか。何が記録されたか |

障害のときは、Grafana でエラー率の上昇に気づき(AMP)、その時間の失敗したトレースを開き(X-Ray)、
トレース ID でログを探す(CloudWatch Logs)、という順に調べる。

### 集める、保存する、見る

別々なのは保存先である。集める経路は、トレースとメトリクスで共通である。

| データ | 集める経路 | 保存先 | 見る場所 |
| --- | --- | --- | --- |
| トレース | アプリの OpenTelemetry SDK から ADOT Collector へ | AWS X-Ray | Grafana |
| アプリのメトリクス | アプリの OpenTelemetry SDK から ADOT Collector へ | AMP | Grafana |
| DB のスパン | アプリの OpenTelemetry SDK(`pgx` の計装 `otelpgx`。[ADR-0015](adr/0015-instrument-pgx-with-otelpgx.md))から ADOT Collector へ | AWS X-Ray | Grafana |
| ログ | アプリが標準出力に書き、ECS のログ出力(awslogs)が送る | CloudWatch Logs | Grafana |
| DB のログ | RDS のログを CloudWatch Logs にエクスポートする | CloudWatch Logs | Grafana |
| AWS のサービスのメトリクス(ALB、ECS、RDS) | AWS が自動で出す | CloudWatch | Grafana |

- トレースとメトリクスは、同じ Collector が保存先ごとに振り分ける。
- DB のスパンは、API のスパンの子として同じトレースに入る。1 つのリクエストが SQL でどこまで時間を使ったかを、同じトレースで見られる。
- ログは OpenTelemetry を通さない。ログとトレースは、ログに書いたトレース ID で結び付ける。
- RDS のメトリクス(接続数、CPU、空き容量など)は CloudWatch に自動で出る。アラームも CloudWatch で出す。
- Grafana はデータを持たない。3 つの保存先に問い合わせて、1 つの画面に並べる。
- アラートは Grafana ではなく、CloudWatch アラームで出す。

## 構成

![ECS Fargate の API と RDS を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](images/observability-security-stack.png)

図の元は [observability-security-stack.drawio](images/observability-security-stack.drawio) である。
データベースは RDS for PostgreSQL で、タスクと同じ VPC のプライベートサブネットに置く(ADR-0008)。

アプリが知っているのは、Collector の OTLP の受け口だけである。
送り先を替えるときは、Collector の設定だけを変える。アプリは変えない。
Collector の設定例は [collector-stack.yaml](../examples/otel-go/collector-stack.yaml) に置いた。

## ページ一覧

| ページ | 内容 |
| --- | --- |
| [selection.md](selection.md) | 実行基盤(Lambda ではなく ECS Fargate)、領域ごとの選定、Datadog を外した理由、作る前に決めておくこと、ECS の料金とサービスの分け方 |
| [verification.md](verification.md) | 検証項目の方法、合格の基準、結果 |
| [themes.md](themes.md) | 扱うテーマの決め方と、外したもの |
| [network.md](network.md) | 通信の経路とセキュリティグループの設定。正しい設定と誤った設定の Terraform の例 |
| [database.md](database.md) | DB の選定(RDS と Aurora DSQL の比較)と、DB の中身を調べる接続 |
| [frontend.md](frontend.md) | フロントエンドの置き場所。CloudFront の地理的制限、ドメイン、内部向けの ALB |
| [glossary/](glossary/README.md) | 辞書。使う技術の用語、導入の手順、確かめた結果 |
| [local-development.md](local-development.md) | ローカル開発環境の手順。docker compose での起動、DB への接続、マイグレーション、シード、テスト |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式 |

## 検証項目の一覧

方法、合格の基準、結果は [verification.md](verification.md) に書いた。

| # | 確かめること |
| --- | --- |
| V1 | アプリを変えずに送り先を替えられる |
| V2 | テレメトリがリージョンの外に出ない |
| V3 | VPC エンドポイントだけで動く |
| V4 | サンプリングで量を減らせる |
| V5 | 1 つの画面で調べられる |
| V6 | 脅威の検知が届く |
| V7 | アプリのメトリクスの置き場所による費用の違い |
| V8 | GuardDuty のエージェントがタスクに与える影響 |
| V9 | 検証 1 回の費用 |
| V10 | Web から API へトレースがつながる |
| V11 | DB の動きも 1 つの画面で追える |
| V12 | DB のパスワードをローテーションできる |
| V13 | DB の中身をログに残さずに調べられる |

## 構築の順番

1 段階で 1 つだけ新しい要素を足す。

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | Go の API を、プライベートサブネットの Fargate で動かす。RDS for PostgreSQL をプライベートサブネットに置き、Secrets Manager のパスワードで接続する。ECR、S3、CloudWatch Logs、Secrets Manager のエンドポイントを置く | V3、V9 |
| 2 | OpenTelemetry で計測し、ADOT Collector から X-Ray へトレースを送る。X-Ray のエンドポイントを置く | V2、V3、V4 |
| 3 | AMP のワークスペースを作り、メトリクスを送る。AMP のエンドポイントを置く | V3、V7 |
| 4 | AMG を作り、X-Ray、AMP、CloudWatch を 1 つの画面にまとめる | V5 |
| 5 | Collector の設定だけで、トレースの送り先を替えて戻す | V1 |
| 6 | GuardDuty とランタイム監視を有効にし、検知結果を Slack に通知する | V6、V8 |
| 7 | 検知結果を Security Hub に集め、基準で評価する | — |

## 未確認の点

- 料金はリージョンと時期で変わる。各サービスの単価は、検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。
- CloudWatch エージェントで AMP へ送れる範囲は、まだ確かめていない。V1 では CloudWatch エージェントを導入していないため、比較は未実施である。
- AMG で X-Ray のトレースから CloudWatch Logs のログへ移れるかは、まだ確かめていない(V5 は一部確認)。
- ローテーション後もアプリが DB に接続できるかは、V12 で不合格だった。接続のたびにパスワードを読み直すようにコードを直し、手元の PostgreSQL では接続できることを確かめた。AWS では再検証が必要である。Secrets Manager のエンドポイント経由でパスワードを取得できるか、ローテーションの Lambda をプライベートサブネットで動かせるかは、V12 の結果に記録がない。
- V11 は一部確認である。`otelpgx` の計装で DB のスパンが取れることと、CloudWatch Logs に RDS のロググループがあることは確かめた。RDS のメトリクスは AMG で No data になり、RDS のログを AMG で見る確認は記録がない。
- 踏み台の EC2 から SSM のエンドポイント経由で Session Manager につながり、ポート転送で手元の psql から DB に接続できるか、DB の中身が CloudWatch Logs や S3 に残らないかは、V13 で確かめた(合格)。

## 参考

- [AWS X-Ray SDKs/Daemon の OpenTelemetry への移行(AWS のブログ)](https://aws.amazon.com/blogs/mt/aws-x-ray-sdks-daemon-migration-to-opentelemetry/)
- [X-Ray のドキュメント履歴(2027-02-25 のサポート終了の告知)](https://docs.aws.amazon.com/xray/latest/devguide/document-history.html)
- [X-Ray の計測から OpenTelemetry の計測への移行](https://docs.aws.amazon.com/xray/latest/devguide/xray-sdk-migration.html)
- [Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)
- [Amazon Managed Grafana](https://aws.amazon.com/grafana/)
- [GuardDuty のランタイム監視の 30 日無料試用](https://docs.aws.amazon.com/en_us/guardduty/latest/ug/runtime-monitoring-free-trial-works.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing)
- [AWS PrivateLink の料金](https://aws.amazon.com/privatelink/pricing/)
- [Amazon VPC の料金(NAT Gateway)](https://aws.amazon.com/vpc/pricing/)
- [AWS Fargate の料金](https://aws.amazon.com/fargate/pricing/)
- [Amazon RDS の料金(PostgreSQL)](https://aws.amazon.com/rds/postgresql/pricing/)
- [Amazon Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)
- [Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)
- [Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)
- [Aurora DSQL の SQL の互換性](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/working-with-postgresql-compatibility.html)
- [AWS Secrets Manager の料金](https://aws.amazon.com/secrets-manager/pricing/)
- [Secrets Manager のローテーション](https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotating-secrets.html)
- [ローテーションのテンプレート](https://docs.aws.amazon.com/secretsmanager/latest/userguide/reference_available-rotation-templates.html)
- [RDS のマスターユーザーのパスワードを Secrets Manager で管理する](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/rds-secrets-manager.html)
- [RDS の IAM 認証(今回の構成では使わない)](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/UsingWithRDS.IAMDBAuth.html)
- [PostgreSQL のログを CloudWatch Logs に出力する](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_LogAccess.Concepts.PostgreSQL.html)
- [RDS の Multi-AZ](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/Concepts.MultiAZ.html)
- [otelpgx(pgx の OpenTelemetry 計装)](https://github.com/exaring/otelpgx)
- [Systems Manager Session Manager(ポート転送)](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-sessions.html)
- [Session Manager の VPC エンドポイント](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-private-link.html)
- [Amazon ECS Exec](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/ecs-exec.html)
- [ECS のタスクを 1 回だけ実行する(RunTask)](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/scheduling_tasks.html)
- [AWS Client VPN の料金](https://aws.amazon.com/vpn/pricing/)
- [AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
- [GuardDuty のランタイム監視(対象は EKS、ECS on Fargate、EC2)](https://docs.aws.amazon.com/guardduty/latest/ug/runtime-monitoring.html)
- [ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
- [Elastic Load Balancing の料金](https://aws.amazon.com/elasticloadbalancing/pricing/)
- [CloudFront とは(世界中のエッジロケーション)](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Introduction.html)
- [CloudFront の地理的制限](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/georestrictions.html)
- [CloudFront Functions](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/using-cloudfront-functions.html)
- [Lambda@Edge](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/lambda-at-the-edge.html)
- [CloudFront VPC origins](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/vpc-origins.html)
- [CloudFront で使う証明書(ACM は us-east-1)](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/cnames-and-ssl.html)
- [Application Load Balancer(インターネット向けと内部向け)](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/application-load-balancers.html)
- [ALB のリスナーのルール(ホストとパスでの振り分け)](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-listeners.html)
- [Amazon ECS Service Connect](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect.html)
- [Amazon ECS のサービス検出(Cloud Map)](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-discovery.html)
- [AWS Cloud Map の料金](https://aws.amazon.com/cloud-map/pricing/)
