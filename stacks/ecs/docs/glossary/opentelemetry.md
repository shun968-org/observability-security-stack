# OpenTelemetry

## 一言で

アプリの動きを外から調べるためのデータ(テレメトリ)を、
特定の監視サービスに依存しない形で取り、送るための標準である。
CNCF のプロジェクトで、仕様、各言語の API と SDK、Collector からなる。

このリポジトリでは、アプリの計測に OpenTelemetry だけを使う。
理由は [ADR-0001](../adr/0001-use-opentelemetry-for-instrumentation.md) に書いた。

## 何を解決するか

監視サービスごとに専用の SDK でアプリを計測すると、
サービスを替えるときにアプリのコードを書き換えることになる。
OpenTelemetry で計測すると、アプリは決まった形式(OTLP)で送るだけになる。
どの監視サービスに届けるかは、アプリの外にある Collector の設定で決まる。

```text
アプリ(OpenTelemetry SDK) --OTLP--> Collector --> X-Ray、Prometheus、Tempo など
```

## 用語

### データの種類

| 用語 | 意味 |
| --- | --- |
| テレメトリ | アプリの動きを外から調べるためのデータの総称 |
| シグナル | テレメトリの種類。トレース、メトリクス、ログがある |
| トレース | 1 つのリクエストが、どの処理をどの順に通ったかの記録。スパンの木でできている |
| スパン | トレースの中の 1 つの処理。開始と終了の時刻、名前、属性、状態を持つ |
| トレース ID | 1 つのトレースを表す ID。同じリクエストのスパンはすべて同じトレース ID を持つ |
| 親スパン | あるスパンを呼び出した側のスパン。親子の関係で処理の流れを表す |
| メトリクス | 数値の集計。件数、処理時間の分布、使用量など |
| ログ | 時刻付きの出来事の記録。トレース ID を入れると、トレースと突き合わせられる |
| 属性 | スパンやメトリクスに付ける、キーと値の組。`order.id` など |
| エグゼンプラー | メトリクスの値に付く、そのとき記録されたトレース ID。数値から実際のリクエストへたどる手がかりになる |

### 計測の仕組み

| 用語 | 意味 |
| --- | --- |
| 計装(instrumentation) | アプリにテレメトリを取るコードを入れること |
| 計装ライブラリ | よく使うライブラリ用に用意された計装。Go の `net/http` には `otelhttp` がある |
| API | アプリが呼ぶ部分。スパンを作る、値を記録する。これだけでは何も送らない |
| SDK | API の実体。集計し、まとめて、エクスポーターに渡す |
| Provider | SDK の入口。トレースは `TracerProvider`、メトリクスは `MeterProvider` |
| Tracer、Meter | Provider から取り出す、スパンを作る道具とメトリクスを記録する道具 |
| リソース | データの出どころを表す属性の集まり。`service.name` など |
| セマンティック規約(semconv) | 属性の名前の決まり。`service.name`、`http.request.method` など。Go では `semconv` パッケージで使う |
| サンプリング | トレースを全件ではなく、一部だけ記録すること。量と費用を減らす |
| コンテキストの伝搬 | サービスをまたいでトレースをつなぐこと。HTTP では W3C Trace Context の `traceparent` ヘッダーで渡す |

### 送る仕組み

| 用語 | 意味 |
| --- | --- |
| OTLP | OpenTelemetry の送信の形式。gRPC(既定のポート 4317)と HTTP(4318)がある |
| エクスポーター | SDK や Collector から、データを外へ送る部品 |
| Collector | テレメトリを受け取り、加工し、送り先へ振り分けるプログラム |
| レシーバー | Collector の受け口。`otlp` など |
| プロセッサー | Collector の中で加工する部品。属性の削除、サンプリングなど |
| パイプライン | シグナルごとの、レシーバーからエクスポーターまでの流れ |
| ADOT | AWS Distro for OpenTelemetry。AWS が配布し、サポートする Collector と SDK |

## 全体の流れ

プロセス単位の流れである。

![OpenTelemetry のデータの流れを、プロセス単位で、起動時、リクエストの処理、バックグラウンドの送信、終了時に分けたシーケンス図](images/opentelemetry-flow.png)

図の元は [opentelemetry-flow.drawio](images/opentelemetry-flow.drawio) である。番号は図の矢印の番号である。

### 登場するプロセス

| プロセス | 何をするか |
| --- | --- |
| 利用者 | API を呼ぶ。上流のサービスなら `traceparent` ヘッダーでトレースを引き継ぐ |
| Amazon ECS | タスクを起動し、止めるときに SIGTERM を送る |
| アプリのプロセス | Go の API。処理しながらスパンとメトリクスをメモリにため、別に Collector へ送る |
| ADOT Collector | 同じタスクのサイドカー。受け取ったデータを、設定に従って振り分ける |
| AWS X-Ray | トレースを保存する |
| Amazon Managed Service for Prometheus | メトリクスを保存する |

