# ドキュメント

国内限定を VPC なしで守る構成(S3 直接配信、Lambda、API Gateway、Aurora DSQL)を扱う。
メインの構成は別のリポジトリ `observability-security-stack`、国内限定の条件を外したサーバーレス構成は `observability-security-stack-serverless` にある。

| ファイル | 内容 |
| --- | --- |
| [design.md](design.md) | 構成。前提、判断の基準、候補の比較、費用、検証項目 |
| [observability-security-stack-serverless-jp.drawio](images/observability-security-stack-serverless-jp.drawio) | 構成図。書き出した PNG は [images/observability-security-stack-serverless-jp.png](images/observability-security-stack-serverless-jp.png) |
| [adr/](adr/) | 設計判断の記録(ADR)。Nygard 形式。書き方は `.claude/skills/managing-adrs/` にある |

ADR は一覧を持たない。各 ADR のステータス欄を唯一の情報源とし、次で確かめる。

```sh
grep -H "^- ステータス:" docs/adr/*.md
```

## 既存の 2 つの構成との違い

| 観点 | メインの構成(observability-security-stack) | serverless の構成(observability-security-stack-serverless) | この構成 |
| --- | --- | --- | --- |
| 国内限定 | ある。VPC のプライベートサブネットと VPC エンドポイントで守る | ない。CloudFront を使う | ある。CloudFront を使わず、東京リージョンのエンドポイントだけで守る |
| VPC | あり(月 $184.0) | なし | なし |
| 実行基盤 | ECS Fargate | Lambda | Lambda |
| 入口 | ALB | CloudFront + Function URL | API Gateway の HTTP API + Cognito |
| フロントエンド | ECS の Web サービス | S3 + CloudFront | S3 東京直接 |
| DB | RDS for PostgreSQL | Aurora DSQL | Aurora DSQL |
| 常時かかる費用 | 月 $240 を超える | 月 $25〜30 程度 | 月 $20〜30 程度 |

## 注意

- フロントエンドと API は別のオリジンになるので、CORS が要る(ADR-0002、ADR-0003)。
- S3 の REST エンドポイントは独自ドメインの HTTPS を持たない。ホスト名は `<バケット>.s3.ap-northeast-1.amazonaws.com` になる(ADR-0002)。
- WAF が API Gateway の HTTP API に付けられるかは未確認である(検証 R8)。
- DSQL のトークンは既定 15 分、接続は最長 1 時間である。接続プールは実行環境のモジュールスコープに置き、公式の Go コネクタを使う(ADR-0001)。
- GuardDuty のランタイム監視は Lambda が対象外である。Lambda Protection(ネットワーク活動)を使う(ADR-0004)。

## ドキュメントの置き方

- リポジトリの入口は、ルートの [README.md](../README.md) である。リポジトリの説明と、フォルダの役割を書く。
- `docs/` の直下に、構成を決めた文書を 1 テーマ 1 ファイルで置く。ファイル名は小文字のケバブケースにする。
- `docs/adr/` に、決定を 1 件 1 ファイルで置く。採用済みの ADR のコンテキストと決定は書き換えない。
- 図は、使う文書と同じ階層の `images/` に `.drawio` と `.png` を対で置く。
- スクリプトは `scripts/` に置く。
