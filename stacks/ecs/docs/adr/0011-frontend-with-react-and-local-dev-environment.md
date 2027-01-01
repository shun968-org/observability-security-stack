# ADR-0011: フロントエンドを React の SPA にし、ローカル開発を docker compose で行う

- ステータス: 採用
- 日付: 2026-12-31
- 関連: [ADR-0005](0005-split-api-and-web-into-separate-ecs-services.md)、[ADR-0006](0006-serve-frontend-from-ecs-without-cloudfront.md)、[ADR-0010](0010-use-alb-oidc-with-google-and-rbac.md)、[local-development.md](../local-development.md)(ローカル開発環境の手順)

## コンテキスト

ADR-0005 で API と Web を別の ECS サービスにし、ADR-0006 で Web は CloudFront を使わず ECS のサービスとして ALB の配下に置くと決めた。ADR-0010 で認証は ALB の OIDC(Google)、認可はアプリが RDS のロールとグループで行うと決めた。フロントエンドの中身と、手元で動かして確かめる方法がまだ決まっていない。

働く制約は次の 2 つである。

- Web タスクもプライベートサブネットに置く(ADR-0004)。ALB がパスで `/` を Web、`/api` を API に振り分ける(ADR-0005、ADR-0006)。
- 手元には ALB の OIDC 認証、RDS、Secrets Manager、ADOT Collector がない。それでも画面と API を手元で動かし、ロールごとの動きを確かめたい。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| React + Vite の SPA を nginx のコンテナで配る | 採用 | 静的ファイルで配れ、ECS の Web サービスにそのまま載る。ALB のパス振り分けに合う |
| サーバー側で描画する(SSR) | 却下 | 今回の画面に SSR の要る要件はない。コンテナが増える |
| S3 + CloudFront で配る | 却下 | 国内限定の要件で CloudFront は使えない(ADR-0006) |
| ローカル開発は AWS 上に作った環境を使う | 却下 | 費用と手間がかかる。OIDC のログインなしでロールごとの動きを試せない |
| ローカル開発は docker compose(Postgres、API、Web) | 採用 | 認証と DB 接続の 2 点を差し替えれば、本番と同じコンテナを手元で動かせる |

## 決定

**フロントエンドは React + Vite + TypeScript の SPA とし、nginx のコンテナ(ECS の Web サービス、port 8080)で配る。API は `/api` 配下に置き、ALB のパスで振り分ける。ローカル開発は docker compose で行い、認証は `AUTH_DEV_EMAIL`、DB 接続は `DATABASE_DSN` で Secrets Manager を外し、マイグレーションは埋め込んだ SQL を起動時に適用し、シードは `-seed` で入れる。**

決定の内容:

1. フロントエンドは `examples/web` に置き、React + Vite + TypeScript で書く。ビルドすると静的ファイルになり、nginx のコンテナで配る。nginx は SPA のフォールバックを持ち、`/healthz` で 200 を返し、`/api/` を API にプロキシする。ECS の Web サービスのポートは 8080 とする。
2. API のルートは `/api` 配下(`/api/me`、`/api/orders`、`/api/users` など)に置く。`GET /healthz` は認証なしで 200 を返す。本番の ALB は `/` を Web、`/api` を API に振り分ける(ADR-0005、ADR-0006 の実装)。
3. ローカル開発はリポジトリのルートの `compose.yaml` で行う。Postgres(`db`)、Go の API(`api`)、nginx の Web(`web`)の 3 つのコンテナを起動し、Web は http://localhost:3000、API は http://localhost:8080 で開く。Web の `/api/` は nginx が `http://api:8080` にプロキシする。フロントだけは `npm run dev`(port 5173、`/api` は `http://localhost:8080` にプロキシ)で動かせる。
4. ローカル専用の環境変数を 2 つ足す。
   - `AUTH_DEV_EMAIL`: ALB の `x-amzn-oidc-data` ヘッダがないときに、この email で認証されたものとして扱う。ローカル専用であり、本番の Terraform には設定しない。
   - `DATABASE_DSN`: 設定されているときは Secrets Manager を使わず、この DSN で Postgres に接続する。
   - あわせて `OTEL_SDK_DISABLED=true` で OpenTelemetry を無効にし、`INITIAL_ADMIN_EMAIL` で最初の admin を入れる。
