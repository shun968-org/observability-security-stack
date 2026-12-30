# 国内限定を VPC なしで守る構成(S3 直接配信、Lambda、API Gateway、Aurora DSQL)

国内限定を守りつつ、VPC も常時費用も置かない構成を決める。
メインの構成(observability-security-stack)は国内限定のために VPC と 9 種の VPC エンドポイント(月 $184.0)を置き、
observability-security-stack-serverless は費用を 0 に近づけるために国内限定を外して CloudFront を使った。
この構成は、CloudFront を外して東京リージョンのエンドポイントだけで配信・処理することで、両方を同時に狙う。

## 前提

2 つの既存の構成との違いは次のとおりである。

| 条件 | メインの構成 | serverless の構成 | この構成 |
| --- | --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある | **ない。** CloudFront を使う | **ある。** CloudFront を使わない |
| 実行環境の置き場所 | VPC のプライベートサブネット | VPC の外 | VPC の外 |
| VPC | あり(エンドポイント 9 種、月 $184.0) | なし | なし |
| 実行基盤 | ECS Fargate(月 $11.25/タスク〜) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の HTTP API(東京) |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | **S3 の東京エンドポイント直接** |
| DB | RDS for PostgreSQL | Aurora DSQL | Aurora DSQL |
| 証明書 | ACM 東京 | ACM us-east-1(CloudFront 用) | ACM 東京。us-east-1 には何も置かない |
| DB の中身をログに残さない | 守る | 守る | 守る |
| テレメトリをリージョンの外に出さない | 守る | 守る | 守る |
| 費用の目標 | 固定費を受け入れる | 使わないときは 0 に近づける | 使わないときは 0 に近づける |

- 対象は、Lambda で動く Go の API と、S3 に置く静的の SPA である。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

メインの構成と同じ 6 つを使う(observability-security-stack の docs/architecture-decision.md の「判断の基準」)。
この構成では、基準 4(検証の費用を抑え、`destroy` で消せる)と国内限定の要件を同時に満たすことを目指す。

### 譲れない条件

メインの構成の 4 つのうち、次の 3 つはこの構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 通信の経路と処理の場所を国内に限定する | この構成の存在理由である。国内限定のために払していた固定費を、VPC なしで守る |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 東京リージョンのマネージドサービスだけを使えば守れる |

実行環境を VPC の中に置く条件は、この構成では条件にしない。
国内限定の本体は「経路と処理の場所」であり、VPC はその手段の 1 つでしかない(ADR-0001)。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| フロントエンドの配信 | Amazon S3(東京)の直接配信 | 東京リージョンで完結。計算資源を持たず、固定費がほぼない。[ADR-0002](adr/0002-serve-frontend-from-s3-without-cloudfront.md) |
| API の入口 | Amazon API Gateway(HTTP API、東京)+ Cognito | 独自ドメインと ACM 東京が使える。認証と CORS を入口に集約できる。[ADR-0003](adr/0003-use-api-gateway-as-api-entry.md) |
| API | AWS Lambda | VPC が要らない。使った分だけ。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| データベース | Amazon Aurora DSQL(パブリックエンドポイント、東京) | 時間課金がない。IAM のトークンだけで認証し、Secrets Manager が要らない。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| 計測(アプリ側) | OpenTelemetry SDK | 送り先に依存しない標準(基準 1) |
| 収集と振り分け | ADOT の Lambda レイヤー | Lambda にはサイドカーを置けない。[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) |
| トレース | AWS X-Ray | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| アプリのメトリクス | Amazon Managed Service for Prometheus(AMP) | PromQL で集計できる。最初の 40M サンプルと 10 GB の保存が無料 |
| AWS のサービスのメトリクスとログ | CloudWatch | 最初からここに出る(基準 3) |
| 可視化 | Amazon Managed Grafana(AMG) | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| アラート | CloudWatch アラーム、SNS、Amazon Q Developer、Slack | メインの構成と同じ仕組みを使い回す |
| 脅威検知 | Amazon GuardDuty(Lambda Protection) | Lambda のネットワーク活動を分析する |

## 構成

![S3 東京の直接配信、API Gateway の HTTP API、Lambda、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内完結のサーバーレス構成](images/observability-security-stack-serverless-jp.png)

図の元は [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) である。

