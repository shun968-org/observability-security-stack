# 検証項目

[design.md](design.md) の結論(仮説)を確かめる項目である。
確かめることの一覧は [design.md の「検証項目の一覧」](design.md#検証項目の一覧)にある。

結果の列は、検証のたびに埋める。

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| V1 | アプリを変えずに送り先を替えられる | Collector の設定だけを変え、トレースの送り先を X-Ray と、確認用のログ出力(`debug`)で切り替える。CloudWatch エージェントとも比べる | アプリのコードとイメージの差分がない | **合格(一部未実施)**: Collector の traces の送り先を `awsxray` → `debug` に切り替えて再デプロイし、API のイメージが `v0.2.0` のまま変わらないこと、Collector のログに `ResourceTraces … service.name=orders-api` が出ることを確認した。`awsxray` に戻して X-Ray への送信再開も確認(直近 2 分で 16 トレース)。CloudWatch エージェントは導入していないため比較は未実施 |
| V2 | テレメトリがリージョンの外に出ない | Cost Explorer で、使用タイプ `DataTransfer-Out` の増え方を見る | 監視による増加がない | **不明**: 1 月 1 日に、ほかのリージョンへ約 40 KB の転送があった(ALB から us-east-1 へ約 22 KB、us-west-1 へ約 5.5 KB、RDS から ap-northeast-3 へ約 12 KB)。使用タイプは ELB と RDS のもので、X-Ray、AMP、CloudWatch Logs の名前のものはない。監視による増加を示すものは見つからないが、出どころを特定できていないので合格にはしない。調べたことは[再検証の V2](#v2-リージョンの外への転送)に書いた |
| V3 | VPC エンドポイントだけで動く | NAT Gateway もパブリック IP もない状態で、タスクの起動(イメージの取得)、X-Ray、AMP、CloudWatch Logs への送信ができるかを見る。エンドポイントの費用を Cost Explorer で見る | 全部が届き、インターネットへは出られない。1 日の費用を表にできる | **合格(費用は後日)**: NAT Gateway なし、プライベートルートテーブルに `0.0.0.0/0` なし、タスクの ENI にパブリック IP なし、VPC エンドポイント 11 個(インターフェース型 10 種 + S3 ゲートウェイ型)が `available`。タスクの起動(ECR から取得)、X-Ray、AMP、CloudWatch Logs への送信がすべて動いた。費用の実測は V2・V9 と併せて後日(Cost Explorer の単価計算では 10 種 × 2 AZ で月 $204.40) |
| V4 | サンプリングで量を減らせる | サンプリング率を 100%、10%、1% に変え、X-Ray のトレースの件数と費用を比べる | 障害の調査に足りる率を決められる | **件数は合格、費用の比較は未実施**: 2027-01-02 に各 1 回計測した。100% は 1,001 件を送って 1,001 件、10% は 3,000 件で 305 件(10.2%)、1% は 6,000 件で 60 件(1.0%)が X-Ray に届いた([画面](verification/screenshots/2027-01-02/grafana-xray-sampling.png))。1% では、100 回に 1 回しか起きない失敗は 1 万回に 1 件しか残らない。この構成の規模(月 100 万リクエスト)では 100% で月 100 万トレース、10% で 10 万トレースになり、10% なら無料枠に収まる |
| V5 | 1 つの画面で調べられる | AMG で、エラー率の上昇(AMP)から X-Ray のトレース、CloudWatch Logs のログへたどる | 画面を移らずに原因の箇所まで行ける | **合格**: 2027-01-02 に、API の 500 を 40 件起こし、Grafana の中だけで、エラー率のパネル → 失敗したトレース → 同じ `trace_id` のアプリのログとたどり、原因の SQL のエラー(`relation "users" does not exist`)まで行けた([画面](#v5-エラー率からトレースログへ))。前回 No data だった RDS CPU、ECS CPU、ALB 5xx も表示できた。前回の No data の原因は、当時のダッシュボードの定義が残っていないので特定できない。同じ表示になる条件は[再検証の V5](#v5-no-data-になる条件)に書いた。確認の途中で、メトリクスの値が実際より大きく出る不具合を見つけて直した([下の節](#見つけて直した不具合-メトリクスの値が大きく出る)) |
| V6 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | **合格**: 見本の検知 `Recon:EC2/Portscan`(Severity 5、リソース `i-99999999`)を CLI で作り、1 分以内に Slack に届いた(2027-01-01。[slack-guardduty-finding.png](verification/screenshots/slack-guardduty-finding.png))。CloudWatch アラームの異常(ALARM)の通知は 2027-01-02 に 1 回確かめた。ALB に 503 を 20 件返させ、実際の指標でアラームが 13:06:56 に ALARM になり、Slack に 13:07 に届いた([slack-alarm.png](verification/screenshots/2027-01-02/slack-alarm.png))。`set-alarm-state` は使っていない |
| V7 | アプリのメトリクスの置き場所による費用の違い | AMP と EMF で、同じ指標を 1 日送る | 指標の数に対する費用を比べられる | **未実施**: 指示により実施しない(AMP に `orders_created_total` と `db_client_operation_duration_seconds_*` が届くことは確認済み) |
| V8 | GuardDuty のエージェントがタスクに与える影響 | ランタイム監視の有無で、タスクの起動時間とメモリを比べる | 影響を数値で示せる | **合格**: 2027-01-02 に、同じタスク定義の Web タスクを、有効と無効で 8 回ずつ起動して比べた。起動時間の中央値は有効 18.8 秒、無効 15.6 秒(差 3.2 秒)。メモリの中央値は有効 55.8 MB、無効 24.6 MB(差 31.2 MB)で、差のほとんどは GuardDuty のエージェントのコンテナ(平均 29.8 MB)である([画面](verification/screenshots/2027-01-02/grafana-guardduty-memory.png))。API のタスクの前回の値(有効 約 66 MB、無効 約 32 MB)とも向きが合う |
| V9 | 検証 1 回の費用 | `apply` から `destroy` までの費用を Cost Explorer で見る。AMG の利用者課金も含める | 1 回の費用を README に書ける | **未検証(後日)**: Cost Explorer の反映待ち。リソースは検証後に `terraform destroy` で削除した。確定値は後日 Cost Explorer で確認する。2 回目(2027-01-02)の見方は[下](#v9-翌日以降に-cost-explorer-で確かめること)に書いた |
| V10 | Web から API へトレースがつながる | Web の画面から API を呼ぶ(Web は呼び出しごとに `traceparent` を付け、クライアントスパンを `/otlp/v1/traces` から Web タスクの Collector へ送る。ADR-0014)。X-Ray か AMG で 1 つのトレースとして見えるかを見る | 1 つのトレースに Web(`orders-web`)と API(`orders-api`)のスパンが並ぶ | **合格**: X-Ray のトレース `1-ab4038b8-f35d24d8b841f91be7c2d846` で、Web の `HTTP PUT` スパンの子として `orders-api` スパンが並ぶことを確認した。curl に `traceparent` を付けて API を呼ぶ確認も行った(HTTP 200) |
| V11 | DB の動きも 1 つの画面で追える | 注文を作成し、X-Ray で API のスパンの下に DB のスパンが入るか、AMG で RDS のメトリクスと CloudWatch Logs にエクスポートしたログが見えるかを見る | 1 つのトレースに DB のスパンが並び、RDS のメトリクスとログが AMG で見える | **合格**: 注文作成のトレース `1-44b156e6-88b2442689f63c3f5c4421df` で、Web の `HTTP POST` → `orders-api` → DB のスパン 4 本が 1 つのトレースに並んだ(2027-01-01。ADR-0015 の otelpgx 計装。注文はメモリに保存するので、DB のスパンは `users` / `user_groups` の照会である)。2027-01-02 に、RDS の CPU([画面](verification/screenshots/2027-01-02/grafana-rds-cpu.png))と、CloudWatch Logs にエクスポートした PostgreSQL のログ([画面](verification/screenshots/2027-01-02/grafana-rds-log.png))が AMG で見えることを確かめた |
| V12 | DB のパスワードをローテーションできる | Secrets Manager のローテーションを実行し、その前後でアプリが DB に接続できるか、古いパスワードで接続できなくなるかを見る | ローテーション後もアプリは接続でき、古いパスワードは使えない | **合格**: 2027-01-02 13:03:50 にローテーションが終わった後、API の 2 タスク(13:02 に開始)を再起動せずに 1 時間待った。14:04:23 と 14:04:27 に DB への新しい接続が 1 本ずつ張られ(`pg_stat_activity` の `backend_start`)、DB を読む `/api/users` は 30 回とも 200 だった。API のログの `28P01` と、API と RDS のログの `password authentication failed` は 0 件だった。古いパスワードで接続できないことは 2027-01-01 に確かめた。その時点のコードはパスワードを起動時にしか読まず不合格だったので、接続のたびに読み直すように直している(ADR-0008) |
| V13 | DB の中身をログに残さずに調べられる | SSM Session Manager のポート転送で手元の psql から DB に接続する。その前後で CloudWatch Logs と S3 に DB の中身が出ていないかを見る。SSM のセッション記録に何が残るかも見る | 手元の画面で中身が見え、CloudWatch Logs と S3 に中身が残らない | **合格**: 踏み台(`bastion_enabled = true`)から SSM のポート転送で接続し、`users = 2` を確認した(`orders` テーブルは無し。注文はメモリ実装)。CloudWatch Logs にクエリ文・結果は無く、S3 は state バケットに tfstate があるだけ、SSM のセッション履歴はポート転送の記録だけだった。※ アプリのログには操作したユーザーの email(`actor_email` / `target_email`)が出る(DB の照会結果ではないが、別途確認事項) |

V3 は実務で効く。エンドポイントが 1 つ欠けると、そのサービスへの通信だけが黙って失敗する。
タスクが起動しない(ECR、S3 の欠け)、トレースだけ届かない(X-Ray の欠け)といった形で現れるため、1 つずつ確かめる。

## 再検証(2027-01-02)

前回に確かめきれなかった項目を、環境を作り直して確かめた。手順と合格の基準は[計画](verification/plan-2027-01-02.md)、
コマンドと出力は [cli-log-2027-01-02.txt](verification/cli-log-2027-01-02.txt) にある。時刻は日本時間である。

検証項目の表にないものの結果は次のとおり。

| 確かめたこと | 結果 |
| --- | --- |
| ALB 5xx が記録され、表示されるか | **合格**: ターゲットのない一時的な振り分け先で、ALB に 503 を 20 件と 48 件返させた。CloudWatch の `HTTPCode_ELB_5XX_Count` と Grafana の表示が、送った数と合った([画面](verification/screenshots/2027-01-02/grafana-alb-5xx.png)) |
| ALB の OIDC ヘッダの検証(ADR-0013) | **合格**: 踏み台からタスクの 8080 へ直接送って比べた(各 1 回)。本物のヘッダは 200。ヘッダなし、`alg=none`、署名の削除、クレームの改変、別の鍵の署名、`signer` の不一致、期限切れの 7 つはすべて 401。ブラウザが付けた偽の `x-amzn-oidc-data` は、ALB が本物で上書きした |
| 公開鍵を取るプロキシ(ADR-0013) | **合格**: 公開鍵のホストの 443 だけが通り、ほかの宛先(`example.com`、別リージョンの公開鍵)とほかのポート(80、8443)は 403 になった。プロキシを止めると、鍵を覚えたタスクは 200 のまま、新しいタスクは 401 になった。起動し直すと新しいタスクも 200 に戻った |
| `/logout`(Issue #51、ADR-0016) | **合格**: 修正前は、AWS 上でもローカル開発用のページが出て、その後も `/api/me` が 200 だった。修正後(`3aab872`)は、セッションの Cookie が消え、直後の `/api/me` は Google への 302 になった。別のオリジンからの POST は 403 だった。1 回目は、ブラウザに残った修正前の画面を使っていて失敗した。読み直した後の 1 回で確かめた |
| SSM のエンドポイント 3 種の切り替え(ADR-0009) | **合格**: `bastion_enabled = false`(12:54〜13:19)では 3 種がなく、アプリは動いた。`true`(13:21〜)では 3 種ができ、踏み台のポート転送で psql から DB に接続できた |

### V2: リージョンの外への転送

Cost Explorer では、1 月 1 日に次の転送があった。

| 向き | 量 | 操作名 |
| --- | --- | --- |
| ALB → us-east-1 | 送信 21.99 KB、受信 11.71 KB | `LoadBalancing-PublicIP-Out` / `-In` |
| ALB → us-west-1 | 送信 5.51 KB、受信 2.44 KB | `LoadBalancing-PublicIP-Out` / `-In` |
| RDS → ap-northeast-3 | 送信、受信とも 12.32 KB | `Not Applicable` |

- **ALB の分**: ALB はインターネットに公開しているので、ほかのリージョンの AWS 上にある送信元へ応答を返した可能性がある。ただし、1 月 1 日の WAF のログは残っておらず、裏付けはない。1 月 2 日の WAF のログ(13:33 まで、送信元の IP 10 個)には、AWS の IP からのリクエストはなかった。
- **RDS の分**: 不明である。大阪リージョンに自動バックアップの複製はなく、CloudTrail にも複製を始めた記録はない。

### V5: No data になる条件

同じ時間帯に、問い合わせの条件を 1 つずつ変えて比べた。次の条件では、エラーは出ずに系列が空になる。

| パネル | 空になる条件 | 値が出る条件 |
| --- | --- | --- |
| RDS CPU | 環境を作り直す前の識別子、識別子の接頭辞だけ、リージョンが `us-east-1` | 今の識別子、東京 |
| ECS CPU | リージョンが `us-east-1`、`ServiceName` がタスク定義の名前、`ClusterName` がない | `ClusterName` と `ServiceName`(`orders-api`)の両方、東京 |

![左は空になる条件、右は値が出る条件](verification/screenshots/2027-01-02/grafana-nodata-causes.png)

作り直すと変わる識別子(RDS、ALB)は、ダッシュボードでは `*` にした。定義は [grafana/dashboard.json](../grafana/dashboard.json) に残した。

### V5: エラー率からトレース、ログへ

DB の `users` テーブルの名前を 14:13:15 から 14:14:02 まで変え、API に 500 を 40 件返させた。

1. エラー率が上がる。

   ![5xx エラー率](verification/screenshots/2027-01-02/trace-1-error-rate.png)
2. その時間帯の失敗したトレースを開く。

   ![エラーになったトレースの一覧](verification/screenshots/2027-01-02/trace-2-error-traces.png)
3. トレースの ID を押す。失敗したのは DB の呼び出しだと分かる。

   ![失敗したトレース](verification/screenshots/2027-01-02/trace-3-trace.png)
4. 同じ `trace_id` のログに、SQL のエラーが出ている。

   ![同じ trace_id のアプリのログ](verification/screenshots/2027-01-02/trace-4-log.png)

修正前は、500 のログに `trace_id` がなく、3 から 4 へ進めなかった。ログに `trace_id` を付けた。

### 見つけて直した不具合: メトリクスの値が大きく出る

API の 2 つのタスクが、AMP の同じ系列に、別々のカウンタの値を交互に書いていた(`orders_created_total` が 3、2、3、2 と行き来する)。
`rate` と `increase` は値が下がるとリセットとみなすので、リクエスト数や注文件数が実際より大きくなる。

タスクごとに違う `service.instance.id` を付け、系列を分けた(AMP では `instance` ラベルになる)。

| | 実際の注文 | 画面の「注文件数(5 分)」 |
| --- | --- | --- |
| 修正前(13:23〜13:34) | 0 件 | 約 30 件([画面](verification/screenshots/2027-01-02/grafana-orders-before.png)) |
| 修正後(14:17:45〜) | 10 件 | 約 11 件([画面](verification/screenshots/2027-01-02/grafana-orders-after.png)) |

修正後の 1 件の差は、`increase` が集計の範囲の端を補って計算するためである([Prometheus の `increase`](https://prometheus.io/docs/prometheus/latest/querying/functions/#increase))。

### V6: Slack の ALARM の通知

![Slack に届いた ALARM の通知](verification/screenshots/2027-01-02/slack-alarm.png)

同じ名前のアラームの通知が前にあると、新しい投稿ではなく、前の投稿へのスレッドの返信として届き、元の投稿の「Latest Update」が書き換わる。
今回は前日の投稿に付いたので、チャンネルを流し見していると見落としやすい。

![元の投稿の Latest Update](verification/screenshots/2027-01-02/slack-alarm-parent.png)

### V9: 翌日以降に Cost Explorer で確かめること

2 回目の環境は、UTC では 2027-01-02 の 03:42 から 05:28 まで動いた。2027-01-04 以降に、2027-01-02 の 1 日分を使用タイプ別に見る。

| 使用タイプ | 期待する値 |
| --- | --- |
| `APN1-VpcEndpoint-Hours` | 約 40 時間($0.56)。7 種 × 2 AZ × 2 時間と、SSM の 3 種 × 2 AZ × 2 時間(1 時間未満は切り上げ) |
| `APN1-Fargate-vCPU-Hours:perCPU`、`APN1-Fargate-GB-Hours` | 単独で起動した検証用のタスクの分だけ、サービスの 4 タスクの分より多い |
| `APN1-Grafana:FreeTrialUser` | 1 月 1 日と同じく $0 |
| `APN1-USE1-AWS-Out-Bytes`、`APN1-USW1-AWS-Out-Bytes` | 出どころが AWS 上からのアクセスなら、WAF のログに AWS の IP がなかったこの日は 0 に近い。V2 の手がかりになる |
| 環境を消した後(2027-01-03 以降) | このスタックの使用タイプは、残っているホストゾーンを除いて 0 |

## 画面キャプチャ(2027-01-01)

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

2027-01-01 と 2027-01-02 の 2 回、環境を作って検証した。

- 2027-01-01、sandbox アカウントの東京リージョン(`ap-northeast-1`)。
- ドメインは管理アカウントで登録しているものを、サブドメイン(`app.<ドメイン>`)として sandbox アカウントに委任して使った。
- `terraform apply` で 118 リソースを作成(API・Web は `v0.2.0`)。検証後に `terraform destroy` で削除した。
- 2027-01-02 は 12:42:15 から 12:54:34 に `terraform apply` で作り、14:19:16 から 14:28:07 に `terraform destroy` で 121 リソースを削除した。API は `v0.3.0`(メトリクスの修正後は `v0.4.0`)、Web は `v0.3.0`(`/logout` の修正後は `v0.4.0`)。

## エビデンス

- 画面キャプチャ(マスク済み・メタデータ除去済み): [verification/README.md](verification/README.md)、[verification/screenshots/](verification/screenshots/)
- CLI の出力(マスク済み): [2027-01-01](verification/cli-log.txt)、[2027-01-02](verification/cli-log-2027-01-02.txt)

## 検証で見つかり修正したもの

- Web のセキュリティグループに S3 への egress が無く、Web タスクが ECR のイメージを取得できなかった(PR #52)
- OIDC プロキシの `t4g.nano` で `dnf install squid` が OOM になり Squid が起動しなかった(PR #52)
- Web のトレース計装が無く V10 が確かめられなかった(ADR-0014、PR #52)
- DB の計装が無く V11 の DB スパンが出なかった(ADR-0015、PR #52)
- API が DB のパスワードを起動時にしか読まず、ローテーション後に張る接続が失敗する(V12)。接続のたびに読み直すように修正した
- 本番の `/logout` がローカル開発用のページを返す(Issue #51)。ALB にログアウトの機能はなく、Web の nginx で Cookie を消すように修正した(ADR-0016)。AWS 上でも確かめた
- API の 2 タスクが同じメトリクスの系列に書き込み、値が大きく出ていた。`service.instance.id` を付けて分けた
- API の 500 のログに `trace_id` がなく、トレースからログへ進めなかった。`trace_id` を付けた
- AMG で X-Ray のプラグインを入れられなかった。ワークスペースの設定でプラグインの管理を有効にした
