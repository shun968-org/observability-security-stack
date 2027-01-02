# Grafana のダッシュボード

`dashboard.json` は、Amazon Managed Grafana(AMG)で使うダッシュボードの定義である。
AMP のメトリクス、X-Ray のトレース、CloudWatch のメトリクスとログを 1 つの画面に並べる。

Terraform が作るのは AMG のワークスペースまでで、データソースとダッシュボードは画面から入れる。

## 入れ方

1. IAM Identity Center の利用者に、ワークスペースの ADMIN のロールを付けてログインする。
2. 「Administration」→「Plugins」で AWS X-Ray のプラグインを入れる(最初は入っていない)。
3. データソースを 3 つ作る。認証はどれも「Workspace IAM Role」、リージョンは `ap-northeast-1` にする。UID はダッシュボードから参照しているので、この名前にそろえる。

   | 種類 | UID | 設定 |
   | --- | --- | --- |
   | Prometheus | `obs-amp` | URL は `terraform output amp_workspace_endpoint` の値。SigV4 を有効にする |
   | CloudWatch | `obs-cloudwatch` | 既定のリージョンを東京にする |
   | AWS X-Ray | `obs-xray` | 既定のリージョンを東京にする |

4. 「Dashboards」→「Import」で `dashboard.json` を読み込む。

## エラーの調べ方

1. 「5xx エラー率(API)」で上がった時間帯を選び、リンクから「エラーになったトレース」を開く。
2. トレースの ID を押すと、そのトレースと、同じ `trace_id` を持つアプリのログが並んで出る。

X-Ray の ID(`1-xxxxxxxx-…`)と、ログの `trace_id`(32 桁)は書き方が違う。ログのパネルの問い合わせで、ログの側を X-Ray の形に直して比べている。
