# 監視と脅威検知の構成をどう選ぶか

ECS Fargate で動く API を対象に、監視(トレース、メトリクス、ログ)と
脅威検知の構成を決める。
採用したものだけでなく、判断の基準と、外した候補とその理由を残す。
結論は仮説であり、「検証項目」の結果で確定させる。

## 前提

- 対象は、ECS Fargate で動く Go の API である。このリポジトリで作る。実行基盤に Lambda ではなく ECS Fargate を使う理由は下に書いた(ADR-0007)。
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

## 実行基盤(Lambda ではなく ECS Fargate)

実行基盤の候補は、Lambda(Function URL や API Gateway の後ろ)と ECS Fargate である。
どちらもサーバーを管理しなくてよい。選ぶときの基準は次のとおりである(ADR-0007)。

| 条件 | 向く実行基盤 |
| --- | --- |
| Collector やエージェントのサイドカーを同じタスクに置く | ECS Fargate |
| 常時接続、15 分を超える処理がある | ECS Fargate |
| コンテナの運用(タスクサイズ、オートスケール、デプロイ)の技能を使う | ECS Fargate |
| 短い処理、イベント駆動、負荷の波が大きい | Lambda |
| 使わない時間が長く、費用を 0 に近づけたい | Lambda |
| サーバーもタスクサイズも管理したくない | Lambda |

このリポジトリでは ECS Fargate を使う。

| 観点 | Lambda | ECS Fargate |
| --- | --- | --- |
| 常駐のサイドカー | 置けない。Collector はレイヤーやラッパーで呼び出しごとに動かす | ADOT Collector や GuardDuty のエージェントを同じタスクに置ける |
| 費用 | リクエストと実行時間に比例。使わないときはほぼ 0。検証の規模では桁違いに安い | タスクの時間に比例。常時動かすと最低でも月 $11.25(0.25 vCPU、0.5 GB) |
| 監視 | X-Ray へはレイヤーやラッパーで送る。GuardDuty は Lambda Protection(ネットワーク)が別のプランになる | サイドカーの Collector から送る。GuardDuty のランタイム監視の対象 |

- 採用した理由: Collector をサイドカーにできる(ADR-0001、ADR-0003)。GuardDuty のランタイム監視を試せる(対象は EKS、ECS on Fargate、EC2 で、Lambda は対象外)。RDS for PostgreSQL に接続し続けるので、接続を使い回せる(ADR-0008)。Lambda で同じことをするなら RDS Proxy などが要る。プライベートサブネットと VPC エンドポイントの構成を本番想定で作れる(ADR-0004)。コンテナの運用は案件で求められている。
- 受け入れた不利益: 使わないときもタスクの費用がかかる。オートスケールとタスクサイズの設定を自分で決める。
- 費用は ECS を選ぶ理由にならない。検証の規模では Lambda のほうが安い(256 MB、100 ms のリクエストで月 100 万回でも、無料枠を除いて約 $0.62。東京、2026-12-10 公開の Price List)。Fargate は最低でも月 $11.25 かかる。
- 短い処理やイベント駆動の処理を後で足すなら Lambda のほうが向く。そのときは計測の入れ方(ADOT の Lambda レイヤーなど)を別に決める。

### 理由にならないもの

ECS Fargate を選ぶときに、よく挙げられるが、このリポジトリでは理由にならないものがある。

| よく挙げられる理由 | なぜ理由にならないか |
| --- | --- |
| コールドスタートで初回の起動に時間がかかる | Go の冷起動は短く、プロビジョニング済み同時実行で緩和できる。Fargate にもタスクの起動とイメージの取得に時間がかかる。通常の API では理由にならない |
| 1 回の実行が 15 分までに制限される | 通常の API のリクエストは数秒以下で、制約にならない。15 分を超える処理があるなら理由になる |
| 実行環境を使い回さない | 誤りである。Lambda の実行環境は再利用されうるが、保証されない。同時実行ごとに別の環境になり、応答を返すと凍結される。「接続プールを前提にしにくい」が正確で、RDS Proxy などで緩和できる。ECS は接続を使い回せるので、DB を持つこの構成では実際に効く |
| 費用が安い | 検証の規模では Lambda のほうが安い。費用は受け入れる不利益である |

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
| DB のスパン | アプリの OpenTelemetry SDK(`database/sql` の計装)から ADOT Collector へ | AWS X-Ray | Grafana |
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

## 領域ごとの選定

### 計測(アプリに入れる SDK)

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| OpenTelemetry SDK | 採用 | 送り先に依存しない。X-Ray も OpenTelemetry を主な計測方式に移している |
| X-Ray SDK | 外す | 2026-02-25 に保守モードに入り、2027-02-25 にサポートが終わる。判断は [ADR-0001](adr/0001-use-opentelemetry-for-instrumentation.md) に記録した |
| 監視サービス専用の SDK | 外す | 基準 1 に反する。替えるときにアプリの改修が要る |

### 収集と振り分け(Collector)

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT Collector | 採用 | AWS が配布し、サポートする。X-Ray、AMP(SigV4 の署名付き)、CloudWatch への送信を含む |
| OpenTelemetry Collector(contrib 版) | 予備 | 機能は同等で、部品は多い。ADOT にない部品が要るときに替える |
| CloudWatch エージェント | 外す | X-Ray デーモンの後継の 1 つだが、AWS への送信が中心である。AMP への送信は検証 V1 で比べる |
| X-Ray デーモン | 外す | SDK と同じく、2027-02-25 にサポートが終わる |

### 保存先と画面

自前で運用するかマネージドにするかは、要件によって変わる。
このリポジトリでは運用の手間を減らし、シンプルな構成を優先してマネージドにした。
判断は [ADR-0003](adr/0003-use-managed-services-for-observability.md) に記録した。

| 要件 | 向く構成 |
| --- | --- |
| 運用の手間を最小にしたい | マネージド |
| AWS の外へ同じ構成を持ち込みたい | 自前 |
| 使うときだけ立てて費用を抑えたい | 自前 |
| 保存期間や設定を自由に決めたい | 自前 |

#### トレース

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| AWS X-Ray | 採用 | マネージドで運用が要らない。OpenTelemetry のトレースをそのまま受け取れる |
| Grafana Tempo(自前) | 外す | 自分で運用するものが増える。AWS に相当するマネージドサービスがない。[ADR-0002](adr/0002-store-traces-in-grafana-tempo.md) で一度採ったが、ADR-0003 で置き換えた |
| Jaeger(自前) | 外す | 長く保存するには Elasticsearch などを別に立てる必要がある |
| 外部の SaaS | 外す | 基準 2 に反する。トレースは量が多く、転送料が最も効く |

#### メトリクス

