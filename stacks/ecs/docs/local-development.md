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
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web、疑似 ALB、Mailpit) |
| `dev/local-alb/` | ローカル専用の疑似 ALB の nginx 設定(njs で `x-amzn-oidc-data` を作る)とログインページ |
| `.env.example` | ローカル開発用の環境変数の例(`INITIAL_ADMIN_EMAIL`、Google の OAuth クライアントの認証情報) |
| `examples/otel-go/` | Go の API。起動は `cmd/api`、業務は `internal/` のパッケージ、マイグレーション(`internal/platform/migrations/*.sql`)を含む |
| `examples/web/` | React + Vite の SPA。本番は nginx のコンテナで配る |
| `terraform/` | 本番の構成を Terraform で作るルートモジュール |

## Google の OAuth クライアントの準備

ローカルでも本番と同じく、Google のログイン画面で認証する。そのために、自分の Google Cloud プロジェクトで OAuth クライアントを作る(一度作れば使い回せる)。

1. [Google Cloud の認証情報](https://console.cloud.google.com/apis/credentials)で「認証情報を作成」→「OAuth クライアント ID」を選ぶ(初回は同意画面の設定を求められる。種類は「外部」、テスト中は「テストユーザー」に自分の Google アカウントを追加する)
2. アプリケーションの種類は「ウェブ アプリケーション」にする
3. 「承認済みのリダイレクト URI」に `http://localhost:3000/oauth2/callback` を追加する
4. 発行されたクライアント ID とクライアントシークレットを `.env` の `GOOGLE_OAUTH_CLIENT_ID` と `GOOGLE_OAUTH_CLIENT_SECRET` に書く

## 起動手順

ログインには自分の Google アカウントを使う。ダミーのアカウントは使わない(テスト用のアカウントは自動テストの中だけに出てくる)。

`stacks/ecs/` で、`.env` を用意してから起動する。`.env` は git にコミットしない。

```sh
cp .env.example .env
# .env を書き換える
#   INITIAL_ADMIN_EMAIL: 自分の Google アカウントの email(最初の admin になる)
#   GOOGLE_OAUTH_CLIENT_ID / GOOGLE_OAUTH_CLIENT_SECRET: 上の手順で作った OAuth クライアントの値
#   OAUTH2_PROXY_COOKIE_SECRET: openssl rand -hex 16 で作った値
docker compose up --build
```

- ブラウザで http://localhost:3000 を開く。未ログインなので、ローカル用の疑似 ALB(`local-alb`)が `/dev/login` にリダイレクトする。
- `/dev/login` のページで「Google でログイン」を押すと、Google のログイン画面に移動する(本番の ALB の OIDC 認証と同じ流れ)。Google アカウントで認証すると元の画面に戻る。
- 認証は `oauth2-proxy` が担当する。認証済みの email を `local-alb` が受け取り、本番の ALB と同じく `x-amzn-oidc-data` ヘッダを付けて Web(`/`)と API(`/api/*`)に振り分ける。アプリのコードは本番と同じものを使う。
- `users` が空のときは、`INITIAL_ADMIN_EMAIL` のアカウントが admin として投入される。最初にログインするこのアカウントが admin になる。
- ヘッダーの「ログアウト」を押すと、Cookie が消えて `/dev/login` に戻る。
- 招待メールはローカルの Mailpit に届く。http://localhost:8025 を開くと、登録した email 宛ての招待メール(ロールとログイン URL)を読める。
- API(http://localhost:8080)を直接叩くときは認証ヘッダがないので、`AUTH_DEV_EMAIL`(ローカルでは `INITIAL_ADMIN_EMAIL` と同じ値)のユーザーとして扱われる。`GET /healthz` は認証なしで 200 を返す。
- Go のコードやマイグレーションを変えたあとは、`--build` を付けて作り直す。付けないと、前にビルドしたイメージのまま動き、新しいマイグレーションも適用されない。
- 前の手順で `seed.sql` のダミーユーザーが DB に残っているときは、`docker compose down -v` で DB を消してから起動し直す。`users` が空でないと `INITIAL_ADMIN_EMAIL` が投入されない。

  ```sh
  docker compose up -d --build api
  ```

別のロールで試すときは、admin でログインしてユーザ管理画面から別の Google アカウントの email を登録し、ヘッダーの「ログアウト」を押してからそのアカウントで Google にログインする。登録できるロールとグループは [docs/adr/0010-use-alb-oidc-with-google-and-rbac.md](adr/0010-use-alb-oidc-with-google-and-rbac.md) にある。
自分で持っている別の Google アカウントがなければ、その email の登録まではできる(ログインにはそのアカウントが必要)。

## ログインとログアウトの確認

ブラウザでの確認に加えて、リダイレクトと API を curl からも確かめられる。Google のログイン画面を通す部分はブラウザで行う(curl でログインするときは、ブラウザの開発者ツールで `_oauth2_proxy` Cookie の値をコピーして使う)。

```sh
# 未ログインで / を開くと、ログインページにリダイレクトされる(302、Location: /dev/login?next=/)
curl -i http://localhost:3000/

# ログインページの「Google でログイン」は /oauth2/start へ行き、Google のログイン画面にリダイレクトされる(302)
curl -i "http://localhost:3000/oauth2/start?rd=%2F"

# ログイン済みの Cookie を付けると、そのユーザーとして API に届く
curl -sS -b "_oauth2_proxy=<ブラウザの Cookie の値>" http://localhost:3000/api/me

# ログアウトすると、Cookie が消えてログインページに戻る(Set-Cookie: _oauth2_proxy=; Max-Age=0)
curl -i -b "_oauth2_proxy=<ブラウザの Cookie の値>" http://localhost:3000/logout
```

本番の `/logout`(Web の nginx)とローカルの `/logout`(疑似 ALB)の応答は、次のスクリプトでまとめて検査できる。Google のログインも `.env` も要らない。

```sh
scripts/check-web-logout.sh
```

## 招待メールの確認

ユーザ管理画面の「ユーザーを登録」で新しい email を登録すると、API が招待メールを送る。ローカルでは compose の `mailpit` が受け取る。

- 受信箱: http://localhost:8025
- 送信元: `MAIL_FROM`(既定は `noreply@example.link`)
- 本文のログイン URL: `APP_BASE_URL`(既定は `http://localhost:3000`)
- 既存ユーザのロール変更では送らない。メールが送れなくても登録は成功し、API のログに「招待メールの送信に失敗した」が残る

## フロントだけ npm で動かす

Web のコードを変えながら確かめるときは、Vite の開発サーバーを使う。API は compose で動かしておく。

```sh
cd examples/web
npm ci
npm run dev
```

- http://localhost:5173 で開く。
- `/api` へのリクエストは `http://localhost:8080`(compose の API)にプロキシされる。
- ログインを通さない(`AUTH_DEV_EMAIL` のユーザーとして動く)ので、「ログアウト」は使えない。ログアウトは http://localhost:3000 で確かめる。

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

マイグレーションは `examples/otel-go/internal/platform/migrations/*.sql` を API のバイナリに埋め込み(embed)、起動時にファイル名順に適用する。
適用したマイグレーションは `schema_migrations` に記録され、適用済みのものは再実行されない。

- `0001_init.sql`: `users`、`user_groups`、`schema_migrations` を作る
- `0002_users_updated_at_trigger.sql`: `users` を UPDATE したときに `updated_at` を自動で `now()` にするトリガーを作る。アプリからでも、DBeaver などで直接 UPDATE したときでも更新される
  - `user_groups` は行の追加と削除だけで、行の更新がないため時刻の列は持たない

スキーマを変えるときは `examples/otel-go/internal/platform/migrations/` に `0003_xxx.sql` のような新しいファイルを追加する。
適用済みのファイル(`0001_init.sql` など)は書き換えない。

## テスト用の seed

`examples/otel-go/internal/platform/migrations/seed.sql` は自動テスト(統合テスト)専用で、テスト用のダミーアカウントを入れるためのもの。`ON CONFLICT DO NOTHING` なので、何度適用しても結果は同じである。
ローカルの compose では適用しない(手で動かすときは `INITIAL_ADMIN_EMAIL` の実アカウントを使う)。
`-seed` フラグは統合テストから seed を適用するために使う。

```sh
cd examples/otel-go
DATABASE_DSN=... INITIAL_ADMIN_EMAIL=... go run ./cmd/api -seed   # テスト用 DB に対してだけ使う
```

## テストの実行

### Go

Go は Docker の `golang:1.27` イメージで実行する。`examples/otel-go` で次を実行する。

```sh
docker run --rm -v "$PWD":/src -w /src golang:1.27 go test ./...
```

Postgres を使う統合テスト(`internal/user/postgres_test.go` など)は、`TEST_DATABASE_DSN` を渡すと動く。渡さないときはスキップされる。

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
| 認証 | ALB の OIDC(Google)。アプリは `x-amzn-oidc-data` の署名と `signer` を検証してから email を使う(ADR-0013) | `oauth2-proxy` が Google の OIDC で認証し、疑似 ALB(`local-alb`)が `x-amzn-oidc-data` を付ける。ローカルでは `ALB_ARN` を設定しないので署名は検証しない。API を直接叩くときは `AUTH_DEV_EMAIL`(`INITIAL_ADMIN_EMAIL` と同じ) |
| DB 接続 | Secrets Manager からパスワードを取得して RDS に接続する | `DATABASE_DSN` で Postgres に直接接続する |
| ログとトレース | トレースとメトリクスは ADOT Collector から X-Ray、AMP へ送る。ログは標準出力に書き、ECS の awslogs が CloudWatch Logs へ送る | ADOT Collector を置かない。ログは標準出力に出るだけである。`compose.yaml` は `OTEL_SDK_DISABLED=true` を渡しているが、API も使っている Go の SDK(v1.48.0)もこの変数を読まないので、トレースとメトリクスは無効にならない |
| 配信 | ALB がパスで `/` を Web、`/api` を API に振り分ける | nginx が `/api/` を `http://api:8080` にプロキシする |
| 初期 admin | Terraform の `initial_admin_email` | `INITIAL_ADMIN_EMAIL`(`.env`)。ダミーのシードは使わない |
| 招待メール | Amazon SES(API、VPC エンドポイント `email` 経由) | Mailpit(SMTP、http://localhost:8025 で確認) |

## 注意

- `AUTH_DEV_EMAIL` はローカル専用である。本番の Terraform には設定しない。設定すると、ALB を通らないリクエストが誰でもその email として通る。
- `.env` には自分の Google アカウントの email と OAuth クライアントの認証情報を書く。`.env` は git にコミットしない(`.gitignore` に入っている)。
- ローカルの OAuth クライアントは `http://localhost:3000/oauth2/callback` をリダイレクト URI にした開発専用のもの。本番のクライアントとは分ける。
- 認証情報やパスワードを git に書かない。`compose.yaml` の値はローカル専用の固定値である。
- 疑似 ALB(`dev/local-alb/`)はローカル専用で、本番の構成(Terraform)には含めない。本番の `/logout` は Web の nginx が処理し、ALB の認証セッション Cookie を消して `/signed-out` へ移す([ADR-0016](adr/0016-expire-alb-session-cookie-in-web-on-logout.md))。ローカルでは疑似 ALB が先に処理するので、Web の nginx の `/logout` には届かない。
