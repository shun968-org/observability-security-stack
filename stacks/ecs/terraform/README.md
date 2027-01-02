# terraform: 監視と脅威検知の構成を Terraform で作る

## 何の練習か

[design.md](../docs/design.md) で決めた構成を、1 つのルートモジュールで作る。
ECS Fargate のタスク(Go の API と ADOT Collector のサイドカー)をプライベートサブネットに置き、
外への通信は VPC エンドポイントだけにする(NAT Gateway は置かない)。例外は、ALB の公開鍵を取るプロキシ 1 台への通信である(ADR-0013)。

- インターネットから届くのは ALB だけにし、セキュリティグループは許可のルールだけを対で書く。
- タスクの外への通信を、VPC エンドポイントと S3 のゲートウェイ型エンドポイントの 443 に絞る。API のタスクだけは、ALB の公開鍵を取るプロキシへの 3128 も許可する。
- OpenTelemetry のトレースを X-Ray、メトリクスを AMP に送り、AMG で見る。
- GuardDuty のランタイム監視で脅威を検知し、検知結果とアラームを Slack に通知する。
- DB のパスワードをコードに書かず、RDS と Secrets Manager に管理させる。

## 作るもの

- VPC 1 つ(`10.20.0.0/16`、2 つの AZ)
  - パブリックサブネット 2 つ(ALB 用)とインターネットゲートウェイ
  - プライベートサブネット 2 つ(タスク、RDS、VPC エンドポイント、踏み台用)
  - プライベートサブネットのルートテーブルには、インターネットへのルートを追加しない
- VPC エンドポイント
  - インターフェース型 7 種(X-Ray、AMP、CloudWatch Logs、ECR 2 種、Secrets Manager、SES)を 2 AZ に置く
  - 踏み台を使うとき(`bastion_enabled = true`)だけ、SSM の 3 種(`ssm`、`ssmmessages`、`ec2messages`)を足す
  - S3 のゲートウェイ型 1 つ(プライベートサブネットのルートテーブルに関連付ける)
- セキュリティグループ 7 つとルール(ALB、タスク、Web、DB、踏み台、VPC エンドポイント、ALB の公開鍵を取るプロキシ)
- ECR リポジトリ 2 つ(API 用と Web 用。タグはイミュータブル、ライフサイクルポリシー、push 時の基本スキャン)と、public.ecr.aws のプルスルーキャッシュ
- ECS クラスタ、タスク定義(API と ADOT Collector のサイドカー)、サービス(2 タスク)
- Web の ECS サービス(ADR-0005 の 2 つ目のサービス)
  - タスク定義(React の SPA を配る Web と ADOT Collector のサイドカー。0.25 vCPU・0.5 GB)、サービス(2 タスク)
  - タスクロールとタスク実行ロールは API と同じものを共有し、セキュリティグループは Web 用に分ける
- ALB とターゲットグループ(API 用と Web 用)、HTTPS(443)のリスナー
  - リスナーの既定のアクションで ALB の OIDC 認証(Google に直接)を行い、認証済みのリクエストだけを Web へ転送する
  - パスが `/api/*` のときは同じ OIDC 認証を通してから API へ、それ以外(`/`)は Web へ振り分ける
  - `/logout` と `/signed-out` だけは、認証を通さずに Web へ振り分ける(ADR-0016)
  - OAuth クライアントの ID とシークレットは Secrets Manager のシークレット(`obs-sec-stack/google-oauth`)から読み、このモジュールでは作らない(手作業で作る)
- ACM の証明書(ドメイン名、DNS 検証)、検証用の CNAME、ドメインを ALB に向けるエイリアス A レコード
- AWS WAF の Web ACL(マネージドルール 1 つ)と ALB への関連付け、ログの CloudWatch Logs への出力
- Amazon SES のドメイン検証(東京リージョン、Route 53 に検証用の TXT と DKIM の CNAME 3 件)と、タスクロールへの `ses:SendEmail` の許可(招待メール用。ADR-0012)
- RDS for PostgreSQL 1 台(`db.t4g.micro`、シングル AZ、非公開)
  - マスターパスワードは RDS が生成し、Secrets Manager に保管する(7 日ごとにローテーション)
- AMP のワークスペース 1 つと、AMG のワークスペース 1 つ
- CloudWatch Logs のロググループ(ECS のコンテナ、WAF)
- SNS トピック 2 つ(アラーム用、脅威検知用)と Amazon Q Developer in chat applications の Slack チャンネル設定
- CloudWatch アラーム 3 つ(ALB の 5xx、ECS の CPU、RDS の CPU)
- GuardDuty の検知器とランタイム監視(ECS on Fargate のエージェントの自動管理)
- EventBridge のルール(GuardDuty の検知結果を SNS に渡す)
- 踏み台の EC2 1 台(`bastion_enabled = true` のときだけ。プライベートサブネット、パブリック IP なし、SSM のポート転送用)
- ALB の公開鍵を取得するプロキシの EC2 1 台(`t4g.nano`、パブリックサブネット、パブリック IP あり)。Squid で `public-keys.auth.elb.<region>.amazonaws.com:443` への CONNECT だけを通す。API のタスクは `x-amzn-oidc-data` の署名を検証するためにここから鍵を取る(ADR-0013)