| データ | 送り先 | 理由 |
| --- | --- | --- |
| AWS のサービスのメトリクス | CloudWatch | 最初からここに出る。選ぶ余地がない |
| アプリのメトリクス | AMP | PromQL で集計できる。マネージド |

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| Amazon Managed Service for Prometheus | 採用 | 運用が要らない。取り込み、保存、問い合わせの量で課金される |
| Prometheus(自前) | 外す | 自分で運用するものが増える。Fargate ではタスクが止まるとデータが消える |
| CloudWatch のカスタムメトリクス(EMF) | 比較対象 | 構成は最も簡単である。指標の数で課金される。費用を V7 で比べる |

#### 可視化

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| Amazon Managed Grafana | 採用 | 運用が要らない。X-Ray、AMP、CloudWatch のデータソースを持つ。利用者の数で課金され、ログインに IAM Identity Center か SAML が要る |
| Grafana(自前) | 外す | 自分で運用するものが増える。画面への入口(認証付きの ALB など)も自分で作る必要がある |
| CloudWatch ダッシュボード | 外す | Prometheus のデータを見られない |

### ログ

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| CloudWatch Logs | 採用 | ECS の標準のログの出力先である。`practice-terraform` の演習 25、26 と同じ仕組みを使える |
| Grafana Loki | 外す | 保存先と運用を自分で持つ |
| Amazon OpenSearch Service | 外す | 時間課金が大きく、個人の検証に向かない |

### 脅威検知

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| Amazon GuardDuty | 採用 | CloudTrail、VPC フローログ、DNS のログを、自分で集めなくても分析する。Fargate のランタイム監視は、エージェントがサイドカーとして自動で追加される |
| AWS Security Hub | 次の段階で足す | 検知はしない。GuardDuty などの検知結果を集めて評価する役割である |
| Amazon Inspector | 役割が違う | 脆弱性の検査である。コンテナイメージの検査で後から足す候補 |
| Amazon Detective | 後回し | 検知の後の調査に使う。検知の仕組みが先に要る |
| 自前のランタイム検知(ホストに入れる型) | 外す | Fargate では基盤のホストに触れないため、置けない |

GuardDuty のランタイム監視には条件がある。

- 対象は Linux の Fargate タスクで、プラットフォームのバージョンは 1.4.0 以降である。
- EKS on Fargate と ECS Managed Instances は対象外である。
- 無料試用は、リソースの種類ごとに 30 日である。ECS の最初のランタイムイベントが届いた時点から数える。

## Datadog を外した理由

機能は十分で、実務で使った経験もある。外したのは、この構成の基準に合わないためである。

- 基準 2:テレメトリをリージョンの外に送る。量に比例して、AWS 側のデータ転送料がかかる。
- 基準 4:ホストや取り込み量に応じた課金で、個人の検証には高い。
- 基準 1:専用の SDK を使うと、アプリが Datadog に依存する。

OpenTelemetry で計測しておけば、Datadog を使う現場でも Collector の設定だけで送り先を替えられる。
この構成で得た技能は、Datadog を使う案件でもそのまま使える。

## 作る前に決めておくこと

- ECS のタスクロールに、AMP への書き込み(`aps:RemoteWrite`)と、X-Ray への送信の権限を付ける。
  Collector の `sigv4auth` は起動時に認証情報を取りにいき、取れないと Collector が起動しない。
- AMG のログインに使う IAM Identity Center を用意する。
- タスクはプライベートサブネットに置き、外への通信は VPC エンドポイントだけにする。次の節に書いた。

### プライベートサブネットから送る経路

本番を想定し、タスクはパブリック IP を付けずにプライベートサブネットに置く。
外への通信は VPC エンドポイントだけで行い、NAT Gateway は置かない。
インターネットから届くのは ALB だけである。
判断は [ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) に記録した。

| 経路 | 判定 | 理由 |
| --- | --- | --- |
| インターフェース型の VPC エンドポイント | 採用 | インターネットを通らず、決めた AWS のサービスにしか出られない。データの単価は NAT Gateway の約 6 分の 1 |
| NAT Gateway | 外す | インターネットの任意の宛先へ出られ、侵入されたときに持ち出しを止める地点がない。固定費はほぼ同じで、データの単価が高い |
| パブリックサブネットとパブリック IP | 外す | ALB と WAF を通らずにアプリと Collector へ直接届く。守りがセキュリティグループ 1 枚になる。何がまずいかは ADR-0004 に書いた |

置く VPC エンドポイントは次のとおりである。

| 用途 | エンドポイント | 種類 |
| --- | --- | --- |
| トレース | X-Ray(`com.amazonaws.ap-northeast-1.xray`) | インターフェース型 |
| メトリクス | AMP(`com.amazonaws.ap-northeast-1.aps-workspaces`) | インターフェース型 |
| ログ | CloudWatch Logs(`com.amazonaws.ap-northeast-1.logs`) | インターフェース型 |
| コンテナイメージの取得 | ECR(`ecr.api`、`ecr.dkr`) | インターフェース型 |
| イメージの本体の取得 | S3 | ゲートウェイ型(無料) |
| DB のパスワードの取得 | Secrets Manager(`secretsmanager`) | インターフェース型 |
| 踏み台への接続(SSM) | SSM(`ssm`、`ssmmessages`、`ec2messages`) | インターフェース型 |

ECR、S3、CloudWatch Logs のエンドポイントは、デプロイのときだけでなく、タスクが起動するたびに使う。

| タスクが起動する場面 | 例 |
| --- | --- |
| デプロイ | 新しい版に入れ替える |
| スケールアウト | 負荷が増えてタスクを足す |
| 障害からの自動復旧 | ヘルスチェックに失敗したタスクを、ECS が新しいタスクに置き換える |
| AWS の基盤の保守 | AWS が Fargate の基盤を更新するため、タスクを入れ替える |

Fargate は起動のたびにイメージを取る。デプロイの後にエンドポイントを外すと、
その後の自動復旧とスケールで新しいタスクが起動できなくなるため、常に置く。
CloudWatch Logs に届かない場合も、ログの送り先がないためタスクは起動しない。

ADOT Collector のイメージは、パブリックな ECR(`public.ecr.aws`)にある。
NAT Gateway がないため、タスクからは直接取れない。
ECR のプルスルーキャッシュで、自分のアカウントのプライベートな ECR に取り込み、そこから取る。
取り込みは ECR のサービスが行うため、タスクにインターネットへの経路は要らない(構築のときに確かめる)。

RDS for PostgreSQL は同じ VPC のプライベートサブネットに置くので、DB 自体へのエンドポイントは要らない(ADR-0008)。
タスクからは、DB のセキュリティグループで 5432 だけを許可する。
RDS のログの CloudWatch Logs へのエクスポートも AWS のサービスの中で行われ、タスクの経路は使わない。
アプリは Secrets Manager に置いたパスワードで接続するので、Secrets Manager のエンドポイントを 1 種足す(2 AZ で月 $20.44、1 AZ で $10.22)。
シークレットの料金は月 $0.40 で、外す理由にならない。パスワードのローテーションは Secrets Manager のローテーション(Lambda)で行う。
マスターユーザーのパスワードは RDS が管理し、7 日ごとに自動で入れ替える。アプリは使わない。

