# 国内限定を VPC なしで守る構成(API Gateway REST API + リージョナル AWS WAF、Lambda、非公開 S3、Aurora DSQL)

国内限定を守りつつ、VPC も常時費用も置かない構成を決める。
メインの構成(observability-security-stack)は国内限定のために VPC と 9 種の VPC エンドポイント(月 $184.0)を置き、
observability-security-stack-serverless は費用を 0 に近づけるために国内限定を外して CloudFront を使った。
この構成は、CloudFront を外して東京リージョンのエンドポイントだけで配信・処理することで、両方を同時に狙う。

フロントエンドの S3 は非公開にし、SPA も API も API Gateway(REST API、東京、リージョナルエンドポイント)の 1 つの入口から配信する。
入口にはリージョナル AWS WAF(Web ACL)を関連付け、レートベースルール、マネージドルール、Bot Control、IP セットで悪用を抑える(ADR-0009、ADR-0010)。
あわせて、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム、AWS Budgets で費用の上限を作る(ADR-0006、ADR-0008)。

## 前提

2 つの既存の構成との違いは次のとおりである。

| 条件 | ecs | serverless | serverless-jp |
| --- | --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある | **ない。** CloudFront を使う | **ある。** CloudFront を使わない |
| 実行環境の置き場所 | VPC のプライベートサブネット | VPC の外 | VPC の外 |
| VPC | あり(エンドポイント 9 種、月 $184.0) | なし | なし |
| 実行基盤 | ECS Fargate(月 $11.25/タスク〜) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の REST API(東京、リージョナルエンドポイント。SPA と API の共通の入口)+ リージョナル AWS WAF |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | **非公開の S3 を API Gateway + Lambda で配信** |
| WAF | ALB に関連付け | CloudFront に関連付け(マネージドルール、レートベース、IP reputation、Bot Control) | **API Gateway の REST API に関連付け(マネージドルール、レートベース、IP reputation、Anonymous IP、Bot Control common、IP セット、動的 IP 拒否)** |
| 費用の上限 | 固定費として把握できる | CloudFront の Free プランと従量 | WAF のレートベースと IP 拒否、スロットリング、予約同時実行、サインアップ制限、予算で上限を作る(データ転送は完全な上限なし) |
| DB | RDS for PostgreSQL | Aurora DSQL | Aurora DSQL |
| 証明書 | ACM 東京 | ACM us-east-1(CloudFront 用) | ACM 東京。us-east-1 には証明書を置かない(請求メトリクスのアラームだけ例外) |
| DB の中身をログに残さない | 守る | 守る | 守る |
| テレメトリをリージョンの外に出さない | 守る | 守る | 守る |
| 費用の目標 | 固定費を受け入れる | 使わないときは 0 に近づける | 使わないときは 0 に近づける(WAF の固定費 約 $7.30/月はかかる) |

- 対象は、Lambda で動く Go の API と、S3 に置いて Lambda 経由で配信する静的の SPA である。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

メインの構成と同じ 6 つを使う(observability-security-stack の docs/design.md の「判断の基準」)。
この構成では、基準 4(検証の費用を抑え、`destroy` で消せる)と国内限定の要件を同時に満たすことを目指す。

### 譲れない条件

メインの構成の 4 つのうち、次の 3 つはこの構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 通信の経路と処理の場所を国内に限定する | この構成の存在理由である。国内限定のために払していた固定費を、VPC なしで守る |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 東京リージョンのマネージドサービスだけを使えば守れる |
| 悪用されても費用が青天井にならない | 公開の入口を置くので、WAF、スロットリング、予約同時実行、サインアップ制限、予算で上限を決める(ADR-0006、ADR-0008、ADR-0009、ADR-0010) |

実行環境を VPC の中に置く条件は、この構成では条件にしない。
国内限定の本体は「経路と処理の場所」であり、VPC はその手段の 1 つでしかない(ADR-0001)。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| フロントエンドの配信 | Amazon API Gateway(REST API、東京)+ Lambda(静的配信)。S3 は非公開 | 公開バケットをやめ、費用と攻撃面を入口に集約する。フロントエンドと API が同一オリジンになる。[ADR-0006](adr/0006-serve-spa-through-api-gateway-and-lambda.md)、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) |
| API の入口 | Amazon API Gateway(REST API、東京、リージョナル)+ Cognito ユーザープールオーサライザー | 独自ドメインと ACM 東京が使える。静的配信・認証・スロットリングを入口に集約でき、リージョナル AWS WAF を関連付けられる。[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) |
| WAF | 付ける(リージョナル AWS WAF)。レートベース(1 IP あたり 5 分で 200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP、Bot Control common)、Allow/Deny の IP セット、動的 IP 拒否リスト、Block のみのログ | HTTP API には付けられず、`429` の課金有無も不明で費用上限を固めないため、REST API に替えて WAF を付ける。IP 拒否とボット対策を要件にできる。[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md)、[ADR-0010](adr/0010-dynamic-ip-deny-list.md) |
| 費用の上限 | WAF のルールと IP 拒否、ルート単位スロットリング(静的 5 rps・burst 20 / API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、Cognito のサインアップ制限、CloudWatch アラーム 10 本、AWS Budgets(月 $50・日 $5) | 悪用時の費用を抑える。WAF のレートベースで 1 IP からの集中を入口で止め、動的 IP 拒否で継続的な超過を 24 時間止める。データ転送量には完全な上限がないことを明記する。[ADR-0008](adr/0008-abuse-and-cost-guardrails.md)、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md)、[ADR-0010](adr/0010-dynamic-ip-deny-list.md) |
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

![リージョナル AWS WAF と API Gateway の REST API 経由で非公開 S3 の SPA と Lambda の API を配信し、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内完結のサーバーレス構成](images/observability-security-stack-serverless-jp.png)

図の元は [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) である。

VPC を置かない。CloudFront も置かない。
利用者は、東京リージョンの API Gateway(REST API、リージョナルエンドポイント)の 1 つの入口にアクセスする。
入口にはリージョナル AWS WAF の Web ACL が関連付けられ、WAF のルールをすべて通過したリクエストだけが API Gateway に届く(ADR-0009)。
入口のルートは 2 つに分ける。

- 静的配信(`GET /` と `GET /{proxy+}`、オーサライザーなし): Lambda が非公開の S3(東京)からオブジェクトを `GetObject` で取得して返す。
- API(`ANY /api/{proxy+}`、Cognito ユーザープールオーサライザーあり): Lambda(Go)がリクエストを処理し、DSQL の東京のパブリックエンドポイントへ TLS と IAM のトークンで接続する。

S3 は Block Public Access を 4 つとも有効にし、バケットポリシーでも公開しない(ADR-0006)。
TLS の終端は API Gateway で東京リージョンに行われ、経路と処理の場所は国内で完結する。
VPC エンドポイントも NAT Gateway もセキュリティグループも、us-east-1 の証明書も要らない。

フロントエンドと API は同じ API Gateway のオリジンなので、CORS は要らない(ADR-0006)。
WAF のレートベースルールと IP 拒否リスト、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム 10 本、AWS Budgets で費用の上限を作る(ADR-0008、ADR-0009、ADR-0010)。

## 国内限定の根拠(公式ドキュメント)

「通信の経路と処理の場所を国内に限定する」を、使うサービスの公式ドキュメントの記述で確かめる(2027-01-01 確認)。

