# リポジトリのルール

## 秘密・利用者固有の値

- 利用者固有の値(ドメイン、個人メール、AWS アカウント ID など)をドキュメント・ソース・設定例に書かない。サンプルは `example.com` / `example.link` や `<ドメイン>` のようなプレースホルダにする。
- `.env` は git 管理に含めない(`.env.example` だけを置く)。履歴にも残さない。
- 本番 DB の中身をログや別の保存先に残さない。

## コミット・PR・ブランチ

- コミットメッセージは Conventional Commits の件名のみ。body とトレーラーは付けない。
- PR の本文に `🤖 Generated with Claude Code` などのツール由来の文言を入れない。過去のものからも消す。

## ドキュメント・ADR

- AWS の挙動を書くときは、公式ドキュメントの URL と原文を併記する(例: `docs/glossary/oauth-authorization-code-flow.md` の ALB)。
- 設計判断は ADR(`docs/adr/`)に記録し、`scripts/check-adr-format.sh` を通す。採用済み ADR のコンテキストと決定は書き換えず、結果に追記する。
- 構成を変えたら、構成図(`docs/images/observability-security-stack.drawio`、`docs/images/security-groups.drawio`、`terraform/diagrams/architecture.drawio`)と PNG、費用表(`terraform/README.md`)、関連ドキュメント(`README.md`、`docs/network.md`、`docs/local-development.md`、`examples/otel-go/README.md`)も合わせて更新する。

## アーキテクチャ

- Go の API(`examples/otel-go`)は業務ごとのパッケージに分ける(`cmd/api`、`internal/auth`、`internal/user`、`internal/order`、`internal/httpapi`、`internal/platform`)。層(handler / service / repository)でパッケージを切らない。
- ユーザ管理のルールは `internal/user` の `Service` に置き、ハンドラは HTTP の解釈と応答だけにする。
- 依存は内向き。許可した組(`auth → user`、`user → platform`、`httpapi → auth / user / order`)だけを import し、業務パッケージ同士は互いを呼ばない。
- インターフェースは境界(DB、メール、公開鍵の取得、シークレットの取得)だけに置く。層ごとにインターフェースを作らない。
- Web(`examples/web`)は feature ごとに分ける(`src/features/<業務>/`)。feature 同士は互いを import しない。`src/api/` は通信の共通部分だけ、`src/components/` は複数の画面で使う部品だけを置く。
- この決まりは `scripts/check-go-layering.sh` と `scripts/check-web-layering.sh` で検査する。`lefthook.yml` により、コミット前に自動で走る(`lefthook install` で有効になる)。CI(`.github/workflows/checks.yml`)でも同じ検査を走らせる。

## 構成図

- 構成図は `aws-architecture-diagram` スキルで draw.io として作る。書いたら `post_process_drawio.py` と `validate_drawio.py` を手で実行し、`VALIDATION PASSED` を確認する。PNG は drawio CLI で書き出す。
- 部分図・解説図は `docs/images/observability-security-stack.drawio`（全体構成図）の要素・配置・色をベースに抜き出して作る。形を変えると元図と対応付けられず混乱する。
- 注釈は対象の近くに吹き出しを置き、太い矢印で直接指す（凡例の色見本やバッジでの対応付けはしない）。注釈の矢印は太く、途中点は 0〜1 個、他のグループ・アイコン・矢印・ラベルと重ならない経路にする。注釈の矢印はフローの矢印と見た目で区別し（例: 太い破線）、関連するフロー矢印は強調、無関係な矢印は薄くする。
- ステップ番号バッジはフローの手順だけに使い、注釈側には付けない。対応する矢印のすぐ近くに置き、矢印・アイコン・ラベル・吹き出しと重ねない。`fix_step_badges.py` は矢印との重なりを見ないので、PNG を目で確認して位置を決める。

## テスト・実行環境

- テストは TDD で書き、AAA パターン、モックで疎結合にする。
- 手元に Go のツールチェーンがないので、Go のテストは Docker で回す(`docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...`)。
