# ADR-0003: 監視の保存先と画面をマネージドサービスにする

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [ADR-0001](0001-use-opentelemetry-for-instrumentation.md)、[ADR-0002](0002-store-traces-in-grafana-tempo.md)、[design.md](../design.md)(判断の基準 6)、[verification.md](../verification.md)(検証 V3、V5、V7)

## コンテキスト

ADR-0002 で、トレースの保存先を Grafana Tempo にした。
メトリクスの Prometheus と画面の Grafana も、ECS Fargate で自前で動かす構成だった。
その結果、自分で運用するものが Tempo、Prometheus、Grafana の 3 つになった。

ADR-0002 を決めたとき、判断の基準 6(運用の手間が少ない)と照らし合わせていなかった。
このリポジトリの目的は、実務に持ち込める実践的な構成である。
自前で運用するかマネージドにするかは、要件によって答えが変わる。

| 要件 | 向く構成 |
|---|---|
| 運用の手間を最小にしたい | マネージド |
| AWS の外へ同じ構成を持ち込みたい | 自前 |
| 使うときだけ立てて費用を抑えたい | 自前 |
| 保存期間や設定を自由に決めたい | 自前 |

このリポジトリでは、AWS の外へ持ち込むことは要件にない。
シンプルな構成を優先し、運用の手間を減らす。

Prometheus と Grafana は案件で求められる技能であり、使い方(PromQL、ダッシュボード)は残したい。
AWS には、どちらもマネージドサービスがある。Tempo に相当するマネージドサービスはない。

### 検討した選択肢

| 案 | 却下理由 |
|---|---|
| Tempo、Prometheus、Grafana を自前で運用する(ADR-0002 の構成) | 自分で運用するものが 3 つになる。基準 6 に反する |
| CloudWatch だけにする(トレースは X-Ray、メトリクスは EMF、画面は CloudWatch ダッシュボード) | 部品は最も少ないが、Prometheus と Grafana の技能が残らない。基準 5 に反する |
| Grafana Cloud など外部の SaaS | 判断の基準 2 に反する。テレメトリがリージョンの外へ出る |

## 決定

**監視の保存先と画面を、AWS のマネージドサービスにする。トレースは AWS X-Ray、メトリクスは Amazon Managed Service for Prometheus(AMP)、画面は Amazon Managed Grafana(AMG)とする。ログは CloudWatch Logs のままとする。ADR-0002 の Grafana Tempo は使わない。**

それぞれの役割は次のとおりである。

| サービス | 役割 | 答えられる問い |
|---|---|---|
| AMP | メトリクスを保存し、PromQL で集計する | どれくらいか(件数、エラー率、処理時間) |
| X-Ray | トレースを保存し、1 つのリクエストの中身を見せる | どこで時間がかかり、どこで失敗したか |
| AMG | データを持たず、AMP、X-Ray、CloudWatch をつないで 1 つの画面で見せる | まとめて見る |
| CloudWatch | AWS のサービスのメトリクスとログ、アラーム | ALB や ECS はどうか。何が記録されたか |

判断の根拠:

1. **自分で運用するものがなくなる。** 版の更新、保存、可用性は AWS が受け持つ。
2. **Prometheus と Grafana の使い方は残る。** AMP は PromQL で問い合わせられ、AMG は Grafana そのものである。
3. **X-Ray は計測を変えずに使える。** サポートが終わるのは SDK とデーモンで、OpenTelemetry で計測したトレースを送れる(ADR-0001)。
4. **アプリは変わらない。** 変えるのは Collector の設定だけである。

## 結果

- Collector は、トレースを `awsxray` エクスポーターで、メトリクスを `prometheus_remote_write` エクスポーターで送る。AMP には AWS の署名が要るため、`sigv4auth` 拡張を使う。設定例は [collector-stack.yaml](../../examples/otel-go/collector-stack.yaml) に置いた。
- `sigv4auth` は、Collector の起動時に AWS の認証情報を取りにいく。取れないと起動しない。ECS では、タスクロールに AMP への書き込み(`aps:RemoteWrite`)と X-Ray への送信の権限を付ける。
- AMG のログインには、IAM Identity Center か SAML が要る。個人の検証でも IAM Identity Center の設定が要る。後で扱う複数アカウントの統制のテーマと重なる。
- 費用の出方が変わる。AMP は取り込み、保存、問い合わせの量で、AMG は利用者の数で課金される。自前のように、使わないときに止めて費用をなくすことはできない。単価は検証の前に料金ページで確かめる(検証 V7、V9)。
- プライベートサブネットから AMP と X-Ray へ送る経路が要る。NAT Gateway か、インターフェース型の VPC エンドポイントを使う。費用の分かれ目を検証 V3 で確かめる。
  - 2026-12-29 追記:[ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md) で、VPC エンドポイントだけを使い、NAT Gateway は置かないと決めた。
- ADR-0002 で S3 に置く予定だったトレースの保存と、ゲートウェイ型の VPC エンドポイントは要らなくなる。
- 参考:[Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)、[Amazon Managed Grafana](https://aws.amazon.com/grafana/)、[AWS X-Ray](https://aws.amazon.com/xray/)
