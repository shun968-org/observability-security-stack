# ADR-0014: フロントエンドのトレースを Web タスクの Collector へ送る

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0001](0001-use-opentelemetry-for-instrumentation.md)、[ADR-0003](0003-use-managed-services-for-observability.md)、[ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0005](0005-split-api-and-web-into-separate-ecs-services.md)、[design.md](../design.md)、[verification.md](../verification.md)

## コンテキスト

検証項目 V10 は「Web から API へトレースがつながる」ことを、1 つのトレースに Web と API のスパンが並ぶ形で確かめる。
しかし Web(`examples/web`)には計装がなく、API を呼んでも `traceparent` ヘッダーを付けていなかった。
そのため API 側のスパンだけが X-Ray に残り、Web から API への流れが 1 つのトレースにならない。

働く制約は次のとおりである。

- タスクはプライベートサブネットにあり、外への通信は VPC エンドポイントだけ(ADR-0004)。Collector は各タスクのサイドカーで、`127.0.0.1` だけで待ち受ける。
- インターネットから届くのは ALB だけで、ALB の OIDC 認証の配下に Web と API がある(ADR-0010)。
- 通信の経路と処理の場所は国内に限定する(ADR-0006)。外部のトレース収集 SaaS には送らない。
- 依存を増やすときは、互いに整合するバージョンを選ぶ。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| `traceparent` だけを付ける(Web のスパンは送らない) | 却下 | API のトレースは Web の trace ID で始まるが、Web のスパンが X-Ray に並ばず、V10 の合格の基準を満たさない |
| OpenTelemetry の Web SDK と OTLP エクスポーターを入れる | 却下 | `@opentelemetry/sdk-trace-web` 2.x は `@opentelemetry/api` を 1.10 未満に制限し、`@opentelemetry/exporter-trace-otlp-http` 0.30x は 1.10 以上を要求する。整合する組み合わせが取れない |
| 外部のトレース収集 SaaS へ送る | 却下 | テレメトリがリージョンの外に出る(基準 2、ADR-0003) |
| **ブラウザで W3C Trace Context と OTLP/HTTP JSON を作り、Web の nginx から同じタスクの Collector へ渡す** | 採用 | 依存を増やさない。ALB の OIDC 配下の経路のままで、Collector は `127.0.0.1:4318` のまま。国内の経路で完結する |

## 決定

**Web の API 呼び出しに W3C Trace Context の `traceparent` ヘッダーを付け、同じトレースのクライアントスパンを OTLP/HTTP JSON で `/otlp/v1/traces` へ送る。Web の nginx は `/otlp/` を同じタスクの ADOT Collector(`127.0.0.1:4318`)へ中継する。**

- `src/telemetry.ts`: 32 桁の traceId と 16 桁の spanId を作り(`crypto.getRandomValues`)、`traceparent`(`00-<traceId>-<spanId>-01`)と OTLP/HTTP JSON のスパン(`kind = SPAN_KIND_CLIENT`、`http.request.method`、`url.path`、`http.response.status_code`、`service.name = orders-web`)を組み立てる。送信は `fetch` の `keepalive` で行い、失敗しても画面の動作には影響させない
- `src/api/client.ts`: `request()` の呼び出しごとにクライアントスパンを開始し、`traceparent` をヘッダーに付けて API を呼ぶ。応答のステータスを属性に載せ、5xx と通信失敗は `STATUS_CODE_ERROR` にする
- `nginx.conf`: `location /otlp/` を `http://127.0.0.1:4318/` へプロキシする(本番の ALB は既定の `/` の振り分けでこの Web タスクへ届ける。同じタスクのコンテナはネットワーク名前空間を共有するので `127.0.0.1` で Collector に届く)
- API の `otelhttp` は受け取った `traceparent` の続きとしてスパンを作るので、Web・API・DB のスパンが同じ trace ID に並ぶ

## 結果

- X-Ray と AMG で、1 つのトレースに Web(`orders-web`)・API(`orders-api`)・DB のスパンが並ぶ(V10)
- 追加の VPC エンドポイントも外部サービスも要らない。費用はほぼ 0(スパンはリクエストごとに 1 件)
- `/otlp/` は ALB の OIDC 認証の配下にあり、未認証の外部からは Collector に届かない。Collector の受け口は引き続き `127.0.0.1` だけに開く
- ローカルの docker compose では Web コンテナに Collector が居ないので `/otlp/` は 502 になるが、送信失敗は無視するので画面の動作に影響はない
- OpenTelemetry の Web SDK のバージョン整合が取れたら、手作りの送信部分を SDK に置き換えてよい。属性の名前(`http.request.method` など)は OpenTelemetry の Semantic Conventions に合わせてある
- 参考:[W3C Trace Context](https://www.w3.org/TR/trace-context/)、[OpenTelemetry Protocol(OTLP)](https://opentelemetry.io/docs/specs/otlp/)、[OpenTelemetry Semantic Conventions](https://opentelemetry.io/docs/specs/semconv/)
