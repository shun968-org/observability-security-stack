# 検証項目

[design.md](design.md) の「検証項目の一覧」の詳細である。構築の順番と未確認の点も [design.md](design.md) にある。

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| R1 | S3 と Function URL が CloudFront からだけ届く | CloudFront の URL でフロントエンドと API を呼ぶ。S3 の URL と Function URL を直接呼ぶ | CloudFront では届き、直接の URL は 403 になる | 未検証 |
| R2 | POST と PUT が OAC を通る | フロントエンドで本文の SHA-256 を `x-amz-content-sha256` に付けて POST する。通らなければ API Gateway の HTTP API に替える | 作成と更新のリクエストが通る | 未検証 |
| R3 | Lambda から DSQL に接続できる | VPC の外の Lambda から、公式の Go コネクタでプールを作り、注文を保存する | 接続でき、トークンの期限(15 分)と接続の上限(1 時間)を超えてもつながる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | ADOT の Lambda レイヤーで、X-Ray、AMP、CloudWatch Logs に送る | 3 つとも届き、アプリは送り先を知らない | 未検証 |
| R5 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| R6 | 使わない月の費用が 0 に近い | 何も呼ばない月の Cost Explorer を見る | 固定費が AMG とストレージだけになる | 未検証 |
| R7 | DB の中身がログに残らない | 注文を保存し、CloudWatch Logs に SQL や結果が出ていないかを見る | 中身が CloudWatch Logs に残らない | 未検証 |
| R8 | 国内限定を満たさないことの確認 | CloudFront のエッジと DSQL のパブリックエンドポイントの経路を確かめる | 経路と処理の場所が国内に固定されないことを記録できる | 未検証 |
| R9 | WAF のレートベースルールで集中アクセスがブロックされる | 1 つの IP から 5 分間に 200 回を超えるリクエストを送る。WAF の `BlockedRequests` と CloudWatch Logs の WAF ログを見る | 200 回を超えた分がブロックされ(403)、`BlockedRequests` が増える。ブロックされたリクエストが Lambda に届かない | 未検証 |
| R10 | 予約同時実行で Lambda がスロットルされる | 予約同時実行数(5)を超える負荷をかける。Lambda の `Throttles` と `ConcurrentExecutions` を見る | `ConcurrentExecutions` が 5 を超えず、超えた分がスロットルされる。Throttles のアラームが届く | 未検証 |
| R11 | AWS Budgets の通知が届く | 予算を一時的に小さい値にして、実績が 80% を超えるようにする。または予算の通知を確認する | SNS から Slack に 80% の通知が届く。課金は止まらないことを記録できる | 未検証 |
| R12 | Bot Control と IP reputation でボット・悪意ある IP がブロックされる | ブラウザ以外の User-Agent(例: `curl`)や自動化ツールから送る。IP reputation の対象 IP があればそれからも送る。WAF の BlockedRequests と WAF ログを見る | 該当リクエストが 403 になり、該当ルールのメトリクスが増える。通常のブラウザからは通る。Bot Control による誤検知の有無を記録できる | 未検証 |
| R13 | ログが最小化されている | 通常の画面操作と API 呼び出しのあと、CloudWatch Logs の Lambda ログと WAF ログを見る | Lambda は起動時とエラー以外のアプリのログを出さず(プラットフォームの START / END / REPORT だけ)、WAF ログは BLOCK のリクエストだけが残る。どちらの保持期間も 7 日になっている | 未検証 |
