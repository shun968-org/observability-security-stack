# orders-api(Lambda と Aurora DSQL のサンプル)

Go の API を AWS Lambda(Function URL)で動かし、Aurora DSQL に接続するサンプルです。
OpenTelemetry の SDK で計測し、ADOT の Lambda レイヤー(Collector の拡張機能)へ OTLP で送ります(ADR-0003)。
フロントエンドは S3 と CloudFront で配り、CloudFront の OAC が Function URL を署名して呼びます(ADR-0002)。

## パッケージ構成

業務ごとにパッケージを分け、ルールは Service に置く。依存は内向き(ハンドラ → ルール → 保存先のインターフェース)で、業務パッケージ同士は互いを呼ばない。

| パッケージ | 役割 |
| --- | --- |
| `cmd/lambda` | Lambda の入口。モジュールスコープの DSQL 接続プール、OpenTelemetry の初期化、Function URL のイベントの変換 |
| `cmd/migrate` | Aurora DSQL にスキーマのマイグレーションを適用するコマンド |
| `internal/httpapi` | HTTP の入口。ルーティング、リクエストの解釈、応答の書き出し |
| `internal/auth` | 認証(検証用の `X-User-Email` ヘッダと `AUTH_DEFAULT_EMAIL`)と認可(ロール、ルートごとの権限表、ミドルウェア)。ADR-0005 |
| `internal/user` | ユーザとグループ、ロール。ルールは `service.go`、保存先は `memory.go` / `postgres.go` |
| `internal/order` | 注文。ルールは `order.go`、保存先はメモリと Aurora DSQL(`postgres.go`) |
| `internal/platform` | DSQL の接続プール(公式の Go コネクタ)、マイグレーション、OpenTelemetry の初期化 |

## エンドポイントと必要ロール

API は CloudFront の `/api/*` から呼ばれ、パスは書き換わらない。

| メソッド | パス | 必要ロール | 応答 |
| --- | --- | --- | --- |
| GET | `/healthz` | 認証なし | 200 |
| GET | `/api/me` | 認証済みの全ロール | 200 `{"email","role","groups"}`(groups は昇順、なければ `[]`) |
| GET | `/api/orders` | viewer 以上 | 200 `{"orders":[{"id","item"}]}` |
| POST | `/api/orders` | operator 以上 | body `{"item":"..."}`。item が空なら 400。201 `{"id","item"}` |
| GET | `/api/users` | manager 以上 | 200 `{"users":[{"email","role","groups"}]}`(manager は共有グループのユーザのみ) |
| PUT | `/api/users/{email}` | manager 以上 | body `{"role":"..."}`。200 `{"email","role","groups","invite_sent"}` |
| POST | `/api/users/{email}/invite` | admin | 招待メールの再送。serverless 構成では送らないので 502 |
| PUT | `/api/users/{email}/groups/{group}` | admin | 204 |
| DELETE | `/api/users/{email}/groups/{group}` | manager 以上 | 204 |
| DELETE | `/api/users/{email}` | admin | 204(最後の admin は不可) |

表にないルートはデフォルト拒否で 403 になります。

## 認証(検証用)

serverless 構成には ALB の OIDC 認証がないため、検証用に次のどちらかでユーザの email を決めます(ADR-0005)。

- `X-User-Email` ヘッダ(CloudFront がそのまま転送する)
- ヘッダがないときは環境変数 `AUTH_DEFAULT_EMAIL`(Terraform が `initial_admin_email` を渡す)

Function URL は IAM 認証で CloudFront の OAC からしか呼べず、検証の範囲では成り立ちます。本番で使う場合は、Cognito や ALB の OIDC など、署名を検証できる認証に置き換えてください。

## 環境変数

| 名前 | 説明 |
| --- | --- |
| `DSQL_ENDPOINT` | Aurora DSQL クラスタのパブリックエンドポイント(ホスト名)。空ならメモリの保存先で動く(ローカル開発用) |
| `DSQL_REGION` | DSQL のリージョン。空なら `AWS_REGION` を使う |
| `DSQL_MAX_CONNS` | 実行環境ごとの最大接続数。1〜3(既定 2) |
| `INITIAL_ADMIN_EMAIL` | 初期 admin の email。`users` が空のときだけ投入する |
| `AUTH_DEFAULT_EMAIL` | `X-User-Email` ヘッダがないときの既定のユーザ(検証用) |
| `OPENTELEMETRY_COLLECTOR_CONFIG_URI` | ADOT の Lambda レイヤーが読む Collector の設定。S3 の `collector.yaml` を指す |
| `OTEL_SERVICE_NAME` | サービスの名前(`orders-api`) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 送り先。コードには書かず、既定の `localhost:4317`(同じ実行環境の ADOT レイヤー)に送る |

## 接続プールとマイグレーション

- 接続プールは実行環境ごとにモジュールスコープに 1 つ置き、最大接続数 1〜3、最大寿命 55 分、TLS 必須にする(ADR-0001)。
- 接続は公式の Aurora DSQL Go コネクタ(`github.com/awslabs/aurora-dsql-connectors/go/pgx/dsql`)を使い、IAM のトークンを接続を開くたびに作る。Secrets Manager は使わない。
- スキーマは `internal/platform/migrations/*.sql` に置き、`cmd/migrate` で適用する。Aurora DSQL の制約(1 トランザクションに DDL は 1 つ、トリガーと外部キーは使えない)に合わせ、各ファイルは 1 つの DDL 文にしている。
- SQL と結果はログに出さない。注文の保存と認可の結果は Debug レベルのログにし、既定の Info レベルではリクエストごとのログを出さない(ログの量を抑える。ADR-0008)。エラーと起動時のログは残し、`trace_id` でトレースと紐付ける。

### マイグレーションの実行

手元の AWS の認証情報(対象のアカウント)で DSQL のパブリックエンドポイントに接続する。

```sh
export DSQL_ENDPOINT="<terraform output -raw dsql_endpoint>"
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  -e DSQL_ENDPOINT -e AWS_REGION -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
  golang:1.27-bookworm go run ./cmd/migrate
```

## ビルドとテスト

Lambda のパッケージ(zip)は `scripts/build-lambda.sh` で作る(Docker の `golang:1.27-bookworm` で arm64 向けにビルドする)。

```sh
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...
```

Postgres の統合テストは `TEST_DATABASE_DSN` があるときだけ実行し、無ければ飛ばす。
