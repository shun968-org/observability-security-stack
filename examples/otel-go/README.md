# orders-api(OpenTelemetry のサンプル)

Go の API に OpenTelemetry の SDK を組み込み、ALB の OIDC(Google)ヘッダからユーザを認証して、RDS のロールとグループで認可するサンプルです。React の SPA を別の ECS サービス(Web)で配る前提で、API のルートはすべて `/api` 配下にあります(ALB は `/` を Web、`/api/*` を API に振り分け、パスは書き換えません)。

## パッケージ構成

業務ごとにパッケージを分け、ルールは Service に置く。依存は内向き(ハンドラ → ルール → 保存先のインターフェース)で、業務パッケージ同士は互いを呼ばない。

| パッケージ | 役割 |
| --- | --- |
| `cmd/api` | 起動だけ。環境変数の読み込み、OpenTelemetry の初期化、依存の組み立て |
| `internal/httpapi` | HTTP の入口。ルーティング、リクエストの解釈、応答の書き出し |
| `internal/auth` | 認証(`x-amzn-oidc-data` の検証)と認可(ロール、ルートごとの権限表、ミドルウェア) |
| `internal/user` | ユーザとグループ、ロール、招待メール。ルールは `service.go`、保存先は `memory.go` / `postgres.go` |
| `internal/order` | 注文(メモリ) |
| `internal/platform` | DB 接続、マイグレーション、シークレットの取得、OpenTelemetry の初期化 |

## エンドポイントと必要ロール

| メソッド | パス | 必要ロール | 応答 |
| --- | --- | --- | --- |
| GET | `/healthz` | 認証なし | 200(ALB のヘルスチェック用) |
| GET | `/api/me` | 認証済みの全ロール | 200 `{"email","role","groups"}`(groups は昇順、なければ `[]`) |
| GET | `/api/orders` | viewer 以上 | 200 `{"orders":[{"id","item"}]}` |
| POST | `/api/orders` | operator 以上 | body `{"item":"..."}`。item が空なら 400。201 `{"id","item"}` |
| GET | `/api/users` | manager 以上 | 200 `{"users":[{"email","role","groups"}]}`(manager は共有グループのユーザのみ) |
| PUT | `/api/users/{email}` | manager 以上 | body `{"role":"..."}`。200 `{"email","role","groups","invite_sent"}`(`invite_sent` は新規登録のときだけ。招待メールを送れたか) |
| POST | `/api/users/{email}/invite` | admin | 登録済みユーザに招待メールを再送。200 `{"email","invite_sent":true}`、送れなければ 502 |
| PUT | `/api/users/{email}/groups/{group}` | admin | 204 |
| DELETE | `/api/users/{email}/groups/{group}` | manager 以上 | 204 |
| DELETE | `/api/users/{email}` | admin | 204(最後の admin は不可) |

表にないルートはデフォルト拒否で 403 になります。詳しい権限ルールは [ADR-0010](../../docs/adr/0010-use-alb-oidc-with-google-and-rbac.md) を参照してください。

## x-amzn-oidc-data の検証

`ALB_ARN` が設定されているときは、ALB が付ける `x-amzn-oidc-data`(JWT)を検証してから email を使います(ADR-0013)。

1. ヘッダの `alg` が `ES256`、`kid` が URL に置ける文字だけ、`signer` が `ALB_ARN` と一致すること
2. `exp` があり、現在時刻より先であること
3. `kid` の公開鍵を `OIDC_KEYS_URL` + `kid` から取得し(`OIDC_KEYS_PROXY` があればそのプロキシ経由)、`ヘッダ.ペイロード` に対する ES256 の署名が正しいこと

鍵は `kid` ごとにメモリに覚え、知らない `kid` が来たときだけ取りに行きます。どれかが合わなければ 401 にします。
`ALB_ARN` が空のとき(ローカル開発)は検証しません。ローカルの疑似 ALB は署名なしの JWT を作るためです。

## 環境変数