このモジュールに含めていないものは次のとおりである。

- アプリ用パスワードのローテーション Lambda。PostgreSQL のドライバを Lambda に同梱する必要があるため含めていない(検証 V12)。マスターパスワードは RDS が管理する。

通信の流れは次のとおりである。

```text
利用者 --(HTTPS 443)--> ALB(WAF)
                           |-- /api/* --(HTTP 8080)--> タスク(API + ADOT Collector) --(5432)--> RDS
                           |-- / ------ (HTTP 8080)--> タスク(Web + ADOT Collector)
                                                        |
                                                        +--(HTTPS 443)--> VPC エンドポイント --> X-Ray、AMP、CloudWatch Logs など
                                                        |
                                                        +--(HTTP 3128)--> プロキシ(パブリックサブネット) --(HTTPS 443)--> ALB の公開鍵
```

## 構成図

![ECS Fargate の API と RDS を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](images/architecture.png)

## ファイル構成

- `terraform.tf`: Terraform 本体と AWS provider のバージョン制約を定義する。
- `backend.tf`: state の保存先(S3 backend、`use_lockfile` によるロック)を定義する。バケット名は `init` の引数で渡す。
- `providers.tf`: AWS provider の設定(リージョン、`default_tags`)を定義する。Chatbot 用に別名 provider(`ap-southeast-1`)も置く。
- `main.tf`: AZ、アカウント ID、リージョン、S3 のプレフィックスリスト、AMI の data source を定義する。
- `locals.tf`: 名前の接頭辞、AZ、VPC エンドポイントの一覧、コンテナイメージ、Collector の設定を定義する。
- `variables.tf`: タスク数、ドメイン名、Slack の ID、踏み台の有無などを定義する。
- `network.tf`: VPC、サブネット、インターネットゲートウェイ、ルートテーブルを定義する。
- `endpoints.tf`: インターフェース型 7 種(踏み台を使うときは SSM の 3 種を足して 10 種)と S3 のゲートウェイ型の VPC エンドポイントを定義する。
- `security.tf`: 7 つのセキュリティグループ(ALB、タスク、Web、DB、踏み台、VPC エンドポイント、ALB の公開鍵を取るプロキシ)と許可のルールを定義する。
- `ecr.tf`: API 用の ECR リポジトリ、ライフサイクルポリシー、public.ecr.aws のプルスルーキャッシュを定義する。
- `iam.tf`: ECS のタスク実行ロールとタスクロール、AMG のロール、踏み台のロールを定義する。
- `database.tf`: DB サブネットグループ、パラメータグループ(タイムゾーンを UTC)、RDS for PostgreSQL を定義する。
- `alb.tf`: ALB、API のターゲットグループ、HTTPS のリスナー(OIDC 認証。既定は Web へ、`/api/*` は API へ振り分ける。`/logout` と `/signed-out` は認証なしで Web へ)、Google OAuth のシークレットの参照を定義する。
- `certificate.tf`: ACM の証明書、DNS 検証用の CNAME と検証を定義する。
- `dns.tf`: ホストゾーンの参照と、ドメインを ALB に向けるエイリアス A レコードを定義する。
- `email.tf`: 招待メールを送る Amazon SES のドメイン検証(TXT)と DKIM(CNAME)のレコードを定義する。
- `compute.tf`: ロググループ、ECS クラスタ、API のタスク定義とサービスを定義する。
- `web.tf`: Web 用の ECR リポジトリとライフサイクルポリシー、Web のターゲットグループ、タスク定義(Web と ADOT Collector のサイドカー)、サービスを定義する。
- `observability.tf`: AMP と AMG のワークスペースを定義する。
- `waf.tf`: WAF の Web ACL、ALB への関連付け、ログ出力を定義する。
- `sns.tf`: アラーム用と脅威検知用の SNS トピックとトピックポリシーを定義する。
- `chatbot.tf`: Slack チャンネル設定と、そのための IAM ロールを定義する。
- `alarms.tf`: CloudWatch アラーム 3 つを定義する。
- `guardduty.tf`: GuardDuty の検知器、ランタイム監視、EventBridge のルールとターゲットを定義する。
- `bastion.tf`: 踏み台の EC2 インスタンスを定義する(`count` で条件付き)。
- `oidc-proxy.tf`: ALB の公開鍵を取得するプロキシの EC2 インスタンスと、Squid の設定(起動時に実行するスクリプト)を定義する。
- `outputs.tf`: ALB の DNS 名、RDS の接続先、AMP・AMG の URL などを出力する。
- `terraform.tfvars.example`: 渡す必要がある変数の見本。
- `.terraform.lock.hcl`: `init` が選んだ provider のバージョンとハッシュを記録する。
  - 自動生成されるファイルで、手では編集しない。コミットする。
