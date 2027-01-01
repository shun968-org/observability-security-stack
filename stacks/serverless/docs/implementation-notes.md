# 実装の結果(2027-01-01 追記)

この設計を、`terraform/`(ルートモジュール)と `examples/`(Go の API、React の SPA)に実装した。
設計書の決定を変えた箇所はない(悪用・大量アクセスへの対策は ADR-0007 と ADR-0008 で追加した)。実装で決めたことを次に記録する。

| 決めたこと | 内容 | 記録 |
| --- | --- | --- |
| Lambda のパッケージ | zip にして S3 のバケットに置く。Collector の設定も Terraform が同じバケットに書き、`OPENTELEMETRY_COLLECTOR_CONFIG_URI` で読む | [ADR-0004](adr/0004-deploy-lambda-from-s3-zip.md) |
| 認証 | 検証用に `X-User-Email` ヘッダと `AUTH_DEFAULT_EMAIL` を使う。認可のルールは ecs 構成と同じ | [ADR-0005](adr/0005-verify-with-header-auth.md) |
| SPA の配信 | ハッシュルーティング(`#orders` / `#users`)のまま配信し、CloudFront のパスごとのフォールバックを置かない | [ADR-0006](adr/0006-serve-spa-with-hash-routing.md) |
| 悪用・大量アクセスへの対策と費用の上限 | WAF のレートベースルール(IP 単位 5 分 200 回)、Lambda の予約同時実行 5、CloudFront と WAF のアラーム、AWS Budgets(月 $50)、CloudFront の定額プラン(Pro) | [ADR-0007](adr/0007-add-abuse-protection-and-cost-cap.md) |
| ボット対策とログの最小化 | WAF に Amazon IP reputation list と Bot Control(common-level)を追加、WAF ログは BLOCK だけにフィルタ、Lambda のリクエストごとの info ログをやめて Debug、ログの保持期間を 7 日に短縮 | [ADR-0008](adr/0008-add-bot-control-ip-reputation-and-log-minimization.md) |

## Terraform で作るもの

- S3 バケット 2 つ(フロントエンド、Lambda のパッケージと Collector の設定)。どちらもパブリックアクセスをブロックし、SSE-S3 で暗号化する
- CloudFront のディストリビューション 1 つ(OAC 2 つ: S3 用と Lambda 用。`/` は S3、`/api/*` は Function URL。セキュリティヘッダーのレスポンスヘッダーポリシー。PriceClass_200)
- Lambda の Function URL(`AWS_IAM`)と、CloudFront からの呼び出しを許可する `aws_lambda_permission` 2 つ
- Lambda 関数(`provided.al2023`、arm64、`bootstrap`、ADOT の Lambda レイヤー `aws-otel-collector-arm64-ver-1-166-0:1`、アクティブトレース)
- Aurora DSQL のクラスタ(削除保護は無効。検証後に `destroy` で消せるようにする)
- ACM の証明書(us-east-1)、DNS 検証、Route 53 のエイリアス A と AAAA レコード
- AWS WAF の Web ACL(scope は `CLOUDFRONT`、us-east-1、マネージドルール `AWSManagedRulesCommonRuleSet`・`AWSManagedRulesAmazonIpReputationList`・`AWSManagedRulesBotControlRuleSet`(common-level)とレートベースルール)と CloudWatch Logs へのログ出力(BLOCK だけを `logging_filter` で残す)
- Lambda の予約同時実行数(既定 5)
- AMP と AMG のワークスペース、AMG のロール
- CloudWatch Logs のロググループ(Lambda と WAF。保持期間は 7 日)
- SNS トピック 2 つ、Amazon Q Developer in chat applications の Slack チャンネル設定(ap-southeast-1)
- CloudWatch アラーム 7 つ(Lambda の Errors、Throttles、Aurora DSQL の TotalDPU、CloudFront の Requests・4xxErrorRate・5xxErrorRate、WAF の BlockedRequests)
- AWS Budgets(月 $50。実績 80%・100%、予測 100% で SNS に通知)
- GuardDuty の検知器と Lambda Protection(`LAMBDA_NETWORK_LOGS`)、EventBridge のルール

CloudFront の定額プラン(Pro)は、provider v6.75.0 の `aws_cloudfront_distribution` に引数がないため Terraform では設定しない。`apply` のあとにコンソールで選ぶ。

## 実装で分かったこと・設計書に追記する点

