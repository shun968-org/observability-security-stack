# serverless-jp 構成

通信の経路と処理の場所を国内に限定する要件を、VPC と CloudFront を使わずに守るサーバーレス構成を扱う。

**例外: Slack への通知は国外で処理される。** 通知に使う Amazon Q Developer in chat applications は、東京リージョンでは処理されない。設定は 4 つのリージョン(オハイオ、オレゴン、シンガポール、アイルランド)に保存・複製され、通知もそのいずれかで処理される([公式ドキュメント](https://docs.aws.amazon.com/chatbot/latest/adminguide/chatbot-regions.html)、2027-01-02 確認)。利用者からの通信、アプリ、DB の経路には使わない。アラームと検知結果の内容は国外に出るので、通知に DB の中身や個人情報を入れない。通知も国内で処理するなら、東京リージョンの Amazon SES によるメール通知に替える案がある(SNS → 東京リージョンの Lambda → SES)。ただし、SES から先は受信者のメールサーバーに渡るので、受信側のサーバーも国内にあるものを選ぶ必要がある。2027-01-02 に、受信側も東京の SES に置いた構成で、検知結果 3 件とアラーム 3 件が届くことを確かめた([結果](docs/verification.md#通知も国内で処理する案ses-のメール))。この案はスタックには入れていない。比べた案は [ADR-0005](docs/adr/0005-send-alerts-through-global-chat-service.md) にある。
S3 は非公開にして API Gateway(REST API、東京、リージョナル)と Lambda で SPA を配信し、API Gateway と Cognito、Lambda、Aurora DSQL で API を動かす。
入口にはリージョナル AWS WAF を関連付け、レートベースルール、マネージドルール、Bot Control、IP セット、動的 IP 拒否リストで悪用を抑える。
あわせて、ルート単位のスロットリング、Lambda の予約同時実行、Cognito のサインアップ制限、CloudWatch アラーム、AWS Budgets で悪用・大量アクセス時の費用の上限を作る。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法を残す。

![リージョナル AWS WAF と API Gateway の REST API 経由で非公開 S3 の SPA と Lambda の API を配信し、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する国内限定のサーバーレス構成(Slack への通知は国外で処理)](docs/images/observability-security-stack-serverless-jp.png)

2027-01-02 に AWS へデプロイして検証し、同じ日に削除した。結果と、残っている確認は [docs/verification.md](docs/verification.md) にある。

## 読む順

1. [docs/design.md](docs/design.md) — 構成の索引(前提、判断の基準、結論、構成図、ページ一覧、検証項目の一覧、構築の順番)
2. [docs/selection.md](docs/selection.md) — 領域ごとの選定
3. [docs/domestic-only.md](docs/domestic-only.md) — 国内限定の根拠(公式ドキュメント)
4. [docs/abuse-and-cost.md](docs/abuse-and-cost.md) — 悪用・大量アクセスへの備えと費用の上限
5. [docs/comparison.md](docs/comparison.md) — ecs 構成・serverless 構成との比較と費用の目安
6. [docs/verification.md](docs/verification.md) — 検証項目、構築の順番、未確認の点
7. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)
8. [terraform/README.md](terraform/README.md) — 準備、デプロイ、検証、削除の手順

ドキュメントの一覧と置き方は [docs/README.md](docs/README.md) にある。

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `docs/` | ドキュメント本体 |
| `docs/adr/` | 設計判断の記録(ADR) |
| `docs/images/` | 構成図(`.drawio` と `.png`) |
| `terraform/` | 構成一式の Terraform と、デプロイ・削除の手順 |
| `examples/otel-go/` | Go のアプリ(API、静的配信、動的 IP 拒否リストの Lambda と、DSQL のマイグレーション) |
| `examples/web/` | React の SPA(ログイン、注文、ユーザ管理) |
| `scripts/` | ビルド、デプロイ、マイグレーション、書式と依存の向きの検査 |
| `.claude/skills/managing-adrs/`(モノレポのルート) | ADR の書き方 |

## 同じモノレポの構成

- [stacks/ecs](../ecs/README.md) — ecs 構成(ECS Fargate、RDS、VPC エンドポイント)
- [stacks/serverless](../serverless/README.md) — 国内限定の要件を外したサーバーレス構成(CloudFront を使用)
