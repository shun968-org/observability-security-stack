# ドキュメント

| ファイル | 内容 |
| --- | --- |
| [themes.md](themes.md) | 扱うテーマの決め方と、外したもの |
| [architecture-decision.md](architecture-decision.md) | 監視と脅威検知の構成。判断の基準、候補の比較、検証項目 |
| [glossary/](glossary/README.md) | 辞書。使う技術の用語、導入の手順、確かめた結果 |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方は `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

読む順番は、上から順である。
テーマを決め、テーマから構成を決めている。
