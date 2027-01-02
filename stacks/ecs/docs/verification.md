# 検証項目

[design.md](design.md) の結論(仮説)を確かめる項目である。
確かめることの一覧は [design.md の「検証項目の一覧」](design.md#検証項目の一覧)にある。

結果の列は、検証のたびに埋める。

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| V1 | アプリを変えずに送り先を替えられる | Collector の設定だけを変え、トレースの送り先を X-Ray と、確認用のログ出力(`debug`)で切り替える。CloudWatch エージェントとも比べる | アプリのコードとイメージの差分がない | **合格(一部未実施)**: Collector の traces の送り先を `awsxray` → `debug` に切り替えて再デプロイし、API のイメージが `v0.2.0` のまま変わらないこと、Collector のログに `ResourceTraces … service.name=orders-api` が出ることを確認した。`awsxray` に戻して X-Ray への送信再開も確認(直近 2 分で 16 トレース)。CloudWatch エージェントは導入していないため比較は未実施 |
| V2 | テレメトリがリージョンの外に出ない | Cost Explorer で、使用タイプ `DataTransfer-Out` の増え方を見る | 監視による増加がない | **未検証(後日)**: Cost Explorer の当日データがまだ反映されないため(反映は最大 24 時間)。削除後に確認する |
| V3 | VPC エンドポイントだけで動く | NAT Gateway もパブリック IP もない状態で、タスクの起動(イメージの取得)、X-Ray、AMP、CloudWatch Logs への送信ができるかを見る。エンドポイントの費用を Cost Explorer で見る | 全部が届き、インターネットへは出られない。1 日の費用を表にできる | **合格(費用は後日)**: NAT Gateway なし、プライベートルートテーブルに `0.0.0.0/0` なし、タスクの ENI にパブリック IP なし、VPC エンドポイント 11 個(インターフェース型 10 種 + S3 ゲートウェイ型)が `available`。タスクの起動(ECR から取得)、X-Ray、AMP、CloudWatch Logs への送信がすべて動いた。費用の実測は V2・V9 と併せて後日(Cost Explorer の単価計算では 10 種 × 2 AZ で月 $204.40) |
| V4 | サンプリングで量を減らせる | サンプリング率を 100%、10%、1% に変え、X-Ray のトレースの件数と費用を比べる | 障害の調査に足りる率を決められる | **一部確認**: Collector の traces パイプラインに `probabilistic_sampler` を付けて計測し、件数を減らせることは確認した。100% は 50 リクエストで 50 トレース、10% は 100 リクエストで 6 トレース、1% は 300 リクエストで 1 トレースだった。設定は元に戻した。各 1 回の計測で件数が少なく、障害の調査に足りる率は決められていない。費用の比較も未実施 |
| V5 | 1 つの画面で調べられる | AMG で、エラー率の上昇(AMP)から X-Ray のトレース、CloudWatch Logs のログへたどる | 画面を移らずに原因の箇所まで行ける | **一部確認**: AMG にデータソース(AMP・AWS X-Ray・CloudWatch)とダッシュボードを作成し、AMP のパネル(注文件数・リクエスト数・5xx エラー率・p95 レイテンシ・DB クエリ数)に値が出ることを確認した([grafana-dashboard.png](verification/screenshots/grafana-dashboard.png))。CloudWatch の RDS CPU と ECS CPU は No data で、原因は未調査である(CloudWatch 側には、少なくとも RDS の CPU の値がある。アラームの通知に実測値が入っていた)。ALB 5xx も No data だが、この指標は 5xx が 1 件以上あるときだけ記録されるため、表示できるかは判断できない。エラー率からトレース、ログへたどる確認は記録がなく、未確認とする |
| V6 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | **合格**: 見本の検知 `Recon:EC2/Portscan`(Severity 5、リソース `i-99999999`)を CLI で作成・取得し、Slack への GuardDuty 通知を確認した([slack-guardduty-finding.png](verification/screenshots/slack-guardduty-finding.png))。検知の作成は 18:47:26、Slack の表示時刻は 18:47 で、1 分以内に届いた。CloudWatch アラームの通知も Slack に届いた([slack-cloudwatch-alarms.png](verification/screenshots/slack-cloudwatch-alarms.png))が、3 件とも正常(OK)への変化の通知である。異常(ALARM)の通知が届くことは未確認 |
| V7 | アプリのメトリクスの置き場所による費用の違い | AMP と EMF で、同じ指標を 1 日送る | 指標の数に対する費用を比べられる | **未実施**: 指示により実施しない(AMP に `orders_created_total` と `db_client_operation_duration_seconds_*` が届くことは確認済み) |
| V8 | GuardDuty のエージェントがタスクに与える影響 | ランタイム監視の有無で、タスクの起動時間とメモリを比べる | 影響を数値で示せる | **一部確認(後日)**: 有効時は起動 25〜38 秒、メモリ平均 API 約 66 MB・Web 約 59.5 MB。ランタイム監視を無効にしたときの API タスクはエージェントが付かず、起動 23.4 / 24.6 秒、メモリ平均約 32 MB だった。Web は無効化中に再デプロイする前に検知器が再作成されたため、無効時の値は未計測(後日確認) |
| V9 | 検証 1 回の費用 | `apply` から `destroy` までの費用を Cost Explorer で見る。AMG の利用者課金も含める | 1 回の費用を README に書ける | **未検証(後日)**: Cost Explorer の反映待ち。リソースは検証後に `terraform destroy` で削除した。確定値は後日 Cost Explorer で確認する |
| V10 | Web から API へトレースがつながる | Web の画面から API を呼ぶ(Web は呼び出しごとに `traceparent` を付け、クライアントスパンを `/otlp/v1/traces` から Web タスクの Collector へ送る。ADR-0014)。X-Ray か AMG で 1 つのトレースとして見えるかを見る | 1 つのトレースに Web(`orders-web`)と API(`orders-api`)のスパンが並ぶ | **合格**: X-Ray のトレース `1-ab4038b8-f35d24d8b841f91be7c2d846` で、Web の `HTTP PUT` スパンの子として `orders-api` スパンが並ぶことを確認した。curl に `traceparent` を付けて API を呼ぶ確認も行った(HTTP 200) |
| V11 | DB の動きも 1 つの画面で追える | 注文を作成し、X-Ray で API のスパンの下に DB のスパンが入るか、AMG で RDS のメトリクスと CloudWatch Logs にエクスポートしたログが見えるかを見る | 1 つのトレースに DB のスパンが並び、RDS のメトリクスとログが AMG で見える | **一部確認**: 注文作成のトレース `1-44b156e6-88b2442689f63c3f5c4421df` で、Web の `HTTP POST` → `orders-api` → DB のスパン 4 本が 1 つのトレースに並んだ(ADR-0015 の otelpgx 計装)。AMP に `orders_created_total{channel="web"}=1` と `db_client_operation_duration_seconds_*`、CloudWatch Logs に RDS のロググループがあることを確認した。注文はメモリ上のスライスに保存する実装のため、DB のスパンは同じリクエスト内の `users` / `user_groups` の照会である。RDS のメトリクスは AMG で No data(V5)、RDS のログを AMG で見る確認は記録がなく、どちらも未達 |
| V12 | DB のパスワードをローテーションできる | Secrets Manager のローテーションを実行し、その前後でアプリが DB に接続できるか、古いパスワードで接続できなくなるかを見る | ローテーション後もアプリは接続でき、古いパスワードは使えない | **不合格(コードは修正済み、AWS では再検証が必要)**: `aws secretsmanager rotate-secret` でローテーションし、`LastRotated` が 2027-01-01T19:43:49+09:00 に更新された。古いパスワードは `password authentication failed`、新しいパスワード(`sslmode=require`)では手元の psql から接続して `users = 2` を確認した。一方、API で確かめたのは既存の接続で動作を続けたことだけだった。当時の API はパスワードを起動時に 1 回しか読まず、`pgxpool` は既定で 1 時間ごとに接続を作り直すため、ローテーション後に張る接続は認証に失敗する。手元の PostgreSQL 18 で、修正前のコードは失敗し(SQLSTATE 28P01)、接続のたびにシークレットを読み直す修正後のコードは接続できることを確認した(ADR-0008) |
| V13 | DB の中身をログに残さずに調べられる | SSM Session Manager のポート転送で手元の psql から DB に接続する。その前後で CloudWatch Logs と S3 に DB の中身が出ていないかを見る。SSM のセッション記録に何が残るかも見る | 手元の画面で中身が見え、CloudWatch Logs と S3 に中身が残らない | **合格**: 踏み台(`bastion_enabled = true`)から SSM のポート転送で接続し、`users = 2` を確認した(`orders` テーブルは無し。注文はメモリ実装)。CloudWatch Logs にクエリ文・結果は無く、S3 は state バケットに tfstate があるだけ、SSM のセッション履歴はポート転送の記録だけだった。※ アプリのログには操作したユーザーの email(`actor_email` / `target_email`)が出る(DB の照会結果ではないが、別途確認事項) |

V3 は実務で効く。エンドポイントが 1 つ欠けると、そのサービスへの通信だけが黙って失敗する。
タスクが起動しない(ECR、S3 の欠け)、トレースだけ届かない(X-Ray の欠け)といった形で現れるため、1 つずつ確かめる。

## 画面キャプチャ

マスク済み・メタデータ除去済みの画面キャプチャを、検証項目ごとに併記する(元の一覧は [verification/README.md](verification/README.md))。

### V5: Grafana のダッシュボード

AMP の注文件数・リクエスト数・5xx エラー率・p95 レイテンシ・DB クエリ数と、CloudWatch の RDS / ECS / ALB のメトリクスを 1 つの画面に並べたもの。CloudWatch の 3 つのパネルは No data である(V5)。

![Grafana のダッシュボード](verification/screenshots/grafana-dashboard.png)

### V6: GuardDuty の検知結果と Slack 通知

GuardDuty の要約・検出結果の一覧・詳細(見本の検知 `Recon:EC2/Portscan`)。

![GuardDuty の要約](verification/screenshots/guardduty-summary.png)

![GuardDuty の検出結果一覧](verification/screenshots/guardduty-findings-list.png)

![GuardDuty の検出結果の詳細](verification/screenshots/guardduty-finding-detail.png)

Slack に届いた GuardDuty の検知結果と CloudWatch アラームの通知。

![Slack の GuardDuty 通知](verification/screenshots/slack-guardduty-finding.png)

![Slack の CloudWatch アラーム通知](verification/screenshots/slack-cloudwatch-alarms.png)

## 実施環境

- 2027-01-01、sandbox アカウントの東京リージョン(`ap-northeast-1`)。
- ドメインは管理アカウントで登録しているものを、サブドメイン(`app.<ドメイン>`)として sandbox アカウントに委任して使った。
- `terraform apply` で 118 リソースを作成(API・Web は `v0.2.0`)。検証後に `terraform destroy` で削除した。

## エビデンス

- 画面キャプチャ(マスク済み・メタデータ除去済み): [verification/README.md](verification/README.md)、[verification/screenshots/](verification/screenshots/)
- CLI の出力(マスク済み): [verification/cli-log.txt](verification/cli-log.txt)

## 検証で見つかり修正したもの

- Web のセキュリティグループに S3 への egress が無く、Web タスクが ECR のイメージを取得できなかった(PR #52)
- OIDC プロキシの `t4g.nano` で `dnf install squid` が OOM になり Squid が起動しなかった(PR #52)
- Web のトレース計装が無く V10 が確かめられなかった(ADR-0014、PR #52)
- DB の計装が無く V11 の DB スパンが出なかった(ADR-0015、PR #52)
- API が DB のパスワードを起動時にしか読まず、ローテーション後に張る接続が失敗する(V12)。接続のたびに読み直すように修正した
- 本番の `/logout` がローカル開発用のページを返す(Issue #51)。ALB にログアウトの機能はなく、Web の nginx で Cookie を消すように修正した(ADR-0016)。AWS 上での確認は残っている
