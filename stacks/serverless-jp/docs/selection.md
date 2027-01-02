# 領域ごとの選定

## 実行基盤(Lambda)

ecs 構成では ECS Fargate を選んだ(ecs 構成の ADR-0007)。
serverless-jp 構成では serverless 構成と同じく Lambda を選ぶ(ADR-0001)。
Lambda の実行は東京リージョンで行われるので、国内限定は VPC がなくても守れる。

| 観点 | Lambda(採用) | ECS Fargate |
| --- | --- | --- |
| VPC | 要らない。VPC の外で動かせる | 要る。プライベートサブネットに置く |
| 費用 | リクエストと実行時間に比例。無料枠は月 100 万リクエストと 40 万 GB 秒 | タスクの時間に比例。最低でも月 $11.25 |
| 国内限定 | 満たす(東京リージョンで実行) | 満たす |
| 常駐のサイドカー | 置けない。ADOT の Lambda レイヤーを使う | 置ける |
| DB の接続 | 実行環境ごとにモジュールスコープのプール。1〜3 本 | タスクごとにプールを持てる |
| 脅威検知 | GuardDuty の Lambda Protection(ネットワーク活動) | GuardDuty のランタイム監視 |

- ecs 構成の ADR-0007 に書いた「理由にならないもの」(コールドスタート、15 分の制限、実行環境の再利用)は、ここでも理由にしない。
- 接続プールは実行環境ごとに 1〜3 本にする。同時実行が増えると接続も増えるので、DSQL の接続数の上限と合わせて同時実行数の上限を決める。

## フロントエンド(非公開 S3 を API Gateway + Lambda で配信)

ecs 構成が CloudFront を外したのは、エッジを日本国内に固定できないからである(ecs 構成の ADR-0006)。
最初の案(ADR-0002)は、その CloudFront を外したうえで S3 の東京リージョンの REST エンドポイントから直接配信するものだった。
しかし、バケットを公開すると次の問題がある。

- **費用が青天井になる。** ダウンロードを頻発されると、S3 のデータ転送料(東京で $0.114/GB)と GET のリクエスト料が、回数と量に比例して増える。上限を決める仕組みがない。
- **入口の制御が効かない。** WAF、レート制限、認証、帯域の上限を付けられない。
- **攻撃面が広い。** 公開するために Block Public Access を外す必要があり、バケットポリシーの誤りがそのまま公開になる。

そこで、S3 は非公開のまま置き、SPA の配信も API Gateway(REST API、東京)の静的配信ルートに通す(ADR-0006、ADR-0009)。
Lambda が S3 からオブジェクトを取得して返す。静的配信のルートは未認証で通すが、WAF のレートベースルール、API Gateway のスロットリング、Lambda の予約同時実行で回数を抑える。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| 非公開 S3 + API Gateway + Lambda(静的配信) | 採用 | 入口を 1 つに集約でき、WAF、スロットリング、予約同時実行で回数を抑えられる。フロントエンドと API が同一オリジンになり CORS が要らない。S3 は非公開のまま |
| S3(東京)の直接配信(ADR-0002) | 置き換え | 国内完結だが、公開バケットになり費用の上限がなく、WAF・レート制限・認証も付けられない(ADR-0006) |
| S3 + CloudFront(serverless 構成) | 外す | エッジを国内に固定できず、国内限定を満たさない(ecs 構成の ADR-0006) |
| SPA を Lambda のパッケージに同梱する | 予備 | S3 と GET が要らなくなるが、フロントエンドを更新するたびに Lambda をデプロイし直すことになる。静的ファイルは S3 に分ける |
| ECS + ALB(ecs 構成) | 外す | 国内限定は守れるが、タスクの常時費用とコンテナの管理が戻る |

- 独自ドメインは、API Gateway のリージョナルカスタムドメイン(ACM 東京)でフロントエンドと API の両方に使える。ADR-0002 で「持てない」としていた不利益は解消した。
- SPA の画面は URL のハッシュで切り替え、存在しないパスは 404 にする。理由は [ADR-0013](adr/0013-route-spa-by-hash.md) にある。
- Lambda の同期レスポンスは 6 MB までである(公式ドキュメント: "Invocation payload (request and response): 6 MB each for request and response (synchronous)")。それより大きい静的ファイルは置かない。
- 費用の上限と、データ転送量に完全な上限がないことは、[abuse-and-cost.md](abuse-and-cost.md) の「費用の上限」に書いた。

## 入口(API Gateway の REST API + リージョナル AWS WAF、Cognito)

