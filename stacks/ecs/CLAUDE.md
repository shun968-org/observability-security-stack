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

## テスト・実行環境

- テストは TDD で書き、AAA パターン、モックで疎結合にする。
- 手元に Go のツールチェーンがないので、Go のテストは Docker で回す(`docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...`)。