- Aurora DSQL は 1 つのトランザクションに DDL を 1 つだけ実行でき、DDL と DML を同じトランザクションに混ぜられない。
  また、トリガーと外部キーを使えない。マイグレーションは 1 ファイル 1 文にし、SQL の実行と `schema_migrations` への記録を別のトランザクションにした。
  `users.updated_at` はアプリが UPDATE の文で更新し、ユーザを消すときはアプリが `user_groups` も消す。
  ([Aurora DSQL の CloudWatch メトリクス](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/cloudwatch-monitoring.html)に、
  `AWS/AuroraDSQL` 名前空間の `TotalDPU` と `ClusterId` ディメンションがある。アラームはこれを使う)
- Aurora DSQL のクラスタのエンドポイントは、Terraform の `aws_dsql_cluster` が属性として出さないため、
  `identifier` から `<クラスタ ID>.dsql.<リージョン>.on.aws` を組み立てる。
- 招待メールは serverless 構成では送らない(`NoopInviteMailer`)。SES のドメイン検証を置いていないため、
  新規登録の応答の `invite_sent` は `false` になり、再送(`POST /api/users/{email}/invite`)は 502 を返す。
- 注文の保存先をメモリから Aurora DSQL に変えた(`orders` テーブル)。id は `gen_random_uuid()` で作る。
- Go の DB の計測には `github.com/exaring/otelpgx` を使い、SQL と結果はスパンの属性にもログにも載せない。
- `aws_dsql_cluster` の削除保護は既定で無効である。検証後に `terraform destroy` で消せるよう、明示的に `false` にしている。
- CloudFront のメトリクス(`AWS/CloudFront`)と、CloudFront に付ける WAF のメトリクス(`AWS/WAFV2`)は us-east-1 に出る。
  CloudWatch アラームは `provider = aws.us_east_1` で作り、CloudFront のディメンションには `DistributionId` と `Region = "Global"` を付ける。
  WAF の `BlockedRequests` は `WebACL`(Web ACL の `visibility_config` の `metric_name`)と `Rule = "ALL"` で引く。
- AWS Budgets の通知をアラームと同じ SNS トピックに送るため、トピックポリシーに `budgets.amazonaws.com` の発行を許す文を足した
  (条件は公式ドキュメントの例と同じ `aws:SourceAccount` と `arn:aws:budgets::<アカウント>:*`)。
- Lambda の予約同時実行は `reserved_concurrent_executions` で設定する。DSQL の最大接続数(`dsql_max_conns` = 2)と合わせて、
  同時接続は最大 5 × 2 = 10 本になる。
- Bot Control(common-level)は `managed_rule_group_statement` の `managed_rule_group_configs` に
  `aws_managed_rules_bot_control_rule_set { inspection_level = "COMMON" }` を書く(provider v6.75.0 のスキーマで確認)。
- WAF のログのフィルタは `aws_wafv2_web_acl_logging_configuration` の `logging_filter` で、`default_behavior = "DROP"`、
  `action_condition { action = "BLOCK" }` を `MEETS_ALL` で `KEEP` する。
- Go の API の認可の結果(`logAuthz`)と注文の保存(`order.Create`)のログは `slog.DebugContext` に下げた。
  既定のログレベル(Info)では出力しない。エラー(500 になる失敗、テレメトリを送り切れないとき、初期化の失敗)は残し、
  ログとトレースの紐付け(`trace_id`)も残す。

## 検証したこと(2027-01-01)

| 確かめたこと | コマンド | 結果 |
| --- | --- | --- |
| Terraform の書式 | `terraform fmt -check -recursive` | 成功 |
| Terraform の構文と参照 | `terraform init -backend=false && terraform validate` | 成功 |
| Go のビルドとテスト | Docker の `golang:1.27-bookworm` で `go build ./... && go vet ./... && go test ./...` | 成功 |
| Web のテストとビルド | `npm ci && npm test -- --run && npm run build` | 成功 |
| Go と Web の依存の向き | `scripts/check-go-layering.sh`、`scripts/check-web-layering.sh` | 成功 |
| ADR の書式 | `scripts/check-adr-format.sh docs/adr/*.md` | 成功 |
| 構成図の検証 | `post_process_drawio.py`、`validate_drawio.py`、`fix_step_badges.py` | VALIDATION PASSED |
| AWS への `apply` と検証項目 R1〜R11 | — | 未実施(AWS のリソースは作っていない) |