- `diagrams/architecture.drawio`: 構成図のソース。
- `images/architecture.png`: draw.io CLI で出力した画像。直接編集しない。

## AWS コンソールでの設定手順

同じものをコンソールで作る場合の手順である。リージョンは「東京」にする。

1. Route 53 でドメインを登録する(例: `example.link`)。登録すると、同じ名前のパブリックホストゾーンが自動作成される。
2. ACM でドメインの証明書をリクエストし(DNS 検証)、ホストゾーンに検証用の CNAME を登録して発行する。
3. VPC コンソールで VPC を作る(CIDR は `10.20.0.0/16`、DNS 解決と DNS ホスト名を有効)。
4. サブネットを 4 つ作る。
   - パブリック用: `10.20.0.0/24`、`10.20.1.0/24`(2 つの AZ)
   - プライベート用: `10.20.10.0/24`、`10.20.11.0/24`(2 つの AZ)
5. インターネットゲートウェイを作って VPC にアタッチし、パブリック用のルートテーブルに `0.0.0.0/0` のルートを追加する。
   プライベート用のルートテーブルにはルートを追加しない。
6. セキュリティグループを 7 つ作る(ALB、タスク、Web、DB、踏み台、VPC エンドポイント、ALB の公開鍵を取るプロキシ)。
   それぞれの既定のアウトバウンドを消し、次のルールを足す。
   - ALB: インバウンド 443 を `0.0.0.0/0` から。アウトバウンド 8080 をタスクと Web のグループへ、443 を `0.0.0.0/0` へ(Google の OIDC 認証のため)。
   - タスク: インバウンド 8080 を ALB のグループから。アウトバウンド 443 を VPC エンドポイントのグループと S3 のプレフィックスリストと VPC の CIDR(GuardDuty のエージェント用)へ、5432 を DB のグループへ、3128 をプロキシのグループへ。
   - Web: インバウンド 8080 を ALB のグループから。アウトバウンド 443 を VPC エンドポイントのグループと S3 のプレフィックスリストと VPC の CIDR(GuardDuty のエージェント用)へ。
   - DB: インバウンド 5432 をタスクのグループと踏み台のグループから。
   - 踏み台: インバウンドなし。アウトバウンド 5432 を DB のグループへ、443 を VPC エンドポイントのグループへ。
   - VPC エンドポイント: インバウンド 443 をタスクと Web のグループと踏み台のグループから。
   - ALB の公開鍵を取るプロキシ: インバウンド 3128 をタスクのグループから。アウトバウンド 443 を `0.0.0.0/0` へ。
7. VPC コンソールの「エンドポイント」で、インターフェース型を 7 種(X-Ray、AMP、CloudWatch Logs、ECR 2 種、Secrets Manager、SES)を 2 AZ に、S3 のゲートウェイ型をプライベート用ルートテーブルに関連付けて作る。SSM の 3 種は、踏み台を使うときだけ足す。
8. ECR で API 用と Web 用のリポジトリを作り、イメージを push する。ADOT Collector のイメージ用に、`ecr-public` のプルスルーキャッシュのルールを作る。
9. RDS で DB サブネットグループ(プライベート用サブネット 2 つ)を作り、PostgreSQL のデータベースを作る。
   インスタンスクラスは `db.t4g.micro`、パブリックアクセスは「なし」、セキュリティグループは DB 用、
   認証情報の管理は「AWS Secrets Manager で管理」を選び、CloudWatch Logs への PostgreSQL ログのエクスポートを有効にする。
10. IAM でロールを 4 つ作る。
   - ECS のタスク実行ロール(`AmazonECSTaskExecutionRolePolicy`)
   - タスクロール(`AmazonPrometheusRemoteWriteAccess`、`AWSXRayDaemonWriteAccess`、DB のシークレットの取得、検証済みドメインからの `ses:SendEmail`)
   - AMG のロール(信頼されたエンティティは `grafana.amazonaws.com`。CloudWatch、X-Ray、AMP の読み取り)
   - 踏み台のロール(`AmazonSSMManagedInstanceCore`)とインスタンスプロファイル
11. ECS でクラスタを作り、タスク定義を 2 つ作る(Fargate)。
    - API(0.5 vCPU・1 GB): コンテナは API(ポート 8080)と ADOT Collector の 2 つ。
      ALB が付けるヘッダの署名を検証するため(ADR-0013)、先にパブリックサブネットに EC2(`t4g.nano`、パブリック IP あり、プロキシのグループ)を 1 台作り、Squid で公開鍵のホストへの CONNECT だけを許可する(設定は `oidc-proxy.tf` の `user_data`)。
      API には環境変数 `ALB_ARN`(手順 12 で作る ALB の ARN)、`OIDC_KEYS_URL`、`OIDC_KEYS_PROXY` を渡す。`ALB_ARN` が空だと署名を検証しない。
    - Web(0.25 vCPU・0.5 GB): コンテナは Web(ポート 8080)と ADOT Collector の 2 つ。
    Collector の設定は環境変数 `AOT_CONFIG_CONTENT` で渡す。
