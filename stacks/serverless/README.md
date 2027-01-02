# serverless 構成

国内限定の要件を外した場合のサーバーレス構成を扱う。
S3 と CloudFront でフロントエンドを配り、Lambda(Function URL)と Aurora DSQL で API を動かす。VPC は置かない。
悪用・大量アクセスへの対策として、WAF のマネージドルール(IP reputation・Bot Control)とレートベースルール、
Lambda の予約同時実行、CloudWatch アラーム、AWS Budgets、CloudFront の定額プラン(Pro)で費用の上限を作る(ADR-0007、ADR-0008)。
費用が膨らむ CloudWatch Logs を抑えるため、WAF ログは BLOCK だけを残し、Lambda のリクエストごとの info ログをやめ、保持期間を 7 日にする(ADR-0008)。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![S3 と CloudFront のフロントエンド、Lambda の API、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](docs/images/observability-security-stack-serverless.png)

## 読む順

1. [docs/design.md](docs/design.md) — 構成の索引(前提、判断の基準、結論、構成、ページ一覧、検証項目の一覧)
2. [docs/selection.md](docs/selection.md) — 領域ごとの選定(候補の比較と理由)
3. [docs/abuse-and-cost.md](docs/abuse-and-cost.md) — 費用の上限(悪用・大量アクセスへの備え、料金の比較、費用の見積もり)
4. [docs/comparison.md](docs/comparison.md) — ecs 構成との比較、費用の目安
5. [docs/verification.md](docs/verification.md) — 検証項目の方法と合格の基準
6. [docs/implementation-notes.md](docs/implementation-notes.md) — 実装の結果(Terraform で作るもの、分かったこと、検証したこと)
7. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)
8. [terraform/README.md](terraform/README.md) — Terraform で作るもの、ファイル構成、手順、費用の目安
9. [examples/otel-go/README.md](examples/otel-go/README.md) — Go の API(Lambda、Aurora DSQL、OpenTelemetry)
10. [examples/web/README.md](examples/web/README.md) — React の SPA(S3 と CloudFront、OAC の `x-amz-content-sha256`)

ドキュメントの一覧と置き方は [docs/README.md](docs/README.md) にある。

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `docs/` | ドキュメント本体 |
| `docs/adr/` | 設計判断の記録(ADR) |
| `docs/images/` | 構成図(`.drawio` と `.png`) |
| `terraform/` | 構成を Terraform で作るルートモジュール(README つき) |
| `examples/otel-go/` | Lambda で動く Go の API、Aurora DSQL の接続とマイグレーション、Collector の設定例 |
| `examples/web/` | React + Vite の SPA(本番は S3 に置き、CloudFront から配る) |
| `scripts/` | スクリプト(ADR の書式、Go と Web の依存の向き、Lambda のパッケージ作成) |
| `lefthook.yml`(モノレポのルート) | コミット前の検査(ADR の書式、パッケージの依存の向き)の設定 |
| `.github/`(モノレポのルート) | Dependabot、検査のワークフロー |
| `.claude/skills/managing-adrs/`(モノレポのルート) | ADR の書き方 |

## ローカルで動かす(テストとビルド)

手元に Go のツールチェーンがないため、Go は Docker で回す。

```sh
# Go のビルドとテスト(Docker の golang イメージ)
cd examples/otel-go
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  golang:1.27-bookworm sh -c 'go build ./... && go vet ./... && go test ./...'

# Web のテストとビルド
cd ../web
npm ci
npm test -- --run
npm run build
```

- Go のテストは AAA パターンで書き、保存先と認証はモックに差し替えて疎結合にする。`TEST_DATABASE_DSN` があるときだけ Postgres の統合テストを回す。
- Web のテストは vitest + Testing Library + MSW で書く。`src/api/client.test.ts` で、POST と PUT に `x-amz-content-sha256` が付くことも確かめる。
- API は `DSQL_ENDPOINT` が空ならメモリの保存先で動く(ローカル開発用)。Lambda のハンドラは `cmd/lambda` にあり、ローカルでは単体テストで確かめる。
- Web の開発サーバーは `npm run dev`(5173 番)。`/api` を `http://localhost:8080` にプロキシするので、API を 8080 番で動かすか、プロキシ先を変える。

## デプロイ

AWS のリソースを作る手順である。検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。詳しい手順と費用の目安は [terraform/README.md](terraform/README.md) にある。

### 1. 準備

- Route 53 でドメインを登録し、同じ名前のパブリックホストゾーンを用意する(例: `example.link`)。
- Amazon Q Developer in chat applications の Slack ワークスペースを、コンソール(`us-east-2`)で先に認可しておく(この操作はコンソール専用)。
- state を置く S3 バケットを、このモジュールの外で作る(`terraform/README.md` の手順)。
- `terraform.tfvars` に `domain_name`、`initial_admin_email`、`slack_team_id`、`slack_channel_id` を入れる(`terraform/terraform.tfvars.example` をコピーする。コミットしない)。

### 2. Lambda のパッケージを作る

```sh
./scripts/build-lambda.sh
```

Docker の `golang:1.27-bookworm` で arm64 向けの `bootstrap` をビルドし、`examples/otel-go/dist/orders-api.zip` を作る(ADR-0004)。

### 3. Terraform で作る