2 つの AZ に置くと、インターフェース型 9 種で固定費は月約 $184.0 になる(2026-12-14 発行の価格表による)。
NAT Gateway を 2 つの AZ に置く場合は月約 $97.8 で、差は月約 $86.1 である。
データの単価の差から、月約 1.7 TB を超えるとエンドポイントのほうが安くなる。

### セキュリティグループの設定

タスクをパブリックサブネットに置くと、守りはセキュリティグループ 1 枚だけになる。
プライベートサブネットに置けば、セキュリティグループを誤っても、インターネットからは届かない。
置き場所とセキュリティグループの組み合わせで、インターネットから届くかが決まる。

![セキュリティグループの付け方と通信の許可。赤い枠が 1 つのセキュリティグループで、ALB、タスク、DB、VPC エンドポイント、踏み台、ローテーションの Lambda に付く](images/security-groups.png)

図の元は [security-groups.drawio](images/security-groups.drawio) である。
赤い枠が 1 つのセキュリティグループで、ENI に付く(タスク、RDS、VPC エンドポイント、踏み台、ローテーションの Lambda、ALB)。
インバウンドとアウトバウンドで向きを分けて許可する通信を決め、送信元・送信先は IP ではなく相手のセキュリティグループで指定する。
許可した通信の返りは、ステートフルなので逆向きのルールがなくても通る。

| 置き場所 | セキュリティグループ | インターネットから |
| --- | --- | --- |
| パブリックサブネット、パブリック IP あり | 正しい | 届かない。ただし守りはセキュリティグループ 1 枚だけ |
| パブリックサブネット、パブリック IP あり | 誤り | **届く** |
| プライベートサブネット、パブリック IP なし | 正しい | 届かない。経路とセキュリティグループの 2 つで止まる |
| プライベートサブネット、パブリック IP なし | 誤り | 届かない。インターネットからの経路がない。VPC の中からは届く |

#### 正しい設定

送り元は IP アドレスではなく、相手のセキュリティグループで指定する。
タスクが受けるのは ALB からのアプリのポートだけで、外へ出るのは VPC エンドポイントと S3 への HTTPS だけである。

```hcl
# ALB:インターネットから届くのはここだけ。HTTPS だけを受ける。
resource "aws_security_group" "alb" {
  name   = "orders-api-alb"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "alb_https" {
  security_group_id = aws_security_group.alb.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

resource "aws_vpc_security_group_egress_rule" "alb_to_task" {
  security_group_id            = aws_security_group.alb.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスク:ALB からのアプリのポートだけを受ける。送り元は IP ではなく ALB のセキュリティグループで指定する。
# Collector の 4317、4318 は同じタスクの中(localhost)でしか使わないので、開けない。
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "task_from_alb" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスクから外へは、VPC エンドポイントと S3(ゲートウェイ型)への HTTPS だけ。
resource "aws_vpc_security_group_egress_rule" "task_to_endpoints" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_egress_rule" "task_to_s3" {
  security_group_id = aws_security_group.task.id
  prefix_list_id    = var.s3_prefix_list_id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# タスクから DB へは、PostgreSQL の 5432 だけ。送り先は DB のセキュリティグループで指定する。
resource "aws_vpc_security_group_egress_rule" "task_to_db" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# DB:RDS for PostgreSQL。プライベートサブネットに置き、タスクからの 5432 だけを受ける。
resource "aws_security_group" "db" {
  name   = "orders-db"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_task" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# パスワードを入れ替える Secrets Manager のローテーションの Lambda からも 5432 を許可する。
resource "aws_security_group" "rotation" {
  name   = "orders-db-rotation"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_rotation" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_db" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_endpoints" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# DB の中身を調べる踏み台(SSM のポート転送)。インバウンドのルールは置かない。
resource "aws_security_group" "bastion" {
  name   = "orders-db-bastion"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_bastion" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_db" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_endpoints" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_db_instance" "orders" {
  identifier                      = "orders-db"
  engine                          = "postgres"
  instance_class                  = "db.t4g.micro"
  allocated_storage               = 20
  storage_type                    = "gp3"
  storage_encrypted               = true
  publicly_accessible             = false
  manage_master_user_password     = true # マスターのパスワードは RDS が Secrets Manager で管理し、7 日ごとにローテーションする
  db_subnet_group_name            = aws_db_subnet_group.private.name
  vpc_security_group_ids          = [aws_security_group.db.id]
  backup_retention_period         = 7
  skip_final_snapshot             = false
  multi_az                        = false # 本番は true。検証は費用を抑えて Single-AZ
}

# VPC エンドポイント:タスク、ローテーションの Lambda、踏み台からの HTTPS だけを受ける。
resource "aws_security_group" "endpoints" {
  name   = "orders-api-endpoints"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_task" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_rotation" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_bastion" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# ECS サービス:プライベートサブネットに置き、パブリック IP を付けない。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.private_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = false
  }
}
```

#### 誤った設定

どれも Terraform としては正しく、`terraform validate` も通る。書いた時点では誤りに気づけない。

```hcl
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

# 誤り 1:アプリのポートをインターネット全体に開けている。ALB と WAF を通らずに届く。
resource "aws_vpc_security_group_ingress_rule" "task_app_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 8080
  to_port           = 8080
}

# 誤り 2:全ポートを開けている。Collector の 4317、4318 にも誰でも送り込める。
resource "aws_vpc_security_group_ingress_rule" "task_all_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 3:外へはどこへでも出られる。侵入されたときに持ち出しを止められない。
resource "aws_vpc_security_group_egress_rule" "task_all_out" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 4:パブリックサブネットに置き、パブリック IP を付けている。上の誤りがそのままインターネットに公開される。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.public_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = true
  }
}
```

| 誤り | 何が起きるか |
| --- | --- |
| 1. アプリのポートを `0.0.0.0/0` に開ける | ALB と WAF を通らずにアプリへ届く。WAF の検査も ALB のログも通らない |
| 2. 全ポート(`ip_protocol = "-1"`)を `0.0.0.0/0` に開ける | Collector の 4317、4318 にも届き、誰でも偽のトレースやメトリクスを送り込める |
| 3. 外へ全部許可する | 侵入されたとき、インターネットの任意の宛先へ出られ、持ち出しを止められない |
| 4. パブリックサブネットに置き、`assign_public_ip = true` にする | 1〜3 の誤りが、そのままインターネットに公開される |
| 5. DB のセキュリティグループを `0.0.0.0/0` に開ける(または `publicly_accessible = true` にする) | VPC 内の任意のリソースから DB に届く。パブリックサブネットに置くとインターネットからも届く。DB の SG はタスクの SG からの 5432 だけを許可する |

- 例は Terraform 1.17.3、AWS provider 6.75.0 で `terraform validate` と `terraform fmt -check` が通ることを確かめた(2026-12-29)。実際の AWS には作っていない。
- `aws_security_group` で作ると、AWS が既定で付ける「外へ全部許可」のルールを Terraform が消す。外への通信は、必要なものを明示して足す。
- ルールは `aws_security_group` の中に書かず、`aws_vpc_security_group_ingress_rule` と `aws_vpc_security_group_egress_rule` で 1 つずつ書く。AWS provider の推奨の書き方である。