| 対象 | 公式ドキュメント | 原文 | この構成での扱い |
| --- | --- | --- | --- |
| API Gateway のリージョナルエンドポイント | [API endpoint types for REST APIs in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/api-gateway-api-endpoint-types.html) | "A Regional API endpoint is intended for clients in the same Region." / "For a Regional API, any custom domain name that you use is specific to the Region where the API is deployed." / "An edge-optimized API endpoint typically routes requests to the nearest CloudFront Point of Presence (POP)" / "This is the default endpoint type for API Gateway REST APIs." | REST API は `endpointConfiguration.types = REGIONAL` を明示する。既定のエッジ最適化エンドポイントは CloudFront を経由するので使わない。既定の URL は `https://<api-id>.execute-api.ap-northeast-1.amazonaws.com/<stage>` になる |
| API Gateway のリージョナルカスタムドメイン | [Set up a Regional custom domain name in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-regional-api-custom-domain-create.html) | "You must provide a Region-specific ACM certificate. This certificate must be in the same Region as your API." / "API Gateway creates a service-linked role in your account. ... The role is named AWSServiceRoleForAPIGateway" / "The DomainNameConfigurations property value returns the Regional API's hostname." | 独自ドメインの証明書は ACM の東京リージョンに置き、`ap-northeast-1` のリージョナルカスタムドメインで SPA と API の両方に使う。Route 53 の A エイリアス(または CNAME)で向ける |
| API Gateway の REST API の認証 | [Control access to REST APIs using Amazon Cognito user pools as an authorizer](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-integrate-with-cognito.html) / [Control access to REST APIs using JWT authorizers](https://docs.aws.amazon.com/apigateway/latest/developerguide/rest-api-jwt-authorizer.html) | "you must first create an authorizer of the COGNITO_USER_POOLS type and then configure an API method to use that authorizer." / "The identity token is used to authorize API calls based on identity claims of the signed-in user." / "You can use a JWT authorizer on Regional, edge-optimized, and private REST APIs." | REST API では HTTP API の JWT オーサライザーは使えない。Cognito の `COGNITO_USER_POOLS` 型のオーサライザーを `Authorization` ヘッダーに付ける。REST API にも JWT オーサライザーがある(2027-01-01 確認)が、プールの全アプリクライアントのトークンを受け付ける `COGNITO_USER_POOLS` を選ぶ |
| Lambda の実行場所 | [Working with Lambda environment variables](https://docs.aws.amazon.com/lambda/latest/dg/configuration-envvars.html) | "`AWS_REGION` – The AWS Region where the Lambda function is executed." | 関数を `ap-northeast-1` に置けば、実行も東京リージョンで行われる |
| Lambda の VPC | [Giving Lambda Event Functions access to resources in an Amazon VPC](https://docs.aws.amazon.com/lambda/latest/dg/foundation-networking.html) | "Every Lambda function runs inside a VPC that is owned and managed by the Lambda service." | VPC を置かなくても、Lambda はサービスが管理する VPC の中で動く |
| Aurora DSQL のリージョンとエンドポイント | [Region availability for Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/what-is-aurora-dsql.html#region-availability) | "Asia Pacific (Tokyo) \| ap-northeast-1 \| dsql.ap-northeast-1.api.aws \| HTTPS" | 東京リージョンでクラスタを作る |
| Aurora DSQL のクラスタエンドポイント | [Generating an authentication token in Amazon Aurora DSQL](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html) | "It follows the format `{your_cluster_identifier}.dsql.{region}.on.aws`" | 東京のクラスタなら `<cluster-id>.dsql.ap-northeast-1.on.aws` になる |
| Aurora DSQL のパブリックエンドポイント | [Get started with the Aurora DSQL Query Editor](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/getting-started-query-editor.html) | "Your cluster endpoint is publicly accessible." | 既定でパブリックエンドポイントから接続できる。国内限定はエンドポイントのリージョン(東京)で守る。アクセスは IAM のトークンと TLS で制限する |
| Aurora DSQL の PrivateLink(採らない) | [Managing and connecting to Amazon Aurora DSQL clusters using AWS PrivateLink](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html) | "Aurora DSQL requires two different types of AWS PrivateLink endpoints." | VPC を置くとインターフェースエンドポイントが 2 種必要になる。費用を抑えるため採らない |
| S3 のリージョンエンドポイント | [Virtual hosting of general purpose buckets](https://docs.aws.amazon.com/AmazonS3/latest/userguide/VirtualHosting.html) | "https://{bucket-name}.s3.{region-code}.amazonaws.com/{key-name}" / "Requests made with the legacy global endpoint go to the US East (N. Virginia) Region by default." | Lambda がバケットから `GetObject` するときだけ使う。`s3.ap-northeast-1.amazonaws.com` を使い、旧グローバルエンドポイント(`s3.amazonaws.com`)は使わない |
| S3 の Block Public Access | [Blocking public access to your Amazon S3 storage](https://docs.aws.amazon.com/AmazonS3/latest/userguide/access-control-block-public-access.html) | "By default, new buckets, access points, and objects don't allow public access." / "we recommend that you turn on all four settings for block public access" | バケットは非公開にする。4 つの設定をすべて有効にし、利用者は S3 に直接アクセスできない(ADR-0006) |
| S3 の静的ウェブサイトエンドポイント(採らない) | [Website endpoints](https://docs.aws.amazon.com/AmazonS3/latest/userguide/WebsiteEndpoints.html) | "Amazon S3 website endpoints do not support HTTPS or access points." / "Secure Sockets Layer (SSL) support: Does not support SSL connections" | HTTPS が要るので REST エンドポイントを使う |
| AWS WAF の地域リソース | [Resources that you can protect with AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/how-aws-waf-works-resources.html) | "The protection pack (web ACL) and any AWS WAF resources that it uses must be located in the Region where the associated resource is located." / 地域リソースの一覧に "Amazon API Gateway REST API" はあるが HTTP API はない / "When monitoring and managing web requests for a protected regional resource, AWS WAF keeps all data in the same Region as the protected resource." | REST API にリージョナル WAF(スコープ `REGIONAL`)を関連付ける。Web ACL、ルール、IP セット、ログはすべて東京リージョンに置く(ADR-0009) |
| AWS WAF の REST API への関連付け | [Use AWS WAF to protect your REST APIs in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-control-access-aws-waf.html) | "API Gateway requires an AWS WAFV2 web ACL for a Regional application" / "Associate the AWS WAF web ACL with an API stage." / "AWS WAF rules are evaluated before other access control features, such as resource policies, IAM policies, Lambda authorizers, and Amazon Cognito authorizers." | `aws wafv2 associate-web-acl` で REST API のステージ(`arn:aws:apigateway:ap-northeast-1::/restapis/<api-id>/stages/prod`)に Web ACL を関連付ける。WAF は Cognito オーサライザーより先に評価される |
| CloudFront(使わない) | [What is Amazon CloudFront?](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Introduction.html) | "CloudFront delivers your content through a worldwide network of data centers called edge locations." / "the request is routed to the edge location that provides the lowest latency" | 世界中のエッジで受けるので、経路と処理の場所を国内に固定できない。使わない |
| Amazon Q Developer in chat applications(通知) | [Administrator Guide](https://docs.aws.amazon.com/pdfs/chatbot/latest/adminguide/qdev-in-chat-applications-ag.pdf)、[endpoints and quotas](https://docs.aws.amazon.com/general/latest/gr/chatbot.html) | "Service resources are stored and replicated across four AWS Regions: US East (Ohio), US West (Oregon), Asia Pacific (Singapore), and Europe (Ireland)" / 通知は "can be processed in any of the four supported Regions" | グローバルサービスで、東京にはエンドポイントがない。検知結果の通知だけに使い、利用者からの通信と DB の経路には使わない(ADR-0005) |

- X-Ray、AMP、CloudWatch、Amazon Managed Grafana は東京リージョンのサービスで、テレメトリは東京の中で処理・保存する。
- 国内限定の対象は「利用者からのリクエストの経路と、TLS の終端・処理の場所」とする。Slack への運用通知は対象外とし、リージョン外で処理されることを受け入れる(ADR-0005)。通知に DB の中身や個人情報を入れない。
- ACM の証明書は東京リージョンに置く。CloudFront を使わないので us-east-1 に証明書は置かない。例外は請求メトリクス(`AWS/Billing` の `EstimatedCharges`)の CloudWatch アラーム 1 本だけで、利用者の通信やテレメトリは通らない(ADR-0008)。

### 集める、保存する、見る

| データ | 集める経路 | 保存先 | 見る場所 |
| --- | --- | --- | --- |
| トレース | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| アプリのメトリクス | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AMP | Grafana |
| DB のスパン | アプリの OpenTelemetry SDK(`pgx` の計装)から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| ログ | アプリが標準出力に書き、Lambda が送る | CloudWatch Logs | Grafana |
| WAF のログ | ブロックしたリクエストだけを AWS WAF が送る(Block 以外は破棄) | CloudWatch Logs(`aws-waf-logs-` で始まるロググループ) | CloudWatch Logs / Grafana |
| AWS のサービスのメトリクス(Lambda、API Gateway、WAF、S3、DSQL) | AWS が自動で出す | CloudWatch | Grafana |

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

### フロントエンド(非公開 S3 を API Gateway + Lambda で配信)

メインの構成が CloudFront を外したのは、エッジを日本国内に固定できないからである(observability-security-stack の ADR-0006)。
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
| S3 + CloudFront(serverless の構成) | 外す | エッジを国内に固定できず、国内限定を満たさない(observability-security-stack の ADR-0006) |
| SPA を Lambda のパッケージに同梱する | 予備 | S3 と GET が要らなくなるが、フロントエンドを更新するたびに Lambda をデプロイし直すことになる。静的ファイルは S3 に分ける |
| ECS + ALB(メインの構成) | 外す | 国内限定は守れるが、タスクの常時費用とコンテナの管理が戻る |

- 独自ドメインは、API Gateway のリージョナルカスタムドメイン(ACM 東京)でフロントエンドと API の両方に使える。ADR-0002 で「持てない」としていた不利益は解消した。
- SPA のパスルーティングは、Lambda が拡張子のないパスや見つからないパスに `index.html` を返す(またはハッシュルーティングにする)。詳細は [ADR-0006](adr/0006-serve-spa-through-api-gateway-and-lambda.md) の「結果」にある。
- Lambda の同期レスポンスは 6 MB までである(公式ドキュメント: "Invocation payload (request and response): 6 MB each for request and response (synchronous)")。それより大きい静的ファイルは置かない。
- 費用の上限と、データ転送量に完全な上限がないことは、下の「費用の上限」に書いた。

### 入口(API Gateway の REST API + リージョナル AWS WAF、Cognito)

CloudFront が要らないので、OAC と `AuthType: AWS_IAM` による Function URL の保護も使えない。
入口は API Gateway の REST API(東京、リージョナルエンドポイント)に集約し、静的配信と API のルートを分ける(ADR-0006、ADR-0009)。
REST API のステージにリージョナル AWS WAF の Web ACL を関連付け、WAF のルールをすべて通過したリクエストだけを API Gateway に通す。
認証は Cognito のユーザープールオーサライザー(`COGNITO_USER_POOLS`)で API のルートにだけ付ける。

当初は HTTP API を選んだ(ADR-0003)。しかし HTTP API には WAF を付けられず(公式ドキュメントの地域リソースの一覧に HTTP API がない)、スロットリングで返す `429` の課金有無も公式ドキュメントに明記がなく、費用の上限を固められない。WAF の IP 拒否リストとボット対策を要件にできることも含めて、REST API + リージョナル WAF に切り替える(ADR-0009)。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF | 採用 | 独自ドメインと ACM 東京、Cognito ユーザープールオーサライザー、静的配信と API のルート分け、ルート単位スロットリングを 1 か所に置ける。WAF のレートベース、マネージドルール、Bot Control、IP セットを付けられる |
| API Gateway の HTTP API(東京)(ADR-0003、ADR-0007) | 置き換え | 単価は安い($1.29/100 万リクエスト)が、WAF を付けられない。`429` の課金有無も不明で、費用の上限を固められない |
| Lambda の Function URL に一本化(案 A) | 外す | 費用は安いが、WAF が付けられず、認証・bot 対策・IP 拒否をアプリで持つことになる。予約同時実行の枯渇で可用性も守れない。詳細は下の「案 A を採らない理由」と [ADR-0011](adr/0011-reject-function-url-only-entry.md) |
| ALB(メインの構成) | 外す | ALB は VPC に置くリソースなので、VPC なしという前提が消える |

- REST API の単価は東京で $4.25/100 万リクエスト(HTTP API の $1.29 の約 3.3 倍)。WAF の固定費は 2027-02-01 以降で 1 リソースあたり $0.01/時間(約 $7.30/月)である。
- WAF のルールは、Cognito のユーザープールオーサライザーやリソースポリシーより先に評価される(公式ドキュメント)。無効なトークンのリクエストも WAF を通過してから `401`/`403` になる。
- **Cognito のユーザープールにもリージョナル WAF を関連付けられる**(公式ドキュメントの地域リソースの一覧に "Amazon Cognito user pool" がある)。サインアップを開く場合はユーザープールに WAF のレートベースルールを関連付けられる(ADR-0008)。
- 認証は Cognito のユーザープールと `COGNITO_USER_POOLS` 型のオーサライザーを使う。

| 認証の案 | 判定 | 理由 |
| --- | --- | --- |
| Cognito のユーザープール + `COGNITO_USER_POOLS` オーサライザー | 採用 | 無料枠は月 10,000 アクティブユーザー(Essentials)。トークンの発行と検証を入口に寄せられ、アプリはクレームを受け取るだけ。プールの全アプリクライアントのトークンを受け付ける |
| REST API の JWT オーサライザー(OIDC) | 予備 | REST API でも使える(2027-01-01 確認)。複数の IdP を受け付けたい場合に使う。今回は Cognito だけなので、クライアント ID を列挙しなくてよい `COGNITO_USER_POOLS` を選ぶ |
| アプリ内の認証(自前の JWT とパスワード保存) | 外す | 部品は増えなく見えるが、パスワードの保存、リセット、鍵の管理を自分で持つ。Cognito の無料枠内なら費用の利点もない |
| ALB の OIDC(メインの構成) | 外す | ALB は VPC に置くリソースなので使えない |

- ルートは、`GET /` と `GET /{proxy+}` を静的配信(オーサライザーなし)、`ANY /api/{proxy+}` を API(`COGNITO_USER_POOLS`)にする。REST API は具体的なリソースを優先するので、`/api/*` は `/api/{proxy+}` の API の Lambda に届き、それ以外のパスは `/{proxy+}` の静的配信に届く。
- オーサライザーのトークンソースは `Authorization` ヘッダーにする。スコープを指定しない場合は ID トークン、スコープを指定する場合はアクセストークンで検証される(公式ドキュメント)。クレームは `$context.authorizer.claims` で Lambda に渡る。
- WAF を付ける決定とルールは [ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) と [ADR-0010](adr/0010-dynamic-ip-deny-list.md)、下の「費用の上限」にある。

#### 案 A(Lambda Function URL に一本化)を採らない理由

入口を Lambda の Function URL だけにして、静的配信も API も Function URL で受ける案(案 A)を検討したが、採らない([ADR-0011](adr/0011-reject-function-url-only-entry.md))。
費用は API Gateway のリクエスト料($1.29〜$4.25/100 万リクエスト)より安く、Lambda の予約同時実行で費用の上限も固く作れる。しかし、入口の防御層と可用性を失う分、削減できるコストに見合わない。

| 観点 | 案 A で生じる脆弱性・問題 |
| --- | --- |
| 入口の防御(WAF なし) | L7 攻撃パターン(SQLi、XSS、パストラバーサル、悪性入力)を遮断するマネージドルール(OWASP 系)がない。ボット・既知の悪性 IP を遮断する IP reputation、Anonymous IP リスト、Bot Control、Challenge/CAPTCHA が使えない。IP 単位のレート制限・拒否リストもない |
| リクエストの検査 | Function URL には本文検査とサイズ制限がない。同期の上限 6 MB まで Lambda に届き、巨大なペイロードで実行時間と同時実行を消費する |
| 認証を Lambda 内で行う | 未認証のリクエストも Lambda を起動する(API Gateway のオーサライザーのような Lambda 前の `401` がない)。JWT の検証(RS256 署名、JWKS の取得とキャッシュ、`iss`・`aud`・`exp`、アルゴリズム混乱)をアプリで実装する責任が生まれ、検証漏れが全 API の露出につながる。パスごとの認可の掛け分け漏れが認証バイパスになり、トークンの即時失効もしにくい |
| 拒否するリクエストも課金・消費 | `AuthType: NONE` の Function URL には WAF も IP 制限もない。拒否するリクエストでも Lambda が起動して同時実行を消費する |
| 可用性(予約同時実行の枯渇) | 予約同時実行 5 を遅いリクエスト 5 本で埋めるだけで、正規の利用者が全員 `429` になる。費用はほぼ $0 で攻撃側のコストが低く、費用は上限内でも可用性は守れない。静的配信と API で同時実行を共有すると、静的ファイルの連打で API を枯渇させられる |
| キャッシュとルート制御 | 静的ファイルも毎回 Lambda を起動するので、連打が同時実行と実行時間を消費する。ルート単位のスロットリングがなく、同時実行が唯一の制御になる。CloudFront や Shield Advanced のような L7 DDoS の吸収もない |
| 独自ドメインと証明書 | Function URL のホスト名は `*.lambda-url.ap-northeast-1.on.aws` に固定で、独自ドメインと ACM 証明書を使えない。ドメインの評判を持てず、HSTS などのヘッダは Lambda 側で返す必要がある |
| 監視・監査・運用 | API Gateway のメトリクス(`Count`、`4XXError`、`5XXError`、レイテンシ)とアクセスログがない。WAF の `BlockedRequests` と WAF ログがなく、IP 単位の分析や IP セットへの自動登録の材料が取れない。アプリでアクセスログを出すと CloudWatch Logs の費用が増え、出さなければ監査が残らない |

案 A を選ぶ場合の緩和策(静的配信と API の関数を分けて予約同時実行も分ける、JWT 検証を 1 か所に集約する、ペイロードとタイムアウトを制限する、アプリ内に簡易なレート制限を置く、同時実行 0 のサーキットブレーカーを用意する)は考えられる。しかし、これらを入れても WAF のマネージドルールや Bot Control、IP 単位のレート制限、オーサライザーによる Lambda 前の拒否という入口の防御層は戻らない。アプリで攻撃を防ぐのは現実的でなく、防御層が薄く、bot 対策や IP 拒否リストを自作せねばならず、全体として削減コストに見合わないため、案 A は採らない。

#### ルートごとの攻撃面と対策

入口は API Gateway の REST API 1 つ(リージョナル WAF 付き)だが、ルートによって攻撃者が到達できる先と費用が違う。分けて書く。

| ルート | 認証 | 攻撃者が到達できる先 | かかる費用 | 主な対策 |
| --- | --- | --- | --- | --- |
| 静的配信 `GET /`・`GET /{proxy+}` | なし(未認証) | WAF → API Gateway → 静的配信 Lambda → S3 の `GetObject` → インターネットへの転送 | WAF のリクエスト料、API Gateway のリクエスト料、Lambda、S3 GET、データ転送 | WAF のレートベース(1 IP あたり 5 分で 200 回)、マネージドルール、Bot Control common、Deny IP セット、ルート単位スロットリング(rate 5 rps・burst 20)、予約同時実行 5、配信ファイルのサイズ制限(平均 100 KB 以下、1 ファイル 1 MB 目安。同期の上限は 6 MB)、gzip 圧縮、Count アラーム、Budgets |
| API `ANY /api/{proxy+}` | Cognito ユーザープールオーサライザー | WAF → API Gateway のオーサライザー(`COGNITO_USER_POOLS`)で無効なトークンは `401`/`403`。有効なトークンだけが Lambda → Aurora DSQL に届く | WAF のリクエスト料、無効なトークン: API Gateway のリクエスト料だけ。有効: Lambda、DSQL の DPU、データ転送 | WAF のレートベース、マネージドルール、Bot Control common、Deny IP セット、ルート単位スロットリング(rate 5 rps・burst 10)、予約同時実行 5(DSQL の接続は 5〜15 本)、オーサライザー、Throttles・ConcurrentExecutions・TotalDPU のアラーム |
| Cognito(サインアップ・サインイン) | なし(公開の API) | Cognito のユーザープール API とホストされた UI | MAU($0.015/MAU、10,000 MAU まで無料)、確認メールの送信 | セルフサインアップを無効化(管理者作成のみ)。要件があればユーザープールに WAF のレートベースルールと Pre Sign-up トリガー |

- **静的配信は未認証なので、誰でも叩ける。** 回数は WAF のレートベースとスロットリングで抑えられるが、バイト数は「レスポンスサイズ × 回数」で決まり、完全な上限はない。レスポンスを小さく保つこと(gzip 圧縮、画像・フォントの削減、平均 100 KB 以下)が最も効く。REST API にはキャッシュがないので(使うなら時間課金のキャッシュを別に払う)、キャッシュで費用を下げることはできない。
- **API は無効な JWT だと Lambda に届かない。** 無効なトークンの連打でかかるのは WAF のリクエスト料($0.60/100 万)と API Gateway のリクエスト料($4.25/100 万)だけで、5 rps に抑えれば最大 12.96M リクエスト/月 = WAF $7.78 + API Gateway $55.08/月である。有効なトークンにはアカウントが要る。セルフサインアップを閉じているので、攻撃者はアカウントを作れない。
- **Cognito の組み込みのクォータ** (公式ドキュメント、2027-01-01 確認):
  - `UserCreation`(`SignUp`・`ConfirmSignUp` など)は 50 rps(アカウント・リージョン単位、調整可)。
  - `UserAuthentication`(`InitiateAuth` など)は 120 rps(調整可)。`UserAccountRecovery` は 30 rps(調整不可)。
  - 1 ユーザーあたり 10 rps。ホストされた UI は送信元 IP あたり 300 rps、アプリクライアントあたり 300 rps、ドメイン全体で 500 rps(いずれも調整不可)。
  - セルフサインアップを開くと、50 rps で成功するサインアップが 1 か月続いて最大 129.6M MAU になり、Essentials の $0.015/MAU を一律に当てると約 $194 万/月になり得る。**このため、この構成ではセルフサインアップを無効(`AllowAdminCreateUserOnly: true`)にし、利用者は管理者が作る。** サインアップが必要な要件なら、ユーザープールに WAF のレートベースルールを関連付ける(Cognito ユーザープールはリージョナル WAF の保護対象。ADR-0008)。
- アプリクライアントの認証フローは `ALLOW_USER_SRP_AUTH` と `ALLOW_REFRESH_TOKEN_AUTH` だけにする(平文パスワードのフローを許さない)。ID プールは作らない。
- Cognito の脅威保護(Plus プラン)はレート制限を行わないと公式ドキュメントにある("Threat protection doesn't apply rate limits ... To implement defenses against volumetric attacks in your user pools, add AWS WAF web ACLs.")。Plus プラン($0.020/MAU)にはせず、サインアップを閉じることと、必要なら WAF で備える。
- Function URL の扱い、証明書の置き場所、CloudFront がないことによる DDoS の吸収の差は、[ADR-0009](adr/0009-use-rest-api-and-regional-waf.md) の「結果」と「受け入れた不利益」にある。

### 費用の上限(悪用・大量アクセスへの備え)

公開の入口を置くので、回数と転送量に上限を作る。入口の制御(ADR-0008、ADR-0009、ADR-0010)と、費用の見張り(アラームと予算)を分けて示す。

#### 仕組みと設定値

| 仕組み | 設定 | 何を抑えるか |
| --- | --- | --- |
| AWS WAF の Allow IP セット | `AllowIpSet`(IPv4 と IPv6 で別セット)、ルール優先度 0、アクション Allow | 管理用の IP などを WAF のルールから外す。Allow は終了アクションなので、後続の Deny・レートベース・マネージドルールを評価しない。最小限の IP だけを入れる |
| AWS WAF の Deny IP セット(動的 IP 拒否リスト) | `DenyIpSet`、ルール優先度 1、アクション Block。期限付き(24 時間)で Lambda が更新する | レートベースの評価ウィンドウをまたいで繰り返し上限を超える IP を、まとめて 24 時間止める(ADR-0010) |
| AWS WAF のレートベースルール | 送信元 IP ごとに 300 秒で 200 リクエストを超えたら Block(優先度 2) | 1 つの IP からの集中アクセス(HTTP flood)。超えた分は API Gateway に届く前に `403` になる |
| AWS WAF のマネージドルール `AWSManagedRulesCommonRuleSet` | Block(優先度 3) | 既知の脆弱性を突くパターン(XSS、LFI、RFI、EC2 メタデータ SSRF、サイズ超過など)。リクエストボディは 8 KB を超えると `SizeRestrictions_BODY` でブロックされるので、大きいボディの API があればこのルールを Count に上書きする |
| AWS WAF のマネージドルール `AWSManagedRulesAmazonIpReputationList` | Block(優先度 4) | Amazon の脅威情報で悪意図の疑いがある IP(ボット、スキャン、DDoS) |
| AWS WAF のマネージドルール `AWSManagedRulesAnonymousIpList` | Block(優先度 5) | Tor、プロキシ、VPN、ホスティング事業者の IP。VPN を使う正当な利用者がいる場合は `HostingProviderIPList` などを Count に上書きする |
| AWS WAF の Bot Control(`AWSManagedRulesBotControlRuleSet`、common レベル) | Block(優先度 6)。検証済みのボット(検索エンジンなど)は通す | 自己申告するボット、スクレイピングフレームワーク、自動ブラウザ |
| AWS WAF のログ | CloudWatch Logs の `aws-waf-logs-` で始まるロググループ(東京)に、Block になったリクエストだけを出力(それ以外は破棄)。`Authorization` ヘッダーと Cookie は伏せる。保持は 7 日 | ログの取り込みと保存の費用を抑え、トークンと Cookie をログに残さない |
| API Gateway のステージ既定スロットリング | rate 5 rps、burst 10 | ルート個別の設定を忘れたときの既定値。アカウント既定の 10,000 rps に依存しない |
| ルート単位スロットリング(静的配信 `GET /`・`GET /{proxy+}`) | rate 5 rps、burst 20 | 1 秒あたりの回数。SPA の初回読み込みは複数ファイルを同時に取るので、burst は 20 に上げた。超えると `429` を返す |
| ルート単位スロットリング(API `ANY /api/{proxy+}`) | rate 5 rps、burst 10 | 同上。無効な JWT は Lambda に届く前に `401`/`403` になる |
| Lambda の予約同時実行数 | 静的配信: 5。API: 5 | 同時に動く実行環境の数。API は DSQL の接続(5 × 1〜3 本 = 5〜15 本)も抑える |
| Cognito のサインアップ | セルフサインアップを無効(管理者作成のみ)。認証フローは SRP とリフレッシュのみ | 大量のアカウント作成(MAU 課金)とパスワードの総当たり |
| 静的ファイルのサイズ | 平均 100 KB 以下、1 ファイル 1 MB を目安(同期の上限は 6 MB)。gzip で返す | データ転送量(回数 × サイズ) |
| CloudWatch アラーム | 下の表の 10 本 | 異常と費用の増加に気づく |
| AWS Budgets | 月額 $50 と日額 $5。通知は 50%・80%・100%(実績)と 100%(予測)を SNS とメール | 月額・日額の見込みを超えたときに通知する |
| Shield Standard | 既定で有効(追加料金なし) | ネットワーク層(L3/L4)とアプリケーション層(L7)の DDoS |

値の根拠:

- **通常時の平均との比較。** 月 100 万リクエスト(静的 80 万 + API 20 万)の平均は 0.39 rps(静的 0.31 rps、API 0.08 rps)である。rate 5 rps は平均の約 13 倍で、ページ読み込み時の集中は burst 20 で受ける。
- **WAF のレートベースの値。** 評価ウィンドウは 60・120・300・600 秒から選べ、既定は 300 秒である。レートの最小値は 10 リクエストである("The lowest limit setting allowed is 10.")。SPA の 1 回の表示で静的ファイル 4 本と API 2〜3 回の約 6〜7 リクエストが発生するので、200 回/5 分は初回表示 30 回分程度に当たり、1 人の利用には十分な余裕がある。NAT や携帯の CGNAT で複数人が同じ IP を共有する場合を考えて 200 を既定にした(変数 `waf_rate_limit` で変えられる)。
- **WAF のレートベースは厳密な上限ではない。** 公式ドキュメントに "AWS WAF applies rate limiting near the limit that you set, but does not guarantee an exact limit match." とある。集計は既定で送信元 IP であり、プロキシやロードバランサーを経由すると最後のプロキシのアドレスになる。
- **WAF の WCU。** Web ACL の容量は、Allow IP 1 + Deny IP 1 + レートベース 2 + CommonRuleSet 700 + Amazon IP reputation 25 + Anonymous IP 50 + Bot Control common 50 = 829 WCU である。旧料金の既定枠 1,500 WCU、新料金で基本料に含まれる 2,500 WCU のどちらにも収まる。
- **Lambda の同時実行。** 同時実行数 = 平均 rps × 平均実行時間。5 rps × 0.1 秒 = 0.5 なので、予約同時実行 5 は 10 倍の余裕がある。
- **DSQL の上限との整合。** DSQL は 1 クラスタあたり最大接続数 10,000、接続レート 100 接続/秒(バースト 1,000)。予約同時実行 5 × プール 1〜3 本 = 5〜15 本、新規接続も最大 5/秒なので、DSQL の上限の 0.15% 程度に収まり、整合する。
- 予約同時実行は上限と下限の両方になる("Reserved concurrency – This sets both the maximum and minimum number of concurrent instances allocated to your Event Function.")。設定に追加料金はかからない。意図的に関数を止めるなら 0 にする("To intentionally throttle an Event Function, set its reserved concurrency to 0.")。
- スロットリングは厳密な上限ではない。公式ドキュメントに "Throttles are applied on a best-effort basis and should be thought of as targets rather than guaranteed request ceilings." とある。

#### CloudWatch アラームと AWS Budgets の具体値

| アラーム | メトリクス(統計・期間) | しきい値 | 目的 |
| --- | --- | --- | --- |
| API Gateway のリクエスト数 | `Count`(Sum・5 分) | > 1,200(5 rps × 300 秒 = 1,500 の 80%) | スロットリングの上限に近づいた |
| API Gateway の 4XX | `4XXError`(Sum・5 分) | > 100 | `429`(スロットリング)と `401`/`403` の急増 |
| API Gateway の 5XX | `5XXError`(Sum・5 分) | > 5 | Lambda のスロットリングや障害 |
| 静的配信 Lambda の Throttles | `Throttles`(Sum・5 分) | > 0 | 予約同時実行 5 に達した |
| API Lambda の Throttles | `Throttles`(Sum・5 分) | > 0 | 同上 |
| API Lambda の同時実行 | `ConcurrentExecutions`(Maximum・1 分) | >= 5 | 予約同時実行の上限(DSQL の接続の保護) |
| DSQL の DPU | `TotalDPU`(Sum・1 時間、`AWS/AuroraDSQL`) | > 1,000 | 通常(月 20 万 DPU ≈ 278/時間)の約 3.6 倍 |
| Cognito のスロットリング | `ThrottleCount`(Sum・5 分、`UserCreation`・`UserAuthentication` のカテゴリ) | > 0 | サインアップ・サインインの急増(ディメンションは構築時に確認) |
| WAF のブロック数 | `BlockedRequests`(Sum・5 分、`AWS/WAFV2`、WebACL と `Rule = "ALL"`) | > 100 | レートベース・マネージドルール・Deny IP セットによるブロックの急増 |
| 概算料金 | `EstimatedCharges`(Maximum・6 時間、`AWS/Billing`、us-east-1) | > $20 | 月額の早期警告(請求メトリクスで直接見る) |

- `AWS/Billing` のメトリクスは us-east-1 にしかない。このアラームだけは us-east-1 に置く(利用者の通信やテレメトリは通らない)。
- **AWS Budgets**: 月額 $50(50% = $25、80% = $40、100% = $50 の実績と 100% の予測)と、日額 $5(100%)。通知先は既存の SNS トピック(Slack)とメール。予算は最大 3 回/日、前回から 8〜12 時間遅れて更新される("AWS Budgets information is updated up to three times a day. Updates typically occur 8–12 hours after the previous update.")ので、短時間の攻撃は Budgets より CloudWatch アラームで先に気づく。
- Budgets のアクションで選べるのは、IAM ポリシー・SCP の適用と EC2/RDS インスタンスの停止である。API Gateway や Lambda を直接止めるアクションはない。止めたいときは、アラームから人が判断して、ルートの rate を 0 にするか、Lambda の予約同時実行を 0 にする。
- AWS Budgets の最初の 2 つ(アクション付き)は無料で、3 つ目からは 1 日 $0.10 である("Your first two action-enabled budgets are free ... Additional action-enabled budgets cost $0.10 daily.")。Budgets は通知とアクションの仕組みで、課金をその場で止める上限ではない。
- 参考:[AWS Budgets の管理](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-managing-costs.html)、[予算アクションの設定](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-controls.html)

#### 4 ケースのコスト見積もり(東京、2027-01-01 確認)

前提と単価を先に置く。単価は東京リージョン(`ap-northeast-1`)の Price List(各サービスの `current/ap-northeast-1/index.json`)と料金ページで確認した。

| 項目 | 単価(東京) | 出典(確認日) |
| --- | --- | --- |
| API Gateway REST API | $4.25/100 万リクエスト | [料金ページ](https://aws.amazon.com/api-gateway/pricing/)、Price List `AmazonApiGateway`(2026-12-10) |
| API Gateway HTTP API(比較用) | $1.29/100 万リクエスト | 同上 |
| Lambda | リクエスト $0.20/100 万(無料枠 100 万/月)、実行 $0.0000166667/GB 秒(無料枠 40 万 GB 秒/月) | [料金ページ](https://aws.amazon.com/lambda/pricing/)、Price List `AWSLambda`(2026-12-10) |
| S3 GET | $0.0037/10,000 | [料金ページ](https://aws.amazon.com/s3/pricing/)、Price List `AmazonS3`(2026-12-14) |
| データ転送(アウト、最初の 10 TB) | $0.114/GB | [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、Price List `AWSDataTransfer`(2026-12-16) |
| Aurora DSQL | DPU $0.00001(無料枠 10 万 DPU/月)、ストレージ $0.40/GB 月(1 GB 無料) | [料金ページ](https://aws.amazon.com/rds/aurora/dsql/pricing/)、Price List `AuroraDSQL`(2026-12-10) |
| AWS WAF(2027-02-01 以降) | $0.01/時間/リソース(約 $7.30/月)+ $0.60/100 万リクエスト。Web ACL・ルール・IP セット・非プレミアムのマネージドルール(Bot Control common を含む)は基本料に含まれる。ログは 100 万リクエストあたり 500 MB まで基本料に含まれる | [料金ページ](https://aws.amazon.com/waf/pricing/)(2027-01-01 確認) |
| AWS WAF(2027-01-31 まで) | $5/WebACL/月 + ルール・マネージドルールグループ $1/月 + $0.60/100 万リクエスト。Bot Control common は $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料) | 同上 |
| CloudWatch アラーム | $0.10/本・月 | [料金ページ](https://aws.amazon.com/cloudwatch/pricing/)、Price List `AmazonCloudWatch`(2026-12-17) |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月 | 同上 |
| Cognito(Essentials) | 10,000 MAU まで無料、超えると $0.015/MAU | [料金ページ](https://aws.amazon.com/cognito/pricing/) |
| AWS Budgets | 最初の 2 つ(アクション付き)は無料 | [料金ページ](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/) |
| Amazon Managed Grafana | Editor $9/月 | [料金ページ](https://aws.amazon.com/grafana/pricing/)、Price List `AmazonGrafana`(2026-09-11) |
| DynamoDB(動的 IP 拒否リスト) | オンデマンドで書き込み $0.715/100 万 WRU、読み $0.1425/100 万 RRU、保存 $0.285/GB・月 | [料金ページ](https://aws.amazon.com/dynamodb/pricing/) |

共通の前提: 30 日 = 2,592,000 秒、Lambda は 256 MB・100 ms、静的レスポンスは平均 100 KB、API レスポンスは平均 10 KB、API の 1 リクエスト = 1 DPU(保守的な仮定)、DB 20 GB、ログ 1 GB/月、AMG 1 人、アラーム 10 本、WAF は新料金(2027-02-01 以降)で計算する。固定費(WAF を除く)は AMG $9 + DSQL ストレージ 19 GB × $0.40 = $7.60 + CloudWatch Logs $0.80 + アラーム $1.00 = **$18.40/月**。WAF の固定費 約 $7.30/月 を加えると **$25.70/月**。動的 IP 拒否リスト(Lambda・DynamoDB・EventBridge)は月 $1 未満なので、固定費には含めず注記する。

##### 1. 正常時(月 100 万リクエスト: 静的 80 万 + API 20 万、データ転送 10 GB)

| 項目 | 前提 | 計算 | 月額 |
| --- | --- | --- | --- |
| Lambda | 1M リクエスト、25,000 GB 秒 | 無料枠内 | $0 |
| API Gateway(REST API) | 1M リクエスト | 1M × $4.25/M | $4.25 |
| AWS WAF | 1M リクエスト、固定費 | $7.30 + 1M × $0.60/M | $7.90 |
| Cognito | 10,000 MAU 以下 | 無料枠内 | $0 |
| Aurora DSQL | 200k DPU、20 GB | (200k - 100k) × $0.00001 + 19 GB × $0.40 | $8.60 |
| S3 | 1 GB、GET 80 万回 | $0.025 + 800k × $0.0037/10,000 | $0.32 |
| データ転送 | 10 GB | 10 × $0.114 | $1.14 |
| AMG・CloudWatch Logs・アラーム | 固定費 | $9 + $0.80 + $1.00 | $10.80 |
| 合計 | | | **約 $33**(GuardDuty の数ドルを含めると $33〜37) |

- WAF のログは Block のみ出力するので、正常時はほぼ 0(新料金では 100 万リクエストあたり 500 MB のログが基本料に含まれる)。動的 IP 拒否リストは月 $1 未満。
- HTTP API(WAF なし)のときの約 $22 から +$11 である(REST API の単価差 +$2.96、WAF +$7.90、アラーム 1 本 +$0.10)。

##### 2. 単一 IP からの集中アクセス(各ルートへ 100 rps を 1 日)

1 つの IP から静的配信と API の両方へ、それぞれ 100 rps(合計 200 rps)を 24 時間(86,400 秒)送り続ける。WAF のレートベースルール(1 IP あたり 300 秒で 200 リクエスト)が、最初の約 200 リクエストが通過したところでブロックを始める。送信が続く間は直近 300 秒のカウントが 200 を下回らないので、残りはすべて WAF の `403` になる。WAF を通過するのは各ルート約 200 リクエスト、合計約 400 リクエストである。WAF はブロックしたリクエストも評価するので、WAF のリクエスト料は送った 17.28M リクエスト分かかる。動的 IP 拒否リストは、最初のブロックが繰り返された時点でこの IP を 24 時間 Deny IP セットに入れるが、WAF のリクエスト料は変わらない。

| 項目 | 前提 | 計算 | 金額 |
| --- | --- | --- | --- |
| AWS WAF のリクエスト料 | 200 rps × 86,400 秒 = 17.28M リクエスト | 17.28M × $0.60/M | $10.37 |
| AWS WAF の固定費 | 1 か月分 | | $7.30 |
| API Gateway(REST API) | WAF を通過した約 400 リクエスト | 0.0004M × $4.25/M | $0.00 |
| S3 GET(静的) | 約 200 回 | 200 × $0.0037/10,000 | $0.00 |
| データ転送 | 200 × 100 KB + 200 × 10 KB = 22 MB | 0.022 × $0.114 | $0.00 |
| DSQL の DPU | 約 200 DPU | 無料枠内 | $0 |
| Lambda | 約 400 リクエスト | 無料枠内 | $0 |
| 固定費(WAF を除く) | 1 か月分 | | $18.40 |
| 合計 | | | **約 $36**(GuardDuty を除く) |

- HTTP API + スロットリングだけのとき(約 $28)と比べると、WAF のリクエスト料と固定費で約 $8 増えるが、通るリクエストは 864,000 件から約 400 件に減る。データ転送と DSQL の費用はほぼ 0 になる。
- 動的 IP 拒否リスト(ADR-0010)が入ると、同じ IP は次の 24 時間 Deny IP セットでブロックされる。ただし WAF は拒否したリクエストも評価するので、送り続けられる限り WAF のリクエスト料($0.60/100 万)はかかり続ける。
- 攻撃が 1 か月続けば、下の 3 と同じ上限(約 $456/月)に近づく。

##### 3. 分散 IP からの大量アクセス(スロットリング上限に張り付き)

両方のルートが 1 か月間ずっと上限の rate 5 rps に張り付いた場合。各ルート 12.96M リクエスト、合計 25.92M リクエストである。

| 項目 | 前提 | 計算 | 月額 |
| --- | --- | --- | --- |
| API Gateway(REST API) | 合計 25.92M リクエスト(静的 12.96M + API 12.96M) | 25.92M × $4.25/M | $110.16 |
| AWS WAF のリクエスト料 | 25.92M リクエスト | 25.92M × $0.60/M | $15.55 |
| AWS WAF の固定費 | 1 か月分 | | $7.30 |
| S3 の GET(静的) | 12.96M 回 | 12.96M × $0.0037/10,000 | $4.80 |
| データ転送(静的) | 12.96M × 100 KB = 1,296 GB | 1,296 × $0.114 | $147.74 |
| データ転送(API) | 12.96M × 10 KB = 129.6 GB | 129.6 × $0.114 | $14.77 |
| DSQL の DPU | 12.96M - 100k DPU | (12.96M - 100k) × $0.00001 | $128.60 |
| Lambda のリクエスト | 合計 25.92M、無料枠 1M を引く | 24.92M × $0.20/M | $4.98 |
| Lambda の実行時間 | 256 MB・100 ms、無料枠 40 万 GB 秒を引く | (25.92M × 0.025 - 400,000) × $0.0000166667 | $4.13 |
| 固定費(WAF を除く) | AMG・DSQL ストレージ・CloudWatch Logs・アラーム 10 本 | $9 + $7.60 + $0.80 + $1.00 | $18.40 |
| 合計 | | | **約 $456/月** |

- 分散 IP では 1 IP あたりの回数が少ないので、レートベースルールと動的 IP 拒否リストは効きにくい。マネージドルール(CommonRuleSet、IP reputation、Anonymous IP、Bot Control)で止まる分は減るが、正常な形のリクエストで押し切られれば、上限を作るのは API Gateway のスロットリングと Lambda の予約同時実行である。
- WAF のログは Block のみ出力する。25.92M リクエストのうち 100 万あたり 500 MB(合計 12.96 GB)までは新料金の基本料に含まれる。ブロックが多く全件 2 KB で出力された場合は、追加で 38.88 GB の取り込み($0.76/GB)が約 $29.55 かかる。ログの保持を 7 日にし、Block だけに絞って抑える。

感度(前提が変わったとき):

- 静的レスポンスの平均が **1 MB** なら、データ転送が $1,477.44 になり、合計は **約 $1,786/月**。**6 MB**(同期の上限)なら $8,864.64 になり、合計は **約 $9,173/月** になる。スロットリングは回数を抑えるが、バイト数を直接は抑えない。レスポンスサイズと rate の積で決まる。
- DSQL の消費が 1 リクエスト 0.1 DPU なら、DPU の費用は $12.86 になり、合計は **約 $341/月** になる。
- **`429` の課金の扱いは公式ドキュメントに明記が見つからない。** 上の計算は「スロットリングを通ったリクエストだけが課金される」と仮定している。仮に `429` も課金対象なら、API Gateway のリクエスト料はスロットリングでは抑えられず、アカウント既定のスロットル(10,000 rps)の範囲でも最大 約 $110,000/月(25.92B × $4.25/M)になり得る。検証 R12 で実際の請求を確かめる。
- **データ転送量には完全な上限がない。** 上の表でもデータ転送が約 36% を占める。スロットリングと WAF は回数を抑えるが、バイト数を直接は抑えない。

##### 4. 未使用時(何も呼ばない月)

| 項目 | 計算 | 月額 |
| --- | --- | --- |
| AMG | Editor 1 人 | $9.00 |
| DSQL ストレージ | 19 GB × $0.40 | $7.60 |
| CloudWatch アラーム | 10 本 × $0.10 | $1.00 |
| S3 の保存 | 1 GB × $0.025 | $0.03 |
| AWS WAF の固定費 | 1 リソース | $7.30 |
| 合計 | | **約 $25**(GuardDuty の数ドルを含めると $25〜28) |

#### 4 ケースのまとめ

| ケース | 前提 | 月額(概算) |
| --- | --- | --- |
| 正常時 | 月 100 万リクエスト(静的 80 万 + API 20 万)、データ転送 10 GB | 約 $33(GuardDuty 込みで $33〜37) |
| 単一 IP からの集中アクセス | 各ルート 100 rps を 1 日(WAF のレートベースで約 400 件だけ通過) | 約 $36(1 日分 + 固定費) |
| 分散 IP からの大量アクセス | 両方のルートが 5 rps で 1 か月、静的 100 KB、1 DPU/req | 約 $456 |
| 未使用時 | リクエスト 0 | 約 $25 |

- 上限は正常時の約 14 倍($456 / $33)を目安に置いた。月 $50 の予算は正常時の約 1.5 倍、最悪時の約 11% に当たる。予算は通知が遅れるので、アラームで先に気づき、予算は月額の見張りに使う。
- より厳しく抑えるなら、WAF のレート制限を下げる、ルートの rate を下げる、Lambda の予約同時実行を下げる、データ転送が大きいファイルを置かない、の 4 つで調整する。
- **2027-01-31 までに構築する場合(旧料金)** は、WAF の固定費が WebACL $5 + ルール 6 本(Allow IP・Deny IP・レートベース・マネージドルール 3 本)× $1 + Bot Control common $10 = **$21.00/月(概算)** になり、Bot Control のリクエスト料 $1/100 万(最初の 1,000 万は無料)が加わる。4 ケースは次のようになる。

| ケース | 旧料金での WAF の月額 | 合計(概算) |
| --- | --- | --- |
| 正常時(1M) | $21.00 + $0.60 = $21.60 | 約 $47 |
| 単一 IP(17.28M) | $21.00 + $10.37 + $7.28 = $38.65 | 約 $57 |
| 分散 IP(25.92M) | $21.00 + $15.55 + $15.92 = $52.47 | 約 $486 |
| 未使用時 | $21.00 | 約 $39 |

#### WAF を付けた場合の比較(採用: REST API + リージョナル WAF)

当初は HTTP API + WAF なしを採用した(ADR-0007)。しかし HTTP API には WAF を付けられず、`429` の課金有無も公式に明記がなく、費用の上限を固められない。WAF の IP 拒否リストとボット対策を要件にできることを含めて、REST API + リージョナル WAF を採用した(ADR-0009)。WAF の料金は 2027-02-01 以降の新料金($0.01/時間/リソース ≈ $7.30/月 + $0.60/100 万リクエスト)で計算する。

| 構成 | 正常時(100 万リクエスト) | 最悪時(25.92M リクエスト) | 備考 |
| --- | --- | --- | --- |
| HTTP API(WAF なし、置き換え) | API Gateway $1.29 | API Gateway $33.44 | 最悪時の合計は約 $357/月。WAF が付けられず、1 IP を名指しで止められない |
| REST API + リージョナル WAF(採用) | REST $4.25 + WAF $7.90 = **$12.15**(HTTP API 比 +$10.86) | REST $110.16 + WAF $22.85 = **$133.01**(HTTP API 比 +$99.58) | 最悪時の合計は約 $456/月。レートベース、マネージドルール、Bot Control、IP セットで止められる。WAF の料金は Web ACL・ルール・IP セット・Bot Control common を含む |
| REST API + WAF + プレミアムな保護(Bot Control targeted、API Security など) | +$5/100 万リクエスト | +$129.60 | より強いボット対策や API セキュリティ。今回は採らない |
| Cognito ユーザープール + WAF(セルフサインアップを開く場合) | 約 $7.30/月 + $0.60/100 万リクエスト | 同左 | 採用案はセルフサインアップを閉じるので不要。サインアップが必要なら候補 |

- WAF のレートベースルールは評価ウィンドウが 60・120・300・600 秒(既定 300 秒)、レートの最小値は 10 リクエストである("The lowest limit setting allowed is 10.")。厳密な上限ではなく、"AWS WAF applies rate limiting near the limit that you set, but does not guarantee an exact limit match." とある。
- 分散 IP からの大量アクセスには、IP 単位のレートベースルールは効きにくい。分散攻撃の費用を下げるのは、どの案でもルート単位のスロットリングと予約同時実行である。
- WAF のリクエスト料は、ブロックしたリクエストにもかかる(DDoS 保護のマネージドルールグループでブロックしたリクエストは課金されない)。1 IP からの集中アクセスでは、WAF を通過する件数は減っても、送り続けられる限りリクエスト料は増える。
- WAF のマネージドルールと Bot Control の設定は、最初は Count で様子を見てから Block に切り替える。`AWSManagedRulesCommonRuleSet` の `SizeRestrictions_BODY`(8 KB 超のボディをブロック)と `AWSManagedRulesAnonymousIpList` の `HostingProviderIPList`(VPN・ホスティング事業者の IP をブロック)は、正当な利用者を止めないか検証で確かめる。

### 動的 IP 拒否リスト(継続的な超過を止める)

レートベースルールは評価ウィンドウ(300 秒)ごとに自動で解除されるので、同じ IP が何度も上限を超えてくる場合に、毎回ウィンドウの最初の数百リクエストを通してしまう。WAF が使えるようになったので、繰り返しブロックされた IP を IP セットに入れて 24 時間まとめて拒否する仕組みを置く(ADR-0010)。コアの決定は WAF のルール(ADR-0009)で、これは追加の対策である。

| 部品 | 役割 | 設定 |
| --- | --- | --- |
| WAF ログ(CloudWatch Logs) | ブロックされたリクエストの記録 | `aws-waf-logs-` で始まるロググループ。Block のみ出力、`Authorization` と Cookie は伏せる |
| CloudWatch Logs のサブスクリプションフィルタ | ログを Lambda に渡す | フィルタで Block のレコードだけを `record-blocked` Lambda に渡す |
| Lambda `record-blocked` | 送信元 IP ごとにブロック回数を数える | DynamoDB の項目(IP をキー)の `count` を増やし、`lastBlockedAt` を更新する。5 分で 3 回、または 1 時間で 10 回を超えたら `expiresAt` を now + 24 時間にする |
| DynamoDB テーブル `waf-deny` | 拒否対象の IP と期限を保存 | オンデマンド。TTL 属性に `expiresAt` を指定する。TTL の削除は遅延するので、同期 Lambda は `expiresAt > now` の項目だけを使う |
| EventBridge のスケジュールルール | 定期同期 | 5 分ごとに `sync-ipset` Lambda を起動する(スケジュールルールは無料) |
| Lambda `sync-ipset` | WAF の Deny IP セットを更新 | `expiresAt > now` の IP を全部読み、`GetIPSet` の LockToken を使って `UpdateIPSet` で全置換する。期限切れの IP は自然に消える |
| WAF の Allow IP セット(`AllowIpSet`) | 許可リスト | WAF のルール優先度 0 で Allow。Allow は終了アクションなので、後続の Deny・レートベース・マネージドルールを評価しない。管理用の IP など最小限だけを入れる |
| WAF の Deny IP セット(`DenyIpSet`) | 動的拒否リスト | WAF のルール優先度 1 で Block。Allow に一致しない IP だけが評価される |

- **拒否は無期限にしない。** 期限付き(24 時間)にし、期限が切れれば自動で解除する。手動で解除するときは DynamoDB の項目の `expiresAt` を過去にする(または項目を消す)と、次の同期で IP セットから消える。誤検知で正当な利用者を永久に締め出さないためである。
- **Allow リストで上書きできる。** Allow のルールを最も高い優先度に置くので、Deny IP セットに入った IP でも Allow IP セットにあれば通る。Allow は WAF の他のルールもすべて飛ばすので、最小限に保ち、追加と削除を記録する。
- **IP セットの上限と更新レート。** IP セットは 1 セットあたり 10,000 CIDR まで(変更不可)。IPv4 と IPv6 は別のセットにする。`UpdateIPSet` は全置換で、WAF の更新系 API はアカウント・リージョンあたり 1 秒 1 回に制限される。1 IP ずつ更新せず、5 分ごとにまとめて 1 回だけ更新する。LockToken で競合を検出する。
- **費用。** Lambda 2 関数、DynamoDB(小さいテーブル)、EventBridge のスケジュールルール、CloudWatch Logs のサブスクリプションフィルタで **月 $1 未満** である。WAF の IP セット自体は 2027-02-01 以降は追加料金なし(基本料に含まれる)。2027-01-31 までは IP セットのルール 2 本がルール料 $1/本・月 に含まれる(上の旧料金のルール 6 本に含めて数えた)。
- **WAF のリクエスト料は減らない。** Deny IP セットでブロックしても、WAF はリクエストを評価するので $0.60/100 万のリクエスト料はかかる。この仕組みが減らすのは、API Gateway・Lambda・DSQL に届くリクエストと、その費用である。

### データベース(Aurora DSQL)

serverless の構成と同じく DSQL を使う(ADR-0001)。
DSQL のパブリックエンドポイントは東京リージョンにあるので、VPC の外の Lambda から接続しても国内限定は守れる。

| 観点 | Aurora DSQL(採用) | RDS for PostgreSQL | DynamoDB |
| --- | --- | --- | --- |
| VPC | 要らない。パブリックエンドポイント(東京) | 要る。プライベートサブネット | 要らない。リージョナルエンドポイント |
| 費用 | DPU $0.00001、ストレージ $0.40/GB・月。無料枠は月 10 万 DPU と 1 GB | db.t4g.micro で月 $18.25、ストレージ 20 GB で $2.76 | オンデマンドで読み $0.1425/100 万 RRU、書き $0.715/100 万 WRU、ストレージ $0.285/GB・月(25 GB まで無料)。固定費なし |
| 認証 | IAM のトークンのみ。トークンは既定 15 分、接続は最長 1 時間 | パスワード。Secrets Manager とローテーションの Lambda が要る | IAM |
| アクセスの制御 | セキュリティグループを持たない。IAM とスキーマの GRANT | セキュリティグループとサブネットグループ | IAM とリソースポリシー |
| 題材 | SQL(PostgreSQL 互換)。このリポジトリ群の題材に合う | SQL(PostgreSQL) | NoSQL。JOIN やトランザクションの書き方を SQL から移す必要がある |
| 可用性 | 3 つの AZ に分散する構成が標準 | Multi-AZ を選ぶ | リージョン内で複数の AZ に分散 |

- 費用だけなら DynamoDB が最も安い。このリポジトリ群は SQL の DB を題材にしているので、SQL のまま使えて固定費のない DSQL を採る(ADR-0001)。
- DSQL のパブリックエンドポイントは既定で公開されている(公式ドキュメントの「国内限定の根拠」)。東京のクラスタエンドポイントと IAM のトークン、TLS で使う。エンドポイント自体を非公開にするなら PrivateLink のインターフェースエンドポイントが 2 種要るが、VPC と費用が戻るので採らない。

- 接続プールの持ち方(モジュールスコープ、最大接続数 1〜3、最大寿命 55 分、公式の Go 向けコネクタ)と、DB の中身を調べるときの手順は、[ADR-0001](adr/0001-use-lambda-and-dsql.md) の「結果」にある。
- 実行ロールに `dsql:DbConnect` の権限を付ける。接続は TLS が必須(`sslmode=require` 以上)。
- 20 GB のストレージで、DPU が無料枠(月 10 万 DPU)に収まるなら月 $7.60(19 GB × $0.40)である。通常時(API 20 万リクエスト、1 リクエスト 1 DPU と仮定)は 10 万 DPU を超えるので、+$1.00 で月 $8.60 になる。

### 計測と収集(OpenTelemetry、ADOT の Lambda レイヤー)

serverless の構成と同じである(ADR-0004)。
アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る。
レイヤーが呼び出しごとに動いて X-Ray、AMP、CloudWatch Logs へ振り分けること、Collector の設定の渡し方は、[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) の「決定」にある。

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
| AWS X-Ray | 採用 | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| Amazon Managed Service for Prometheus | 採用 | PromQL で集計できる |
| Amazon Managed Grafana | 採用 | X-Ray、AMP、CloudWatch を 1 つの画面で見られる。Editor 1 人で月 $9 |
| CloudWatch ダッシュボードだけにする | 外す | 構成は最も簡単で、カスタムダッシュボードは 3 つまで無料。月 $9 を消せるが、AMP と X-Ray を 1 つの画面で見られなくなり、メインの構成と見え方が変わる。費用を最優先するなら切り替え候補 |

- AMG を外した場合の費用は、この表の合計から $9 を引いた月 $11〜21 程度になる。X-Ray と AMP の保存は残る。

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

- Lambda Protection の料金と無料試用は、[ADR-0004](adr/0004-send-lambda-telemetry-with-adot-layer.md) の「結果」にある。
- 検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。

## 既存の 2 つの構成との比較

| 観点 | ecs | serverless | serverless-jp |
| --- | --- | --- | --- |
| VPC | プライベートサブネットと VPC エンドポイント(9 種、月 $184.0) | なし | なし |
| 実行基盤 | ECS Fargate(最低月 $11.25/タスク) | Lambda | Lambda |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL | API Gateway の REST API(SPA と API の共通の入口)+ リージョナル AWS WAF |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | 非公開 S3 を API Gateway + Lambda で配信 |
| WAF | ALB に関連付け | CloudFront に関連付け | REST API に関連付け(レートベース、マネージドルール、Bot Control common、IP セット、動的 IP 拒否) |
| DB | RDS for PostgreSQL(月 $21.0〜) | Aurora DSQL | Aurora DSQL(20 GB で月 $7.60〜) |
| DB の認証 | Secrets Manager のパスワード | IAM のトークン | IAM のトークン |
| フロントエンドと API のオリジン | 同じ(ALB) | 同じ(CloudFront) | 同じ(API Gateway)。CORS は要らない |
| サイドカー | ADOT Collector と GuardDuty のエージェント | なし(レイヤーと Lambda Protection) | なし(レイヤーと Lambda Protection) |
| 常時かかる費用 | 月 $240 を超える | 月 $25〜30 程度 | 月 $33〜37 程度(下の表) |
| 悪用時の費用の上限 | 固定費として把握できる | CloudFront の従量 | WAF のレートベースと IP 拒否、スロットリングで約 $456/月(データ転送 100 KB・1 DPU/req 前提。完全な上限ではない) |
| 国内限定 | 満たす | 満たさない | 満たす |
| 独自ドメインの HTTPS | 持てる(ACM 東京) | 持てる(ACM us-east-1) | 持てる(ACM 東京。API Gateway のリージョナルカスタムドメインで両方に使える) |

### 費用の目安(東京、2027-01-01 確認)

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
| CloudWatch アラーム | $0.10/アラーム・月 | 約 $1.00(10 本) | 同上 |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル | [料金ページ](https://aws.amazon.com/guardduty/pricing/)、Price List `AmazonGuardDuty`(2026-12-16) |
| 合計 | | 月 $33〜37 程度(GuardDuty の数ドルを含む) | |

固定費の大半は AMG、DSQL のストレージ、WAF である。悪用・大量アクセス時の 4 ケース(正常時・単一 IP・分散 IP・未使用時)と WAF を付けた場合の比較は、上の「費用の上限」にある。
serverless の構成との差は、CloudFront(Free プランで $0)が API Gateway(REST API、$4.25)・S3 の GET(約 $0.32)・WAF($7.90)に替わることである。静的配信を Lambda に通す分のリクエストと実行時間は、検証の規模では無料枠に収まる。
AMG を外して CloudWatch ダッシュボード(3 つまで無料)だけにすると、合計は月 $24〜28 程度に下がる。

## 検証項目

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| R1 | 経路と処理の場所が国内に固定される | API Gateway、S3、DSQL のエンドポイントの名前解決と、AWS のドキュメント上の所在を確認する | API Gateway と DSQL は東京のエンドポイントに解決され、文書でも東京と確認できる。S3 は Lambda からの `s3.ap-northeast-1.amazonaws.com` だけを使う | 未検証 |
| R2 | SPA が API Gateway 経由で開き、S3 は非公開である | API Gateway の URL で SPA を開く。S3 の URL を直接開く。S3 の Block Public Access の設定を見る | SPA が表示され、API 呼び出しが同一オリジンで通る(CORS なし)。S3 の直接アクセスは 403 になり、Block Public Access の 4 つが有効である | 未検証 |
| R3 | Lambda から DSQL に接続できる | VPC の外の Lambda から、公式の Go コネクタでプールを作り、注文を保存する | 接続でき、トークンの期限(15 分)と接続の上限(1 時間)を超えてもつながる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | ADOT の Lambda レイヤーで、X-Ray、AMP、CloudWatch Logs に送る | 3 つとも届き、アプリは送り先を知らない | 未検証 |
| R5 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| R6 | 使わない月の費用が 0 に近い | 何も呼ばない月の Cost Explorer を見る | 固定費が AMG($9)、DSQL のストレージ($7.60)、CloudWatch アラーム($1.00)、S3 の保存($0.03)、WAF($7.30)の約 $25 になる(GuardDuty を除く) | 未検証 |
| R7 | DB の中身がログに残らない | 注文を保存し、CloudWatch Logs に SQL や結果が出ていないかを見る | 中身が CloudWatch Logs に残らない。WAF ログにも `Authorization` と Cookie が残らない | 未検証 |
| R8 | WAF を API Gateway の REST API に関連付けられる | リージョナル Web ACL を REST API のステージに関連付ける | 関連付けられ、ブロックの動作を確かめられる。リージョナルエンドポイント(エッジ最適化ではない)で CloudFront を経由しない | 未検証(公式ドキュメントでは REST API は WAF の地域リソース。2027-01-01 確認) |
| R9 | 未認証のリクエストが拒否される | トークンなしで API を呼ぶ。`COGNITO_USER_POOLS` オーサライザーを `ANY /api/{proxy+}` に付ける | 401 になり、有効なトークン(ID トークン、スコープを付ける場合はアクセストークン)では通る | 未検証 |
| R10 | SPA のパスルーティングが動く | 静的配信の Lambda が、見つからないパスに `index.html` を返す(またはハッシュルーティングにする)。ブラウザで各パスを開く | どのパスでも画面が壊れずに開く | 未検証 |
| R11 | 東京以外のリージョンのエンドポイントを使っていない | 配信する SPA のビルド成果物と、Lambda の環境変数・コードにある URL を確かめる | API は `execute-api.ap-northeast-1.amazonaws.com`、S3 は Lambda の SDK が使う `s3.ap-northeast-1.amazonaws.com` だけで、`s3.amazonaws.com`(旧グローバルエンドポイント)を使っていない | 未検証 |
| R12 | 悪用されても WAF・スロットリング・費用の上限が効く | 静的配信と API の両方に、それぞれの rate(5 rps)を超えるリクエストを 1 分以上送る。単一 IP(各ルート 100 rps を 1 日)と、分散 IP(複数の送信元から各ルート 5 rps を 1 日)の両方を試す。Lambda の同時実行数(5)を超える負荷をかける。CloudWatch アラーム 10 本と AWS Budgets の通知を確かめる | 単一 IP は WAF のレートベースで約 200 リクエストを超えた分が `403` になり、API Gateway に届かない。WAF を通過した分は rate を超えると `429` になり、静的配信の初回読み込み(burst 20)は正常に通る。Lambda の Throttles が増え、API Lambda の ConcurrentExecutions が 5 を超えない。1 日の請求から 30 日分を計算し、分散 IP の概算(約 $456/月、静的 100 KB・1 DPU/req 前提)の範囲に収まる。`429` のリクエストが課金されるかどうかを請求で確かめる。アラームと Budgets の通知が届く | 未検証 |
| R13 | 静的配信のレスポンスサイズを抑えられている | 配信する全ファイルのサイズと gzip 後のサイズを集計する | 平均が 100 KB 以下で、1 ファイルが 1 MB 以下(同期の上限 6 MB 以内)。gzip 圧縮が有効になっている | 未検証 |
| R14 | Cognito のサインアップ悪用を防げる | セルフサインアップを無効にした状態で `SignUp` を呼ぶ。アプリクライアントの認証フローを確認する | `SignUp` が拒否され、管理者作成のユーザーだけがサインインできる。認証フローは `ALLOW_USER_SRP_AUTH` と `ALLOW_REFRESH_TOKEN_AUTH` だけである。サインアップを開く場合はユーザープールに WAF のレートベースルールを関連付ける | 未検証 |
| R15 | 予算とアラームのしきい値が実際の請求と合う | Budgets のしきい値を一時的に低くして通知を発生させる。アラームを手動で `ALARM` にする。`429` の課金有無を請求で見る | SNS(Slack)とメールに通知が届き、`EstimatedCharges` のアラームが us-east-1 で動く。`429` の課金有無の結果を記録し、必要なら計算を直す | 未検証 |
| R16 | WAF のレートベースとマネージドルールが動く | 1 つの IP から 5 分間に 200 回を超えるリクエストを送る。`AWSManagedRulesCommonRuleSet` の `SizeRestrictions_BODY`(8 KB 超のボディ)と `AWSManagedRulesAnonymousIpList` の `HostingProviderIPList` に当たるリクエストを送る。Bot Control のラベルを WAF ログで見る | 200 回を超えた分が `403` になり、`AWS/WAFV2` の `BlockedRequests` が増え、API Gateway の `4XXError` には数えない。正当な利用者がブロックされない(誤検知があれば Count に上書きする)。ボットのリクエストがブロックされる | 未検証 |
| R17 | 動的 IP 拒否リストの登録と解除が動く | 同じ IP からレートベースで繰り返しブロックさせる。DynamoDB の項目の `expiresAt` を過去にして、次の同期を待つ。Allow IP セットに入れた IP からもアクセスする | 閾値を超えた IP が 24 時間 Deny IP セットに入り、ブロックされる。期限切れの IP が同期後に IP セットから消え、再び通る。Allow リストの IP は Deny に入っていても通る。`UpdateIPSet` は 1 秒 1 回を超えない | 未検証 |
| R18 | WAF のログが最小化され、費用が抑えられている | WAF のロググループの中身と保持期間を見る。Block 以外のリクエストが出ていないこと、`Authorization` と Cookie が伏せられていることを確かめる | Block のリクエストだけが出力され、`Authorization` と Cookie が残らない。保持は 7 日。ログの取り込みと保存が月 $1 未満に収まる | 未検証 |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 を非公開(Block Public Access 全有効)で作り、SPA を置く | R1、R2、R11 |
| 3 | API Gateway の REST API を `endpointConfiguration.types = REGIONAL` で作り、静的配信の Lambda(`GET /`・`GET /{proxy+}`)と API の Lambda(`ANY /api/{proxy+}`)を Lambda プロキシ統合でつなぐ。Cognito はセルフサインアップを無効にして、`COGNITO_USER_POOLS` オーサライザーを API に付ける。リージョナルカスタムドメイン(ACM 東京)を設定する | R1、R2、R8、R9、R10、R11、R14 |
| 4 | リージョナル WAF の Web ACL(東京、スコープ `REGIONAL`)を作り、Allow IP セット、Deny IP セット、レートベースルール(300 秒・200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP)、Bot Control common を優先度順に置く。最初は Count で誤検知を確かめてから Block に切り替える。REST API のステージに関連付ける。WAF ログを Block のみ・保持 7 日・`Authorization` と Cookie を伏せて出力する | R8、R16、R18 |
| 5 | ステージ既定とルート単位のスロットリング(静的 5 rps・burst 20、API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、CloudWatch アラーム 10 本、AWS Budgets(月 $50・日 $5)を設定する | R12、R15 |
| 6 | 動的 IP 拒否リスト(DynamoDB の TTL、`record-blocked` と `sync-ipset` の Lambda、EventBridge の 5 分ごとのルール、CloudWatch Logs のサブスクリプションフィルタ)を作る | R17 |
| 7 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 8 | AMP と AMG を作り、メトリクスと画面を足す | R4、R6 |
| 9 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 10 | 何も呼ばない月の費用を測る | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。WAF の料金は 2027-02-01 に変わる。2027-01-31 までに構築する場合は旧料金($5/WebACL + $1/ルール + $0.60/100 万リクエスト、Bot Control common は $10/WebACL/月 + $1/100 万リクエスト)になる。
- WAF は API Gateway の HTTP API に付けられないことを公式ドキュメントで確認した(2027-01-01)。そのため REST API + リージョナル WAF に切り替えた(ADR-0009)。REST API はエッジ最適化が既定なので、`endpointConfiguration.types = REGIONAL` を明示する(既定のままだと CloudFront を経由する)。
- REST API にも JWT オーサライザーがあることを公式ドキュメントで確認した(2027-01-01)。今回は `COGNITO_USER_POOLS` オーサライザーを選ぶ。ID トークンとアクセストークンのどちらを使うかは、スコープの有無で決まる(R9 で確かめる)。
- WAF のレートベースルールの値(1 IP あたり 5 分で 200 回)、マネージドルールの上書き(CommonRuleSet の `SizeRestrictions_BODY`、Anonymous IP の `HostingProviderIPList`)、Bot Control common のブロックで正当な利用者が止まらないかは、最初は Count で様子を見て R16 で調整する。
- WAF のレートベースルールは厳密な上限ではなく、検知までに数分かかることがある。送信元 IP の集計は、プロキシやロードバランサーを経由すると最後のプロキシのアドレスになる。NAT や CGNAT で複数人が同じ IP を使う場合、200 回/5 分はその共有分に当たる。
- 動的 IP 拒否リストの閾値(5 分で 3 回、1 時間で 10 回、拒否 24 時間)と同期の間隔(5 分)は仮の値である。R17 の結果と通常時の利用量で調整する。IP セットは 10,000 CIDR まで(変更不可)、`UpdateIPSet` はアカウント・リージョンあたり 1 秒 1 回なので、件数が増えてもまとめて更新する。
- WAF のログは Block のみ・保持 7 日・`Authorization` と Cookie を伏せる設定にする。Block が多い攻撃では、ログの取り込み($0.76/GB)が増える(分散 IP の最悪で全件 2 KB なら約 $29.55/月)。新料金では 100 万リクエストあたり 500 MB まで基本料に含まれる。
- Slack への通知はグローバルサービス(Amazon Q Developer in chat applications)を通り、アジア太平洋(シンガポール)など東京以外でも処理される(ADR-0005)。通知に DB の中身や個人情報を入れない。運用通知も国内に限定する要件があるなら、SNS のメール通知(SES 東京)に替える。
- 静的配信の Lambda のパスルーティング(見つからないパスに `index.html` を返すか、ハッシュルーティングにするか)は R10 で確かめる。
- ルート単位スロットリングの値(静的 5 rps・burst 20、API 5 rps・burst 10)と予約同時実行数(各 5)は仮の値である。検証 R12 の結果と通常時の利用量で調整する。スロットリングは best-effort なので、厳密な上限にはならない。
- データ転送量には完全な上限がない。レスポンスサイズが大きいと、WAF とスロットリング中でも費用が増える(平均 100 KB で約 $456/月、1 MB で約 $1,786/月、6 MB で約 $9,173/月)。配信するファイルのサイズを小さく保つ。
- `429` のリクエストが API Gateway のリクエスト料の課金対象になるかは、公式ドキュメントに明記が見つからない。上の概算は課金されない前提で、課金される場合は API Gateway のリクエスト料に上限がなくなる(アカウント既定のスロットル 10,000 rps でも最大 約 $110,000/月)。検証 R12 で請求を確かめる。WAF のリクエスト料は、ブロックしたリクエストにもかかる。
- CloudWatch の `AWS/Billing`(`EstimatedCharges`)のメトリクスは us-east-1 にしかない。このアラームだけ us-east-1 に置く(利用者の通信やテレメトリは通らない)。置かない場合は Budgets の通知だけにする。
- Cognito の `ThrottleCount` のメトリクスのディメンション(カテゴリ)と、DSQL の `TotalDPU` のしきい値($1,000/時間)は構築時に実測して調整する。
- WAF を Cognito のユーザープールに付ける場合の料金は、API Gateway の WAF と同じく $0.01/時間/リソース(約 $7.30/月)+ $0.60/100 万リクエスト(2027-02-01 以降)。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。予約同時実行を 5 にすると、同時接続も 5 × 1〜3 本に抑えられる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- Cognito のユーザープールの認証フロー(ホストされた UI かカスタムの画面か)は、構築の 3 段階目で決める。検証ではセルフサインアップを無効にし、利用者は管理者が作る(ADR-0008)。

## 参考

- observability-security-stack(メインの構成のリポジトリ。docs/design.md がある)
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