12. ALB を作り、ターゲットグループ 2 つ(API 用と Web 用。HTTP 8080、`target_type = ip`)と HTTPS 443 のリスナー(手順 2 の証明書)を付ける。
    リスナーの既定のアクションは OIDC 認証のあと Web へ転送し、`/api/*` のルールは OIDC 認証のあと API へ転送する。`/logout` と `/signed-out` のルールは、認証なしで Web へ転送する。Route 53 でドメインのエイリアス A レコードを ALB に向ける。
    その後、ECS のサービスを 2 つ(API と Web)作り、どちらもプライベートサブネット 2 つ、それぞれのセキュリティグループ、パブリック IP なしで動かす。
13. WAF で Web ACL を作り、ALB に関連付ける。ログは `aws-waf-logs-` で始まる名前のロググループへ出力する。
14. AMP と AMG のワークスペースを作る。AMG のログインには IAM Identity Center を使う。
15. SNS トピックを 2 つ作り、CloudWatch と EventBridge から発行できるトピックポリシーを付ける。
    Amazon Q Developer in chat applications で Slack チャンネルを設定し、2 つのトピックを購読させる。
    - このサービスはグローバルで、コンソールは US East (Ohio)(`us-east-2`)、API のエンドポイントは `us-east-2`、`us-west-2`、`eu-west-1`、`ap-southeast-1` にしかない。東京にはない。
    - 先にコンソール(`us-east-2`)で「Configure new client」から Slack ワークスペースを認可しておく(この操作はコンソール専用)。Terraform は `ap-southeast-1` の別名 provider でチャンネル設定を作る。
    - 東京の SNS トピックは、別リージョンのチャンネル設定から購読できる。
16. CloudWatch アラーム 3 つ(ALB の 5xx、ECS の CPU、RDS の CPU)を作り、アラーム用トピックに通知する。
17. GuardDuty を有効にし、ランタイム監視の ECS on Fargate のエージェントの管理を有効にする。
    EventBridge のルール(`source = aws.guardduty`)を作り、脅威検知用トピックへ渡す。

## Terraform での実行手順

state は S3 backend に保存する(`backend.tf`)。まず state を置くバケットを用意する。

### state を置く S3 バケットを用意する

バケットはこのモジュールの外で先に作る。名前は全世界で一意にする。
次の例は AWS CLI で作る場合である(バージョニング、SSE-S3、パブリックアクセスのブロック、HTTPS 以外の拒否)。

```bash
STATE_BUCKET="obs-sec-stack-tfstate-<任意の文字列>"

aws s3api create-bucket --bucket "$STATE_BUCKET" --region ap-northeast-1 \
  --create-bucket-configuration LocationConstraint=ap-northeast-1
aws s3api put-bucket-versioning --bucket "$STATE_BUCKET" \
  --versioning-configuration Status=Enabled
aws s3api put-bucket-encryption --bucket "$STATE_BUCKET" \
  --server-side-encryption-configuration '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}'
aws s3api put-public-access-block --bucket "$STATE_BUCKET" \
  --public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
aws s3api put-bucket-policy --bucket "$STATE_BUCKET" --policy "{
  \"Version\": \"2012-10-17\",
  \"Statement\": [{
    \"Effect\": \"Deny\",
    \"Principal\": \"*\",
    \"Action\": \"s3:*\",
    \"Resource\": [\"arn:aws:s3:::${STATE_BUCKET}\", \"arn:aws:s3:::${STATE_BUCKET}/*\"],
    \"Condition\": {\"Bool\": {\"aws:SecureTransport\": \"false\"}}
  }]
}"
```

### 事前準備(Google OAuth と Secrets Manager のシークレット)

ALB の OIDC 認証に使う OAuth クライアントとシークレットは、Terraform の外で先に作る。
値はコードにもリポジトリにも書かない。

1. Google Cloud のコンソールで OAuth クライアント ID(アプリケーションの種類は「Web アプリケーション」)を作る。
   承認済みリダイレクト URI に `https://<ドメイン>/oauth2/idpresponse` を登録する。
   発行されたクライアント ID とクライアントシークレットを控える。
2. Secrets Manager にシークレットを作る(名前は `obs-sec-stack/google-oauth`、値は JSON)。

   ```bash
   aws secretsmanager create-secret --name obs-sec-stack/google-oauth \
     --secret-string '{"client_id":"<ID>","client_secret":"<SECRET>"}'
   ```

- シークレット名は `locals.tf` の `google_oauth_secret_name` と一致させる。
- Terraform は data source でこのシークレットを読むため、`apply` の前に作っておく必要がある。
- 値を変えるときは `aws secretsmanager put-secret-value` で更新する。