### 4 つの場面

| 場面 | 矢印 | 起きること |
| --- | --- | --- |
| 起動時 | 1〜2 | ECS がタスクを起動する。アプリは OpenTelemetry を初期化し、送り先を同じタスクの Collector にする |
| リクエストの処理 | 3〜5 | アプリはリクエストを処理しながら、スパンとメトリクスをメモリにためる。ここでは送らない |
| バックグラウンドの送信 | 6〜9 | リクエストとは別に、アプリがためたデータを OTLP で Collector に送る。Collector が X-Ray と AMP に振り分ける |
| 終了時 | 10〜12 | SIGTERM を受けたアプリが、メモリに残ったデータを送り切ってから終わる |

送る処理がリクエストの処理と別に動くため、Collector が遅くても利用者への応答は待たされない。
その代わり、終了時に送り切らないと、メモリに残ったデータは失われる。

アプリが知っているのは、同じタスクの Collector の受け口(`localhost:4317`)だけである。
X-Ray や AMP を知っているのは Collector だけで、送り先を替えてもアプリは変えなくてよい。

### アプリのプロセスの中

図ではアプリを 1 つにまとめた。中では次の部品が分担している。

| 部品 | 何をするか | 書くのは誰か |
| --- | --- | --- |
| otelhttp | HTTP のリクエストごとにスパンを作り、処理時間のメトリクスを記録する | ライブラリ。ハンドラーを包むだけ |
| アプリのコード | 区切りたい処理のスパンと、業務のメトリクスを記録する | 自分 |
| API | スパンを作る、値を記録する口。受け取ったものを SDK に渡す | ライブラリ |
| SDK | スパンをためてまとめ、メトリクスを集計する。図の「メモリにためる」はここ | ライブラリ。起動時の設定は自分 |
| OTLP エクスポーター | まとめたデータを OTLP で Collector に送る。図の 6、7、11 はここ | ライブラリ。送り先は環境変数 |

## Go の SDK の導入

動くサンプルを [examples/otel-go](../../examples/otel-go/) に置いた。
以下は、その要点の抜き出しである。使った版は「確かめた版」に書いた。

### 1. パッケージを入れる

```bash
go get go.opentelemetry.io/otel \
  go.opentelemetry.io/otel/sdk \
  go.opentelemetry.io/otel/sdk/metric \
  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc \
  go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc \
  go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp
```

| パッケージ | 役割 |
| --- | --- |
| `go.opentelemetry.io/otel` | API の入口。グローバルな Provider の登録と取り出し |
| `go.opentelemetry.io/otel/sdk` | トレースの SDK とリソース |
| `go.opentelemetry.io/otel/sdk/metric` | メトリクスの SDK |
| `.../otlptracegrpc`、`.../otlpmetricgrpc` | OTLP(gRPC)で送るエクスポーター |
| `go.opentelemetry.io/otel/semconv/v1.45.0` | セマンティック規約。版は SDK に合わせる(後述) |
| `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` | `net/http` の計装ライブラリ |

### 2. Provider を作って登録する

起動時に 1 回だけ呼ぶ。戻り値の `shutdown` は、終了時に必ず呼ぶ。

```go
func setupOTel(ctx context.Context) (shutdown func(context.Context) error, err error) {
	// どのサービスのデータかを表す属性。service.name は必ず付ける。
	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("orders-api"),
			semconv.ServiceVersion("0.1.0"),
		),
	)
	if err != nil {
		return nil, err
	}

	// 送り先は環境変数 OTEL_EXPORTER_OTLP_ENDPOINT で決まる。コードに書かない。
	traceExporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(traceExporter), // まとめて送る
		// サンプリングはコードに書かず、環境変数で決める。
	)

	metricExporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, errors.Join(err, tp.Shutdown(ctx))
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter,
			sdkmetric.WithInterval(30*time.Second))),
	)

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	// サービスをまたいでトレースをつなぐ。W3C Trace Context を使う。
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}
```

### 3. HTTP サーバーを計装する

ハンドラーを `otelhttp.NewHandler` で包むだけで、リクエストごとにスパンが作られる。
処理時間などの HTTP のメトリクス(`http.server.request.duration`)も記録される。
リクエストに `traceparent` ヘッダーがあれば、そのトレースの続きになる。

```go
srv := &http.Server{
	Addr:    ":8080",
	Handler: otelhttp.NewHandler(mux, "orders-api"),
}
```

### 4. 自分の処理をスパンにする

区切って見たい処理は、自分でスパンを作る。
`ctx` を引き継ぐと、HTTP のスパンの子になる。