CloudFront が要らないので、OAC と `AuthType: AWS_IAM` による Function URL の保護も使えない。
入口は API Gateway の REST API(東京、リージョナルエンドポイント)に集約し、静的配信と API のルートを分ける(ADR-0006、ADR-0009)。
REST API のステージにリージョナル AWS WAF の Web ACL を関連付け、WAF のルールをすべて通過したリクエストだけを API Gateway に通す。
認証は Cognito のユーザープールオーサライザー(`COGNITO_USER_POOLS`)で API のルートにだけ付ける。

当初は HTTP API を選んだ(ADR-0003)。しかし HTTP API には WAF を付けられず(公式ドキュメントの地域リソースの一覧に HTTP API がない)、スロットリングで返す `429` の課金有無も公式ドキュメントに明記がなく、費用の上限を固められない。WAF の IP 拒否リストとボット対策を要件にできることも含めて、REST API + リージョナル WAF に切り替える(ADR-0009)。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF | 採用 | 独自ドメインと ACM 東京、Cognito ユーザープールオーサライザー、静的配信と API のルート分け、ルート単位スロットリングを 1 か所に置ける。WAF のレートベース、マネージドルール、Bot Control、IP セットを付けられる |
| API Gateway の HTTP API(東京)(ADR-0003、ADR-0007) | 置き換え | 単価は安い($1.29/100 万リクエスト)が、WAF を付けられない。`429` の課金有無も不明で、費用の上限を固められない |
| Lambda の Function URL に一本化(案 A) | 外す | 費用は安いが、WAF が付けられず、認証・bot 対策・IP 拒否をアプリで持つことになる。予約同時実行の枯渇で可用性も守れない。詳細は [abuse-and-cost.md](abuse-and-cost.md) の「案 A を採らない理由」と [ADR-0011](adr/0011-reject-function-url-only-entry.md) |
| ALB(ecs 構成) | 外す | ALB は VPC に置くリソースなので、VPC なしという前提が消える |

- REST API の単価は東京で $4.25/100 万リクエスト(HTTP API の $1.29 の約 3.3 倍)。WAF の固定費は 2027-02-01 以降で 1 リソースあたり $0.01/時間(約 $7.30/月)である。
- WAF のルールは、Cognito のユーザープールオーサライザーやリソースポリシーより先に評価される(公式ドキュメント)。無効なトークンのリクエストも WAF を通過してから `401`/`403` になる。
- **Cognito のユーザープールにもリージョナル WAF を関連付けられる**(公式ドキュメントの地域リソースの一覧に "Amazon Cognito user pool" がある)。サインアップを開く場合はユーザープールに WAF のレートベースルールを関連付けられる(ADR-0008)。
- 認証は Cognito のユーザープールと `COGNITO_USER_POOLS` 型のオーサライザーを使う。

| 認証の案 | 判定 | 理由 |
| --- | --- | --- |
| Cognito のユーザープール + `COGNITO_USER_POOLS` オーサライザー | 採用 | 無料枠は月 10,000 アクティブユーザー(Essentials)。トークンの発行と検証を入口に寄せられ、アプリはクレームを受け取るだけ。プールの全アプリクライアントのトークンを受け付ける |
| REST API の JWT オーサライザー(OIDC) | 予備 | REST API でも使える(2027-01-01 確認)。複数の IdP を受け付けたい場合に使う。今回は Cognito だけなので、クライアント ID を列挙しなくてよい `COGNITO_USER_POOLS` を選ぶ |
| アプリ内の認証(自前の JWT とパスワード保存) | 外す | 部品は増えなく見えるが、パスワードの保存、リセット、鍵の管理を自分で持つ。Cognito の無料枠内なら費用の利点もない |
| ALB の OIDC(ecs 構成) | 外す | ALB は VPC に置くリソースなので使えない |

- ルートは、`GET /` と `GET /{proxy+}` を静的配信(オーサライザーなし)、`ANY /api/{proxy+}` を API(`COGNITO_USER_POOLS`)にする。REST API は具体的なリソースを優先するので、`/api/*` は `/api/{proxy+}` の API の Lambda に届き、それ以外のパスは `/{proxy+}` の静的配信に届く。
- オーサライザーのトークンソースは `Authorization` ヘッダーにする。スコープを指定しない場合は ID トークン、スコープを指定する場合はアクセストークンで検証される(公式ドキュメント)。クレームは `$context.authorizer.claims` で Lambda に渡る。
- ログイン画面は SPA に作り、東京のユーザープール API を SRP で直接呼ぶ。Cognito のホストされた画面は、独自ドメインが CloudFront を通り、プレフィックスドメインも国内で完結することを確認できないので使わない([ADR-0012](adr/0012-build-login-page-in-spa.md))。
- WAF を付ける決定とルールは [ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) と [ADR-0010](adr/0010-dynamic-ip-deny-list.md)、[abuse-and-cost.md](abuse-and-cost.md) の「費用の上限」にある。

## データベース(Aurora DSQL)

