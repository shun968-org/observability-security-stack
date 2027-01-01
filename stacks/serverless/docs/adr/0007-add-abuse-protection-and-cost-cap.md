# ADR-0007: 悪用・大量アクセスへの対策を入れ、費用の上限を作る

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0002](0002-serve-frontend-from-s3-and-cloudfront.md)、[abuse-and-cost.md](../abuse-and-cost.md)(費用の上限)

## コンテキスト

serverless 構成は CloudFront と Lambda の Function URL をインターネットに公開する。
S3 と Function URL は OAC で非公開にしてあるが、CloudFront の URL は誰でも呼べる。
WAF は `AWSManagedRulesCommonRuleSet` だけで、レートベースのルールも、予約同時実行も、予算の通知もなかった。

- 1 つの IP からの集中アクセス(HTTP flood)を止める仕組みがない。CloudFront は従量課金なので、リクエスト数と転送量に比例して費用が増える。
- Lambda は同時実行数の上限がなく、大量アクセスで実行環境と DSQL への接続が増える。Lambda の費用もリクエスト数と実行時間に比例する。
- 月額の予算を超えたことに気づく仕組みがない。

公開の入口を持つ構成なので、悪用されても費用が青天井にならないようにする。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| WAF のレートベースルールで 1 IP の回数を抑える | 採用 | CloudFront に付ける WAF で完結する。追加の部品が要らない |
| Lambda の予約同時実行で同時実行数と rps を抑える | 採用 | 追加料金なし。DSQL の接続数と Lambda の費用の上限になる |
| CloudWatch アラームと AWS Budgets で通知する | 採用 | 異常と費用の増加に早く気づける。Budgets の通知は無料 |
| CloudFront の定額プラン(Pro)で CloudFront と WAF を定額にする | 採用 | 超過課金がなく、WAF の料金も含まれる |
| CloudFront の従量課金のままにする | 外す | 悪用時の費用に上限がない |
| CloudFront の Free 定額のままにする | 外す | 超過課金はないが、通常の想定(月 100 万リクエスト)で枠いっぱいになる |
| Shield Advanced | 外す | 月額が高く、検証の規模に合わない。Shield Standard で足りる |

## 決定

**悪用・大量アクセスへの対策として、WAF のレートベースルール、Lambda の予約同時実行、CloudWatch アラーム、AWS Budgets、CloudFront の定額プラン(Pro)を入れる。**

- AWS WAF にレートベースルールを足す。集計は送信元 IP、評価ウィンドウは 300 秒(5 分)、上限は 1,000 リクエスト、超えた分はブロック(優先度 2)。`AWSManagedRulesCommonRuleSet`(優先度 1)は残す。値は変数(`waf_rate_limit`、`waf_rate_limit_evaluation_window_sec`)で変えられる。
- Lambda の予約同時実行数を 5 にする(`reserved_concurrent_executions`)。DSQL の最大接続数(2)と合わせて、同時接続は最大 10 本になる。
- CloudWatch アラームを 4 本足す。CloudFront の `Requests`(5 分で 10 万)、`4xxErrorRate`(10%)、`5xxErrorRate`(5%)、WAF の `BlockedRequests`(5 分で 1,000)。既存の Lambda の `Errors` / `Throttles` と DSQL の `TotalDPU` と合わせて 7 本にする。CloudFront と WAF のメトリクスは us-east-1 に出るので、別名 provider で作る。
- AWS Budgets で月 $50 の予算を作り、実績が 80%・100%、予測が 100% を超えたら、アラームと同じ SNS トピックから Slack に通知する。予算のアクション(課金を止める操作)は付けない。
- CloudFront の定額プランは Pro(月 $15。1,000 万リクエスト、50 TB、WAF 25 ルール、WAF の Web ACL・ルール・リクエスト料金と WAF ログの取り込みを含む)を選ぶ。Terraform の provider v6.75.0 にはプランを選ぶ引数がないので、`apply` のあとにコンソールで選ぶ。
- Shield Standard は既定で有効なものを使う。追加の設定はしない。