```go
var tracer = otel.Tracer("example.com/orders-api")

func saveOrder(ctx context.Context, orderID string) error {
	ctx, span := tracer.Start(ctx, "saveOrder",
		trace.WithAttributes(attribute.String("order.id", orderID)),
	)
	defer span.End()

	// ログにトレース ID を入れておくと、ログとトレースを ID で突き合わせられる。
	slog.InfoContext(ctx, "注文を保存する",
		"order_id", orderID,
		"trace_id", span.SpanContext().TraceID().String(),
	)

	if err := writeToDB(ctx); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}
```

### 5. 自分のメトリクスを記録する

```go
var meter = otel.Meter("example.com/orders-api")

ordersCreated, err := meter.Int64Counter("orders.created",
	metric.WithDescription("作成した注文の件数"),
	metric.WithUnit("{order}"),
)
// ...
ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("channel", "web")))
```

### 6. 終了時に送り切る

SDK はデータをまとめてから送るため、終了時にバッファに残る。
ECS はタスクを止めるときに SIGTERM を送るので、それを受けて `shutdown` を呼ぶ。

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

shutdown, err := setupOTel(ctx)
// ...
defer func() {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = shutdown(c)
}()
```

### 7. 環境変数で設定する

送り先とサンプリングは、コードに書かず環境変数で決める。
同じイメージのまま、検証と本番で設定を変えられる。

| 環境変数 | 例 | 意味 |
| --- | --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://localhost:4317` | OTLP の送り先。サイドカーの Collector を指す |
| `OTEL_EXPORTER_OTLP_INSECURE` | `true` | TLS を使わない。同じタスクの中の通信に限って使う |
| `OTEL_TRACES_SAMPLER` | `parentbased_traceidratio` | 親の判断に従い、親がなければ割合で決める |
| `OTEL_TRACES_SAMPLER_ARG` | `0.1` | 記録する割合。0.1 は 10% |

## Collector の設定

このリポジトリの構成での ADOT Collector の設定は
[examples/otel-go/collector-stack.yaml](../../examples/otel-go/collector-stack.yaml) に置いた。
トレースは X-Ray へ、メトリクスは Amazon Managed Service for Prometheus(AMP)へ送る。

```yaml
extensions:
  # AMP への remote write に、AWS の署名(SigV4)を付ける。
  sigv4auth:
    region: ap-northeast-1
    service: aps

receivers:
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
      http:
        endpoint: 0.0.0.0:4318

exporters:
  # トレースを X-Ray へ送る。
  awsxray:
    region: ap-northeast-1

  # メトリクスを AMP のワークスペースへ送る。<workspace-id> は作ったワークスペースの ID に替える。
  prometheus_remote_write:
    endpoint: https://aps-workspaces.ap-northeast-1.amazonaws.com/workspaces/<workspace-id>/api/v1/remote_write
    auth:
      authenticator: sigv4auth

service:
  extensions: [sigv4auth]
  pipelines:
    traces:
      receivers: [otlp]
      exporters: [awsxray]
    metrics:
      receivers: [otlp]
      exporters: [prometheus_remote_write]
```

- AMP には AWS の署名(SigV4)が要るため、`sigv4auth` 拡張を使う。
- `sigv4auth` は、Collector の起動時に AWS の認証情報を取りにいく。取れないと Collector が起動しない。ECS では、タスクロールに AMP への書き込み(`aps:RemoteWrite`)と X-Ray への送信の権限を付ける。
- この設定は、ADOT Collector v0.52.0 で起動できることを確かめた。手元には AWS の認証情報がないため、ダミーの認証情報を渡して起動だけを確かめた。実際の送信はまだ確かめていない。なお、ecs 構成で使う Collector の設定(`terraform/locals.tf`)では、X-Ray と AMP へ送れることを検証 V3 で確かめた([verification.md](../verification.md))。
- 送り先を替えるときも、アプリは変えない。`exporters` を替えるだけである。

## 確かめた版

2026-12-29 時点で、互いに整合が取れる範囲の最新版を使った。

| 対象 | 版 |
| --- | --- |
| Go | 1.27.5 |
| `go.opentelemetry.io/otel` 系(API、SDK、エクスポーター) | v1.48.0 |
| `otelhttp` | v0.73.0 |
| `semconv` | v1.45.0(SDK v1.48.0 が使う版) |
| `google.golang.org/grpc` | v1.86.0 |
| `go.opentelemetry.io/proto/otlp` | v1.12.0 |
| ADOT Collector | v0.52.0(OpenTelemetry Collector v0.167.0 を基にしている) |

## 確かめた結果

ローカルの Docker で、サンプルと ADOT Collector を同じネットワークに置いて確かめた。
Collector は [collector-debug.yaml](../../examples/otel-go/collector-debug.yaml) で、受け取ったものをログに出す。

