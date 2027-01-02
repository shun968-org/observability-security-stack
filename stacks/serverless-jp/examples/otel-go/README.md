# orders-api(Lambda 4 つと、Aurora DSQL のマイグレーション)

serverless-jp 構成の Go のアプリです。すべて VPC の外の Lambda(東京、arm64)で動きます。

| コマンド | 起動のきっかけ | 役割 |
| --- | --- | --- |
| `cmd/api` | API Gateway の `ANY /api/{proxy+}` | 注文とユーザ管理の API。Aurora DSQL に保存し、OpenTelemetry で計測する |
| `cmd/static` | API Gateway の `GET /` と `GET /{proxy+}` | 非公開の S3 から SPA のファイルを読んで返す(ADR-0006) |
| `cmd/record-blocked` | WAF のログのサブスクリプションフィルタ | 送信元 IP ごとのブロックを数え、DynamoDB に記録する(ADR-0010) |
| `cmd/sync-ipset` | EventBridge(5 分ごと) | 拒否中の IP を WAF の IP セットに反映する(ADR-0010) |
| `cmd/migrate` | 手元から実行する | DSQL のスキーマ、API 用の DB ロール、最初の admin を用意する |

## パッケージ構成

業務ごとにパッケージを分け、ルールは Service に置く。依存は内向き(ハンドラ → ルール → 保存先のインターフェース)で、業務パッケージ同士は互いを呼ばない。
許可する依存の組は `scripts/check-go-layering.sh` の表にあり、コミット前と CI で検査する。

| パッケージ | 役割 |
| --- | --- |
| `internal/httpapi` | API の HTTP の入口。ルーティング、リクエストの解釈、応答の書き出し、計測 |
| `internal/auth` | 認証(Cognito のクレーム)と認可(ロール、ルートごとの権限表、ミドルウェア) |
| `internal/user` | ユーザとグループ、ロール。ルールは `service.go`、保存先は `memory.go` / `postgres.go` |
| `internal/order` | 注文。ルールは `order.go`、保存先はメモリと Aurora DSQL(`postgres.go`) |
| `internal/platform` | DSQL の接続プール(公式の Go コネクタ)、マイグレーション、DB ロールの準備、OpenTelemetry の初期化 |
| `internal/static` | 静的配信。Content-Type、gzip、ETag、CSP などのヘッダ |
| `internal/denylist` | 動的 IP 拒否リスト。拒否する条件、DynamoDB への記録、WAF への反映 |

## 認証と認可

- API Gateway の Cognito オーサライザーが `Authorization` ヘッダの ID トークンを検証し、通ったリクエストだけが Lambda に届く。
- Lambda は、イベントの `requestContext.authorizer.claims` からユーザを決める。`token_use` が `id` で、`email_verified` が真のときだけ認める。**HTTP のヘッダからは決めない**(serverless 構成の検証用の `X-User-Email` は受け付けない)。
- ロールは DB の `app.users` で決める。Cognito にいても、DB に登録がなければ 403 になる。この 403 の本文にだけ `code: "USER_NOT_REGISTERED"` を付け、WAF の 403 と画面で見分ける。
- 監査ログには、email の代わりに Cognito の `sub`(`actor_sub`)とルートの形(`/api/users/{email}`)を残す。

| メソッド | パス | 必要ロール | 応答 |
| --- | --- | --- | --- |
| GET | `/api/me` | 認証済みの全ロール | 200 `{"email","role","groups"}`(groups は昇順、なければ `[]`) |
| GET | `/api/orders` | viewer 以上 | 200 `{"orders":[{"id","item"}]}` |
| POST | `/api/orders` | operator 以上 | body `{"item":"..."}`。item が空なら 400。201 `{"id","item"}` |
| GET | `/api/users` | manager 以上 | 200 `{"users":[{"email","role","groups"}]}`(manager は共有グループのユーザのみ) |
| PUT | `/api/users/{email}` | manager 以上 | body `{"role":"..."}`。200 `{"email","role","groups","invite_sent"}` |
| POST | `/api/users/{email}/invite` | admin | 招待メールの再送。この構成では送らないので 502 |
| PUT | `/api/users/{email}/groups/{group}` | admin | 204 |
| DELETE | `/api/users/{email}/groups/{group}` | manager 以上 | 204 |
| DELETE | `/api/users/{email}` | admin | 204(最後の admin は不可) |