- GuardDuty のランタイム監視は、AWS の説明では、エージェントの自動管理を有効にすると、GuardDuty が専用の VPC エンドポイントを自動で作る。構築のときに確かめる。
- AMG から X-Ray、AMP、CloudWatch への問い合わせは、AWS のサービス同士の通信であり、VPC の経路は要らない。

### データベースに RDS を使う理由(Aurora DSQL にしない理由)

データベースは RDS for PostgreSQL にする(ADR-0008)。同じ PostgreSQL 互換の候補に Amazon Aurora DSQL がある。
DSQL はサーバーレスで、3 つの AZ にまたがる分散構成が標準で、マルチリージョンの active-active に対応する。
アイドル時は 0 にスケールし、DPU の料金もかからない。次の点で、この構成には合わない。

| 観点 | RDS for PostgreSQL(採用) | Aurora DSQL |
| --- | --- | --- |
| 接続の経路 | VPC のプライベートサブネットに置く。DB へのエンドポイントは要らない | PrivateLink のインターフェース型エンドポイントが 2 種要る(管理用 `dsql` と、クラスタごとの接続用 `dsql-xxxx`) |
| 認証 | パスワード(Secrets Manager)。取得は CloudTrail に残る | IAM のトークンのみ。パスワード認証はない。トークンは既定 15 分で切れ、接続は最長 1 時間。トークンの生成は手元の署名で、CloudTrail に残らない |
| アクセスの制御 | セキュリティグループとサブネットグループ | セキュリティグループを持たない。IAM とスキーマの GRANT で制御する |
| 可用性 | Multi-AZ を選ぶ(本番)。検証は Single-AZ | 3 AZ の分散構成が標準。Multi-AZ の選択肢はない |
| 費用(東京、2026-12-10 Price List) | VPC エンドポイント(Secrets Manager)1 種($20.44)＋ db.t4g.micro・20 GB($21.0)＝月約 $41.4 | VPC エンドポイント(PrivateLink のインターフェース型)2 種($40.88)＋ ストレージ 20 GB($8.0)＝月約 $48.9。DPU は無料枠(月 10 万 DPU)を超えると $0.00001/DPU |

- **この構成の題材にならない。** このリポジトリは、セキュリティグループ、サブネットグループ、接続プール、RDS の CloudWatch メトリクスという、本番で一般的な DB の運用を題材にする。DSQL はセキュリティグループを持たず、メトリクスも DPU 中心(ComputeDPU、ReadDPU、WriteDPU)で、その題材にならない。
- **DSQL の強みが生きない。** マルチリージョンの active-active や自動スケールは、単一リージョンの小さい API には要らない。
- **認証の考え方が逆になる。** RDS では Secrets Manager のパスワードにして取得を CloudTrail に残すと決めた。DSQL は IAM トークンのみで、トークンの生成は CloudTrail に残らず、接続ごとに 15 分のトークンを作る。
- **エンドポイントが増える。** DSQL は VPC エンドポイント(PrivateLink のインターフェース型)が 2 種要る。RDS は DB への VPC エンドポイントが要らない(Secrets Manager 用の 1 種だけ)。エンドポイント込みの費用は DSQL のほうが月約 $7.5 高い。
- **案件での需要と知見が少ない。** DSQL は新しいサービスで、RDS のほうが案件でも知見でも一般的である(基準 5)。

DSQL の本体の費用(DPU とストレージ)は、呼び出すのが Lambda でも ECS でも変わらない。安く抑えられるのは、アイドル時に 0 にスケールして DPU がかからず、無料枠(毎月、先頭の 10 万 DPU と 1 GB のストレージ)があるためである。
VPC の外にある Lambda からは、パブリックエンドポイント(`<cluster-id>.dsql.<リージョン>.on.aws`)へ TLS と IAM トークンで直接つなげるので、VPC エンドポイントは要らない。同じリージョンの AWS サービスとのデータ転送は無料である。
今回は ECS をプライベートサブネットに置き、NAT Gateway を持たない(ADR-0004)。そのため DSQL を使うなら、パブリックエンドポイントへ出る代わりに PrivateLink の VPC エンドポイント 2 種($40.88)が要る。NAT Gateway を 2 つの AZ に置けば月約 $97.8 とさらに高く、コンテナをインターネットに出さない条件にも反する。Lambda でも VPC の中に置けば同じ 2 種が要る。RDS は `publicly_accessible = false` なので、VPC の外の Lambda からはそもそも届かない。

NAT Gateway を他のリソースの都合で既に使っている場合は、固定費は済んでいるので DSQL をあいのりさせやすい。追加でかかるのは従量の分だけで、NAT のデータ処理料($0.062/GB)とインターネットへの転送料(東京は最初の 10 TB まで $0.114/GB、月 100 GB は無料)を合わせて約 $0.176/GB である。VPC エンドポイント 2 種($40.88 ＋ $0.01/GB)との分かれ目は月約 246 GB で、それ未満ならあいのりのほうが安い。Secrets Manager の VPC エンドポイント($20.44)も、NAT があればパブリックエンドポイント経由にできるので外せる。NAT がある前提で比べると、RDS は db.t4g.micro・20 GB の $21.0、DSQL はストレージ 20 GB の $8.0 と転送料なので、月約 74 GB までは DSQL のほうが安くなる。ただし、この構成で NAT Gateway を外したのは費用ではなく、インターネットの任意の宛先へ出られて持ち出しを止める地点がないためである(ADR-0004)。NAT が既にある環境では、その前提が崩れているので、エンドポイントだけで外へ出さない方針をそのまま当てはめられるかを見直す。

マルチリージョンの active-active や、負荷がほとんどないが自動スケールが要る処理を足すなら、DSQL を検討する。

### DB の中身を調べるときの接続

障害の調査やデータの確認で、DB クライアント(psql など)から DB の中身を見る必要がある。本番を想定する以上、この経路は用意しておく。
DB はプライベートサブネットにあり、インターネットから届かない(ADR-0004)。手元の PC からは直接つながらない。

経路を選ぶときに、次の 2 つは譲れない(「譲れない条件」に書いた)。

- **本番の DB の中身をログに残さない。** CloudWatch Logs、S3、セッションの記録など、どこにも残さない。見えた内容は手元の画面にだけ出す。
- **公開する面を増やさない。** インターネットから届くのは ALB だけのままにする(ADR-0004)。

