# 要件が緩い場合の構成(S3、CloudFront、Lambda、Aurora DSQL)

要件が緩い場合の構成を決める。
メインの構成(別のリポジトリ observability-security-stack の docs/architecture-decision.md)は、
国内限定、実行環境を VPC のプライベートサブネットに置き外への通信を VPC エンドポイントだけにする、という条件の下で作った。
この構成は、その条件がない場合に、費用と運用をできるだけ軽くする。

## 前提

メインの構成との違いは次のとおりである。

| 条件 | メインの構成 | この構成 |
| --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある。CloudFront を使わない(observability-security-stack の ADR-0006) | **ない。** CloudFront とパブリックエンドポイントを使う |
| 実行環境の置き場所と外への通信 | VPC のプライベートサブネットに置き、外への通信は VPC エンドポイントだけ(observability-security-stack の ADR-0004) | **VPC を置かない。** Lambda は VPC の外に置き、AWS のパブリックエンドポイントへインターネット経由で通信する |
| テレメトリをリージョンの外に出さない | 守る(observability-security-stack の ADR-0003) | 守る。AWS のマネージドサービスだけを使う |
| 本番の DB の中身をログに残さない | 守る(observability-security-stack の ADR-0009) | 守る。SQL と結果を CloudWatch Logs に出さない |
| 実行基盤 | ECS Fargate(observability-security-stack の ADR-0007) | Lambda |
| データベース | RDS for PostgreSQL(observability-security-stack の ADR-0008) | Aurora DSQL |
| 費用の目標 | 本番を想定し、固定費を受け入れる | 使わないときは 0 に近づける |

- 対象は、Lambda で動く Go の API と、S3 に置く静的のフロントエンドである。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

メインの構成と同じ 6 つを使う(observability-security-stack の docs/architecture-decision.md の「判断の基準」)。
この構成では、基準 4(検証の費用を抑え、`destroy` で消せる)を特に重く見る。

### 譲れない条件

メインの構成の 4 つのうち、次の 2 つはこの構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 外部の SaaS に送ると、量に比例してデータ転送料がかかる(基準 2) |

国内限定と、実行環境を VPC の外に出さない条件は、この構成では条件にしない。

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
| アラート | CloudWatch アラーム、SNS、Amazon Q Developer、Slack | メインの構成と同じ仕組みを使い回す |
| 脅威検知 | Amazon GuardDuty(Lambda Protection) | Lambda のネットワーク活動を分析する |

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

## 領域ごとの選定

### 実行基盤(Lambda)

メインの構成では ECS Fargate を選んだ(observability-security-stack の ADR-0007)。その理由(サイドカーの Collector、GuardDuty のランタイム監視、接続の使い回し、プライベートサブネット)は、この構成では要件にしない。
Lambda を選ぶ理由は、VPC が要らないことと、使わないときの費用がほぼ 0 になることである。

| 観点 | Lambda(採用) | ECS Fargate |
| --- | --- | --- |
| VPC | 要らない。VPC の外で動かせる | 要る。プライベートサブネットに置く |
| 費用 | リクエストと実行時間に比例。無料枠は月 100 万リクエストと 40 万 GB 秒 | タスクの時間に比例。最低でも月 $11.25 |
| 常駐のサイドカー | 置けない。ADOT の Lambda レイヤーを使う | 置ける |
| DB の接続 | 実行環境ごとにモジュールスコープのプール。1〜3 本 | タスクごとにプールを持てる |
| 脅威検知 | GuardDuty の Lambda Protection(ネットワーク活動) | GuardDuty のランタイム監視 |

- メインの構成の ADR-0007 に書いた「理由にならないもの」(コールドスタート、15 分の制限、実行環境の再利用)は、ここでも理由にしない。Lambda を選ぶのは、VPC が要らず費用が使った分だけだからである。
- 接続プールは実行環境ごとに 1〜3 本にする。同時実行が増えると接続も増えるので、DSQL の接続数の上限と合わせて同時実行数の上限を決める。

### フロントエンドと入口(S3、CloudFront、Function URL)

国内限定の条件がないので、CloudFront を使える。フロントエンドは S3 に置き、CloudFront から OAC で配信する(ADR-0002)。
1 つのディストリビューションで、`/` は S3、`/api/*` は Lambda の Function URL に振り分ける。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| S3 + CloudFront(OAC) | 採用 | 計算資源が要らない。固定費がほぼない |
| ECS + ALB(メイン) | 外す | 計算資源の管理と常時の費用がかかる |
| CloudFront を使わず Function URL を直接公開 | 外す | CORS が要る。WAF も入口ごとに付けることになる |

