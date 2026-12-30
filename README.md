# observability-security-stack

ECS Fargate で動く Go の API を対象に、監視(トレース、メトリクス、ログ)と脅威検知の構成を決める。
通信の経路と処理の場所を国内に限定する要件を満たすため、タスクは VPC のプライベートサブネットに置き、外への通信は VPC エンドポイントだけにする。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![ECS Fargate の API と RDS を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](docs/images/observability-security-stack.png)

## 読む順

1. [docs/themes.md](docs/themes.md) — 扱うテーマの決め方
2. [docs/design.md](docs/design.md) — 構成の判断(判断の基準、候補の比較、選定、検証項目)
3. [docs/network.md](docs/network.md) — 通信の経路とセキュリティグループ
4. [docs/database.md](docs/database.md) — DB の選定と、DB の中身を調べる接続
5. [docs/frontend.md](docs/frontend.md) — フロントエンドの置き場所
6. [docs/glossary/](docs/glossary/README.md) — 辞書(用語、導入の手順、確かめた結果)
7. [docs/local-development.md](docs/local-development.md) — ローカル開発環境の手順
8. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)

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
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web) |
| `examples/otel-go/` | Go と OpenTelemetry のサンプル、Collector の設定例 |
| `examples/web/` | React + Vite の SPA(本番は nginx のコンテナで配る) |
| `scripts/` | スクリプト(ADR の書式チェック) |
| `.github/` | Dependabot と SonarQube Cloud の設定 |
| `.claude/skills/managing-adrs/` | ADR の書き方 |

## 前提

- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。
- 基本の構成は、別のリポジトリ `practice-terraform` の演習で作ったものを前提にする。
- 図の元は `docs/**/images/*.drawio` で、PNG は draw.io の CLI で書き出す。

## 関連リポジトリ

- `observability-security-stack-serverless` — 国内限定の要件を外したサーバーレス構成(S3、CloudFront、Lambda、Aurora DSQL)
- `observability-security-stack-serverless-jp` — VPC と CloudFront を使わずに国内限定を守るサーバーレス構成
