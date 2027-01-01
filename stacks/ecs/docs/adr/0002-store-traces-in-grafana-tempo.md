# ADR-0002: トレースの保存先に X-Ray ではなく Grafana Tempo を使う

- ステータス: 置換済み（ADR-0003）
- 日付: 2026-12-29
- 関連: [ADR-0001](0001-use-opentelemetry-for-instrumentation.md)、[design.md](../design.md)(判断の基準)、[verification.md](../verification.md)(検証 V1、V3、V5)

## コンテキスト

ADR-0001 で、アプリの計測には OpenTelemetry の SDK を使い、トレースの送り先は「当面 X-Ray」とした。
その時点では、終わるのは X-Ray の SDK とデーモンで、X-Ray のサービスは続くことを理由に、送り先を変えていなかった。

送り先を決めるうえで、次の事情がある。

- メトリクスは Prometheus、画面は Grafana にすると決めている。トレースだけを X-Ray に置くと、
  保存先と画面が AWS 側と Grafana 側に分かれる。
- X-Ray の利点は、AWS のサービス側のトレースとつながることである。ただし、ecs 構成の入口は ALB で、
  ALB はリクエストにトレース ID のヘッダーを付けるだけで、X-Ray にトレースを送らない。
  API Gateway や Lambda のように、サービス自身が X-Ray にトレースを送る部品は、ecs 構成にはない。
- X-Ray は AWS の中でしか使えない。同じ構成を AWS 以外(GCP など)や、AWS を使わない現場へ持ち込めない。
- 判断の基準 2 により、テレメトリはリージョンの外へ出さない。外部の SaaS は使えない。
- 判断の基準 4 により、個人の検証で作っては消せる構成にする。

### 検討した選択肢

| 案 | 却下理由 |
|---|---|
| X-Ray に保存する(ADR-0001 の当面の案) | 保存先と画面が Grafana 側と分かれる。ecs 構成では AWS のサービス側のトレースとつながる利点がほとんどない。AWS の外へ持ち込めない |
| Jaeger に保存する | 単体でも動くが、長く保存するには Elasticsearch、OpenSearch、Cassandra などを別に立てる必要があり、個人の検証には重い。Grafana とメトリクスやログを結び付ける機能は Tempo のほうが揃っている |
| Grafana Cloud など外部の SaaS に保存する | 判断の基準 2 に反する。トレースは量が多く、データ転送料が最も効く |

## 決定

**トレースの保存先に Grafana Tempo を使い、X-Ray は使わない。Tempo は ECS Fargate で動かし、トレースの本体は同じリージョンの S3 に保存する。アプリは ADR-0001 のとおり OTLP で ADOT Collector に送り、Collector から Tempo に送る。**

判断の根拠:

1. **監視の画面と保存先を 1 系統にまとめられる。** トレースは Tempo、メトリクスは Prometheus、画面は Grafana になり、どれも同じ Grafana から調べられる。
2. **ecs 構成では X-Ray の利点が小さい。** ALB は X-Ray にトレースを送らず、サービス側のトレースとつながる部品がない。
3. **AWS の外へも持ち込める。** Tempo、Prometheus、Grafana はどこでも動く。保存先が S3 から GCS などへ替わるだけで、同じ構成を使える。
4. **リージョンの外へ出ず、使わないときは消せる。** Tempo と S3 は東京リージョンに置く。Fargate のタスクと S3 のバケットは `terraform destroy` で消せる。

## 結果

- Tempo のタスク(と、Prometheus、Grafana のタスク)を自分で運用する。版の更新、設定、保存期間の管理が要る。
- トレースの本体は S3 に置く。プライベートサブネットからは S3 のゲートウェイ型 VPC エンドポイントを使えば、NAT Gateway のデータ処理料がかからない。この効果は検証 V3 で確かめる。
- Fargate のタスクは止めるとディスクが消える。Tempo の取り込み途中のデータ(WAL)は、タスクが止まると失われうる。検証ではこれを許容し、実務に持ち込むときに保存の方法を見直す。
- Tempo の metrics-generator で、トレースから処理時間やエラー率のメトリクスを作り、Prometheus に送れる。使うかは構築の段階 3 で決める。
- Grafana で、トレースから CloudWatch Logs のログへ移れるかは確かめていない。検証 V5 で確かめ、移れなければ代わりの方法を「結果」に追記する。
- X-Ray の画面は使わない。ただし ADR-0001 のとおり計測は OpenTelemetry なので、Collector の設定を変えれば X-Ray にも送れる。検証 V1 では、Tempo と X-Ray の切り替えでこれを確かめる。
- 参考:[Grafana Tempo のドキュメント](https://grafana.com/docs/tempo/latest/)、[ALB のリクエストのトレース](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-request-tracing.html)