- Function URL は `AuthType` を `AWS_IAM` にし、CloudFront の OAC で署名する。直接呼ぶと 403 になる。
- **POST と PUT の制約:** OAC を Lambda の Function URL に使うと、POST と PUT では、クライアントが本文の SHA-256 を `x-amz-content-sha256` ヘッダに付ける必要がある。フロントエンドで計算して付ける。付けたくない場合は、API Gateway の HTTP API をオリジンにする(東京で $1.29/100 万リクエスト)。検証 R2 で確かめる。
- WAF は CloudFront に付ける。
- 証明書は ACM を us-east-1 に置く(CloudFront 用)。
- ドメインは CloudFront の 1 つのホスト名で `/` と `/api/*` を分けるので、フロントエンドと API は同じオリジンになり、CORS は要らない。

### データベース(Aurora DSQL)

メインの構成では RDS for PostgreSQL を VPC のプライベートサブネットに置いた(observability-security-stack の ADR-0008)。
この構成では、VPC を置かないので RDS(`publicly_accessible = false`)には届かない。DSQL はパブリックエンドポイントを持つので、VPC の外の Lambda から接続できる。

| 観点 | Aurora DSQL(採用) | RDS for PostgreSQL |
| --- | --- | --- |
| VPC | 要らない。パブリックエンドポイント | 要る。プライベートサブネット |
| 費用 | DPU $0.00001、ストレージ $0.40/GB・月。無料枠は月 10 万 DPU と 1 GB | db.t4g.micro で月 $18.25、ストレージ 20 GB で $2.76 |
| 認証 | IAM のトークンのみ。トークンは既定 15 分、接続は最長 1 時間 | パスワード。Secrets Manager とローテーションの Lambda が要る |
| アクセスの制御 | セキュリティグループを持たない。IAM とスキーマの GRANT | セキュリティグループとサブネットグループ |
| 可用性 | 3 つの AZ に分散する構成が標準 | Multi-AZ を選ぶ |

- 接続には公式の Go 向けコネクタ(`github.com/awslabs/aurora-dsql-connectors/go/pgx`)を使う。`pgxpool` のプールを作り、接続を開くたびにトークンを生成し、最大寿命を 55 分に設定してくれる。
- トークンの生成は手元の署名で、料金も CloudTrail の記録もない。`dsql:DbConnect` の権限を実行ロールに付ける。
- 接続は TLS が必須(`sslmode=require` 以上)。
- DB の中身を調べるときは、手元からパブリックエンドポイントへ psql で接続し、トークンを発行する。本番データを扱うなら、結果をログや Slack に残さない決まりはメインの構成と同じく守る。
- 20 GB のストレージで、DPU が無料枠に収まるなら月 $7.60(19 GB × $0.40)である。

### 計測と収集(OpenTelemetry、ADOT の Lambda レイヤー)

アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る(ADR-0003)。
レイヤーは呼び出しごとに Collector を動かし、`awsxray`、`prometheusremotewrite`(SigV4 の署名付き)、CloudWatch Logs へ振り分ける。
アプリは送り先を知らないままで、Collector の設定で送り先を替えられる(基準 1)。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT の Lambda レイヤー | 採用 | AWS が配布する。X-Ray、AMP、CloudWatch への送信を含む |
| X-Ray SDK や CloudWatch エージェント | 外す | アプリが送り先に依存する(基準 1) |
| Collector を別の Lambda で動かす | 外す | 呼び出しごとのレイヤーで足りる。部品が増える |

### 保存先と画面

メインの構成と同じく、X-Ray、AMP、CloudWatch、AMG を使う(observability-security-stack の ADR-0003)。
Lambda からはパブリックエンドポイント経由で送るので、VPC エンドポイントは要らない。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| AWS X-Ray | 採用 | マネージド。10 万トレースの保存が無料 |
| Amazon Managed Service for Prometheus | 採用 | PromQL で集計できる。最初の 40M サンプルと 10 GB の保存が無料 |
| Amazon Managed Grafana | 採用 | X-Ray、AMP、CloudWatch を 1 つの画面で見られる。Editor $9/月 |
| CloudWatch ダッシュボードだけにする | 予備 | 構成は最も簡単になる。メインの構成と見え方が変わる |

### ログ

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| CloudWatch Logs | 採用 | Lambda の標準の出力先である。取り込み $0.76/GB、保存 $0.033/GB・月 |
| その他(Loki、OpenSearch など) | 外す | 保存先と運用を自分で持つ |

### 脅威検知

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| GuardDuty の Lambda Protection | 採用 | Lambda のネットワーク活動のログ(VPC の外の Lambda も含む)を分析する |
| GuardDuty のランタイム監視 | 対象外 | Lambda は対象外である |
| AWS Security Hub | 次の段階 | 検知結果を集めて評価する役割である |

- Lambda Protection の料金は東京で $1.18/GB(最初の 500 GB)。30 日の無料試用がある。
- 検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。

## メインの構成との比較

