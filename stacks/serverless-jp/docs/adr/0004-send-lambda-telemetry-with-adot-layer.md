# ADR-0004: 監視は ADOT の Lambda レイヤーで集めて、東京リージョンのマネージドサービスに送る

- ステータス: 採用
- 日付: 2026-12-30
- 関連: ecs 構成の ADR-0001、ADR-0003、ADR-0007、serverless 構成の ADR-0003(国内限定の条件を外した構成)、[ADR-0001](0001-use-lambda-and-dsql.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

ecs 構成では、アプリは OpenTelemetry SDK で計測し、同じタスクのサイドカーに置いた ADOT Collector に OTLP で送る。
送り先(X-Ray、AMP、CloudWatch)は Collector の設定で替える(ecs 構成の ADR-0001、ADR-0003)。
脅威検知は GuardDuty のランタイム監視で、エージェントがサイドカーとして自動で追加される。

serverless-jp 構成では、API を Lambda にする(ADR-0001)。
Lambda には常駐のサイドカーを置けない。
GuardDuty のランタイム監視の対象は EKS、ECS on Fargate、EC2 で、Lambda は対象外である。

テレメトリをリージョンの外に出さない条件は、serverless-jp 構成でも守る。
X-Ray、AMP、CloudWatch Logs、AMG はいずれも東京リージョンのサービスなので、ADOT のレイヤーから送ってもリージョンの外に出ない。

| 観点 | ECS Fargate(ecs 構成) | Lambda(serverless-jp 構成) |
| --- | --- | --- |
| Collector | サイドカーとして常駐する | ADOT の Lambda レイヤーが呼び出しごとに動く |
| レイヤーのエクスポーター | — | `awsxray`、`prometheusremotewrite`(SigV4 の署名付き)、CloudWatch Logs |
| GuardDuty | ランタイム監視(タスクの中の動き) | Lambda Protection(ネットワーク活動のログ) |
| テレメトリの所在 | 東京リージョンのサービス | 東京リージョンのサービス(同じ) |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| CloudWatch エージェントや X-Ray SDK で計測する | アプリが送り先に依存する。基準 1 に反する(ecs 構成の ADR-0001) |
| AMP と AMG を使わず、CloudWatch だけで見る | 構成は最も簡単になるが、ecs 構成と見え方が変わる。AMP は最初の 40M サンプルと 10 GB の保存が無料なので、検証の規模では費用がほぼ変わらない |
| GuardDuty のランタイム監視を使う | Lambda は対象外である |

## 決定

**アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る。レイヤーが X-Ray、AMP、CloudWatch Logs へ送る。**

- レイヤーは `aws-otel-collector` の Lambda レイヤーを使い、Collector の設定を環境変数 `OPENTELEMETRY_COLLECTOR_CONFIG_URI` で渡す。
- トレースは `awsxray`、メトリクスは `prometheusremotewrite`(SigV4 の署名付き)、ログは Lambda の標準出力から CloudWatch Logs に届く。
- AMP へ送るため、Lambda の実行ロールに `aps:RemoteWrite` を付ける。
- 可視化は Amazon Managed Grafana(AMG)、アラームは CloudWatch アラーム → SNS → Amazon Q Developer → Slack にする。ecs 構成と同じである。
- 脅威検知は GuardDuty の Lambda Protection を有効にする。VPC の外の Lambda も対象である。

## 結果

- アプリは送り先を知らないまま、Collector の設定で送り先を替えられる(ecs 構成の ADR-0001 の形は保てる)。
- テレメトリは東京リージョンのサービスだけで処理・保存される。リージョンの外には出ない。
- サイドカーとランタイム監視は使えない。検知はネットワーク活動の範囲になる。タスクの中で起きたことは見えない。
- 費用: AMG は利用者ごとに課金される(Editor $9/月、Viewer $5/月)。AMP は最初の 40M サンプルと 10 GB の保存が無料。X-Ray は 10 万トレースの保存が無料。GuardDuty の Lambda Protection は東京で $1.18/GB(最初の 500 GB)で、30 日の無料試用がある。
- 2027-01-01 追記:Slack への通知に使う Amazon Q Developer in chat applications はグローバルサービスで、リソースが US East (Ohio)、US West (Oregon)、Asia Pacific (Singapore)、Europe (Ireland) の 4 リージョンに保存・複製され、通知もそのいずれかで処理される。テレメトリの保存先(X-Ray、AMP、CloudWatch、AMG)は東京リージョンのままだが、運用通知だけはリージョン外を通る。この扱いは [ADR-0005](0005-send-alerts-through-global-chat-service.md) に決めた。
- 2027-01-02 追記: ADOT の Lambda レイヤーの Collector には、`batch` などのプロセッサが 1 つも入っていない([aws-otel-lambda の lambdacomponents](https://github.com/aws-observability/aws-otel-lambda/blob/main/adot/collector/lambdacomponents/default.go))。設定に `processors` を書かず、AMP への送信は列(`remote_write_queue`)を使わずにその場で送る。SDK の OTLP の既定は TLS なので、`OTEL_EXPORTER_OTLP_ENDPOINT` に `http://127.0.0.1:4317` を指定する。
- 2027-01-02 追記: Amazon Managed Grafana は IAM Identity Center が要り、利用者ごとに課金される。用意できないときや費用を抑えたいときのために、Terraform の変数 `enable_grafana` で外せるようにした(既定は作る)。
- 参考:[ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)、[ADOT Lambda の Go 向けの手順](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)、[aws-otel-lambda の README](https://github.com/aws-observability/aws-otel-lambda/blob/main/README.md)、[GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)、[GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