表にないルートはデフォルト拒否で 403 になる。

API でユーザを登録しても、Cognito のアカウントは作られない。利用者を増やすときは両方に登録する(`terraform/README.md` の「利用者を増やす」)。

## 環境変数

値は Terraform(`terraform/lambda.tf`)が渡す。

| コマンド | 名前 | 説明 |
| --- | --- | --- |
| api | `DSQL_ENDPOINT` | Aurora DSQL のパブリックエンドポイント。空ならメモリの保存先で動く |
| api | `DSQL_REGION` | DSQL のリージョン。空なら `AWS_REGION` |
| api | `DSQL_USER` | DB のロール。`orders_api`。空なら admin |
| api | `DSQL_MAX_CONNS` | 実行環境ごとの最大接続数。1〜3(既定 2) |
| api | `OPENTELEMETRY_COLLECTOR_CONFIG_URI` | ADOT の Lambda レイヤーが読む Collector の設定(S3) |
| api | `OTEL_SERVICE_NAME` | サービスの名前(`orders-api`) |
| api | `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://127.0.0.1:4317`。SDK の既定は TLS なので、`http://` の指定が要る |
| static | `FRONTEND_BUCKET` | SPA のファイルを置いた S3 バケット |
| record-blocked、sync-ipset | `DENY_TABLE` | 拒否リストの DynamoDB テーブル |
| record-blocked | `DENY_RULE_ID` | 拒否リスト自身の WAF ルールの名前。このルールのブロックは数えない |
| sync-ipset | `DENY_IPV4_SET_ID`、`DENY_IPV4_SET_NAME`、`DENY_IPV6_SET_ID`、`DENY_IPV6_SET_NAME` | 反映先の IP セット |
| migrate | `DSQL_ENDPOINT`、`LAMBDA_ROLE_ARN`、`INITIAL_ADMIN_EMAIL` | `scripts/migrate.sh` が渡す |

## Aurora DSQL

- 接続プールは実行環境ごとに 1 つ置き、最大接続数 1〜3、最大寿命 55 分、TLS 必須にする(ADR-0001)。
- 接続は公式の Go コネクタ(`github.com/awslabs/aurora-dsql-connectors/go/pgx/dsql`)を使い、IAM のトークンを接続のたびに作る。
- Lambda は専用の DB ロール `orders_api` で接続し、`app` スキーマの表の読み書きだけができる。スキーマを変えられる admin は、手元の `cmd/migrate` だけが使う。
- 同時に同じ行を書くと、DSQL は片方を SQLSTATE `40001` で失敗させる。書き込みはトランザクションにまとめ、公式コネクタの `occretry` で全体をやり直す。
- スキーマは `internal/platform/migrations/*.sql` に置く。1 トランザクションに DDL は 1 つという制約に合わせ、1 ファイルを 1 つの DDL 文にする。

## 計測とログ

- SDK からは OTLP で同じ実行環境の ADOT レイヤーに送り、X-Ray と AMP へ流す(ADR-0004)。Lambda は応答を返すと止まるので、応答の前に送り切る。
- Collector の設定は `collector-lambda.yaml` にあり、Terraform が宛先を埋めて S3 に置く。
- SQL の文、引数、結果、email、リクエストのパスは、ログにもトレースにも出さない。

## ビルドとテスト

```sh
scripts/build-lambda.sh                        # stacks/serverless-jp で実行する。dist/ に zip を 4 つ作る
```

```sh
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...
```

Postgres の統合テストは、`TEST_DATABASE_DSN` があるときだけ実行し、なければ飛ばす。CI では必ず実行する。
Postgres では DSQL 固有の動き(IAM の認証、`AWS IAM GRANT`、`40001` の発生)は確かめられないので、R3 で確かめる。