### 招待メール(Amazon SES)のサンドボックス解除

招待メールは Amazon SES で送る(ADR-0012)。`apply` すると、ドメインの検証用 TXT(`_amazonses.<ドメイン>`)と DKIM の CNAME 3 件が Route 53 に置かれ、検証が通ると `noreply@<ドメイン>` から送れるようになる。

- 新しいアカウントの SES はサンドボックスにあり、検証済みのアドレスにしか送れない。任意の Google アカウントへ送るには、SES のコンソール(東京)の「アカウントダッシュボード」から本番アクセスを申請し、承認を待つ
- ホストゾーンが Terraform を実行するアカウントと同じであれば、検証と DKIM のレコードは自動で作られる。別のアカウントの場合は、`aws_route53_record` の代わりに手でレコードを追加する

### state を S3 に置いて実行する

AWS の認証情報を設定したうえで、このディレクトリで実行する。

```bash
# ドメイン名、Slack のワークスペース ID とチャンネル ID は、コードにもリポジトリにも書かない。
# 環境変数(またはコミットしない terraform.tfvars)で渡す。
export TF_VAR_domain_name="example.link"
export TF_VAR_slack_team_id="T<ワークスペース ID>"
export TF_VAR_slack_channel_id="C<チャンネル ID>"
# 最初の admin ユーザのメールアドレス(Google アカウント)。users テーブルが空のときだけ使う。
export TF_VAR_initial_admin_email="admin@example.com"

terraform init -backend-config="bucket=${STATE_BUCKET}"
terraform plan
terraform apply
```

- 値は `TF_VAR_<変数名>` の環境変数で渡す(`terraform.tfvars` に書く場合はコミットしない。`.gitignore` で除外済み)。
- バケット名は `backend.tf` に書かず、`init` の `-backend-config` で渡す。
- すでにローカルの `terraform.tfstate` がある場合は、`terraform init -migrate-state -backend-config="bucket=${STATE_BUCKET}"` で S3 に移す。
- state のロックは `use_lockfile = true` で S3 の `<key>.tflock` を使う。DynamoDB のテーブルは要らない。
- Route 53 で登録したドメイン(同じ名前のパブリックホストゾーンがあること)と、Slack のワークスペース・チャンネルの ID が必要である。
- 証明書は ACM で DNS 検証で発行し、検証用の CNAME と ALB へのエイリアス A レコードも Terraform が作る。
- `apply` のあとに API と Web のイメージを ECR へ push し、ADOT Collector のイメージを手元から 1 回 pull する。済むまでは、ECS のタスクはイメージを取れずに止まる。

```bash
aws ecr get-login-password --region ap-northeast-1 | docker login --username AWS --password-stdin "$(terraform output -raw api_image | cut -d/ -f1)"
docker build -t "$(terraform output -raw api_image)" ../examples/otel-go
docker push "$(terraform output -raw api_image)"

docker build -t "$(terraform output -raw web_image)" ../examples/web
docker push "$(terraform output -raw web_image)"

# ADOT Collector のイメージをプルスルーキャッシュに取り込む(環境を作り直すたびに 1 回)
docker pull "$(terraform output -raw collector_image)"
```