## 結果

- 1 つの IP からの集中アクセスは、WAF のレートベースルールで CloudFront に届く前にブロックされる。ブロックされたリクエストは CloudFront の定額プランの使用量に数えず、WAF の料金もプランに含まれる。1 か月ずっと上限に張り付いても、追加の費用は約 $1.54/月(Lambda と DSQL とログ。上限 200 回/5 分の場合)に収まる。
- 2027-01-01 追記:レートベースルールの既定値を 1,000 から 200 に下げた。SPA の 1 回の表示は静的ファイル 4 本(`index.html`、CSS、JS、favicon)と API 2〜3 回の約 6〜7 リクエストで、200 回/5 分は初回表示 30 回分程度に当たる。100 回/5 分(初回表示 14〜16 回分)も 1 人なら足りるが、NAT や携帯の CGNAT で複数人が同じ IP を共有する場合に詰めすぎになるため 200 を既定にした(値は変数 `waf_rate_limit` で変えられる)。1 か月張り付いた場合に通るのは 1.728M リクエストになり、追加費用は約 $1.54/月(Lambda のリクエスト $0.15、DSQL の DPU $0.02、CloudWatch Logs $1.37。CloudFront と WAF は Pro の枠内)。
- 分散 IP でレートベースルールをすり抜けても、予約同時実行 5 と rps 上限 50 で、Lambda のリクエストは最大 129.6M/月、実行時間は最大 6.48M GB 秒/月に抑えられる。CloudFront と WAF は Pro の定額で追加課金がない。最悪の見積もりは約 $274/月(ログを含む)である。
- **レートベースルールは厳密な上限ではない。** 公式ドキュメントに "AWS WAF will apply rate limiting near the limit that you set, but does not guarantee an exact limit match." とあり、検知までに数分かかることがある。NAT の内側の複数利用者は同じ IP を共有するので、上限は利用形態に合わせて調整する。
- **予約同時実行は上限と下限の両方になる。** 他の関数と同時実行の枠を分け合うことになる。追加料金はない。
- **AWS Budgets は課金を止めない。** 通知の仕組みである。止める必要が出たら、予算のアクション(SCP や IAM ポリシー)を別に足す。
- **CloudFront の定額プランの使用量の枠は厳密な上限ではない。** 超過課金はない("you will not incur overage charges, regardless of how much you exceed your allowance.")が、枠を大きく超え続けると配信が調整されることがある。Pro の枠を超える大量アクセス(129.6M リクエスト)では、費用は $15 のままだが配信が遅くなる可能性がある。
- **WAF のログの保存料はリクエスト数に比例する。** 定額プランは WAF ログの取り込みを含むが、CloudWatch Logs の保存料($0.033/GB・月)は含まない。ブロックされたリクエストもログに残るので、大量アクセスが続くと保存料が増える。必要ならログのフィルタや保持期間の短縮を検討する。
- **CloudFront の定額プランは Terraform で管理できない。** コンソールで選ぶ手順を terraform/README.md に書いた。プランを選ぶと WAF の Web ACL を外せなくなる。
- WAF の料金は 2027-02-01 に変わる(Web ACL とルールの料金がなくなり、$0.01/時間/リソースになる)。定額プランを使わない場合の費用は構築前に確認する。
- 2027-01-01 追記:WAF に Amazon IP reputation list と Bot Control(common-level)を足し、WAF ログを BLOCK だけにフィルタし、Lambda のリクエストごとの info ログをやめて、ログの保持期間を 7 日にした。悪用時の費用と Bot Control の料金は [ADR-0008](0008-add-bot-control-ip-reputation-and-log-minimization.md) と [abuse-and-cost.md](../abuse-and-cost.md) の「悪用時の費用の見積もり」にある。
- 参考:[AWS WAF のレートベースルール](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html)、[レートベースルールの注意点](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-caveats.html)、[Lambda の同時実行](https://docs.aws.amazon.com/lambda/latest/dg/lambda-concurrency.html)、[AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)、[CloudFront の定額プラン](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)、[AWS Shield](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)
