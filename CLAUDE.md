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

## 構成図

- 構成図は `aws-architecture-diagram` スキルで draw.io として作る。書いたら `post_process_drawio.py` と `validate_drawio.py` を手で実行し、`VALIDATION PASSED` を確認する。PNG は drawio CLI で書き出す。

## テスト・実行環境

- テストは TDD で書き、AAA パターン、モックで疎結合にする。
- 手元に Go のツールチェーンがないので、Go のテストは Docker で回す(`docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...`)。
