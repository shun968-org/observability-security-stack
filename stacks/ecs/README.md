# ecs 構成

ECS Fargate で動く Go の API を対象に、監視(トレース、メトリクス、ログ)と脅威検知の構成を決める。
通信の経路と処理の場所を国内に限定する要件を満たすため、タスクは VPC のプライベートサブネットに置き、外への通信は VPC エンドポイントだけにする(ALB の公開鍵を取るプロキシ 1 台だけはパブリックサブネットに置く)。

**例外: Slack への通知は国外で処理される。** 通知に使う Amazon Q Developer in chat applications は、東京リージョンでは処理されない。設定は 4 つのリージョン(オハイオ、オレゴン、シンガポール、アイルランド)に保存・複製され、通知もそのいずれかで処理される([公式ドキュメント](https://docs.aws.amazon.com/chatbot/latest/adminguide/chatbot-regions.html)、2027-01-02 確認)。利用者からの通信、アプリ、DB の経路には使わない。通知も国内で処理するなら、東京リージョンの Amazon SES によるメール通知に替える案がある(SNS → 東京リージョンの Lambda → SES)。ただし、SES から先は受信者のメールサーバーに渡るので、受信側のサーバーも国内にあるものを選ぶ必要がある。2027-01-02 に、受信側も東京の SES に置いた構成で、検知結果 3 件とアラーム 3 件が届くことを確かめた([結果](../serverless-jp/docs/verification.md#通知も国内で処理する案ses-のメール))。この案はスタックには入れていない。

採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![ECS Fargate の API と RDS を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](docs/images/observability-security-stack.png)

## 読む順

1. [docs/themes.md](docs/themes.md) — 扱うテーマの決め方
2. [docs/design.md](docs/design.md) — 構成の判断の索引(前提、判断の基準、結論、構成、検証項目の一覧、構築の順番)
3. [docs/selection.md](docs/selection.md) — 実行基盤と領域ごとの選定、Datadog を外した理由、ECS の料金とサービスの分け方
4. [docs/verification.md](docs/verification.md) — 検証項目の方法、合格の基準、結果
5. [docs/network.md](docs/network.md) — 通信の経路とセキュリティグループ
6. [docs/database.md](docs/database.md) — DB の選定と、DB の中身を調べる接続
7. [docs/frontend.md](docs/frontend.md) — フロントエンドの置き場所
8. [docs/glossary/](docs/glossary/README.md) — 辞書(用語、導入の手順、確かめた結果)
9. [docs/local-development.md](docs/local-development.md) — ローカル開発環境の手順
10. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)

ドキュメントの一覧と置き方は [docs/README.md](docs/README.md) にある。

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `docs/` | ドキュメント本体。設計書と、その詳細 |
| `docs/adr/` | 設計判断の記録(ADR) |
| `docs/glossary/` | 辞書 |
| `docs/images/` | 設計書が使う図(`.drawio` と `.png`) |
| `docs/glossary/images/` | 辞書が使う図(`.drawio` と `.png`) |
| `terraform/` | 構成を Terraform で作るルートモジュール(README、構成図つき) |
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web、疑似 ALB、Mailpit) |
| `dev/local-alb/` | ローカル専用の疑似 ALB の設定(ログインのリダイレクト、Cookie、ヘッダ付与、ログアウト) |
| `examples/otel-go/` | Go と OpenTelemetry のサンプル、Collector の設定例 |
| `examples/web/` | React + Vite の SPA(本番は nginx のコンテナで配る) |
| `scripts/` | スクリプト(ADR の書式、Go と Web のパッケージの依存の検査) |
| `lefthook.yml`(モノレポのルート) | コミット前の検査(ADR の書式、パッケージの依存の向き)の設定 |
| `.github/`(モノレポのルート) | Dependabot、SonarQube Cloud、検査のワークフロー |
| `.claude/skills/managing-adrs/`(モノレポのルート) | ADR の書き方 |

## ローカルで動かす(フロントエンドとバックエンド)

Docker と Docker Compose があれば、`stacks/ecs/` で次を実行して、バックエンド(Go の API)、フロントエンド(React の Web)、DB(Postgres)をまとめて起動できる。

ローカルでも本番と同じく、Google のログイン画面で認証する。そのために、自分の Google Cloud プロジェクトで OAuth クライアントを作り、認証情報を `.env` に書いておく(`.env` は git にコミットしない)。手順は [docs/local-development.md](docs/local-development.md) にある。