1. `traceparent` ヘッダーを付けて `POST /orders` を呼んだ。応答は 201 だった。
2. Collector に、次のスパンが届いた。
   - `POST /orders`:親スパンの ID は、ヘッダーで渡した ID だった。トレースがつながっている。
   - `saveOrder`:親は `POST /orders` で、トレース ID も同じだった。
3. Collector に、メトリクスの `orders.created`(値 1)と `http.server.request.duration` が届いた。
   どちらにもエグゼンプラーとして同じトレース ID が付いていた。
4. アプリのログにも、同じトレース ID が出ていた。

手順は次のとおりである。上の結果を確かめたあとに API のパッケージ、パス、認証が変わったので、今のコードで動く形に直してある(パスは `/api/orders`、ユーザは `AUTH_DEV_EMAIL` で渡す)。

```bash
cd examples/otel-go
docker network create otel-sample
docker run -d --name otel-col --network otel-sample \
  -v "$PWD/collector-debug.yaml":/etc/col.yaml \
  public.ecr.aws/aws-observability/aws-otel-collector:v0.52.0 --config /etc/col.yaml
docker run --rm -v "$PWD":/src -w /src -e CGO_ENABLED=0 golang:1.27 go build -o app ./cmd/api
docker run -d --name otel-app --network otel-sample -v "$PWD":/src -w /src \
  -e OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-col:4317 -e OTEL_EXPORTER_OTLP_INSECURE=true \
  -e OTEL_TRACES_SAMPLER=parentbased_traceidratio -e OTEL_TRACES_SAMPLER_ARG=1.0 \
  -e AUTH_DEV_EMAIL=admin@example.com -e INITIAL_ADMIN_EMAIL=admin@example.com \
  golang:1.27 ./app
docker run --rm --network otel-sample curlimages/curl -s -X POST \
  -H 'traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01' \
  -d '{"item":"book"}' \
  http://otel-app:8080/api/orders
sleep 35   # メトリクスは 30 秒ごとに送る
docker logs otel-col
docker rm -f otel-app otel-col && docker network rm otel-sample && rm -f app
```

## はまりどころ

確かめる中で、実際に起きたものである。

| 起きたこと | 原因 | 対処 |
| --- | --- | --- |
| ビルドは通るが、起動時に `conflicting Schema URL: https://opentelemetry.io/schemas/1.45.0 and https://opentelemetry.io/schemas/1.37.0` で止まる | `resource.Default()` は SDK が使う版の semconv のスキーマを持つ。古い版の semconv で作ったリソースと混ぜられない | semconv の版を SDK に合わせる。SDK v1.48.0 では v1.45.0 |
| Collector の起動時に、`batch` プロセッサーが非推奨と警告される | `batch` プロセッサーは非推奨になった。v0.177.0(2027 年 5 月の予定)で削除される | エクスポーターの `sending_queue` の `batch` でまとめて送る |
| Collector の起動時に、`"otlp" alias is deprecated; use "otlp_grpc"` と警告される | エクスポーターの名前が変わった | `otlp` を `otlp_grpc` に、`prometheusremotewrite` を `prometheus_remote_write` に替える |
| AWS の認証情報がない環境で、Collector が `extensions::sigv4auth: could not retrieve credential provider` で起動しない | `sigv4auth` は起動時に認証情報を取りにいく | ECS ではタスクロールで渡す。手元で設定の書き方だけを確かめるときは、ダミーの認証情報を環境変数で渡す |
| サンプリングを確かめにくい | サンプリングをコードに 10% と書くと、確かめるたびにトレースが届いたり届かなかったりする | コードに書かず、環境変数で決める。確かめるときは 1.0 にする |

## 参考

- [OpenTelemetry:Signals(シグナルの説明)](https://opentelemetry.io/docs/concepts/signals/)
- [OpenTelemetry:Go](https://opentelemetry.io/docs/languages/go/)
- [OpenTelemetry:Go の Getting Started](https://opentelemetry.io/docs/languages/go/getting-started/)
- [OpenTelemetry:SDK の環境変数](https://opentelemetry.io/docs/languages/sdk-configuration/general/)
- [OpenTelemetry:Collector](https://opentelemetry.io/docs/collector/)
- [OpenTelemetry:Collector の batch プロセッサーからの移行](https://opentelemetry.io/blog/2026/collector-batching-migration/)
- [OTLP の仕様](https://opentelemetry.io/docs/specs/otlp/)
- [セマンティック規約](https://opentelemetry.io/docs/specs/semconv/)
- [W3C Trace Context](https://www.w3.org/TR/trace-context/)
- [otelhttp(pkg.go.dev)](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp)
- [AWS Distro for OpenTelemetry](https://aws-otel.github.io/)
- [ADOT Collector(GitHub)](https://github.com/aws-observability/aws-otel-collector)
