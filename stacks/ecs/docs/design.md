# 監視と脅威検知の構成をどう選ぶか

ECS Fargate で動く API を対象に、監視(トレース、メトリクス、ログ)と
脅威検知の構成を決める。
採用したものだけでなく、判断の基準と、外した候補とその理由を残す。
結論は仮説であり、「検証項目」の結果で確定させる。
通信の経路とセキュリティグループは [network.md](network.md)、DB の選定と調べる接続は [database.md](database.md)、フロントエンドの置き場所は [frontend.md](frontend.md) に書いた。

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
| 実行環境を使い回さない | 誤りである。Lambda の実行環境は再利用されうるが、保証されない。同時実行ごとに別の環境になり、応答を返すと凍結される。「接続プールを前提にしにくい」が正確で、RDS Proxy などで緩和できる。ECS は接続を使い回せるので、DB を持つecs 構成では実際に効く |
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

機能は十分で、実務で使った経験もある。外したのは、ecs 構成の基準に合わないためである。

- 基準 2:テレメトリをリージョンの外に送る。量に比例して、AWS 側のデータ転送料がかかる。
- 基準 4:ホストや取り込み量に応じた課金で、個人の検証には高い。
- 基準 1:専用の SDK を使うと、アプリが Datadog に依存する。

OpenTelemetry で計測しておけば、Datadog を使う現場でも Collector の設定だけで送り先を替えられる。
ecs 構成で得た技能は、Datadog を使う案件でもそのまま使える。

## 作る前に決めておくこと

- ECS のタスクロールに、AMP への書き込み(`aps:RemoteWrite`)と、X-Ray への送信の権限を付ける。
  Collector の `sigv4auth` は起動時に認証情報を取りにいき、取れないと Collector が起動しない。
- AMG のログインに使う IAM Identity Center を用意する。
- タスクはプライベートサブネットに置き、外への通信は VPC エンドポイントだけにする。経路は [network.md](network.md) に書いた。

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