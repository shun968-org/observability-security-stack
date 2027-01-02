# 領域ごとの選定

[design.md](design.md) の「結論(仮説)」の選定を、領域ごとに詳しく説明する。

## 実行基盤(Lambda)

ecs 構成では ECS Fargate を選んだ(ecs 構成の ADR-0007)。その理由(サイドカーの Collector、GuardDuty のランタイム監視、接続の使い回し、プライベートサブネット)は、serverless 構成では要件にしない。
Lambda を選ぶ理由は、VPC が要らないことと、使わないときの費用がほぼ 0 になることである。

| 観点 | Lambda(採用) | ECS Fargate |
| --- | --- | --- |
| VPC | 要らない。VPC の外で動かせる | 要る。プライベートサブネットに置く |
| 費用 | リクエストと実行時間に比例。無料枠は月 100 万リクエストと 40 万 GB 秒 | タスクの時間に比例。最低でも月 $11.25 |
| 常駐のサイドカー | 置けない。ADOT の Lambda レイヤーを使う | 置ける |
| DB の接続 | 実行環境ごとにモジュールスコープのプール。1〜3 本 | タスクごとにプールを持てる |
| 脅威検知 | GuardDuty の Lambda Protection(ネットワーク活動) | GuardDuty のランタイム監視 |

- ecs 構成の ADR-0007 に書いた「理由にならないもの」(コールドスタート、15 分の制限、実行環境の再利用)は、ここでも理由にしない。Lambda を選ぶのは、VPC が要らず費用が使った分だけだからである。
- 接続プールは実行環境ごとに 1〜3 本にする。同時実行が増えると接続も増えるので、DSQL の接続数の上限と合わせて同時実行数の上限を決める。

## フロントエンドと入口(S3、CloudFront、Function URL)

国内限定の条件がないので、CloudFront を使える。フロントエンドは S3 に置き、CloudFront から OAC で配信する(ADR-0002)。
1 つのディストリビューションで、`/` は S3、`/api/*` は Lambda の Function URL に振り分ける。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| S3 + CloudFront(OAC) | 採用 | 計算資源が要らない。固定費がほぼない |
| ECS + ALB(ecs 構成) | 外す | 計算資源の管理と常時の費用がかかる |
| CloudFront を使わず Function URL を直接公開 | 外す | CORS が要る。WAF も入口ごとに付けることになる |

OAC の付け方、POST と PUT の `x-amz-content-sha256` の制約、WAF と証明書(ACM は us-east-1)の置き場所、CORS が要らない理由は、[ADR-0002](adr/0002-serve-frontend-from-s3-and-cloudfront.md) の「決定」にある。

## データベース(Aurora DSQL)

ecs 構成では RDS for PostgreSQL を VPC のプライベートサブネットに置いた(ecs 構成の ADR-0008)。
serverless 構成では、VPC を置かないので RDS(`publicly_accessible = false`)には届かない。DSQL はパブリックエンドポイントを持つので、VPC の外の Lambda から接続できる。

| 観点 | Aurora DSQL(採用) | RDS for PostgreSQL |
| --- | --- | --- |
| VPC | 要らない。パブリックエンドポイント | 要る。プライベートサブネット |
| 費用 | DPU $0.00001、ストレージ $0.40/GB・月。無料枠は月 10 万 DPU と 1 GB | db.t4g.micro で月 $18.25、ストレージ 20 GB で $2.76 |
| 認証 | IAM のトークンのみ。トークンは既定 15 分、接続は最長 1 時間 | パスワード。Secrets Manager での管理とローテーションが要る(ecs 構成では RDS に任せ、Lambda は使わない) |
| アクセスの制御 | セキュリティグループを持たない。IAM とスキーマの GRANT | セキュリティグループとサブネットグループ |
| 可用性 | 3 つの AZ に分散する構成が標準 | Multi-AZ を選ぶ |

- 接続プールの持ち方(モジュールスコープ、最大接続数 1〜3、最大寿命 55 分、公式の Go 向けコネクタ)と、DB の中身を調べるときの手順は、[ADR-0001](adr/0001-use-lambda-and-dsql.md) の「結果」にある。
- 実行ロールに `dsql:DbConnect` の権限を付ける。接続は TLS が必須(`sslmode=require` 以上)。
- 20 GB のストレージで、DPU が無料枠に収まるなら月 $7.60(19 GB × $0.40)である。

## 計測と収集(OpenTelemetry、ADOT の Lambda レイヤー)

アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る(ADR-0003)。
レイヤーが呼び出しごとに動いて X-Ray、AMP、CloudWatch Logs へ振り分けること、Collector の設定の渡し方は、[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) の「決定」にある。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT の Lambda レイヤー | 採用 | AWS が配布する。X-Ray、AMP、CloudWatch への送信を含む |
| X-Ray SDK や CloudWatch エージェント | 外す | アプリが送り先に依存する(基準 1) |
| Collector を別の Lambda で動かす | 外す | 呼び出しごとのレイヤーで足りる。部品が増える |

## 保存先と画面

ecs 構成と同じく、X-Ray、AMP、CloudWatch、AMG を使う(ecs 構成の ADR-0003)。
Lambda からはパブリックエンドポイント経由で送るので、VPC エンドポイントは要らない。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| AWS X-Ray | 採用 | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| Amazon Managed Service for Prometheus | 採用 | PromQL で集計できる |
| Amazon Managed Grafana | 採用 | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| CloudWatch ダッシュボードだけにする | 予備 | 構成は最も簡単になる。ecs 構成と見え方が変わる |

## ログ

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| CloudWatch Logs | 採用 | Lambda の標準の出力先である。取り込み $0.76/GB、保存 $0.033/GB・月 |
| その他(Loki、OpenSearch など) | 外す | 保存先と運用を自分で持つ |

## 脅威検知

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| GuardDuty の Lambda Protection | 採用 | Lambda のネットワーク活動のログ(VPC の外の Lambda も含む)を分析する |
| GuardDuty のランタイム監視 | 対象外 | Lambda は対象外である |
| AWS Security Hub | 次の段階 | 検知結果を集めて評価する役割である |

- Lambda Protection の料金と無料試用は、[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) の「結果」にある。
- 検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。
