# ローカル開発環境

手元の PC で API と Web のフロントエンドを動かし、ロールごとの画面と API の動きを確かめるための手順である。
構成の判断は [ADR-0011](adr/0011-frontend-with-react-and-local-dev-environment.md) に記録した。

## 前提

- Docker と Docker Compose
- 任意: Node.js 22 と npm(フロントエンドだけを npm で動かすとき)
- 任意: Go 1.27(API だけを手元で動かすとき)
- DB クライアント: DBeaver

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web) |
| `examples/otel-go/` | Go の API。マイグレーション(`migrations/0001_init.sql`)とシード(`migrations/seed.sql`)を含む |
| `examples/web/` | React + Vite の SPA。本番は nginx のコンテナで配る |
| `terraform/` | 本番の構成を Terraform で作るルートモジュール |

## 起動手順

リポジトリのルートで次を実行する。

```sh
docker compose up --build
```

- Web は http://localhost:3000 で開く。nginx のコンテナの 8080 を 3000 に公開している。
- API は http://localhost:8080 で動く。`GET /healthz` は認証なしで 200 を返す。
- Web の `/api/` へのリクエストは、nginx が `http://api:8080` に転送する。
- `AUTH_DEV_EMAIL` が `admin@example.com` なので、admin として見える。
- Go のコードやマイグレーションを変えたあとは、`--build` を付けて作り直す。付けないと、前にビルドしたイメージのまま動き、新しいマイグレーションも適用されない。

  ```sh
  docker compose up -d --build api
  ```

別のロールで試すときは、`compose.yaml` の `api` の `AUTH_DEV_EMAIL` を変えて起動し直す。

| ロール | email | グループ |
| --- | --- | --- |
| admin | admin@example.com | なし |
| manager | manager@example.com | sales |
| operator | operator@example.com | sales |
| viewer | viewer@example.com | sales、support |

```sh
docker compose up --build -d api web
```

## フロントだけ npm で動かす

Web のコードを変えながら確かめるときは、Vite の開発サーバーを使う。API は compose で動かしておく。

```sh
cd examples/web
npm ci
npm run dev
```

- http://localhost:5173 で開く。
- `/api` へのリクエストは `http://localhost:8080`(compose の API)にプロキシされる。

## DB への接続(DBeaver)

DB は compose の `db` サービスで動き、Postgres のポート 5432 をホストに公開している。
DBeaver で新しい接続を作り、次を入れる。

| 項目 | 値 |
| --- | --- |
| ホスト | `localhost` |
| ポート | `5432` |
| データベース | `orders` |
| ユーザー | `postgres` |
| パスワード | `postgres` |
| SSL | 無効(`sslmode=disable`) |

テーブルは `users`(ユーザとロール)、`user_groups`(ユーザとグループ)、`schema_migrations`(適用済みのマイグレーション)である。

## タイムゾーン

時刻はすべて UTC で扱う。

- アプリ(Go)は `time.Now().UTC()` で UTC の時刻を作る。
- DB の時刻の列は `TIMESTAMPTZ`(絶対時刻)で保存する。本番の RDS はパラメータグループで `timezone` を `UTC` に固定している。ローカルの compose も `TZ=UTC` を設定している。
- CloudWatch Logs の時刻も UTC である。
- DBeaver などのクライアントでの表示は、セッションやクライアントのタイムゾーン設定に従う。UTC で見たいときは、接続の設定でタイムゾーンを UTC にするか、クエリの前に `SET TIME ZONE 'UTC';` を実行する。

## マイグレーション

マイグレーションは `examples/otel-go/migrations/*.sql` を API のバイナリに埋め込み(embed)、起動時にファイル名順に適用する。
適用したマイグレーションは `schema_migrations` に記録され、適用済みのものは再実行されない。

- `0001_init.sql`: `users`、`user_groups`、`schema_migrations` を作る
- `0002_users_updated_at_trigger.sql`: `users` を UPDATE したときに `updated_at` を自動で `now()` にするトリガーを作る。アプリからでも、DBeaver などで直接 UPDATE したときでも更新される
  - `user_groups` は行の追加と削除だけで、行の更新がないため時刻の列は持たない

スキーマを変えるときは `examples/otel-go/migrations/` に `0003_xxx.sql` のような新しいファイルを追加する。
適用済みのファイル(`0001_init.sql` など)は書き換えない。

## シード

compose の `api` は `-seed` を付けて起動し、`examples/otel-go/migrations/seed.sql` の 4 ユーザを入れる。
`ON CONFLICT DO NOTHING` なので、何度実行しても結果は同じである。

手元で Go を直接動かすときは、環境変数を設定してから次を実行する。

```sh
cd examples/otel-go
go run . -seed
```

## テストの実行

### Go

Go は Docker の `golang:1.27` イメージで実行する。`examples/otel-go` で次を実行する。

```sh
docker run --rm -v "$PWD":/src -w /src golang:1.27 go test ./...
```

Postgres を使う統合テスト(`users_pg_test.go`)は、`TEST_DATABASE_DSN` を渡すと動く。渡さないときはスキップされる。

```sh
docker run --rm -v "$PWD":/src -w /src \
  -e TEST_DATABASE_DSN='postgres://postgres:postgres@host.docker.internal:5432/postgres?sslmode=disable' \
  golang:1.27 go test ./...
```

### Web

```sh
cd examples/web
npm test
```

Vitest で実行し、カバレッジは lcov で `examples/web/coverage/lcov.info` に出す。

## 本番との違い

| 項目 | 本番 | ローカル |
| --- | --- | --- |
| 認証 | ALB の OIDC(Google)。アプリは `x-amzn-oidc-data` の email を使う | `AUTH_DEV_EMAIL` の email で認証されたものとして扱う |
| DB 接続 | Secrets Manager からパスワードを取得して RDS に接続する | `DATABASE_DSN` で Postgres に直接接続する |
| ログとトレース | ADOT Collector から X-Ray、AMP、CloudWatch Logs へ送る | `OTEL_SDK_DISABLED=true` で無効にする |
| 配信 | ALB がパスで `/` を Web、`/api` を API に振り分ける | nginx が `/api/` を `http://api:8080` にプロキシする |
| シード | なし | `-seed` で `seed.sql` を適用する |

## 注意

- `AUTH_DEV_EMAIL` はローカル専用である。本番の Terraform には設定しない。設定すると、ALB を通らないリクエストが誰でもその email として通る。
- 認証情報やパスワードを git に書かない。`compose.yaml` の値はローカル専用の固定値である。
- Web の「ログアウト」リンク(`/logout`)はローカルでは案内ページを返すだけで、ログアウトはしない。別のロールに切り替えるときは `compose.yaml` の `AUTH_DEV_EMAIL` を変えて起動し直す。