| 方法 | 公開する面 | 追加で要るもの | 費用 | 判定 |
| --- | --- | --- | --- | --- |
| パブリックサブネットに踏み台 EC2 を置き、SSH する | 踏み台のパブリック IP。SG の誤り 1 つで露出する | EC2、鍵、OS のパッチ当て | EC2 の費用とパブリック IPv4(月 $3.65) | 使わない(ADR-0004 に反する) |
| プライベートサブネットに踏み台 EC2 を置き、SSM Session Manager のポート転送でつなぐ | 公開しない | EC2 と SSM のエンドポイント 3 種(`ssm`、`ssmmessages`、`ec2messages`) | 2 AZ で月約 $61.3(1 AZ で約 $30.7) | **採用** |
| ECS Exec で API のタスクに入り、コンテナの中から psql を使う | 公開しない | SSM のエンドポイント 3 種。コンテナに psql | 同上 | 本番のタスクにシェルで入れるのは事故につながりやすいので使わない |
| 一時的な ECS タスク(RunTask)で psql を実行し、結果を CloudWatch Logs で見る | 公開しない | なし(既存のエンドポイントを使う) | タスクの実行時間の分だけ | 使わない。Fargate の標準出力は CloudWatch Logs に書かれ、DB の中身がログに残る |
| Client VPN などで VPC に接続し、手元から直接つなぐ | VPC への経路 | VPN のエンドポイントと利用者ごとの設定 | 利用者と時間の課金。検証には高い | 開発者が多く、日常的に調べる |

このリポジトリでは、**プライベートサブネットに踏み台用の EC2(パブリック IP なし)を置き、SSM Session Manager のポート転送で、手元の psql から DB に接続する**(ADR-0009)。
DB の中身は手元の画面にだけ出し、CloudWatch Logs や S3 には書かない。DB のユーザーは読み取り専用にする。

- DB の中身がログに残らない。ポート転送はトンネルで、psql の入出力は手元のターミナルと DB の間だけで行われる。
- 公開する面が増えない(ADR-0004)。踏み台にパブリック IP は付けず、インバウンドのルールも置かない。
- だれがいつ接続したかは、SSM のセッション履歴と CloudTrail に残る。
- SSM のエンドポイント 3 種で 2 AZ 月約 $61.3 増える。固定費はインターフェース型 9 種 × 2 AZ で月約 $184.0 になる。
- SSM のセッションログ(CloudWatch Logs や S3)は、ポート転送のデータを記録しない設定にする。記録されるのがセッションの開始と終了だけかを V13 で確かめる。
- 手元のクエリの履歴(`~/.psql_history`)にクエリは残るが、結果は残らない。結果を Slack などに貼らないことを運用の決まりにする。
- 検証環境(本番以外)なら、一時的な ECS タスクの結果を CloudWatch Logs で見る方法も使える。本番の DB の中身には使わない。
- 検証 V13 で、ポート転送で手元の psql から DB に接続でき、DB の中身が CloudWatch Logs に記録されないことを確かめる。

## ECS の料金とサービスの分け方

ECS 自体に料金はなく、Fargate で動かすタスクの vCPU とメモリに課金される。
課金はタスク単位で、コンテナの数やサービスの数では変わらない。
東京リージョンの単価は次のとおりである(2026-12-10 公開の AWS Price List、Linux x86)。

| 項目 | 単価 |
| --- | --- |
| vCPU | $0.05056 / vCPU・時間 |
| メモリ | $0.00553 / GB・時間 |
| ARM(Graviton) | vCPU $0.04045、メモリ $0.00442(x86 より約 20% 安い) |
| 一時ストレージ | タスクごとに 20 GB まで無料。超えた分は $0.000133 / GB・時間 |
| Fargate Spot | 割引率は変動する。常時動かす API には向かない |

月額の目安である(730 時間)。

| タスクサイズ | 月額(x86) | 月額(ARM) |
| --- | --- | --- |
| 0.25 vCPU、0.5 GB | $11.25 | — |
| 0.5 vCPU、1 GB | $22.49 | $17.99 |
| 1 vCPU、2 GB | $44.98 | $35.98 |

- vCPU は 0.25、0.5、1、2 のように段階的にしか選べない。メモリにも範囲がある(0.25 vCPU なら 0.5〜2 GB、0.5 vCPU なら 1〜4 GB)。
- ADOT Collector や GuardDuty エージェントのサイドカーは、同じタスクの vCPU とメモリを分け合う。タスクのサイズに含めて見積もる。
- ALB は別料金である。東京で $0.0243 / 時間(月約 $17.74)に、LCU $0.008 / 時間が加わる。

API と Web のフロントエンドを 1 つのタスクに同居させるか、サービスを分けるかで、変わるのは次の点である。

| 観点 | 1 つのタスクに同居 | サービスを分ける |
| --- | --- | --- |
| スケール | タスクごとに増減するので、台数が同じになる | それぞれ別に増減できる |
| デプロイ | タスク定義が 1 つ。片方だけの更新でも両方のコンテナが入れ替わる | 別々にデプロイし、別々に戻せる |
| 通信 | `localhost` で済む | ALB のパス振り分けか、サービス間の通信になる |
| IAM | タスクロールが 1 つ。Web のコンテナも API と同じ権限を持つ | タスクロールを分けられる |
| セキュリティグループ | 1 つの ENI を共有する | タスクごとに分けられる |
| サイドカー | Collector は 1 つで済む | タスクごとに Collector が要る |
| サイズ | 合計に合わせて 1 段上の vCPU に切り上げる | それぞれに合ったサイズを選べる |
| 障害 | essential コンテナが 1 つ止まるとタスク全体が止まり、もう片方も巻き込まれる | 片方だけ止まる |

分けるのは、次のどれかに当てはまるときである。

- デプロイの頻度やタイミングが違う(フロントだけ直すことが多いなど)。
- 必要な台数やリソースが違う(API は CPU を使い、Web は軽いなど)。
- 与える権限や、通信を許す相手を分けたい。
- 片方の障害でもう片方を止めたくない。

同居させるのは、同じチームが同じタイミングでデプロイする、密に連携した画面付きの API など、小さくまとめたいときである。

このリポジトリでは、API と Web はサービスを分ける(ADR-0005)。デプロイとスケールが別になり、タスクロールも分けられる。
サービスをまたいだトレースの伝搬(`traceparent`)を、ALB をまたいで確かめられるのも理由である。
同居させると通信が `localhost` で完結し、伝搬を確かめられない。

費用の差は Collector の分である。1 つのタスク(1 vCPU、2 GB、Collector 込み)で月 $44.98 のところ、
2 つのサービス(API は 0.75 vCPU、1.5 GB、Web は 0.5 vCPU、1 GB、どちらも Collector 込み)で月 $56.23 になる。差は月約 $11 である。
ALB は 1 台で両方に振り分けられるので、ALB の固定費は増えない。

## フロントエンドの置き場所

Web のフロントエンドを ECS で動かすか、S3 と CloudFront で配るかは、次の 2 つで決まる。

1. ビルド後の静的ファイルだけで配れるか。サーバー側で描画する(SSR)、認証や秘密情報をサーバーに置く、API を中継する、といった処理が要るなら ECS になる。
2. 通信の経路や処理の場所を国内に限定する要件がないか。あるなら CloudFront は使えない。理由は次に書く。

