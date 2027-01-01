# observability-security-stack-serverless-jp

通信の経路と処理の場所を国内に限定する要件を、VPC と CloudFront を使わずに守るサーバーレス構成を扱う。
S3 は非公開にして API Gateway(REST API、東京、リージョナル)と Lambda で SPA を配信し、API Gateway と Cognito、Lambda、Aurora DSQL で API を動かす。
入口にはリージョナル AWS WAF を関連付け、レートベースルール、マネージドルール、Bot Control、IP セット、動的 IP 拒否リストで悪用を抑える。
あわせて、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム、AWS Budgets で悪用・大量アクセス時の費用の上限を作る。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![リージョナル AWS WAF と API Gateway の REST API 経由で非公開 S3 の SPA と Lambda の API を配信し、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内完結のサーバーレス構成](docs/images/observability-security-stack-serverless-jp.png)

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
| `.claude/skills/managing-adrs/`(モノレポのルート) | ADR の書き方 |

## 同じモノレポの構成

- [stacks/ecs](../ecs/README.md) — メインの構成(ECS Fargate、RDS、VPC エンドポイント)
- [stacks/serverless](../serverless/README.md) — 国内限定の要件を外したサーバーレス構成(CloudFront を使用)
