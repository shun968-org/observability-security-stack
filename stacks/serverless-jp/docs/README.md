# ドキュメント

国内限定を VPC なしで守る構成(非公開 S3 を API Gateway の REST API + Lambda で配信、リージョナル AWS WAF、Aurora DSQL)を扱う。
ecs 構成は同じモノレポの `stacks/ecs`、国内限定の条件を外したサーバーレス構成は `stacks/serverless` にある。

| ファイル | 内容 |
| --- | --- |
| [design.md](design.md) | 索引。構成の全体像(前提、判断の基準、結論、構成図、ページ一覧、検証項目の一覧、構築の順番、未確認の点、参考) |
| [domestic-only.md](domestic-only.md) | 国内限定の根拠(公式ドキュメントの原文表)と、集める・保存する・見るの対応表 |
| [selection.md](selection.md) | 領域ごとの選定(実行基盤、フロントエンド、入口、データベース、計測と収集、保存先と画面、ログ、脅威検知) |
| [abuse-and-cost.md](abuse-and-cost.md) | 悪用・大量アクセスへの備えと費用の上限(ルールと設定値、アラームと Budgets、4 ケースの見積もり、短期間の検証の費用、WAF を付けた場合の比較、動的 IP 拒否リスト、案 A を採らない理由、ルートごとの攻撃面と対策) |
| [comparison.md](comparison.md) | ecs 構成・serverless 構成との比較と、費用の目安 |
| [verification.md](verification.md) | 検証項目(R1〜R18)、構築の順番、未確認の点 |
| [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless-jp.png](images/observability-security-stack-serverless-jp.png) |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方はモノレポのルートの `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

## 既存の 2 つの構成との違い

[design.md](design.md) の「前提」と [comparison.md](comparison.md) の「ecs 構成・serverless 構成との比較」にある。

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- スクリプトは `scripts/` に置く。
