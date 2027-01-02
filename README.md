# observability-security-stacks

同じ題材(Go の API と React の SPA を、監視と脅威検知つきで AWS に置く構成)を、条件の違いごとに 3 つの構成として扱うモノレポである。
採用した構成だけでなく、判断の基準、外した候補とその理由、確かめる方法、費用を各構成の `docs/` に残す。

## 3 つの構成

| 構成 | ディレクトリ | 条件 | 実行基盤と入口 | DB | 費用の目安(東京) |
| --- | --- | --- | --- | --- | --- |
| ecs 構成 | [stacks/ecs/](stacks/ecs/README.md) | 通信の経路と処理の場所を国内に限定。実行環境は VPC のプライベートサブネット | ECS Fargate + ALB(WAF、OIDC) | RDS for PostgreSQL | 常時 月 $280 程度 |
| serverless-jp 構成 | [stacks/serverless-jp/](stacks/serverless-jp/README.md) | 国内限定を守る。VPC と CloudFront を使わない | API Gateway(REST API、東京)+ リージョナル WAF + Lambda | Aurora DSQL | 正常時 月 $33 程度(2027-02-01 以降の WAF 料金) |
| serverless 構成 | [stacks/serverless/](stacks/serverless/README.md) | 国内限定を外す。VPC を使わない | CloudFront(定額 Pro)+ WAF + Lambda(Function URL) | Aurora DSQL | 正常時 月 $35〜45 程度 |

- 3 つとも、OpenTelemetry で計測し、X-Ray、AMP、CloudWatch、Amazon Managed Grafana で見て、GuardDuty で脅威を検知し、SNS から Slack に通知する。
- **Slack への通知だけは、3 つとも東京リージョンの外で処理される。** 通知に使う Amazon Q Developer in chat applications はグローバルサービスで、設定は 4 つのリージョン(オハイオ、オレゴン、シンガポール、アイルランド)に保存・複製され、通知もそのいずれかで処理される([公式ドキュメント](https://docs.aws.amazon.com/chatbot/latest/adminguide/chatbot-regions.html)、2027-01-02 確認)。「国内限定」は、利用者からの通信の経路と、アプリと DB の処理の場所を指し、運用の通知は含まない。通知も国内で処理するなら、東京リージョンの Amazon SES によるメール通知に替える案がある(SNS → 東京リージョンの Lambda → SES)。ただし、SES から先は受信者のメールサーバーに渡るので、受信側のサーバーも国内にあるものを選ぶ必要がある。2027-01-02 に、受信側も東京の SES に置いた構成で、検知結果 3 件とアラーム 3 件が届くことを確かめた([結果](stacks/serverless-jp/docs/verification.md#通知も国内で処理する案ses-のメール))。この案はスタックには入れていない。
- 3 つとも東京リージョン(`ap-northeast-1`)で作る。検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。
- 悪用・大量アクセス時の対策と費用の上限は、serverless 構成と serverless-jp 構成では各構成の `docs/abuse-and-cost.md` にある。費用の目安は各構成の `docs/` と `terraform/README.md` にある。

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `stacks/ecs/` | ecs 構成(ECS Fargate、RDS、VPC エンドポイント)。Terraform、Go API、React SPA、ドキュメント、ADR |
| `stacks/serverless/` | serverless 構成(国内限定を外す。S3、CloudFront、Lambda、Aurora DSQL)。Terraform、Go API、React SPA、ドキュメント、ADR |
| `stacks/serverless-jp/` | serverless-jp 構成(国内限定を守る。REST API、リージョナル WAF、Lambda、Aurora DSQL)。Terraform、Go API、React SPA、ドキュメント、ADR |
| `.github/` | CI(構成ごとの検査)、Dependabot、SonarQube Cloud、Dependency Review |
| `.claude/skills/managing-adrs/` | ADR の書き方(3 つの構成で共通) |
| `scripts/` | (なし。検査スクリプトは各構成の `scripts/` にある) |
| `lefthook.yml` | コミット前の検査(構成ごとの ADR 書式、Go と Web のパッケージの依存の向き) |

## 構成の対応(旧リポジトリ名)

もとは 3 つのリポジトリに分かれていた。ディレクトリと旧リポジトリ名の対応は次のとおりである。

| ディレクトリ | 旧リポジトリ名 |
| --- | --- |
| `stacks/ecs/` | `observability-security-stack` |
| `stacks/serverless/` | `observability-security-stack-serverless` |
| `stacks/serverless-jp/` | `observability-security-stack-serverless-jp` |

ドキュメントの本文では、構成を `ecs`・`serverless`・`serverless-jp`(「ecs 構成」のように「構成」を付けることもある)と呼ぶ。旧リポジトリ名はこの対応表にだけ残している。

## コミット前の検査

ルートで `lefthook install` を 1 回実行すると、コミット前に次の検査が走る(違反があればコミットが止まる)。同じ検査は CI(`.github/workflows/checks.yml`)でも構成ごとに走らせる。

- `stacks/*/scripts/check-adr-format.sh`: ADR の書式(`stacks/*/docs/adr/*.md`)
- `stacks/ecs/scripts/check-go-layering.sh`、`stacks/serverless/scripts/check-go-layering.sh`、`stacks/serverless-jp/scripts/check-go-layering.sh`: Go のパッケージの依存の向き
- `stacks/ecs/scripts/check-web-layering.sh`、`stacks/serverless/scripts/check-web-layering.sh`、`stacks/serverless-jp/scripts/check-web-layering.sh`: Web の feature の分け方
