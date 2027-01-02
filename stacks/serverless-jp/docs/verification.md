# 検証項目・構築の順番・未確認の点

実装は終わったが、AWS へのデプロイはまだである。単体テストと `terraform validate`・`terraform test`(AWS に接続しないモック)で確かめたことは、下の表の検証の代わりにはならない。
デプロイ、検証、削除の手順は [terraform/README.md](../terraform/README.md) にある。環境は短期間で消すので、1 か月残して測る項目は置かない。

## 検証項目

| # | 確かめること | 方法 | 合格の基準 | 結果 |
| --- | --- | --- | --- | --- |
| R1 | 経路と処理の場所が国内に固定される | API Gateway(独自ドメイン)、Cognito、S3、DSQL のエンドポイントの名前解決と、AWS のドキュメント上の所在を確認する | API Gateway、Cognito、DSQL は東京のエンドポイントに解決され、文書でも東京と確認できる。S3 は Lambda からの `s3.ap-northeast-1.amazonaws.com` だけを使う | 未検証 |
| R2 | SPA が API Gateway 経由で開き、S3 は非公開である | 独自ドメインの URL で SPA を開く。S3 の URL を直接開く。S3 の Block Public Access の設定を見る | SPA が表示され、API 呼び出しが同一オリジンで通る(CORS なし)。S3 の直接アクセスは 403 になり、Block Public Access の 4 つが有効である | 未検証 |
| R3 | Lambda から DSQL に接続できる | VPC の外の Lambda から、公式の Go コネクタでプールを作り、注文を保存する | 接続でき、トークンの期限(15 分)と接続の上限(1 時間)を超えてもつながる | 未検証 |
| R4 | レイヤーから 3 つの保存先へ送れる | ADOT の Lambda レイヤーで、X-Ray、AMP、CloudWatch Logs に送る | 3 つとも届き、アプリは送り先を知らない | 未検証 |
| R5 | 脅威の検知が届く | `aws guardduty create-sample-findings` で見本の検知結果を作る | Slack に届くまでの時間を記録できる | 未検証 |
| R6 | 使わない月の費用が 0 に近い | **環境は短期間で消すので、1 か月の実測はしない。** 負荷をかけない 24 時間を含む期間の Cost Explorer を、サービス別・使用タイプ別・1 日単位で見る。1 日あたりの額を 30 日分に直し、料金が時間に比例しない AMG(利用者ごと)は月額を、検証では置かない 20 GB の DSQL のデータは単価からの計算を足す | 固定費の見積もりが、AMG($9)、DSQL のストレージ($7.60)、CloudWatch アラーム(約 $1.40)、S3 の保存($0.03)、WAF($7.30。2027-01-31 までの実績なら $21.00)の約 $25(同 約 $39)と合う(GuardDuty を除く)。差があれば項目と理由を書く。結果には見積もりと明記し、対象の期間と計算を残す | 未検証 |
| R7 | DB の中身がログに残らない | 注文を保存し、CloudWatch Logs に SQL や結果が出ていないかを見る | 中身が CloudWatch Logs に残らない。WAF ログにも `Authorization` と Cookie が残らない | 未検証 |
| R8 | WAF を API Gateway の REST API に関連付けられる | リージョナル Web ACL を REST API のステージに関連付ける | 関連付けられ、ブロックの動作を確かめられる。リージョナルエンドポイント(エッジ最適化ではない)で CloudFront を経由しない | 未検証(公式ドキュメントでは REST API は WAF の地域リソース。2027-01-01 確認) |
| R9 | 未認証のリクエストが拒否される | トークンなしと、アクセストークンで API を呼ぶ。`X-User-Email` ヘッダを付けて呼ぶ。`COGNITO_USER_POOLS` オーサライザーを `ANY /api/{proxy+}` に付ける | トークンなしは 401 になる。アクセストークンと `X-User-Email` ではデータを読めない。ログイン画面で得た ID トークンでは通る | 未検証 |
| R10 | SPA のパスルーティングが動く | `/`、`/#orders`、`/#users` をブラウザで直接開き、再読み込みと戻る・進むを試す。存在しないパス(`/orders`、`/assets/none.js`)を開く(ADR-0013) | ハッシュに合う画面が開き、再読み込みしても保たれる。存在しないパスは 404 になり、`index.html` は返らない | 未検証 |
| R11 | 東京以外のリージョンのエンドポイントを使っていない | 配信する SPA のビルド成果物と、Lambda の環境変数・コードにある URL を確かめる | SPA の通信先は、自分のホスト名と `cognito-idp.ap-northeast-1.amazonaws.com` だけである。S3 は Lambda の SDK が使う `s3.ap-northeast-1.amazonaws.com` だけで、`s3.amazonaws.com`(旧グローバルエンドポイント)を使っていない。既定の `execute-api` の URL は 403 になる。Cognito のドメインがない | 未検証 |
| R12 | 悪用されても WAF・スロットリング・費用の上限が効く | 静的配信と API の両方に、それぞれの rate(5 rps)を超えるリクエストを 1 分以上送る。単一 IP(各ルート 100 rps を 10 分)と、スロットリングの上限(レートベースに当たらないよう Allow IP セットに入れた IP から、各ルート 10 rps を 1 時間)の両方を試す。短期間で費用を抑えるため、1 日は続けない。Lambda の同時実行数(5)を超える負荷をかける。CloudWatch アラーム 13 本と AWS Budgets の通知を確かめる | 単一 IP は WAF のレートベースで約 200 リクエストを超えた分が `403` になり、API Gateway に届かない。WAF を通過した分は rate を超えると `429` になり、静的配信の初回読み込み(burst 20)は正常に通る。Lambda の Throttles が増え、API Lambda の ConcurrentExecutions が 5 を超えない。1 時間分の使用量から 30 日分を計算し、分散 IP の概算(約 $457/月、静的 100 KB・1 DPU/req 前提)の範囲に収まる。`429` のリクエストが課金されるかどうかを請求で確かめる。アラームと Budgets の通知が届く | 未検証 |
| R13 | 静的配信のレスポンスサイズを抑えられている | 配信する全ファイルのサイズと gzip 後のサイズを集計する | 平均が 100 KB 以下で、1 ファイルが 1 MB 以下(同期の上限 6 MB 以内)。gzip 圧縮が有効になっている | 未検証 |
| R14 | Cognito のサインアップ悪用を防げる | セルフサインアップを無効にした状態で `SignUp` を呼ぶ。アプリクライアントの認証フローを確認する | `SignUp` が拒否され、管理者作成のユーザーだけがサインインできる。認証フローは `ALLOW_USER_SRP_AUTH` と `ALLOW_REFRESH_TOKEN_AUTH` だけである。サインアップを開く場合はユーザープールに WAF のレートベースルールを関連付ける | 未検証 |
| R15 | 予算とアラームのしきい値が実際の請求と合う | Budgets のしきい値を一時的に低くして通知を発生させる。アラームを手動で `ALARM` にする。`429` の課金有無を請求で見る | SNS(Slack)とメールに通知が届き、`EstimatedCharges` のアラームが us-east-1 で動く。`429` の課金有無の結果を記録し、必要なら計算を直す | 未検証 |
| R16 | WAF のレートベースとマネージドルールが動く | 1 つの IP から 5 分間に 200 回を超えるリクエストを送る。`AWSManagedRulesCommonRuleSet` の `SizeRestrictions_BODY`(8 KB 超のボディ)と `AWSManagedRulesAnonymousIpList` の `HostingProviderIPList` に当たるリクエストを送る。Bot Control のラベルを WAF ログで見る。ログインした画面を開いたまま自分の IP をブロックさせ、再試行する | 200 回を超えた分が `403` になり、`AWS/WAFV2` の `BlockedRequests` が増え、API Gateway の `4XXError` には数えない。正当な利用者がブロックされない(誤検知があれば Count に上書きする)。ボットのリクエストがブロックされる。画面には「未登録」ではなく、ブロックされた旨が出る | 未検証 |
| R17 | 動的 IP 拒否リストの登録と解除が動く | 同じ IP からレートベースで繰り返しブロックさせる。DynamoDB の項目の `expiresAt` を過去にして、次の同期を待つ。Allow IP セットに入れた IP からもアクセスする。`sync-ipset` のスケジュールを 15 分以上止める。2 つの Lambda の環境変数 `DENY_TABLE` を存在しない名前に一時的に変えて失敗させる | 閾値を超えた IP が 24 時間 Deny IP セットに入り、ブロックされる。期限切れの IP が同期後に IP セットから消え、再び通る。Allow リストの IP は Deny に入っていても通る。`UpdateIPSet` は 1 秒 1 回を超えない。失敗(2 本)と同期の停止のアラームが Slack に届き、戻すと解消する | 未検証 |
| R18 | WAF のログが最小化され、費用が抑えられている | WAF のロググループの中身と保持期間を見る。Block 以外のリクエストが出ていないこと、`Authorization` と Cookie が伏せられていることを確かめる | Block のリクエストだけが出力され、`Authorization` と Cookie が残らない。保持は 7 日。URI のパスとクエリも伏せられている。短期間の取り込み量から見積もった費用が月 $1 未満に収まる | 未検証 |

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 を非公開(Block Public Access 全有効)で作り、SPA を置く | R1、R2、R11 |
| 3 | API Gateway の REST API を `endpointConfiguration.types = REGIONAL` で作り、静的配信の Lambda(`GET /`・`GET /{proxy+}`)と API の Lambda(`ANY /api/{proxy+}`)を Lambda プロキシ統合でつなぐ。Cognito はセルフサインアップを無効にして、`COGNITO_USER_POOLS` オーサライザーを API に付ける。リージョナルカスタムドメイン(ACM 東京)を設定する | R1、R2、R8、R9、R10、R11、R14 |
| 4 | リージョナル WAF の Web ACL(東京、スコープ `REGIONAL`)を作り、Allow IP セット、Deny IP セット、レートベースルール(300 秒・200 回)、マネージドルール(CommonRuleSet、Amazon IP reputation、Anonymous IP)、Bot Control common を優先度順に置く。最初は Count で誤検知を確かめてから Block に切り替える。REST API のステージに関連付ける。WAF ログを Block のみ・保持 7 日・`Authorization` と Cookie を伏せて出力する | R8、R16、R18 |
| 5 | ステージ既定とルート単位のスロットリング(静的 5 rps・burst 20、API 5 rps・burst 10)、Lambda の予約同時実行(各 5)、CloudWatch アラーム 13 本、AWS Budgets(月 $50・日 $5)を設定する | R12、R15 |
| 6 | 動的 IP 拒否リスト(DynamoDB の TTL、`record-blocked` と `sync-ipset` の Lambda、EventBridge の 5 分ごとのルール、CloudWatch Logs のサブスクリプションフィルタ)を作る | R17 |
| 7 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 8 | AMP と AMG を作り、メトリクスと画面を足す | R4 |
| 9 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 10 | 負荷をかけない 24 時間を置き、短期間の実績から使わない月の費用を見積もる | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。WAF の料金は 2027-02-01 に変わる。2027-01-31 までに構築する場合は旧料金($5/WebACL + $1/ルール + $0.60/100 万リクエスト、Bot Control common は $10/WebACL/月 + $1/100 万リクエスト)になる。
- WAF は API Gateway の HTTP API に付けられないことを公式ドキュメントで確認した(2027-01-01)。そのため REST API + リージョナル WAF に切り替えた(ADR-0009)。REST API はエッジ最適化が既定なので、`endpointConfiguration.types = REGIONAL` を明示する(既定のままだと CloudFront を経由する)。
- REST API にも JWT オーサライザーがあることを公式ドキュメントで確認した(2027-01-01)。今回は `COGNITO_USER_POOLS` オーサライザーを選ぶ。ID トークンとアクセストークンのどちらを使うかは、スコープの有無で決まる(R9 で確かめる)。
- WAF のレートベースルールの値(1 IP あたり 5 分で 200 回)、マネージドルールの上書き(CommonRuleSet の `SizeRestrictions_BODY`、Anonymous IP の `HostingProviderIPList`)、Bot Control common のブロックで正当な利用者が止まらないかは、最初は Count で様子を見て R16 で調整する。
- WAF のレートベースルールは厳密な上限ではなく、検知までに数分かかることがある。送信元 IP の集計は、プロキシやロードバランサーを経由すると最後のプロキシのアドレスになる。NAT や CGNAT で複数人が同じ IP を使う場合、200 回/5 分はその共有分に当たる。
- 動的 IP 拒否リストの閾値(5 分で 3 回、1 時間で 10 回、拒否 24 時間)と同期の間隔(5 分)は仮の値である。R17 の結果と通常時の利用量で調整する。IP セットは 10,000 CIDR まで(変更不可)、`UpdateIPSet` はアカウント・リージョンあたり 1 秒 1 回なので、件数が増えてもまとめて更新する。
- WAF のログは Block のみ・保持 7 日・`Authorization` と Cookie を伏せる設定にする。Block が多い攻撃では、ログの取り込み($0.76/GB)が増える(分散 IP の最悪で全件 2 KB なら約 $29.55/月)。新料金では 100 万リクエストあたり 500 MB まで基本料に含まれる。
- Slack への通知はグローバルサービス(Amazon Q Developer in chat applications)を通り、アジア太平洋(シンガポール)など東京以外でも処理される(ADR-0005)。通知に DB の中身や個人情報を入れない。運用通知も国内に限定する要件があるなら、SNS のメール通知(SES 東京)に替える。
- SPA のルーティングはハッシュに決めた([ADR-0013](adr/0013-route-spa-by-hash.md))。動きは R10 で確かめる。
- ルート単位スロットリングの値(静的 5 rps・burst 20、API 5 rps・burst 10)と予約同時実行数(各 5)は仮の値である。検証 R12 の結果と通常時の利用量で調整する。スロットリングは best-effort なので、厳密な上限にはならない。
- データ転送量には完全な上限がない。レスポンスサイズが大きいと、WAF とスロットリング中でも費用が増える(平均 100 KB で約 $457/月、1 MB で約 $1,787/月、6 MB で約 $9,174/月)。配信するファイルのサイズを小さく保つ。
- `429` のリクエストが API Gateway のリクエスト料の課金対象になるかは、公式ドキュメントに明記が見つからない。上の概算は課金されない前提で、課金される場合は API Gateway のリクエスト料に上限がなくなる(アカウント既定のスロットル 10,000 rps でも最大 約 $110,000/月)。検証 R12 で請求を確かめる。WAF のリクエスト料は、ブロックしたリクエストにもかかる。
- CloudWatch の `AWS/Billing`(`EstimatedCharges`)のメトリクスは us-east-1 にしかない。このアラームだけ us-east-1 に置く(利用者の通信やテレメトリは通らない)。置かない場合は Budgets の通知だけにする。
- Cognito のアラームは `AWS/Cognito` の `SignInThrottles` と `SignUpThrottles` で作る。DSQL の `TotalDPU` のしきい値(1 時間に 1,000 DPU)は、構築時に実測して調整する。
- API Gateway の `4XXError` に、`429` と WAF のブロックが含まれるかは、公式ドキュメントに記載がない。R12 と R16 で確かめる。
- 動的 IP 拒否リストの 2 つの Lambda(`record-blocked`、`sync-ipset`)は、失敗と同期の停止をアラームで知らせる。実際に鳴るかは R17 で確かめる。`record-blocked` が呼ばれなくなったことは、アラームでは分からない。
- WAF がブロックしたときの本文のコード(`WAF_BLOCKED`)が、設定どおりブラウザまで届くかは R16 で確かめる。届かなければ、画面には API Gateway の既定の文言が出る(未登録とは表示しない)。
- Bot Control は `curl` などの HTTP ライブラリもブロックする。コマンドで検証するときは、自分の IP を Allow IP セットに入れるか、ブラウザから試す。
- WAF を Cognito のユーザープールに付ける場合の料金は、API Gateway の WAF と同じく $0.01/時間/リソース(約 $7.30/月)+ $0.60/100 万リクエスト(2027-02-01 以降)。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。予約同時実行を 5 にすると、同時接続も 5 × 1〜3 本に抑えられる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- ログイン画面は自作に決めた([ADR-0012](adr/0012-build-login-page-in-spa.md))。本物のユーザープールとの SRP のやり取りと、初回のパスワードの変更は R9 と R14 で確かめる。セルフサインアップを無効にし、利用者は管理者が作る(ADR-0008)。
