# observability-security-stack-serverless-jp

通信の経路と処理の場所を国内に限定する要件を、VPC と CloudFront を使わずに守るサーバーレス構成を扱う。
S3 を東京リージョンから直接配信し、API Gateway(HTTP API)と Cognito、Lambda、Aurora DSQL で API を動かす。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![S3 東京の直接配信、API Gateway の HTTP API、Lambda、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内完結のサーバーレス構成](docs/images/observability-security-stack-serverless-jp.png)

## 読む順

1. [docs/design.md](docs/design.md) — 構成の判断(判断の基準、候補の比較、選定、費用、検証項目)
2. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)

ドキュメントの一覧と置き方は [docs/README.md](docs/README.md) にある。

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `docs/` | ドキュメント本体 |
| `docs/adr/` | 設計判断の記録(ADR) |
| `docs/images/` | 構成図(`.drawio` と `.png`) |
| `scripts/` | スクリプト(ADR の書式チェック) |
| `.claude/skills/managing-adrs/` | ADR の書き方 |

## 関連リポジトリ

- `observability-security-stack` — メインの構成(ECS Fargate、RDS、VPC エンドポイント)
- `observability-security-stack-serverless` — 国内限定の要件を外したサーバーレス構成(CloudFront を使用)
