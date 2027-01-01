# ドキュメント

このリポジトリのドキュメントの一覧である。読む順は上から順。
テーマを決め、テーマから構成を決めている。

| ファイル | 内容 |
| --- | --- |
| [themes.md](themes.md) | 扱うテーマの決め方と、外したもの |
| [design.md](design.md) | 監視と脅威検知の構成の索引。前提、判断の基準、結論、構成、ページ一覧、検証項目の一覧、構築の順番、未確認の点 |
| [selection.md](selection.md) | 実行基盤(Lambda ではなく ECS Fargate)の比較、領域ごとの選定、Datadog を外した理由、作る前に決めておくこと、ECS の料金とサービスの分け方 |
| [verification.md](verification.md) | 検証項目の方法、合格の基準、結果 |
| [network.md](network.md) | 通信の経路とセキュリティグループの設定。正しい設定と誤った設定の Terraform の例 |
| [database.md](database.md) | DB の選定(RDS と Aurora DSQL の比較)と、DB の中身を調べる接続 |
| [frontend.md](frontend.md) | フロントエンドの置き場所。CloudFront の地理的制限、ドメイン、内部向けの ALB |
| [glossary/](glossary/README.md) | 辞書。使う技術の用語、導入の手順、確かめた結果 |
| [local-development.md](local-development.md) | ローカル開発環境の手順。docker compose での起動、DB への接続、マイグレーション、シード、テスト |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方はモノレポのルートの `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。ローカル開発の手順は `docs/local-development.md` に置く。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- `docs/glossary/` に、用語の解説を 1 技術 1 ファイルで置く。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- 構成を Terraform で作るコードは `terraform/` に置く。1 つのルートモジュールとし、README と構成図を添える。
- 動かせるコードと設定例は `examples/`、スクリプトは `scripts/` に置く。
