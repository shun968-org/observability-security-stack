# terraform: 国内限定のサーバーレス構成を Terraform で作る

[design.md](../docs/design.md) の構成を、1 つのルートモジュールで作る。個人のアカウントに短期間だけ作り、検証が終わったら消す前提である。
**まだ AWS にはデプロイしていない。** 確かめたのは `terraform validate`、`tflint`、`terraform test`(AWS に接続しないモック)までである。

## 作るもの

| ファイル | 内容 |
| --- | --- |
| `api_gateway.tf` | REST API(リージョナル)、ルート、Cognito オーサライザー、スロットリング、独自ドメイン、ACM 証明書(東京)、DNS |
| `cognito.tf` | ユーザープール(管理者だけがアカウントを作る)と SPA 用のクライアント(SRP だけ) |
| `waf.tf` | リージョナル Web ACL(ルール 7 つ)、IP セット 4 つ、Block だけのログ |
| `lambda.tf`、`iam.tf` | Lambda 4 つ(API、静的配信、record-blocked、sync-ipset)と、関数ごとの実行ロール |
| `denylist.tf` | 動的 IP 拒否リスト(DynamoDB、サブスクリプションフィルタ、5 分ごとのスケジュール) |
| `dsql.tf`、`s3.tf` | Aurora DSQL のクラスタ、非公開の S3 バケット 2 つ |
| `observability.tf` | AMP、Amazon Managed Grafana(`enable_grafana = false` で外せる) |
| `alarms.tf`、`budgets.tf`、`sns.tf`、`chatbot.tf` | アラーム 13 本、予算 2 つ、SNS、Slack への通知 |
| `guardduty.tf` | GuardDuty と Lambda Protection |

すべて東京(`ap-northeast-1`)に作る。例外は、概算料金のアラームとその SNS トピック(us-east-1)と、Slack の設定(ap-southeast-1)である(ADR-0005、ADR-0008)。

## ほかの構成との重なり

同じ AWS アカウントで ecs 構成や serverless 構成を使っていても、次の名前は重ならない。

| 項目 | 値 |
| --- | --- |
| state のキー | `serverless-jp/terraform.tfstate` |
| リソース名の接頭辞 | `obs-sec-jp` |
| ホスト名 | `<subdomain>.<hosted_zone_name>`(既定の `subdomain` は `jp`) |

**GuardDuty の検知器だけは重なる。** 1 つのアカウントのリージョンごとに 1 つしか作れないので、ecs 構成(と、あれば serverless 構成)を消してからデプロイする。

## 準備(人が用意するもの)

1. **ecs 構成の削除の確認。** `terraform destroy` が終わり、GuardDuty の検知器も残っていないこと。次の結果が空になる。

   ```sh
   aws guardduty list-detectors --region ap-northeast-1 --query DetectorIds
   ```