| フロントの形 | 国内限定なし | 国内限定あり |
| --- | --- | --- |
| 静的(SPA、HTML、CSS、JavaScript) | S3 + CloudFront | ECS の nginx などで配り、ALB(東京)の配下に置く |
| SSR・動的 | ECS(Fargate)を ALB(東京)の配下に置く。前段に CloudFront を置くかは任意 | ECS(Fargate)を ALB(東京)の配下に置く。CloudFront は使わない |
| 利用者が海外中心 | CloudFront の効果が大きい | 要件と両立しない。要件を見直すか、ECS にする |

静的でも国内限定がある場合は、S3 を直接公開せず、ECS の nginx で配るのが素直である。
S3 のウェブサイトエンドポイントは HTTPS に対応していない。
既存の ALB にサービスを 1 つ足すだけで済む。
Lambda(Function URL や API Gateway)で配る案は採らない(ADR-0007)。計測と監視の対象を ECS のタスクに揃えるためである。
実行基盤が違うと、OpenTelemetry の入れ方も Collector の置き方も別に用意することになる。

### なぜ CloudFront では国内に限定できないか

- CloudFront はグローバルなサービスで、世界中のエッジロケーションでリクエストを受ける。利用者に最も近い(遅延の小さい)エッジに振り分けられる。エッジを日本国内に固定する設定はない。
- CloudFront の地理的制限(geo restriction)は、許可した国・拒否した国の利用者を判定する機能である。処理やキャッシュの場所を日本に固定するものではない。日本の利用者にだけ返す設定にしても、リクエストを受けたエッジが国内である保証にはならない。
- TLS の終端、キャッシュ、CloudFront Functions の実行はエッジで行われる。Lambda@Edge の関数は us-east-1 に置き、エッジで動かす。
- CloudFront で使う ACM の証明書は us-east-1 に置く必要がある。CloudFront に付ける WAF もグローバル側のリソースになる。
- CloudFront のパス振り分けで API を ALB に流すと、API の通信もエッジを通る。国内限定なら API も CloudFront を通さず、ALB に直接向ける。別のオリジンになるので CORS の設定が要る。

地理的制限が制御するのは「誰に返すか」だけで、「どこで処理するか」は制御しない。この違いを図にした。

![CloudFront の地理的制限は送信元の国で判定するだけで、リクエストを受理するエッジの場所を国内に固定できないことを示す図](images/cloudfront-geo-restriction.png)

図の元は [cloudfront-geo-restriction.drawio](images/cloudfront-geo-restriction.drawio) である。
日本の利用者でも国外のエッジがリクエストを受理することがあり、TLS の終端とキャッシュはそのエッジの場所で行われる。地理的制限を日本だけに許可しても、海外の利用者に 403 を返す判定が変わるだけで、処理の場所は固定されない。

国内限定がある場合は、CloudFront を通さず、東京リージョンの ALB と ECS で完結させる。
ALB は東京リージョンの AZ にしかなく、ACM の証明書も東京に置ける。
Route 53 はグローバルだが、DNS の応答だけで、データ本体は通らない。

### API を CloudFront に通さない場合のドメイン

フロントエンドも ECS にして同じ ALB の配下に置く場合は、同じホスト名にできる(ADR-0006)。ALB がパスで `/` を Web、`/api` を API に振り分ける。
以下は、フロントエンドを S3 + CloudFront で配り、国内限定のために API を CloudFront に通さない場合の話である。

フロントエンドを S3 + CloudFront で配り、国内限定のために API を CloudFront に通さないと、
フロントエンドと API でホスト名(ドメイン)が分かれる。具体的には次のようになる。

| 場所 | 入口 | ドメインの例 | 証明書 |
| --- | --- | --- | --- |
| フロントエンド | CloudFront | `www.example.com`(Route 53 で CloudFront に向ける) | ACM(us-east-1) |
| API | ALB(東京) | `api.example.com`(Route 53 で ALB に向ける) | ACM(東京リージョン) |

ブラウザで `https://www.example.com` を開き、`https://api.example.com/orders` を呼ぶと、
ブラウザはオリジン(スキーム、ホスト、ポートの組)が違うリクエストとして扱い、CORS の確認をする。

なぜドメインが変わるかは、次のとおりである。

- 同じオリジンにするには、フロントエンドと API を同じホスト名で配る。たとえば `www.example.com/` をフロントエンド、`www.example.com/api/` を API にする。
- 同じホスト名でパスによって行き先を分けるには、両方の前に立って振り分けるもの(CloudFront のパス振り分けか、ALB のパス振り分け)が要る。
- CloudFront を通さないと決めると、API に届く入口は ALB になる。ALB の DNS 名(`orders-api-1234567890.ap-northeast-1.elb.amazonaws.com`)か、そこに向けた独自ドメイン(`api.example.com`)になる。
- フロントエンドは CloudFront のドメイン(`d111111abcdef8.cloudfront.net`)か、そこに向けた独自ドメイン(`www.example.com`)になる。
- DNS(Route 53)はホスト名から行き先を引くだけで、パスで振り分けることはできない。1 つのホスト名を CloudFront と ALB の両方には向けられない。だから入口が 2 つになり、ホスト名も 2 つになる。
- `www.example.com` と `api.example.com` は同じドメインの下でも、ブラウザから見ると別のオリジンである。ポートが違うだけでも別のオリジンになる。

別のオリジンになるので、API 側とフロント側に CORS の設定が要る。

- API の応答に `Access-Control-Allow-Origin: https://www.example.com` を付ける。`*` ではなく、許可するオリジンだけを書く。
- プリフライト(OPTIONS)に応答し、許可するメソッドとヘッダー(`Authorization` など)を返す。
- クッキーで認証する場合は、`Access-Control-Allow-Credentials: true` と、ブラウザ側の `credentials` の指定、クッキーの `SameSite` の設定をそろえる。
- フロントエンドの CSP の `connect-src` に `https://api.example.com` を入れる。
- API のベース URL を、フロントエンドのビルドに渡す。

同じオリジンにしたい場合は、次のどちらかになる。

- フロントエンドも ECS の nginx にして ALB の配下に置く。同じホスト名で、ALB が `/` と `/api` を振り分ける。国内限定の要件と両立する。
- CloudFront の `/api/*` を ALB に流す。同じホスト名になるが、API の通信もエッジを通るため、国内限定の要件とは両立しない。

### ドメインを同じにするか、分けるか

ブラウザから見たオリジンは、スキーム、ホスト、ポートの組で決まる。
一般的な指針として、フロントエンドと API は**同じオリジン(同じホスト名でパス振り分け)を既定**にする。

| 観点 | 同じオリジン | 別のドメイン(サブドメインや別ドメイン) |
| --- | --- | --- |
| CORS | 要らない | 要る |
| クッキー | 第一者のクッキーのまま。`SameSite` の心配が少ない | サブドメインは同じサイトだが、別の登録ドメインはクロスサイトになる。`SameSite=None` とサードパーティクッキーの制限で認証が難しくなる |
| 証明書・WAF・ログ | 1 つで済む | ホストごとに分けられる(ALB を分ければ WAF も分かれる) |
| 設定の誤り | CORS の設定が不要で、ミスの余地が少ない | 許可するオリジンの設定を誤ると、情報を公開したり、呼べなくなったりする |
| 公開する相手 | 1 つのアプリ | API を複数のクライアント(モバイル、外部、別のフロント)に公開できる |

