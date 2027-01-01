# ドキュメント

要件が緩い場合の構成(S3、CloudFront、Lambda、Aurora DSQL)を扱う。
ecs 構成は、同じモノレポの `stacks/ecs` にある。

| ファイル | 内容 |
| --- | --- |
| [design.md](design.md) | 構成の索引。前提、判断の基準、結論(仮説)、構成、ページ一覧、検証項目の一覧、構築の順番、未確認の点、実装の結果の要約 |
| [selection.md](selection.md) | 領域ごとの選定。実行基盤、フロントエンドと入口、データベース、計測と収集、保存先と画面、ログ、脅威検知 |
| [abuse-and-cost.md](abuse-and-cost.md) | 費用の上限。悪用・大量アクセスへの備え、CloudFront の料金の比較、悪用時の費用の見積もり |
| [comparison.md](comparison.md) | ecs 構成との比較、費用の目安 |
| [verification.md](verification.md) | 検証項目(R1〜R13)の方法と合格の基準 |
| [implementation-notes.md](implementation-notes.md) | 実装の結果。Terraform で作るもの、実装で分かったこと、検証したこと |
| [observability-security-stack-serverless.drawio](images/observability-security-stack-serverless.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless.png](images/observability-security-stack-serverless.png) |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方はモノレポのルートの `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

ecs 構成との違いは、[design.md](design.md) の「前提」と [comparison.md](comparison.md) の「ecs 構成との比較」にある。
実装の入口は、[terraform/README.md](../terraform/README.md)、[examples/otel-go/README.md](../examples/otel-go/README.md)、[examples/web/README.md](../examples/web/README.md) にある。

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- スクリプトは `scripts/` に置く。
