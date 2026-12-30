# ドキュメント

要件が緩い場合の構成(S3、CloudFront、Lambda、Aurora DSQL)を扱う。
メインの構成は、別のリポジトリ `observability-security-stack` にある。

| ファイル | 内容 |
| --- | --- |
| [design.md](design.md) | 構成。前提、判断の基準、候補の比較、費用、検証項目 |
| [observability-security-stack-serverless.drawio](images/observability-security-stack-serverless.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless.png](images/observability-security-stack-serverless.png) |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方は `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

## メインの構成との違い

| 観点 | メインの構成(observability-security-stack) | この構成 |
| --- | --- | --- |
| 前提 | 国内限定。実行環境はプライベートサブネットに置き、外への通信は VPC エンドポイントだけ | 国内限定の条件なし。VPC を置かず、Lambda は VPC の外からパブリックエンドポイントへ通信する。テレメトリをリージョン外に出さないことと、本番の DB の中身をログに残さないことは守る |
| VPC | プライベートサブネットと VPC エンドポイント(9 種、月 $184.0) | なし |
| 実行基盤 | ECS Fargate | Lambda |
| 入口 | ALB | CloudFront + Function URL |
| DB | RDS for PostgreSQL(Secrets Manager のパスワード) | Aurora DSQL(IAM のトークン) |
| 常時かかる費用 | 月 $240 を超える | 月 $25〜30 程度 |

## 注意

- 国内限定は満たさない。CloudFront は世界のエッジで配信し、経路と処理の場所を国内に固定できない(observability-security-stack の ADR-0006)。
- CloudFront の OAC を Lambda の Function URL に使うと、POST と PUT ではクライアントが本文の SHA-256 を `x-amz-content-sha256` に付ける必要がある。通らなければ API Gateway の HTTP API に替える(ADR-0002)。
- DSQL のトークンは既定 15 分、接続は最長 1 時間である。接続プールは実行環境のモジュールスコープに置き、公式の Go コネクタを使う(ADR-0001)。
- GuardDuty のランタイム監視は Lambda が対象外である。Lambda Protection(ネットワーク活動)を使う(ADR-0003)。

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- スクリプトは `scripts/` に置く。