| 名前 | 説明 |
| --- | --- |
| `DATABASE_DSN` | 設定されているときは Secrets Manager を使わず、この DSN で Postgres に接続する(ローカル開発用。`sslmode=disable` でもよい)。`DB_HOST` より優先 |
| `AUTH_DEV_EMAIL` | ローカル開発専用。`x-amzn-oidc-data` ヘッダがないとき、この email で認証されたものとして扱う。ヘッダがあればヘッダを優先する。本番の Terraform には設定しない |
| `ALB_ARN` | 検証する ALB の ARN。設定すると `x-amzn-oidc-data` の署名と `signer` を検証する。空なら検証しない(ローカル開発)。本番の Terraform では必ず設定する |
| `OIDC_KEYS_URL` | ALB の公開鍵を配る場所。`https://public-keys.auth.elb.<region>.amazonaws.com/` |
| `OIDC_KEYS_PROXY` | 公開鍵の取得にだけ使う HTTP プロキシ。本番では公開鍵のホストだけを通すプロキシを指定する。空なら直接取りに行く |
| `DB_HOST` | RDS のホスト。`DATABASE_DSN` が空のとき使う |
| `DB_NAME` | DB 名 |
| `DB_SECRET_ARN` | マスターユーザーのシークレットの ARN(Secrets Manager) |
| `INITIAL_ADMIN_EMAIL` | 初期 admin の email。`users` が空のときだけ投入する |
| `MAIL_FROM` | 招待メールの送信元。空なら招待メールを送らない |
| `APP_BASE_URL` | 招待メールに載せるログイン画面の URL。空なら `http://localhost:3000` |
| `SMTP_ADDR` | 設定されているときは SMTP(ローカルの Mailpit など)で招待メールを送る。空なら Amazon SES |

`DATABASE_DSN` と `DB_HOST` がどちらも空なら、メモリのユーザストアで起動します。

## マイグレーションと seed

- `internal/platform/migrations/*.sql` を `embed` で埋め込み、起動時にファイル名順に適用します。適用済みのバージョンは `schema_migrations` に記録され、再起動しても二重に適用しません。
- `0002_users_updated_at_trigger.sql` で、`users` の UPDATE 時に `updated_at` を自動で `now()` にするトリガーを作ります(アプリからでも DBeaver などで直接 UPDATE しても更新されます)。
- `internal/platform/migrations/seed.sql` は自動テスト(統合テスト)専用のダミーアカウントで、マイグレーションには含めません。`-seed` を付けて起動したときだけ、マイグレーションの後に適用します(`ON CONFLICT DO NOTHING` なので冪等)。ローカルで手動確認するときは seed を使わず、`INITIAL_ADMIN_EMAIL` に自分の Google アカウントの email を指定します。
  - `admin@example.com`(admin、グループなし)
  - `manager@example.com`(manager、`sales`)
  - `operator@example.com`(operator、`sales`)
  - `viewer@example.com`(viewer、`sales`、`support`)

## 招待メール

admin が新しい email を登録したとき(`PUT /api/users/{email}` で未登録だったとき)だけ、招待メールを送ります。ロールの変更では送りません。

- 送信の実装は `InviteMailer` インターフェースで切り替えます(`internal/user/invite.go`)。
  - `MAIL_FROM` が空: 送らない(noop)
  - `SMTP_ADDR` がある: SMTP(認証なし。ローカルの Mailpit で使う)
  - それ以外: Amazon SES の `SendEmail`(タスクロールの `ses:SendEmail` で送る)
- メールには招待されたこと、ロール、ログイン URL(`APP_BASE_URL`)、ログインの手順を載せます。
- 送信に失敗しても登録は成功として返し、応答の `invite_sent` を `false` にして、ログに「招待メールの送信に失敗した」を残します。画面はその旨を表示し、一覧の「招待メールを再送」(`POST /api/users/{email}/invite`、admin のみ)から送り直せます。再送の失敗は 502 で返します。

## テスト

Postgres の統合テストは `TEST_DATABASE_DSN` があるときだけ実行し、無ければ飛ばします。

```sh
docker run --rm -d --name pgtest -e POSTGRES_PASSWORD=postgres -p 55433:5432 postgres:17-alpine

docker run --rm --network host -v "$PWD":/src -w /src \
  -e TEST_DATABASE_DSN='postgres://postgres:postgres@127.0.0.1:55433/postgres?sslmode=disable' \
  golang:1.27 sh -c 'go test -count=1 ./...'

docker stop pgtest
```

ローカル開発環境の詳しい手順は [docs/local-development.md](../../docs/local-development.md) を参照してください。
