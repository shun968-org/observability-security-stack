# Grafana のダッシュボード

`dashboard.json` は、Amazon Managed Grafana(AMG)で使うダッシュボードの定義である。
AMP のメトリクス、X-Ray のトレース、CloudWatch のメトリクスとログを 1 つの画面に並べる。

Terraform が作るのは AMG のワークスペースまでで、データソースとダッシュボードは画面から入れる。
ワークスペースを消すと定義も消えるので、変えたときは JSON を書き出してここに残す。

## 入れ方

1. IAM Identity Center の利用者に、ワークスペースの ADMIN のロールを付けてログインする。
2. 「Administration」→「Plugins」で AWS X-Ray のプラグインを入れる(最初は入っていない)。
3. データソースを 3 つ作る。認証はどれも「Workspace IAM Role」、リージョンは `ap-northeast-1` にする。

   | 種類 | UID | 設定 |
   | --- | --- | --- |
   | Prometheus | `obs-amp` | URL は AMP のワークスペースのエンドポイント。SigV4 を有効にする |
   | CloudWatch | `obs-cloudwatch` | 既定のリージョンを東京にする |
   | AWS X-Ray | `obs-xray` | 既定のリージョンを東京にする |

   UID はダッシュボードから参照しているので、この名前にそろえる。
4. 「Dashboards」→「Import」で `dashboard.json` を読み込む。

## エラーの調べ方

1. 「5xx エラー率(API)」で上がった時間帯を選び、パネルのリンクから「エラーになったトレース」を開く。
2. トレースの ID を押すと、そのトレースと、同じ `trace_id` を持つアプリのログが並んで出る。

X-Ray の ID(`1-xxxxxxxx-…`)と、ログの `trace_id`(32 桁)は書き方が違う。
ログのパネルの問い合わせで、ログの側を X-Ray の形に直して比べている。

## 値が出ないとき

CloudWatch のパネルは、条件に合う系列がなければ、エラーを出さずに空になる。次の順に見る。

- **リージョン**: `us-east-1` を見ていると空になる。
- **作り直すと変わる識別子**: RDS の `DBInstanceIdentifier` と ALB の `LoadBalancer` は `apply` のたびに変わる。この定義では `*` にして、値を固定しない。
- **ディメンションの組**: ECS は `ClusterName` と `ServiceName` の両方が要る。`ServiceName` はサービスの名前(`orders-api`)で、タスク定義の名前ではない。
- **ALB 5xx**: 5xx が 1 件もない時間は記録されないので、空でも異常ではない。