#### 分けると証明書・WAF・ログが 1 つで済まなくなる理由

同じホスト名で `/` と `/api` を配ると、外から見える入口が 1 つの ALB と 1 つのホスト名になる。分けると、次のように増える。

| 項目 | 同じホスト名 | サブドメインに分ける | 別の登録ドメインに分ける |
| --- | --- | --- | --- |
| 証明書 | ホスト名が 1 つなので、ACM の証明書は 1 枚 | `*.example.com` のワイルドカードか、両方の名前を入れた 1 枚(SAN)、またはホストごとに 1 枚。ALB を分けると、ALB ごとにリスナーと証明書を付ける | ドメインごとに 1 枚 |
| WAF | ALB に 1 つの Web ACL | 同じ ALB なら 1 つのままだが、ホストごとにルールを変えるならルールの条件にホストヘッダーを書く。別の ALB に向けると、ALB ごとに Web ACL を関連付ける。同じ Web ACL を共有するとルールは共通のままになる | 同じ |
| ログ | ALB のアクセスログは 1 つ | 同じ ALB なら 1 つのままだが、両方のホストの記録が混ざるので、分析では `host` の項目で絞る。別の ALB にすると、出力先・保存期間・分析のクエリが 2 つになる | 同じ |
| クッキー | 第一者のクッキーのまま | ホスト限定のクッキーは相手のホストに送られない。共有するなら `Domain=.example.com` を付ける | クロスサイト(サードパーティ)になる |

- 証明書: ACM の証明書は、証明するホスト名ごとに必要である。ワイルドカード(`*.example.com`)は 1 段のサブドメインにしか一致せず、apex(`example.com`)には一致しない。
- WAF: Web ACL はリソース(ALB など)に紐づく。1 つの ALB なら Web ACL も 1 つである。ホストごとに守りを変えたいなら、ALB を分けて Web ACL も分ける。
- ログ: ALB のアクセスログは ALB ごとに 1 つの出力先に書かれる。WAF のログも Web ACL ごとになる。分けると、保存先の設定と、障害の調査で見る場所が増える。
- クッキー: クッキーは設定したホストにしか送られない(ホスト限定)。同じオリジンなら第一者のままで、`fetch` に `credentials` を付けたり CORS で許可したりしなくてよい。API をサブドメインにすると、認証のクッキーを共有するには `Domain=.example.com` を付けることになり、すべてのサブドメインに送られ、サブドメインから親ドメインのクッキーも設定できる。共有しないなら、オリジンをまたいでクッキーを送るために `credentials: 'include'` と `Access-Control-Allow-Credentials` が要る。別の登録ドメインにすると、クッキーはサードパーティになり、`SameSite=None; Secure` が要るうえ、ブラウザのサードパーティクッキーの制限で送られなくなることがある。
- ただし、同じ ALB にサブドメインを載せるなら、ワイルドカード証明書 1 枚で済む。必ず増えるのは、ALB や Web ACL を分けたときである。

分けるのは、次のどれかに当てはまるときである。

- API をブラウザ以外(モバイルアプリ、外部のパートナー、複数のフロントエンド)に公開する。
- API の URL を、フロントエンドの変更やデプロイから独立させたい。
- 管理画面など、公開する相手や守りを分けたい(IP 制限、別の WAF、クライアント証明書)。
- チームやデプロイの単位が分かれ、別の ALB や別の WAF を持ちたい。
- クッキーを完全に分けたい。`Domain=.example.com` のクッキーは全サブドメインに送られ、サブドメインから親ドメインのクッキーも設定できる(クッキーの投げ込み)。分けるなら、`Domain` を付けないホスト限定のクッキーにするか、別の登録ドメインにする。

このリポジトリでは、同じオリジンにする(ADR-0006)。ブラウザが同じ ALB の `/` と `/api` を呼ぶ。
API を外部に公開する予定はない。

### サブドメインの採用基準

| 目的 | 例 | 使うか | 理由 |
| --- | --- | --- | --- |
| 同じアプリの画面と API | `www.example.com/` と `www.example.com/api` | 使わない(パスで分ける) | CORS が要らず、証明書も 1 つで済む |
| 外部公開の API | `api.example.com` | 使う | URL をフロントエンドから独立させ、複数のクライアントに公開できる |
| 管理画面 | `admin.example.com` | 使うことがある | 公開する相手と守りを分けられる(IP 制限、別の WAF、クライアント証明書、別の ALB) |
| 静的ファイル(画像など) | `static.example.com` | 使わない | 国内限定では CloudFront を使えない。同じホストか、ECS の Web から配る |
| 環境ごと | `stg.example.com` | 基本は別アカウント・別ドメイン | 検証環境を本番と同じドメインの下に置くと、クッキーや DNS の設定が混ざる |

- サブドメイン同士(`www` と `api`)は、同じ登録ドメインでも別のオリジンである。CORS が要る。
- 同じ ALB で複数のホスト名を扱える。リスナーのルールでホストヘッダーとパスを見て振り分け、証明書は SNI で複数持てる。ACM の証明書は無料で、ワイルドカード(`*.example.com`)を東京リージョンに置ける。
- WAF は ALB 単位で 1 つの Web ACL になる。ホストごとにルールを分けるには、ルールの条件にホストヘッダーを入れるか、ALB を分ける(月約 $17.74 増える)。
- サブドメインを分けても、インターネットから届く入口は ALB だけのままにする(ADR-0004)。
- apex(`example.com`)と `www` は別のオリジンである。Route 53 のエイリアスで apex も ALB に向けられるが、どちらかに寄せてリダイレクトし、混在させない。

### セキュリティ面の比較

| 観点 | S3 + CloudFront | ECS + ALB(東京) |
| --- | --- | --- |
| 公開する面 | CloudFront だけ。S3 は OAC で非公開にする | ALB が公開される。コンテナは ALB のセキュリティグループからのみ受ける |
| 計算資源の管理 | ない。パッチ当てが要らない | nginx やアプリのイメージ更新と脆弱性対応が要る |
| DDoS | Shield Standard と CloudFront のエッジで吸収する | ALB と Shield Standard。WAF は ALB に付ける |
| WAF | CloudFront に付けられる | ALB に付けられる |
| オリジンの秘匿 | S3 は非公開。ALB をオリジンにする場合は CloudFront VPC origins で非公開にできる | コンテナは非公開。ALB は公開 |
| 証明書 | ACM は us-east-1 | ACM は東京リージョン |
| 国内限定 | 不可 | 東京リージョン内で完結する |

### 費用の目安

- S3 + CloudFront: S3 の保存料と CloudFront の転送料。固定費はほぼない。
- ECS: タスクは月 $11.25 から(0.25 vCPU、0.5 GB、東京、Linux x86)。既存の ALB にサービスを足すなら、増えるのはタスクの費用だけになる。