```sh
cp .env.example .env
# .env を書き換える
#   INITIAL_ADMIN_EMAIL: 自分の Google アカウントの email(最初の admin になる)
#   GOOGLE_OAUTH_CLIENT_ID / GOOGLE_OAUTH_CLIENT_SECRET: OAuth クライアント(ウェブ アプリケーション)の値
#   OAUTH2_PROXY_COOKIE_SECRET: openssl rand -hex 16 で作った値
docker compose up --build
```

### 動作確認

1. ブラウザで http://localhost:3000 を開く。未ログインなので、ローカル用の疑似 ALB(`local-alb`)が `/dev/login` にリダイレクトする。「Google でログイン」を押すと Google のログイン画面に移動し、`.env` の `INITIAL_ADMIN_EMAIL` の Google アカウントで認証すると Web の画面(注文・ユーザ管理)が表示される。最初にログインしたこのアカウントが admin になる。本番の ALB の OIDC 認証と同じ流れをローカルで確かめられる。
2. API を確認する。疑似 ALB が `/api/*` を API に振り分け、ログインしたユーザーの `x-amzn-oidc-data` ヘッダを付ける。API(http://localhost:8080)を直接叩くときは認証ヘッダがないので、`INITIAL_ADMIN_EMAIL` のユーザーとして扱われる。

   ```sh
   curl -sS http://localhost:8080/api/me      # {"email":"<自分の email>","role":"admin","groups":[]}
   curl -sS http://localhost:8080/api/users   # 登録済みのユーザ
   curl -sS http://localhost:8080/api/orders  # {"orders":[]}
   curl -sS -X POST http://localhost:8080/api/orders \
     -H 'Content-Type: application/json' -d '{"item":"りんご"}'  # {"id":"A-001","item":"りんご"}
   ```

   Cookie を使って http://localhost:3000 経由で叩く手順は [docs/local-development.md](docs/local-development.md) にある。

3. ロールを変えて試す。ヘッダーの「ログアウト」を押すと Cookie が消えて `/dev/login` に戻る。ユーザ管理画面から別の Google アカウントを manager / operator / viewer で登録し、そのアカウントで Google にログインすると、ロールごとの動きを確かめられる。新しいユーザを登録すると招待メールが送られ、ローカルでは http://localhost:8025(Mailpit)で受信内容を読める。

4. 止めるときは次を実行する(DB のデータも消える)。

   ```sh
   docker compose down -v
   ```

- Go のコードやマイグレーションを変えたあとは、`docker compose up -d --build api` で作り直す(`--build` を付けないと、前にビルドしたイメージのまま動く)。
- フロントだけ npm の開発サーバーで動かす場合は、`docker compose up -d db api` のあとに `cd examples/web && npm ci && npm run dev` を実行する(http://localhost:5173。`/api` は `http://localhost:8080` にプロキシされる)。
- DB クライアント(DBeaver)での接続情報、マイグレーション、テストの実行は [docs/local-development.md](docs/local-development.md) にある。

## コミット前の検査

`lefthook` で、コミット前に次の検査を自動で走らせる。違反があればコミットが止まる。

- `scripts/check-adr-format.sh`: ADR の書式(`docs/adr/*.md`)
- `scripts/check-go-layering.sh`: Go のパッケージの依存の向き(`examples/otel-go`)
- `scripts/check-web-layering.sh`: Web の feature の分け方(`examples/web/src`)

クローンしたあとに 1 回だけ、リポジトリのルートで `lefthook install` を実行すると、`.git/hooks/pre-commit` が作られて有効になる。`lefthook` は `brew install lefthook` や公式の手順で入れる。CI(`.github/workflows/checks.yml`)でも同じ検査を走らせる。

## 前提

- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。
- 基本の構成は、別のリポジトリ `practice-terraform` の演習で作ったものを前提にする。
- 図の元は `docs/**/images/*.drawio` で、PNG は draw.io の CLI で書き出す。

## 同じモノレポの構成

- [stacks/serverless](../serverless/README.md) — 国内限定の要件を外したサーバーレス構成(S3、CloudFront、Lambda、Aurora DSQL)
- [stacks/serverless-jp](../serverless-jp/README.md) — VPC と CloudFront を使わずに国内限定を守るサーバーレス構成