2. **Route 53 のパブリックホストゾーン**と、使うサブドメインに既存のレコードがないこと。
3. **state を置く S3 バケット。** ほかの構成のバケットを使ってよい。
4. **Lambda の同時実行の上限が 110 以上。** 2 つの関数に 5 ずつ予約する。公式ドキュメントに "You can reserve up to the **Unreserved account concurrency** value minus 100."([Configuring reserved concurrency](https://docs.aws.amazon.com/lambda/latest/dg/configuration-concurrency.html))とある。新しいアカウントは上限が小さいので、足りなければ Service Quotas で引き上げを申請するか、`enable_lambda_reserved_concurrency = false` で予約を外す(費用と DSQL への接続数を抑えるのはスロットリングだけになる)。

   ```sh
   aws lambda get-account-settings --region ap-northeast-1 --query AccountLimit
   ```

5. **請求アラートの有効化。** Billing の設定で 1 回だけ有効にする。"Before you can create an alarm for your estimated charges, you must enable billing alerts."([Create a billing alarm](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/monitor_estimated_charges_with_cloudwatch.html))
6. **Slack のワークスペースの認可**(Amazon Q Developer in chat applications のコンソール)と、ワークスペース ID、チャンネル ID。非公開のチャンネルには、先にアプリを招待する。
7. **IAM Identity Center** と、Grafana に入るユーザ。用意しないなら `enable_grafana = false` にする。
8. **最初の admin のメールアドレス。** コミットするファイルには書かない。
9. 手元の道具: Terraform 1.10 以上、AWS CLI v2、Docker、Node.js 22.12 以上、`zip`。

## デプロイ

`stacks/serverless-jp` で実行する。

1. Lambda のパッケージを作る。

   ```sh
   scripts/build-lambda.sh
   ```

2. 変数を入れる。`terraform.tfvars` はコミットしない。最初は `waf_managed_rules_mode = "count"` にする。

   ```sh
   cp terraform/terraform.tfvars.example terraform/terraform.tfvars
   ```

3. 適用する。費用がかかり始める。

   ```sh
   terraform -chdir=terraform init -backend-config="bucket=<state のバケット>"
   terraform -chdir=terraform plan -out=tfplan
   terraform -chdir=terraform apply tfplan
   ```

4. DB のスキーマ、API 用の DB ロール、最初の admin を用意する。

   ```sh
   INITIAL_ADMIN_EMAIL=<最初の admin の email> scripts/migrate.sh
   ```

5. SPA をビルドして置く。

   ```sh
   scripts/deploy-web.sh
   ```

6. 最初の admin の Cognito のアカウントを作る(次の節)。`terraform -chdir=terraform output -raw url` の URL を開き、仮パスワードでログインして新しいパスワードを決める。
7. 誤検知がないことを確かめたら、`waf_managed_rules_mode = "block"` に変えて、もう一度適用する(R16)。
8. Grafana を使うなら、IAM Identity Center のユーザをワークスペースに割り当てる。割り当てた人数で課金される。

## 利用者を増やす

Cognito(ログインできるか)と DB(何ができるか)の両方に登録する。

```sh
read -rp 'email: ' email
read -rsp '仮パスワード: ' password; echo
aws cognito-idp admin-create-user --region ap-northeast-1 \
  --user-pool-id "$(terraform -chdir=terraform output -raw cognito_user_pool_id)" \
  --username "$email" --temporary-password "$password" --message-action SUPPRESS \
  --user-attributes Name=email,Value="$email" Name=email_verified,Value=true
```

- 仮パスワードは 12 文字以上で、英大文字、英小文字、数字、記号を含める。3 日で切れる。本人には、メールや Slack ではない安全な方法で渡す。
- API は `email_verified` が真の利用者だけを認めるので、`email_verified=true` を必ず付ける。
- 2 人目からは、admin がユーザ管理の画面でロールも登録する(最初の admin は `scripts/migrate.sh` が登録する)。
- パスワードを忘れた利用者には、`admin-set-user-password`(`--permanent` を付けない)で新しい仮パスワードを設定する。
- やめさせるときは、ユーザ管理の画面で DB から消し、`admin-delete-user` で Cognito からも消す。

## 検証

項目と合格の基準は [verification.md](../docs/verification.md) にある。結果は同じ表に書く。短い期間で終わらせるために、次の順で進める。

| 日 | すること |
| --- | --- |
| 1 日目 | デプロイ。R1〜R5、R7〜R11、R13、R14 |
| 2 日目 | 負荷をかけずに 24 時間置く(R6 の元になる) |
| 3 日目 | `block` に切り替えて R12、R15〜R18。終わったら削除する |

- R6 と R15 の請求の数字は、削除の翌日以降に Cost Explorer で見る。消したあとでも見られる。
- Bot Control は `curl` もブロックする。コマンドで確かめるときは、自分の IP を `waf_allowed_ipv4_cidrs` に一時的に入れる。
- 動的 IP 拒否リスト(R17)の検証では、自分の IP が 24 時間拒否される。すぐに解除するには、DynamoDB の項目を消して次の同期(5 分以内)を待つ。

  ```sh
  aws dynamodb delete-item --region ap-northeast-1 \
    --table-name "$(terraform -chdir=terraform output -raw deny_table_name)" \
    --key '{"ip":{"S":"<自分の IP>"}}'
  ```

## 削除

1. 検証の結果を記録する。ログとメトリクスも一緒に消える。
2. すべて消す。S3 の中身、DB のデータ、Cognito の利用者も消え、元に戻せない。

   ```sh
   terraform -chdir=terraform destroy
   ```

3. 残りがないことを確かめる。どちらも空になる。

   ```sh
   terraform -chdir=terraform state list
   aws logs describe-log-groups --region ap-northeast-1 --log-group-name-prefix /aws/lambda/obs-sec-jp --query 'logGroups[].logGroupName'
   ```

   関数を消す直前の呼び出しで、ロググループが作り直されることがある。残っていたら `aws logs delete-log-group` で消す。
4. 翌日以降に Cost Explorer で、費用が止まったことを確かめる。

state のバケット、ホストゾーン、Slack の認可、IAM Identity Center、請求アラートの設定は、この構成の外で用意したものなので残る。

## 費用

3 日だけ作る場合の見込みは **約 $3〜4**、Grafana を使うと最大で **約 $13** である(2027-01-31 までの WAF の料金)。**見積もりであり、実測ではない。**
計算と前提は [abuse-and-cost.md](../docs/abuse-and-cost.md) の「短期間の検証にかかる費用の見込み」にある。

- 概算料金のアラーム($20)と予算(月 $50、日 $5)は、アカウント全体の費用で判定する。ecs 構成と同じ月にデプロイすると、適用した直後に鳴ることがある。その月の費用を見て、`estimated_charges_alarm_usd`、`monthly_budget_usd`、`daily_budget_usd` を上げる。
- どちらも通知だけで、課金は止めない。急いで止めるときは `lambda_reserved_concurrency` ではなく、`aws lambda put-function-concurrency --reserved-concurrent-executions 0` で 2 つの関数を止める。

## テスト

どれも AWS には接続しない。CI でも同じものを走らせる。

```sh
terraform init -backend=false
terraform fmt -check -recursive && terraform validate && tflint && terraform test
```

`terraform test` は provider をモックに替え、国内限定、認証、費用の上限の設定が崩れていないことを確かめる。`tests/fixtures/*.zip` は、そのときに Lambda のパッケージの代わりに使う空のファイルである。

## 変数

[variables.tf](variables.tf) に説明がある。必ず入れるのは `hosted_zone_name`、`slack_team_id`、`slack_channel_id` の 3 つである。