5. マイグレーションは `examples/otel-go/migrations/0001_init.sql` をバイナリに埋め込み(embed)、起動時に適用して `schema_migrations` に記録する。適用済みのものは再実行しない。スキーマの変更は `0002_xxx.sql` を追加する。
6. シードは `examples/otel-go/migrations/seed.sql` に置き、起動引数 `-seed` で適用する。`ON CONFLICT DO NOTHING` で冪等にし、admin、manager、operator、viewer の 4 ユーザを入れる(admin はグループなし、manager と operator は sales、viewer は sales と support)。
7. テストは Go を `go test ./...`(Postgres の統合テストは `TEST_DATABASE_DSN` を渡すと動く)、Web を `npm test`(Vitest、カバレッジは lcov で `examples/web/coverage/lcov.info`)とする。どちらも CI(SonarQube Cloud)で実行する。

判断の根拠:

1. **本番と同じコンテナを手元で動かせる。** 差し替えるのは認証と DB 接続の 2 点だけで、nginx、API、マイグレーション、シードの動きは本番と同じものを使う。
2. **ALB のパス振り分けにそのまま合う。** SPA の静的ファイルを nginx で配れば、`/` は Web、`/api` は API で分けられる(ADR-0005、ADR-0006)。
3. **OIDC なしでロールごとの動きを試せる。** `AUTH_DEV_EMAIL` を変えて起動し直すだけで、manager、operator、viewer の画面と API の応答を確かめられる。
4. **Secrets Manager を外しても、スキーマの適用は自動で済む。** 埋め込んだ SQL を起動時に適用するので、`docker compose up` だけで DB が使える状態になる。

## 結果

- ローカルでは、`docker compose up --build` で http://localhost:3000 を開くと、`AUTH_DEV_EMAIL=admin@example.com` の admin として見える。`compose.yaml` の `AUTH_DEV_EMAIL` を manager、operator、viewer の email に変えて起動し直すと、そのロールで試せる。
- 本番との違いは、認証(ALB の OIDC(Google) / `AUTH_DEV_EMAIL`)、DB 接続(Secrets Manager / `DATABASE_DSN`)、ログとトレース(ADOT Collector / `OTEL_SDK_DISABLED`)、配信(ALB のパス振り分け / nginx のプロキシ)、シード(なし / `-seed`)の 5 点である。
- 受け入れた不利益: `AUTH_DEV_EMAIL` は、設定すると ALB を通らないリクエストが誰でもその email として通る。本番の Terraform には設定しない。設定したら気づけるよう、本番のタスク定義にこの変数が入っていないことを確かめる。
- ローカルの DB クライアントは DBeaver を想定する。ホスト `localhost`、ポート 5432、データベース `orders`、ユーザー `postgres`、パスワード `postgres`(`sslmode=disable`)で接続し、`users`、`user_groups`、`schema_migrations` を眺める。
- シードのユーザは、admin@example.com(admin、グループなし)、manager@example.com(manager、groups: sales)、operator@example.com(operator、groups: sales)、viewer@example.com(viewer、groups: sales, support)である。
- マイグレーションを起動時に適用するので、API のタスクが複数同時に起動したときに同じ SQL を競合して適用しないよう、適用の記録(`schema_migrations`)で直列化する必要がある。ローカルは 1 タスクなので問題にならない。
- 追記(2026-12-31): ローカルの認証は、疑似 ALB の nginx と `oauth2-proxy` で Google の OIDC を実際に通す形に変えた(本番の ALB の `authenticate-oidc` に合わせる)。`AUTH_DEV_EMAIL` は API を直接叩くときだけ使う。シード(`seed.sql`、`-seed`)は自動テスト専用にし、ローカルで手動かすときは `.env` の `INITIAL_ADMIN_EMAIL` に自分の Google アカウントを指定する。招待メールは [ADR-0012](0012-send-invitation-email-with-amazon-ses.md) を参照。
- 参考:[Vite](https://vite.dev/)、[React](https://react.dev/)、[Vitest](https://vitest.dev/)、[Docker Compose](https://docs.docker.com/compose/)、[DBeaver](https://dbeaver.io/)