- プルスルーキャッシュの最初の pull には、インターネットへの経路が要る。このスタックのタスクは VPC エンドポイントしか通れないので、最初の 1 回だけ手元から pull する。2 回目からは、タスクが ECR のエンドポイントを通して取れる。
  - 原文: "if you've configured Amazon ECR to use an interface VPC endpoint using AWS PrivateLink then you need to ensure the first pull has a route to the internet."([Pull through cache](https://docs.aws.amazon.com/AmazonECR/latest/userguide/pull-through-cache.html))
  - 取り込んでいないと、タスクは `CannotPullContainerError` の `not found` で止まる(2027-01-02 に確認)。
  - 取り込みで作られるリポジトリ(`ecr-public/aws-observability/aws-otel-collector`)は Terraform の state に入らない。`destroy` のあとに手で消す。

- API の Dockerfile は `examples/otel-go/Dockerfile` にある(マルチステージで、実行用は distroless)。
- ECR のタグはイミュータブルなので、`v0.1.0` を push したあとに同じタグでは push できない。
  API の新しいイメージは `api_image_tag` を、Web の新しいイメージは `web_image_tag` を `v0.2.0` などに変えて `apply` し、そのタグで push する。

### ベースイメージと依存の更新

- API のベースイメージ(`golang:1.27-bookworm`、`gcr.io/distroless/static-debian12:nonroot`)は、
  Dockerfile でダイジェストに固定している。更新するときは新しいダイジェストに差し替えて再ビルドし、
  新しいタグで push する。
- ADOT Collector のイメージは、`collector_image_tag`(既定 `v0.52.0`)でバージョンを固定している。
  新しいバージョンにするときは `collector_image_tag` を変えて `apply` する。
  プルスルーキャッシュは最初に取ったイメージを保持するため、同じタグの中身が差し替わることはない。
- **Dependabot**(`.github/dependabot.yml`)が、週 1 回、次の更新の PR を作る。
  - `examples/otel-go` の Go の依存(`go.mod`、`go.sum`)
  - `examples/otel-go` の Docker のベースイメージ(`Dockerfile`)
  - `examples/web` の npm の依存(`package.json`、`package-lock.json`)
  - `examples/web` の Docker のベースイメージ(`Dockerfile`)
  - `terraform` の AWS provider(`.terraform.lock.hcl`)
  - GitHub Actions のアクションのバージョン
- **SonarQube Cloud**(旧 SonarCloud)は、public リポジトリなら無料で使える。
  解析は `.github/workflows/sonarqube.yml` が行う。動かすには、リポジトリの設定で次を登録する。
  - Secret `SONAR_TOKEN`(SonarQube Cloud で発行するトークン)
  - Variables `SONAR_ORGANIZATION`(組織キー)、`SONAR_PROJECT_KEY`(プロジェクトのキー)
  - 3 つがそろっていないときは、ワークフローは何もせずに終わる。
- コンテナイメージの脆弱性は、ECR の push 時の基本スキャン(`scan_on_push`)で見る。
  Amazon Inspector による継続的なスキャンは入れていない。

- 踏み台は既定では作らない。DB の中身を調べるときだけ、次の手順で立ち上げる。

### RDS を Multi-AZ にする

`multi_az` 変数で切り替えられる。既定は `false`(シングル AZ)である。

```bash
# Multi-AZ にする(本番想定)
terraform apply -var multi_az=true

# シングル AZ に戻す(検証用)
terraform apply -var multi_az=false
```

- Multi-AZ では、別の AZ にスタンバイのインスタンスが作られる。RDS の費用は約 2 倍になる(`db.t4g.micro` で月約 $21 → 約 $42 前後)。
- Multi-AZ は DB だけの話である。VPC、サブネット、ALB、ECS のタスク、VPC エンドポイントは、常に 2 つの AZ に置く。
- `TF_VAR_multi_az=true` や `-var-file` でも渡せる。`plan` と `apply` に同じ値を渡す。

### 踏み台で DB の中身を調べる

手元の PC に AWS CLI、Session Manager プラグイン、`psql`、`jq` を入れておく。
踏み台はプライベートサブネットにあり、パブリック IP もインバウンドのルールもない。
接続は SSM Session Manager のポート転送だけで行う。

1. 踏み台を立ち上げる(`bastion_enabled = true` で、インスタンス 1 台と SSM の VPC エンドポイント 3 種が作られる)。

   ```bash
   terraform plan -var bastion_enabled=true
   terraform apply -var bastion_enabled=true
   ```

2. SSM Agent が Systems Manager に登録されるまで 1〜2 分待ち、`Online` になることを確かめる。

   ```bash
   BASTION_ID="$(terraform output -raw bastion_instance_id)"
   aws ssm describe-instance-information \
     --filters "Key=InstanceIds,Values=${BASTION_ID}" \
     --query 'InstanceInformationList[].PingStatus' --output text
   ```

3. ポート転送を開始する。output にそのまま実行できるコマンドが入っている。

   ```bash
   eval "$(terraform output -raw ssm_port_forward_command)"
   ```

   `Waiting for connections...` と出たら、このターミナルは開いたままにする。
   手元の `127.0.0.1` の `local_port`(既定 15432)が、踏み台から見た RDS の 5432 につながる。

4. 別のターミナルで接続する。パスワードは Secrets Manager から取る。

   ```bash
   export PGPASSWORD="$(aws secretsmanager get-secret-value \
     --secret-id "$(terraform output -raw db_master_secret_arn)" \
     --query SecretString --output text | jq -r .password)"
   psql -h 127.0.0.1 -p "$(terraform output -raw local_port)" -U postgres -d orders
   ```

5. 使い終わったら、ポート転送を止め(Ctrl-C)、踏み台を消す。

   ```bash
   terraform apply -var bastion_enabled=false
   ```

- インスタンスを停止(`aws ec2 stop-instances`)しただけでは、ルートボリュームの EBS の料金が残る。
  `bastion_enabled = false` で消せば料金は 0 になる(セキュリティグループと IAM ロールは無料)。
  踏み台だけが使う SSM の VPC エンドポイント 3 種も一緒に消える。
- 変数の渡し方は `-var` のほか、環境変数 `TF_VAR_bastion_enabled=true` や、`-var-file=bastion.tfvars` でもよい。
  どの方法でも、`plan` と `apply` に同じ値を渡す。値を渡さずに `apply` すると、既定の false で踏み台は消える。
- インスタンスを消すと、踏み台の `bastion_instance_id` と `ssm_port_forward_command` の output は表示されなくなる。
- 踏み台のルートボリュームは暗号化し、IMDSv2 を必須にしている。

## ロールと権限

ログインしたユーザは、アプリの `users` テーブルに登録したメールアドレスとロールで認可する。

- ロールは `admin`、`manager`、`operator`、`viewer` の 4 つで、1 人 1 ロールとする。
- ユーザは複数のグループに所属できる(`users` と `user_groups` の多対多)。権限の範囲は、自分が所属するグループを基準に決める。
- できること:
  - `viewer`: 閲覧(`GET /api/orders`)
  - `operator`: `viewer` に加えて、注文の作成(`POST /api/orders`)
  - `manager`: `operator` に加えて、自分が所属するグループを共有するユーザに対して次のことができる。
    - 共有グループのユーザの一覧(`GET /api/users`、共有グループのユーザのみ)
    - `viewer` / `operator` の範囲でのロール変更(`PUT /api/users/{email}`)
    - 自分も所属するグループからの除籍(`DELETE /api/users/{email}/groups/{group}`、対象が `viewer` / `operator` のときのみ。`admin` / `manager` と自分自身は不可)
  - `admin`: 全ユーザの一覧・ロール変更(`admin` / `manager` の付与も可)・未登録ユーザの登録、グループへの追加(`PUT /api/users/{email}/groups/{group}`)、任意のグループからの除籍(`DELETE /api/users/{email}/groups/{group}`)、ユーザの削除(`DELETE /api/users/{email}`、最後の `admin` は不可)
- 自分自身のロール変更と除籍は、どのロールでもできない。
- 除籍はグループのメンバーシップを消すだけで、ユーザ自体は消さない。
- `users` に登録のないメールアドレスでログインすると 403 になる。
- 最初の `admin` ユーザは、`users` テーブルが空のときだけ `TF_VAR_initial_admin_email` の値で投入される(グループなし)。
- ログアウトは画面の「ログアウト」を押す。Web の nginx が ALB の認証セッション Cookie を消し、認証なしの `/signed-out` へ移す(ADR-0016)。`/logout` を直接開くと確認の画面が出る。Google アカウントからはログアウトしない。

ユーザとロールを扱う API のパスは `/api/users` である。詳細は ADR-0010 を参照する。

## 確認

```bash
terraform output
aws ecs describe-services --cluster obs-sec-stack --services orders-api --query 'services[0].runningCount'
aws guardduty create-sample-findings --detector-id "$(terraform output -raw guardduty_detector_id)" --finding-types Recon:EC2/Portscan
```

- API の応答は、ALB に付けたドメイン(`terraform output -raw api_url`)で確認する。ALB の DNS 名(`*.elb.amazonaws.com`)で接続すると、証明書のドメインと一致せず TLS の検証に失敗する。パスは `/healthz` を使う。
- 未ログインでアクセスすると、ALB の OIDC 認証により Google のログイン画面へリダイレクトされる(302 で `accounts.google.com` へ向かう)。ブラウザで開いてログインすると、アプリの画面に届く。

  ```bash
  curl -sS -o /dev/null -D - "$(terraform output -raw api_url)/healthz"
  # ドメインの DNS をまだ ALB に向けていない場合は、名前解決だけ ALB に向ける
  curl -sS -o /dev/null -D - --resolve "<ドメイン>:443:<ALB の IP>" "$(terraform output -raw api_url)/healthz"
  ```

- `admin` でログインし、`PUT /api/users/{email}` で他のユーザのロールを変えられることを確かめる。`PUT /api/users/{email}/groups/{group}` でグループに追加でき、`DELETE /api/users/{email}/groups/{group}` で任意のグループから除籍できることを確かめる。
- `manager` でログインし、共有グループの `viewer` / `operator` のロールを `PUT /api/users/{email}` で変えられることを確かめる。`admin` / `manager` や共有しないグループのユーザを変えようとすると 403 になる。
- `manager` でログインし、共有グループの `viewer` を `DELETE /api/users/{email}/groups/{group}` で除籍できることを確かめる。`admin` / `manager`、自分自身、共有しないグループのユーザを除籍しようとすると 403 になる。
- ロール外の操作(例: `viewer` で `POST /api/orders` を呼ぶ、`operator` で `GET /api/users` を呼ぶ)は 403 になることを確かめる。
- 登録のないメールアドレスでログインすると 403 になることを確かめる。

- 直接タスクへは届かない。
- ECS のサービスの `runningCount` が 2 になることを確かめる。
- GuardDuty の見本の検知結果が Slack に届くことを確かめる。
- AMG の URL を開き、X-Ray、AMP、CloudWatch のデータソースを追加して 1 つの画面で見えることを確かめる。

## 片付け

```bash
terraform destroy
```

- RDS は最終スナップショットを取らずに削除する(検証用の設定)。
- プルスルーキャッシュが作った ECR のリポジトリは残るので、手で消す。

  ```bash
  aws ecr delete-repository --force --repository-name ecr-public/aws-observability/aws-otel-collector
  ```

- Terraform が作ったロググループ(ECS、WAF)は一緒に消える。AWS が自動で作る次の 2 つは残るので、手で消す。RDS のほうは保持期限がない。
  - `/aws/ecs/containerinsights/obs-sec-stack/performance`
  - `/aws/rds/instance/<RDS の識別子>/postgresql`
- state の S3 バケットはこのモジュールの外にあるので残る。不要なら、state のオブジェクト(`terraform/terraform.tfstate` と `.tflock`)を消してから、バケットを削除する。

## コスト

東京リージョンで 1 か月(730 時間)動かした場合の見込みである。
単価は 2026-12 の Price List(東京)による。前提は、既定の設定(`multi_az = false`、`bastion_enabled = false`)、AMG の Editor 1 人、検証の規模(月 100 万リクエスト、ログ 1 GB/月)である。

### 固定費(常時かかるもの)

| 項目 | 単価 | 月額の見込み |
| --- | --- | --- |
| インターフェース型 VPC エンドポイント 7 種 × 2 AZ | $0.014/エンドポイント・AZ・時間 | $143.08 |
| ECS Fargate(API: 0.5 vCPU・1 GB × 2 タスク) | vCPU $0.05056/時間、メモリ $0.00553/GB・時間 | $44.98 |
| ECS Fargate(Web: 0.25 vCPU・0.5 GB × 2 タスク、Collector 込み) | vCPU $0.05056/時間、メモリ $0.00553/GB・時間 | $22.49(1 タスク $11.25) |
| RDS for PostgreSQL(`db.t4g.micro`、20 GB、シングル AZ) | インスタンス $0.025/時間、gp3 ストレージ $0.138/GB・月 | $21.01(インスタンス $18.25 + ストレージ $2.76) |
| ALB | $0.0243/時間 | $17.74(LCU は別) |
| AMG(Editor 1 人) | $9/人・月 | $9.00 |
| WAF(WebACL $5、ルール 1 つ $1) | $5/WebACL、$1/ルール | $6.00(リクエストは別) |
| GuardDuty のランタイム監視(API 0.5 vCPU × 2 タスク + Web 0.25 vCPU × 2 タスク = 1.5 vCPU) | $2/vCPU・月(最初の 500 vCPU まで) | $3.00 |
| ALB の公開鍵を取るプロキシ(`t4g.nano`、パブリック IPv4、EBS 8 GB) | インスタンス $0.0054/時間、パブリック IPv4 $0.005/時間、gp3 $0.096/GB・月 | $8.36(インスタンス $3.94 + IPv4 $3.65 + EBS $0.77) |
| 小計 | | **約 $275.7** |

### 従量分(検証の規模での見込み)

| 項目 | 単価 | 月額の見込み |
| --- | --- | --- |
| ALB の LCU | $0.008/LCU・時間 | 1 ドル未満 |
| WAF のリクエスト | $0.60/100 万リクエスト | 1 ドル未満 |
| GuardDuty の CloudTrail イベント分析 | $4.72/100 万イベント | 数ドル |
| CloudWatch Logs(ECS、WAF のログ) | 取り込み $0.76/GB、保存 $0.033/GB・月 | 約 $1〜2 |
| CloudWatch アラーム 3 つ | $0.10/アラーム・月 | $0.30 |
| Secrets Manager(マスターパスワードのシークレット) | $0.40/シークレット・月 | $0.40(Google OAuth 用にもう 1 つ作るので $0.80) |
| ECR(API、Web と ADOT Collector のイメージ) | 保存 $0.10/GB・月。基本スキャン(`scan_on_push`)とプルスルーキャッシュは追加料金なし | 1 GB 未満なので $0.1 未満 |
| SNS、S3(state)、データ転送 | — | 1 ドル未満 |
| AMP | 最初の 40M サンプルと 10 GB が無料 | $0 |
| X-Ray | 最初の 10 万トレースが無料 | $0 |

### 合計

| 条件 | 月額の見込み |
| --- | --- |
| 既定(シングル AZ、踏み台なし) | **約 $281**(1 日あたり約 $9.4、1 時間あたり約 $0.38) |
| `multi_az = true`(RDS が Multi-AZ) | 約 $302(RDS が約 $21.0 → 約 $42.0) |
| `bastion_enabled = true`(踏み台を出している間だけ) | 約 $66 増(1 日あたり約 $2.2)。SSM のエンドポイント 3 種 × 2 AZ が $61.32、踏み台が約 $5 |

VPC エンドポイント($143.08)と常時起動のタスク(API $44.98、Web $22.49)の固定費が大半を占める。ALB の公開鍵を取るプロキシは 1 台だけで、月 $8.36 である(ADR-0013)。
検証が終わったら `terraform destroy` で消す。踏み台は使い終わったら `bastion_enabled = false` で消す。

コスト配分タグ(`Project`、`Exercise`)はまだ Activate していない。コストをタグで分けて見るために、後で設定する。
