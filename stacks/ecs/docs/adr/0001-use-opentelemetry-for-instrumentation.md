# ADR-0001: アプリの計測には最初から OpenTelemetry の SDK を使う

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [design.md](../design.md)(判断の基準 1)、[verification.md](../verification.md)(検証 V1)

## コンテキスト

ECS Fargate で動く Go の API に、トレースとメトリクスを取るための計測コードを入れる。
AWS では、これまで X-Ray SDK で計測し、X-Ray デーモンで送る方法が標準だった。

AWS は X-Ray のドキュメントで、2025-08-22 に X-Ray SDK と X-Ray デーモンのサポートを終えると告知した。
2025-11-14 のブログでは、OpenTelemetry への移行を案内している。

| 日付 | 内容 |
|---|---|
| 2026-02-25 | 保守モードに入る。重大な不具合とセキュリティの修正だけになり、新機能には対応しない |
| 2027-02-25 | サポートが終わる。更新もリリースもなくなる |

AWS は X-Ray の計測の標準を OpenTelemetry に移すとし、移行先に
OpenTelemetry の SDK(ADOT または上流)と、OpenTelemetry Collector または CloudWatch エージェントを挙げている。
サポートが終わるのは SDK とデーモンで、X-Ray のサービスは続く。OpenTelemetry で計測したトレースも X-Ray に送れる。

計測のコードは一度アプリに入れると替えにくい。
監視サービス専用の SDK がアプリに入り込み、より安い構成を提案しても改修の余力がなく移行できなかった例を、実際に見ている。
そのため、判断の基準の最上位に「アプリのコードを特定の監視サービスに依存させない」を置いている。

### 検討した選択肢

| 案 | 却下理由 |
|---|---|
| X-Ray SDK で計測し、X-Ray デーモンで送る | すでに保守モードで、2027-02-25 にサポートが終わる。新しく作るものに入れると、1 年以内に移行の作業が要る |
| 監視サービス専用の SDK で計測する | アプリがそのサービスに依存し、替えるときにアプリの改修が要る。上の例と同じ状態になる |

## 決定

**アプリの計測には最初から OpenTelemetry の SDK を使い、X-Ray SDK と X-Ray デーモンは使わない。アプリは OTLP で ADOT Collector に送ることだけを知り、送り先への振り分けは Collector に任せる。トレースの送り先は当面 X-Ray とする。**

判断の根拠:

1. **サポート終了に伴う移行の作業が、最初から要らない。** AWS 自身が移行先として OpenTelemetry を指定している。
2. **送り先を替えてもアプリを変えない。** Collector の設定を変えるだけで、X-Ray、Prometheus、Grafana Tempo、外部の SaaS に送れる。
3. **X-Ray は使い続けられる。** 終わるのは SDK とデーモンで、OpenTelemetry のトレースも X-Ray に送れる。ALB などの AWS のサービス側のトレースと同じ画面で見られる。

## 結果

- 送り先を替えるときは Collector の設定だけを変え、アプリのコードとイメージは変えない。これを検証 V1 で確かめる。
- タスクに Collector のサイドカーが加わり、その分のメモリと CPU が増える。費用は検証 V9 で測る。
- X-Ray SDK に比べ、OpenTelemetry と X-Ray を組み合わせた作例がまだ少ない。AWS の移行ガイドを基準に組む。
- トレース ID の形式やサンプリングの設定は、X-Ray SDK と書き方が違う。X-Ray の画面でトレースが正しくつながるかを、構築の段階 2 で確かめる。
- トレースの送り先まで AWS の外(Grafana Tempo など)にするかは、この ADR では決めていない。決めるときは新しい ADR を起こす。
  - 2026-12-29 追記:[ADR-0002](0002-store-traces-in-grafana-tempo.md) で、トレースの保存先を Grafana Tempo にした。計測を OpenTelemetry にするこの ADR の決定は変わらない。
  - 2026-12-29 追記:[ADR-0003](0003-use-managed-services-for-observability.md) で ADR-0002 を置き換え、トレースの保存先を X-Ray に戻した。この ADR の決定のとおり、アプリは変えず、Collector の設定だけを変えた。
- 参考:[AWS のブログ:AWS X-Ray SDKs/Daemon migration to OpenTelemetry](https://aws.amazon.com/blogs/mt/aws-x-ray-sdks-daemon-migration-to-opentelemetry/)、[X-Ray から OpenTelemetry への移行ガイド](https://docs.aws.amazon.com/xray/latest/devguide/xray-sdk-migration.html)、[X-Ray のドキュメント履歴](https://docs.aws.amazon.com/xray/latest/devguide/document-history.html)