### この構成での扱い

- 今回は国内限定の要件がある前提なので、Web も ECS のサービスとして東京リージョンの ALB の配下に置く(ADR-0006)。CloudFront は使わない。
- API と同じ ALB の同じホスト名で `/` と `/api` を振り分けるので、フロントエンドと API のドメインは同じになり、CORS は要らない。CloudFront を使うとドメインが分かれる理由は、上の節に書いた。
- サービスをまたいだトレースの伝搬(`traceparent`)は、Web のプロセスから API へヘッダーを渡す経路を ALB をまたいで作って確かめる(検証 V10)。

### 内部向けの ALB を使うか

今の構成では、内部向けの ALB(`scheme = internal`)は使わない。
ブラウザが同じ ALB の `/` と `/api` を呼ぶので、Web のタスクが API を呼ぶ経路は要らない。

内部向けの ALB が要るのは、タスクの中から別のサービスを HTTP で呼ぶときである。
例: サーバー側で描画する(SSR)Web が、サーバー側から API を呼ぶ。BFF が別のサービスを呼ぶ。
プライベートサブネットのタスクにはインターネットへの経路がない(ADR-0004)。
インターネット向けの ALB の名前はパブリック IP に解決されるため、タスクからは届かない。
タスクからタスクへ届く内部向けの経路が要る。

| 案 | 使うとき | 使わないとき | 費用 |
| --- | --- | --- | --- |
| 内部向けの ALB | パスやホストでの振り分け、TLS の終端、ヘルスチェックによる切り離しが要る。複数のサービスを 1 つの入口にまとめたい。公開する ALB と守りを分けたい(内部の API をインターネットから届かせない、セキュリティグループを Web からのみにする) | 1 対 1 の呼び出しで、L7 の機能が要らない | $0.0243/時間(月約 $17.74)+ LCU $0.008/時間 |
| ECS Service Connect(または [Cloud Map のサービス検出](glossary/cloud-map.md)) | 1 対 1 の呼び出しで、名前で相手を見つけられれば足りる | パスやホストでの振り分け、TLS の終端が要る | Service Connect は追加料金なし。Cloud Map を直接使う場合は $0.10/リソース・月と API 呼び出し $1.00/百万回 |

- 内部向けの ALB を置く場合は、プライベートサブネットに置き、セキュリティグループで呼ぶ側のタスク(Web)のセキュリティグループからのみ許可する。
- 内部向けの ALB は、インターネットからは届かない。名前はプライベート IP に解決される。
- 費用は 1 台増えるごとに月約 $17.74 かかる。L7 の機能が要らないなら、Service Connect で済ませる。

## 検証項目

結果の列は、検証のたびに埋める。

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| V1 | アプリを変えずに送り先を替えられる | Collector の設定だけを変え、トレースの送り先を X-Ray と、確認用のログ出力(`debug`)で切り替える。CloudWatch エージェントとも比べる | アプリのコードとイメージの差分がない | 未検証 |
| V2 | テレメトリがリージョンの外に出ない | Cost Explorer で、使用タイプ `DataTransfer-Out` の増え方を見る | 監視による増加がない | 未検証 |
| V3 | VPC エンドポイントだけで動く | NAT Gateway もパブリック IP もない状態で、タスクの起動(イメージの取得)、X-Ray、AMP、CloudWatch Logs への送信ができるかを見る。エンドポイントの費用を Cost Explorer で見る | 全部が届き、インターネットへは出られない。1 日の費用を表にできる | 未検証 |
| V4 | サンプリングで量を減らせる | サンプリング率を 100%、10%、1% に変え、X-Ray のトレースの件数と費用を比べる | 障害の調査に足りる率を決められる | 未検証 |
| V5 | 1 つの画面で調べられる | AMG で、エラー率の上昇(AMP)から X-Ray のトレース、CloudWatch Logs のログへたどる | 画面を移らずに原因の箇所まで行ける | 未検証 |
| V6 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| V7 | アプリのメトリクスの置き場所による費用の違い | AMP と EMF で、同じ指標を 1 日送る | 指標の数に対する費用を比べられる | 未検証 |
| V8 | GuardDuty のエージェントがタスクに与える影響 | ランタイム監視の有無で、タスクの起動時間とメモリを比べる | 影響を数値で示せる | 未検証 |
| V9 | 検証 1 回の費用 | `apply` から `destroy` までの費用を Cost Explorer で見る。AMG の利用者課金も含める | 1 回の費用を README に書ける | 未検証 |
| V10 | Web から API へトレースがつながる | Web の画面から API を呼び、X-Ray か AMG で 1 つのトレースとして見えるかを見る | 1 つのトレースに Web と API のスパンが並ぶ | 未検証 |
| V11 | DB の動きも 1 つの画面で追える | 注文を作成し、X-Ray で API のスパンの下に DB のスパンが入るか、AMG で RDS のメトリクスと CloudWatch Logs にエクスポートしたログが見えるかを見る | 1 つのトレースに DB のスパンが並び、RDS のメトリクスとログが AMG で見える | 未検証 |
| V12 | DB のパスワードをローテーションできる | Secrets Manager のローテーションを実行し、その前後でアプリが DB に接続できるか、古いパスワードで接続できなくなるかを見る | ローテーション後もアプリは接続でき、古いパスワードは使えない | 未検証 |
| V13 | DB の中身をログに残さずに調べられる | SSM Session Manager のポート転送で手元の psql から DB に接続する。その前後で CloudWatch Logs と S3 に DB の中身が出ていないかを見る。SSM のセッション記録に何が残るかも見る | 手元の画面で中身が見え、CloudWatch Logs と S3 に中身が残らない | 未検証 |

V3 は実務で効く。エンドポイントが 1 つ欠けると、そのサービスへの通信だけが黙って失敗する。
タスクが起動しない(ECR、S3 の欠け)、トレースだけ届かない(X-Ray の欠け)といった形で現れるため、1 つずつ確かめる。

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
- CloudWatch エージェントで AMP へ送れる範囲は、V1 で確かめる。
- AMG で X-Ray のトレースから CloudWatch Logs のログへ移れるかは、V5 で確かめる。
- Secrets Manager のエンドポイント経由でパスワードを取得できるか、ローテーションの Lambda をプライベートサブネットで動かせるか、ローテーション後もアプリが接続できるかは、V12 で確かめる。
- `database/sql` の計装(`otelsql`)で DB のスパンが取れるか、RDS のログを CloudWatch Logs にエクスポートできるか、RDS のメトリクスを AMG で見られるかは、V11 で確かめる。
- 踏み台の EC2 から SSM のエンドポイント経由で Session Manager につながり、ポート転送で手元の psql から DB に接続できるか、DB の中身が CloudWatch Logs や S3 に残らないかは、V13 で確かめる。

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
- [otelsql(database/sql の OpenTelemetry 計装)](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/database/sql/otelsql)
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