```sh
cd terraform
terraform init -backend-config="bucket=${STATE_BUCKET}"
terraform plan
terraform apply
```

`apply` のあとに、CloudFront のコンソールでディストリビューションの定額プランを **Pro**(月 $15)に変える。
Terraform では設定できない。手順は [terraform/README.md](terraform/README.md) の「AWS コンソールでの設定手順」の 15 にある。

### 4. DB のマイグレーション

Aurora DSQL のクラスタは空の状態で作られる。手元の AWS の認証情報で `cmd/migrate` を実行し、スキーマを適用する。
呼び出す IAM の主体(手元の IAM ユーザなど)に、そのクラスタへの `dsql:DbConnectAdmin`(または `dsql:DbConnect`)の権限を付けておく。

```sh
cd ../examples/otel-go
export DSQL_ENDPOINT="$(terraform -chdir=../../terraform output -raw dsql_endpoint)"
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  -e DSQL_ENDPOINT -e AWS_REGION -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
  golang:1.27-bookworm go run ./cmd/migrate
```

マイグレーションは `internal/platform/migrations/*.sql` をファイル名順に適用し、適用済みのバージョンを `schema_migrations` に記録する。
何度実行しても二重に適用しない。Lambda の初回起動時にも `users` が空なら `initial_admin_email` を admin として登録する。

### 5. フロントエンドを配置する

```sh
cd ../examples/web
npm ci
npm run build
aws s3 sync dist/ "s3://$(terraform -chdir=../../terraform output -raw frontend_bucket_name)/" --delete
```

CloudFront のキャッシュに残る場合は、ディストリビューションの無効化(`aws cloudfront create-invalidation`)を行う。

### 6. 動作確認

ブラウザで `https://<domain_name>/` を開く。既定のユーザ(`initial_admin_email`)として API が応答する。
ロールとグループを変えて試すときは、`X-User-Email` ヘッダでユーザを切り替える(検証用。ADR-0005)。

```sh
curl -sS "https://<domain_name>/api/me"
curl -sS "https://<domain_name>/api/orders"
curl -sS -X POST "https://<domain_name>/api/orders" \
  -H 'Content-Type: application/json' -d '{"item":"りんご"}'
```

## 検証項目

[verification.md](docs/verification.md) の「検証項目」R1〜R13 を、実装した構成で確かめる手順は次のとおりである。
いずれも AWS への `apply` 後に実施し、結果を verification.md の表に書く。

| # | 確かめ方 |
| --- | --- |
| R1 | CloudFront の URL で画面と API を呼ぶ。S3 の URL と Function URL を直接呼び、403 になることを見る |
| R2 | 画面から注文を作成(オペレーター以上)し、注文の更新(PUT `/api/users/{email}`)を行う。`x-amz-content-sha256` はフロントエンドが付ける |
| R3 | Lambda から注文を保存し、15 分と 55 分を超えて接続が続くことを CloudWatch Logs の起動ログで見る |
| R4 | X-Ray、AMP、CloudWatch Logs の 3 つにデータが届くことを見る |
| R5 | `aws guardduty create-sample-findings` で見本の検知結果を作り、Slack に届く時間を記録する |
| R6 | 何も呼ばない月の Cost Explorer を見る |
| R7 | 注文を保存したあと、CloudWatch Logs に SQL と結果が出ていないことを見る |
| R8 | CloudFront のエッジと DSQL のパブリックエンドポイントの経路を確かめる |
| R9 | 1 つの IP から 5 分間に 200 回を超えるリクエストを送り、WAF の `BlockedRequests` が増えて、超えた分がブロックされることを見る |
| R10 | 予約同時実行数(5)を超える負荷をかけ、Lambda の `ConcurrentExecutions` が 5 を超えず、`Throttles` が増えることを見る |
| R11 | 予算を一時的に小さい値にして、AWS Budgets の 80% の通知が SNS から Slack に届くことを見る |
| R12 | ブラウザ以外の User-Agent(例: `curl`)や自動化ツールからリクエストを送り、Bot Control で 403 になることと、通常のブラウザからは通ることを見る。IP reputation の対象 IP があればそれからも送る |
| R13 | 通常の画面操作と API 呼び出しのあと、CloudWatch Logs の Lambda ログにアプリのリクエストごとのログが出ていないこと、WAF ログに BLOCK のリクエストだけが残ること、保持期間が 7 日であることを見る |

## コミット前の検査

`lefthook` で、コミット前に次の検査を自動で走らせる。違反があればコミットが止まる。

- `scripts/check-adr-format.sh`: ADR の書式(`docs/adr/*.md`)
- `scripts/check-go-layering.sh`: Go のパッケージの依存の向き(`examples/otel-go`)
- `scripts/check-web-layering.sh`: Web の feature の分け方(`examples/web/src`)

クローンしたあとに 1 回だけ、リポジトリのルートで `lefthook install` を実行すると、`.git/hooks/pre-commit` が作られて有効になる。CI(`.github/workflows/checks.yml`)でも同じ検査と `terraform fmt` を走らせる。

## 同じモノレポの構成

- [stacks/ecs](../ecs/README.md) — ecs 構成(ECS Fargate、RDS、VPC エンドポイント)
- [stacks/serverless-jp](../serverless-jp/README.md) — VPC と CloudFront を使わずに国内限定を守るサーバーレス構成