serverless 構成と同じく DSQL を使う(ADR-0001)。
DSQL のパブリックエンドポイントは東京リージョンにあるので、VPC の外の Lambda から接続しても国内限定は守れる。

| 観点 | Aurora DSQL(採用) | RDS for PostgreSQL | DynamoDB |
| --- | --- | --- | --- |
| VPC | 要らない。パブリックエンドポイント(東京) | 要る。プライベートサブネット | 要らない。リージョナルエンドポイント |
| 費用 | DPU $0.00001、ストレージ $0.40/GB・月。無料枠は月 10 万 DPU と 1 GB | db.t4g.micro で月 $18.25、ストレージ 20 GB で $2.76 | オンデマンドで読み $0.1425/100 万 RRU、書き $0.715/100 万 WRU、ストレージ $0.285/GB・月(25 GB まで無料)。固定費なし |
| 認証 | IAM のトークンのみ。トークンは既定 15 分、接続は最長 1 時間 | パスワード。Secrets Manager での管理とローテーションが要る(ecs 構成では RDS に任せ、Lambda は使わない) | IAM |
| アクセスの制御 | セキュリティグループを持たない。IAM とスキーマの GRANT | セキュリティグループとサブネットグループ | IAM とリソースポリシー |
| 題材 | SQL(PostgreSQL 互換)。このリポジトリ群の題材に合う | SQL(PostgreSQL) | NoSQL。JOIN やトランザクションの書き方を SQL から移す必要がある |
| 可用性 | 3 つの AZ に分散する構成が標準 | Multi-AZ を選ぶ | リージョン内で複数の AZ に分散 |

- 費用だけなら DynamoDB が最も安い。このリポジトリ群は SQL の DB を題材にしているので、SQL のまま使えて固定費のない DSQL を採る(ADR-0001)。
- DSQL のパブリックエンドポイントは既定で公開されている(公式ドキュメントの [domestic-only.md](domestic-only.md) の「国内限定の根拠」)。東京のクラスタエンドポイントと IAM のトークン、TLS で使う。エンドポイント自体を非公開にするなら PrivateLink のインターフェースエンドポイントが 2 種要るが、VPC と費用が戻るので採らない。

- 接続プールの持ち方(モジュールスコープ、最大接続数 1〜3、最大寿命 55 分、公式の Go 向けコネクタ)と、DB の中身を調べるときの手順は、[ADR-0001](adr/0001-use-lambda-and-dsql.md) の「結果」にある。
- API の Lambda は専用の DB ロール `orders_api` で接続し、実行ロールには `dsql:DbConnect` だけを付ける。接続は TLS が必須(`sslmode=require` 以上)。
- 20 GB のストレージで、DPU が無料枠(月 10 万 DPU)に収まるなら月 $7.60(19 GB × $0.40)である。通常時(API 20 万リクエスト、1 リクエスト 1 DPU と仮定)は 10 万 DPU を超えるので、+$1.00 で月 $8.60 になる。

## 計測と収集(OpenTelemetry、ADOT の Lambda レイヤー)

serverless 構成と同じである(ADR-0004)。
アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る。
レイヤーが呼び出しごとに動いて X-Ray、AMP、CloudWatch Logs へ振り分けること、Collector の設定の渡し方は、[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) の「決定」にある。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT の Lambda レイヤー | 採用 | AWS が配布する。X-Ray、AMP、CloudWatch への送信を含む |
| X-Ray SDK や CloudWatch エージェント | 外す | アプリが送り先に依存する(基準 1) |
| Collector を別の Lambda で動かす | 外す | 呼び出しごとのレイヤーで足りる。部品が増える |

## 保存先と画面

ecs 構成と同じく、X-Ray、AMP、CloudWatch、AMG を使う。
いずれも東京リージョンのサービスなので、テレメトリをリージョンの外に出さない条件は守れる。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| AWS X-Ray | 採用 | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| Amazon Managed Service for Prometheus | 採用 | PromQL で集計できる |
| Amazon Managed Grafana | 採用 | X-Ray、AMP、CloudWatch を 1 つの画面で見られる。Editor 1 人で月 $9 |
| CloudWatch ダッシュボードだけにする | 外す | 構成は最も簡単で、カスタムダッシュボードは 3 つまで無料。月 $9 を消せるが、AMP と X-Ray を 1 つの画面で見られなくなり、ecs 構成と見え方が変わる。費用を最優先するなら切り替え候補 |

- AMG を外した場合の費用は、[comparison.md](comparison.md) の「費用の目安」の合計(月 $33〜37 程度。WAF は 2027-02-01 以降の料金)から $9 を引いた月 $24〜28 程度になる。X-Ray と AMP の保存は残る。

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

- Lambda Protection の料金と無料試用は、[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) の「結果」にある。
- 検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。