VPC を置かない。CloudFront も置かない。
利用者は、フロントエンドを S3 の東京リージョンのエンドポイントから直接取得し、
API を同じく東京の API Gateway(HTTP API)に向ける。
Lambda は API Gateway の統合の後ろで動き、DSQL の東京のパブリックエンドポイントへ TLS と IAM のトークンで接続する。
TLS の終端は S3 と API Gateway のどちらも東京リージョンで行われ、経路と処理の場所は国内で完結する。
VPC エンドポイントも NAT Gateway もセキュリティグループも、us-east-1 の証明書も要らない。

フロントエンドと API は別のオリジンになるので、ブラウザからの API 呼び出しには CORS が要る(ADR-0002、ADR-0003)。

### 集める、保存する、見る

| データ | 集める経路 | 保存先 | 見る場所 |
| --- | --- | --- | --- |
| トレース | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| アプリのメトリクス | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AMP | Grafana |
| DB のスパン | アプリの OpenTelemetry SDK(`pgx` の計装)から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| ログ | アプリが標準出力に書き、Lambda が送る | CloudWatch Logs | Grafana |
| AWS のサービスのメトリクス(Lambda、API Gateway、S3、DSQL) | AWS が自動で出す | CloudWatch | Grafana |

- トレースとメトリクスは、同じレイヤーが保存先ごとに振り分ける。送り先は Collector の設定で替えられる。
- ログは OpenTelemetry を通さない。ログに書いたトレース ID でトレースと結び付ける。
- 保存先(X-Ray、AMP、CloudWatch、AMG)はすべて東京リージョンのサービスで、テレメトリはリージョンの外に出ない。

## 領域ごとの選定

### 実行基盤(Lambda)

メインの構成では ECS Fargate を選んだ(observability-security-stack の ADR-0007)。
この構成では serverless の構成と同じく Lambda を選ぶ(ADR-0001)。
Lambda の実行は東京リージョンで行われるので、国内限定は VPC がなくても守れる。

| 観点 | Lambda(採用) | ECS Fargate |
| --- | --- | --- |
| VPC | 要らない。VPC の外で動かせる | 要る。プライベートサブネットに置く |
| 費用 | リクエストと実行時間に比例。無料枠は月 100 万リクエストと 40 万 GB 秒 | タスクの時間に比例。最低でも月 $11.25 |
| 国内限定 | 満たす(東京リージョンで実行) | 満たす |
| 常駐のサイドカー | 置けない。ADOT の Lambda レイヤーを使う | 置ける |
| DB の接続 | 実行環境ごとにモジュールスコープのプール。1〜3 本 | タスクごとにプールを持てる |
| 脅威検知 | GuardDuty の Lambda Protection(ネットワーク活動) | GuardDuty のランタイム監視 |

- メインの構成の ADR-0007 に書いた「理由にならないもの」(コールドスタート、15 分の制限、実行環境の再利用)は、ここでも理由にしない。
- 接続プールは実行環境ごとに 1〜3 本にする。同時実行が増えると接続も増えるので、DSQL の接続数の上限と合わせて同時実行数の上限を決める。

### フロントエンド(S3 直接配信)

メインの構成が CloudFront を外したのは、エッジを日本国内に固定できないからである(observability-security-stack の ADR-0006)。
外されたのは CloudFront であって、S3 の静的配信ではない。
S3 の東京リージョンの REST エンドポイントは TLS の終端も東京で行うので、CloudFront なしで国内限定を守れる(ADR-0002)。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| S3(東京)の直接配信 | 採用 | 国内完結。計算資源が要らない。固定費がほぼない |
| S3 + CloudFront(serverless の構成) | 外す | エッジを国内に固定できず、国内限定を満たさない(ADR-0006) |
| ECS + ALB(メインの構成) | 外す | 国内限定は守れるが、タスクの常時費用とコンテナの管理が戻る |
| フロントエンドを Lambda で動かす | 外す | SSR なら候補。静的 SPA に計算資源は要らない |

- バケットポリシーで静的ファイルの GET だけをパブリックに許可する。OAC は CloudFront の機能なので使えない。
- S3 の REST エンドポイントは独自ドメインの HTTPS を持てない。ホスト名は `<バケット>.s3.ap-northeast-1.amazonaws.com` になる。
- REST エンドポイントにインデックスドキュメントの設定がない。SPA のパスルーティングは、ビルド時に各パスへファイルを置くか、ハッシュルーティングで済ませる。
- CORS が要る。API 側(API Gateway)で許可するオリジンを S3 のエンドポイントに制限する。

### 入口(API Gateway の HTTP API、Cognito)

