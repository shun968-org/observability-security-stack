# ドキュメント

国内限定を VPC なしで守る構成(非公開 S3 を API Gateway の REST API + Lambda で配信、リージョナル AWS WAF、Aurora DSQL)を扱う。
メインの構成は別のリポジトリ `observability-security-stack`、国内限定の条件を外したサーバーレス構成は `observability-security-stack-serverless` にある。

| ファイル | 内容 |
| --- | --- |
| [design.md](design.md) | 構成。前提、判断の基準、候補の比較、費用の上限(悪用・大量アクセス時の 4 ケース、WAF のルールと費用、動的 IP 拒否リスト)、案 A を採らない理由、検証項目 |
| [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless-jp.png](images/observability-security-stack-serverless-jp.png) |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方は `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

## 既存の 2 つの構成との違い

[design.md](design.md) の「前提」と「既存の 2 つの構成との比較」にある。

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- スクリプトは `scripts/` に置く。