| 観点 | メインの構成 | この構成 |
| --- | --- | --- |
| VPC | プライベートサブネットと VPC エンドポイント(9 種、月 $184.0) | なし |
| 実行基盤 | ECS Fargate(タスク 2 サービス、最低月 $11.25/タスク) | Lambda(無料枠内なら $0) |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL(Free プランなら $0) |
| フロントエンド | ECS の Web サービス | S3 + CloudFront |
| DB | RDS for PostgreSQL(月 $21.0〜) | Aurora DSQL(20 GB で月 $7.60〜) |
| DB の認証 | Secrets Manager のパスワードとローテーション | IAM のトークン |
| サイドカー | ADOT Collector と GuardDuty のエージェント | なし(レイヤーと Lambda Protection) |
| 常時かかる費用 | 月 $240 を超える(エンドポイント $184.0、RDS $21.0、Fargate $44.98〜、ALB $17.74、AMG $9 など) | 月 $25〜30 程度(下の表) |
| 国内限定 | 満たす | 満たさない |

### 費用の目安(東京、2026-12 の Price List と料金ページ)

検証の規模(月 100 万リクエスト、256 MB、100 ms、DB 20 GB、ログ 1 GB/月)を想定する。

| 項目 | 単価 | 月額の目安 |
| --- | --- | --- |
| Lambda | $0.0000002/リクエスト、$0.0000166667/GB 秒 | 無料枠(月 100 万リクエスト、40 万 GB 秒)内で $0 |
| Function URL | 無料 | $0 |
| Aurora DSQL | DPU $0.00001、ストレージ $0.40/GB・月 | 20 GB で $7.60(DPU は無料枠の 10 万以内) |
| CloudFront | Free プラン $0(月 100 万リクエスト、100 GB)。従量なら日本向け $0.114/GB、$0.012/1 万 HTTPS リクエスト | $0(Free プラン)。Pro なら $15 |
| S3 | $0.025/GB・月 | 1 GB で $0.03 |
| WAF | $5/WebACL、$1/ルール、$0.60/100 万リクエスト(CloudFront の Free プランには基本の WAF が 5 ルール含まれる) | $0〜7 |
| X-Ray | $5/100 万トレースの保存(10 万トレースまで無料) | $0 |
| AMP | 最初の 40M サンプルと 10 GB の保存が無料 | $0 |
| AMG | Editor $9/月、Viewer $5/月 | $9 |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月 | 約 $0.80 |
| CloudWatch アラーム | $0.10/アラーム・月 | 約 $0.30(3 本) |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル |
| 合計 | | 月 $25〜30 程度 |

固定費の大半は AMG と DSQL のストレージである。VPC エンドポイント($184.0)と常時起動のタスク($44.98〜)が消えるのが大きい。

## 検証項目

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| R1 | S3 と Function URL が CloudFront からだけ届く | CloudFront の URL でフロントエンドと API を呼ぶ。S3 の URL と Function URL を直接呼ぶ | CloudFront では届き、直接の URL は 403 になる | 未検証 |
| R2 | POST と PUT が OAC を通る | フロントエンドで本文の SHA-256 を `x-amz-content-sha256` に付けて POST する。通らなければ API Gateway の HTTP API に替える | 作成と更新のリクエストが通る | 未検証 |
| R3 | Lambda から DSQL に接続できる | VPC の外の Lambda から、公式の Go コネクタでプールを作り、注文を保存する | 接続でき、トークンの期限(15 分)と接続の上限(1 時間)を超えてもつながる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | ADOT の Lambda レイヤーで、X-Ray、AMP、CloudWatch Logs に送る | 3 つとも届き、アプリは送り先を知らない | 未検証 |
| R5 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| R6 | 使わない月の費用が 0 に近い | 何も呼ばない月の Cost Explorer を見る | 固定費が AMG とストレージだけになる | 未検証 |
| R7 | DB の中身がログに残らない | 注文を保存し、CloudWatch Logs に SQL や結果が出ていないかを見る | 中身が CloudWatch Logs に残らない | 未検証 |
| R8 | 国内限定を満たさないことの確認 | CloudFront のエッジと DSQL のパブリックエンドポイントの経路を確かめる | 経路と処理の場所が国内に固定されないことを記録できる | 未検証 |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 にフロントエンドを置き、CloudFront の OAC で配信する。`/api/*` を Function URL に向ける | R1、R2 |
| 3 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 4 | AMP と AMG を作り、メトリクスと画面を足す | R4、R6 |
| 5 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 6 | 何も呼ばない月の費用を測る | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。
- CloudFront の OAC を Lambda の Function URL に使ったとき、POST と PUT がフロントエンドから通るかは R2 で確かめる。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- CloudFront の Free プランで、WAF のルールをどこまで設定できるかは R1 の前に料金ページで確かめる。

## 参考

- observability-security-stack(メインの構成のリポジトリ。docs/architecture-decision.md がある)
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