CloudFront が要らないので、OAC と `AuthType: AWS_IAM` による Function URL の保護も使えない。
入口は API Gateway の HTTP API に集約し、認証は Cognito のユーザープールと JWT オーサライザーで行う(ADR-0003)。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| API Gateway の HTTP API(東京) | 採用 | 独自ドメインと ACM 東京、JWT オーサライザー、CORS の宣言、スロットリングを 1 か所に置ける |
| Function URL を直接公開 | 外す | 費用は $0 だが、独自ドメインを持てず、WAF も付けられず、認証もアプリ自前になる |
| API Gateway の REST API | 予備 | WAF を付けられることは確実だが、HTTP API より単価が高い。R8 の結果で決める |
| ALB(メインの構成) | 外す | ALB は VPC に置くリソースなので、VPC なしという前提が消える |

- Function URL は `AuthType` を `AWS_IAM` にして直接の呼び出しを拒否するか、無効にする。
- WAF が HTTP API に付けられるかは未確認である(検証 R8)。付けられるなら WebACL をこの API Gateway に付ける。
- 独自ドメインを使う場合、ACM の証明書は東京リージョンに置く。CloudFront がないので us-east-1 には何も置かない。
- CloudFront の DDoS の吸収はない。Shield Standard、API Gateway のスロットリング、GuardDuty で受ける。

### データベース(Aurora DSQL)

serverless の構成と同じく DSQL を使う(ADR-0001)。
DSQL のパブリックエンドポイントは東京リージョンにあるので、VPC の外の Lambda から接続しても国内限定は守れる。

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

serverless の構成と同じである(ADR-0004)。
アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る。
レイヤーは呼び出しごとに Collector を動かし、`awsxray`、`prometheusremotewrite`(SigV4 の署名付き)、CloudWatch Logs へ振り分ける。
アプリは送り先を知らないままで、Collector の設定で送り先を替えられる(基準 1)。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT の Lambda レイヤー | 採用 | AWS が配布する。X-Ray、AMP、CloudWatch への送信を含む |
| X-Ray SDK や CloudWatch エージェント | 外す | アプリが送り先に依存する(基準 1) |
| Collector を別の Lambda で動かす | 外す | 呼び出しごとのレイヤーで足りる。部品が増える |

### 保存先と画面

メインの構成と同じく、X-Ray、AMP、CloudWatch、AMG を使う。
いずれも東京リージョンのサービスなので、テレメトリをリージョンの外に出さない条件は守れる。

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

## 既存の 2 つの構成との比較

| 観点 | メインの構成 | serverless の構成 | この構成 |
| --- | --- | --- | --- |
| VPC | プライベートサブネットと VPC エンドポイント(9 種、月 $184.0) | なし | なし |
| 実行基盤 | ECS Fargate(最低月 $11.25/タスク) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の HTTP API |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | S3 東京直接 |
| DB | RDS for PostgreSQL(月 $21.0〜) | Aurora DSQL | Aurora DSQL(20 GB で月 $7.60〜) |
| DB の認証 | Secrets Manager のパスワード | IAM のトークン | IAM のトークン |
| フロントエンドと API のオリジン | 同じ(ALB) | 同じ(CloudFront) | 別(CORS が要る) |
| サイドカー | ADOT Collector と GuardDuty のエージェント | なし(レイヤーと Lambda Protection) | なし(レイヤーと Lambda Protection) |
| 常時かかる費用 | 月 $240 を超える | 月 $25〜30 程度 | 月 $20〜30 程度(下の表) |
| 国内限定 | 満たす | 満たさない | 満たす |
| 独自ドメインの HTTPS | 持てる(ACM 東京) | 持てる(ACM us-east-1) | API は持てる(ACM 東京)。フロントエンドは S3 のホスト名になる |

### 費用の目安(東京、2026-12 の Price List と料金ページ)

検証の規模(月 100 万リクエスト、Lambda は 256 MB・100 ms、DB 20 GB、ログ 1 GB/月)を想定する。

| 項目 | 単価 | 月額の目安 |
| --- | --- | --- |
| Lambda | $0.0000002/リクエスト、$0.0000166667/GB 秒 | 無料枠(月 100 万リクエスト、40 万 GB 秒)内で $0 |
| API Gateway(HTTP API) | $1.29/100 万リクエスト | $1.29 |
| Cognito | 5 万アクティブユーザーまで無料 | $0 |
| Aurora DSQL | DPU $0.00001、ストレージ $0.40/GB・月 | 20 GB で $7.60(DPU は無料枠の 10 万以内) |
| S3 | ストレージ $0.025/GB・月、GET $0.00045/1000、転送 $0.114/GB | 約 $0.60(1 GB、GET 100 万回) |
| WAF | $5/WebACL、$1/ルール、$0.60/100 万リクエスト | $0〜7(付けられれば。R8 で確かめる) |
| X-Ray | $5/100 万トレースの保存(10 万トレースまで無料) | $0 |
| AMP | 最初の 40M サンプルと 10 GB の保存が無料 | $0 |
| AMG | Editor $9/月、Viewer $5/月 | $9 |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月 | 約 $0.80 |
| CloudWatch アラーム | $0.10/アラーム・月 | 約 $0.30(3 本) |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル |
| 合計 | | 月 $20〜30 程度 |

