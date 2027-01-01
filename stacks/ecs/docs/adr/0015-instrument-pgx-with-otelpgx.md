# ADR-0015: DB のスパンは pgxpool を otelpgx で計装して取る

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0001](0001-use-opentelemetry-for-instrumentation.md)、[ADR-0008](0008-use-rds-for-postgresql-in-private-subnets.md)、[ADR-0009](0009-investigate-database-via-ssm-port-forwarding.md)、[verification.md](../verification.md)

## コンテキスト

検証項目 V11 は「注文を作成し、X-Ray で API のスパンの下に DB のスパンが入るか」を確かめる。
設計では `database/sql` の計装(otelsql)を想定していたが、実装の DB は `pgxpool` を直接使っており、
計装が入っていなかった。そのため API のトレースに DB のスパンが出なかった。

## 決定

**`pgxpool` の接続設定に `github.com/exaring/otelpgx` のトレーサーを付け、SQL の実行をスパンにする。SQL 文そのものは属性に載せない(`WithDisableSQLStatementInAttributes`)。**

- `internal/platform/db.go` の `newPool` で `pgxpool.ParseConfig` の `ConnConfig.Tracer` に `otelpgx.NewTracer(...)` を設定する
- 送り先は既存の OTel の設定(ADOT Collector → X-Ray)のままで、アプリは送り先を知らない(ADR-0001)
- SQL 文はスパンの属性に載せず、結果の値も記録しない(ADR-0009 の「DB の中身をログや別の保存先に残さない」に合わせる)

## 結果

- 1 つのトレースに Web(orders-web)・API(orders-api)・DB(PostgreSQL のクエリ)のスパンが並ぶ(V11)
- メトリクス `db_client_operation_duration_seconds_*` も AMP に届く
- 参考:[otelpgx](https://github.com/exaring/otelpgx)、[OpenTelemetry の database の Semantic Conventions](https://opentelemetry.io/docs/specs/semconv/database/)