固定費の大半は AMG と DSQL のストレージである。
serverless の構成との差は、CloudFront(Free プランで $0)が API Gateway($1.29)と S3 の直接配信(約 $0.60)に替わることで、ほぼ相殺される。
WAF を付けられれば $5〜7 増える。

## 検証項目

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| R1 | 経路と処理の場所が国内に固定される | S3、API Gateway、DSQL のエンドポイントの名前解決と、AWS のドキュメント上の所在を確認する | 3 つのエンドポイントとも東京リージョンに解決され、文書でも東京と確認できる | 未検証 |
| R2 | CORS で S3 のオリジンから API を呼べる | S3 に置いた SPA から API Gateway へ `fetch` する | 呼び出しが通り、許可オリジンが S3 のエンドポイントだけに制限されている | 未検証 |
| R3 | Lambda から DSQL に接続できる | VPC の外の Lambda から、公式の Go コネクタでプールを作り、注文を保存する | 接続でき、トークンの期限(15 分)と接続の上限(1 時間)を超えてもつながる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | ADOT の Lambda レイヤーで、X-Ray、AMP、CloudWatch Logs に送る | 3 つとも届き、アプリは送り先を知らない | 未検証 |
| R5 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| R6 | 使わない月の費用が 0 に近い | 何も呼ばない月の Cost Explorer を見る | 固定費が AMG とストレージだけになる | 未検証 |
| R7 | DB の中身がログに残らない | 注文を保存し、CloudWatch Logs に SQL や結果が出ていないかを見る | 中身が CloudWatch Logs に残らない | 未検証 |
| R8 | WAF が API Gateway の HTTP API に付けられる | WebACL を HTTP API に関連付ける | 付けられれば関連付けられ、ブロックの動作を確かめられる。付けられなければ REST API に替えるか、WAF なしで受けるかを決める | 未検証 |
| R9 | 未認証のリクエストが拒否される | トークンなしで API を呼ぶ | 401 になり、有効な JWT では通る | 未検証 |
| R10 | SPA のパスルーティングが動く | ビルドで各パスにファイルを置く(またはハッシュルーティング)。ブラウザで各パスを開く | どのパスでも画面が壊れずに開く | 未検証 |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 に SPA を置き、直接配信する。パスごとのファイル(またはハッシュルーティング)を確認する | R1、R10 |
| 3 | API Gateway の HTTP API と Cognito を作り、CORS と JWT オーサライザーを付ける | R2、R9 |
| 4 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 5 | AMP と AMG を作り、メトリクスと画面を足す | R4、R6 |
| 6 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 7 | WAF が HTTP API に付けられるかを確かめ、付けられなければ対応を決める | R8 |
| 8 | 何も呼ばない月の費用を測る | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。
- WAF を API Gateway の HTTP API に関連付けられるかは、この文書の時点で確認できていない(R8)。付けられない場合は REST API への置き換えか、WAF なしで受けるかを決める。
- S3 の REST エンドポイントで SPA を配信するときのパスルーティングの作り方(ビルド時に各パスへ `index.html` を置くか、ハッシュルーティングにするか)は R10 で確かめる。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- Cognito のユーザープールの認証フロー(ホストされた UI かカスタムの画面か)は、構築の 3 段階目で決める。

## 参考

- observability-security-stack(メインの構成のリポジトリ。docs/architecture-decision.md がある)
- observability-security-stack-serverless(国内限定の条件を外したサーバーレス構成のリポジトリ)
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
- [HTTP API の JWT オーサライザー](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-jwt-authorizer.html)
- [Amazon Cognito の料金](https://aws.amazon.com/cognito/pricing/)
- [AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- [ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
- [ADOT Lambda の Go 向けの手順](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)
- [aws-otel-lambda の README](https://github.com/aws-observability/aws-otel-lambda/blob/main/README.md)
- [GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
- [Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)
- [Amazon Managed Grafana](https://aws.amazon.com/grafana/)
