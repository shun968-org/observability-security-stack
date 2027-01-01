# ADR-0008: Bot Control と IP reputation を足し、ログを最小化して費用を抑える

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0007](0007-add-abuse-protection-and-cost-cap.md)、[abuse-and-cost.md](../abuse-and-cost.md)(費用の上限)

## コンテキスト

ADR-0007 で WAF のレートベースルール(1 IP あたり 5 分で 200 リクエスト)、Lambda の予約同時実行 5、
CloudWatch アラーム、AWS Budgets、CloudFront の定額プラン(Pro)を入れた。
しかし分散 IP からの大量アクセスがレートベースルールをすり抜けた場合、費用が最も膨らむのは CloudWatch Logs である。

- WAF のログは、全リクエストを CloudWatch Logs(`aws-waf-logs-...`)に 30 日保存していた。ブロックされたリクエストも含むため、大量アクセスが続くと保存料が増える。
- Lambda のアプリは、リクエストごとに info ログを出していた(認可の結果、注文を保存した)。分散 IP の大量アクセスでは呼び出し回数に比例してログが増え、取り込み料($0.76/GB)と保存料($0.033/GB・月)がかさむ。
- 入口の WAF には `AWSManagedRulesCommonRuleSet` とレートベースルールしかなく、評判の悪い IP やボットを止めるルールがなかった。
- CloudFront の定額プラン Pro は WAF の Web ACL・ルール・リクエスト料金と WAF ログの取り込みを含むが、CloudWatch Logs の保存料は含まない。

悪用されても費用が青天井にならないよう、ログの量を構造的に下げ、あわせて WAF でボットと評判の悪い IP を止める。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| `AWSManagedRulesAmazonIpReputationList` を足す | 採用 | Amazon の脅威情報で悪意ある IP をブロックする。追加の購読料はない(標準の WAF 料金のみ) |
| `AWSManagedRulesBotControlRuleSet`(common-level)を足す | 採用 | 自ら名乗るボット(スクレイパー、自動化ブラウザ、HTTP ライブラリなど)をブロックする。検証できないボットを止められる |
| `AWSManagedRulesAnonymousIpList` を足す | 外す | VPN、プロキシ、Tor、ホスティング事業者の IP をブロックする。VPN や社内プロキシを使う正規の利用者も止まり、誤検知が大きい。Bot Control の common-level がデータセンターやブラウザ以外の User-Agent のシグナルを扱うので、まずはそちらで足りる |
| Bot Control を targeted にする | 外す | common-level より高い料金($10/100 万リクエスト、2027-01-31 まで)がかかる。検証の規模に合わない |
| WAF ログを全リクエスト残す | 外す | 大量アクセス時の保存料がリクエスト数に比例して増える |
| WAF ログを BLOCK だけにフィルタする | 採用 | 調べたいのはブロックされたリクエストである。ALLOW は CloudWatch のメトリクスで足りる。フィルタで落とした分は取り込みも保存も課金されない |
| Lambda のリクエストごとの info ログをやめる | 採用 | 正常なリクエストではログを出さず、エラーと起動時だけ残す。呼び出し回数に比例するログをなくす |
| CloudWatch Logs の保持期間を 7 日にする | 採用 | 保存料は保存している量に比例する。障害調査に 7 日あれば足りる |

## 決定

**WAF に Amazon IP reputation list と Bot Control(common-level)を足し、WAF ログは BLOCK だけを残し、Lambda のリクエストごとの info ログをやめて、ログの保持期間を 7 日にする。**

- AWS WAF の Web ACL に `AWSManagedRulesAmazonIpReputationList`(優先度 2)と `AWSManagedRulesBotControlRuleSet`(優先度 3、`managed_rule_group_configs` の `aws_managed_rules_bot_control_rule_set` で `inspection_level = "COMMON"`)を足す。`AWSManagedRulesCommonRuleSet`(優先度 1)は残し、レートベースルールは優先度 4 に下げる。ルールは 4 つで、Pro の枠(25 ルール)に収まる。
- `AWSManagedRulesAnonymousIpList` は入れない。VPN やプロキシを使う正規の利用者を止めるためである。
- `aws_wafv2_web_acl_logging_configuration` に `logging_filter` を付け、`default_behavior = "DROP"`、`action_condition` の `action = "BLOCK"` だけ `KEEP` する。ALLOW、COUNT、CAPTCHA、CHALLENGE は CloudWatch Logs に送らない。
- WAF と Lambda の CloudWatch Logs のロググループの保持期間を 30 日から 7 日に短くする。
- Go の API のリクエストごとの info ログ(認可の結果、注文を保存した)を Debug レベルに下げ、既定の Info レベルでは出力しない。エラー(500 になる失敗、テレメトリを送り切れないとき、初期化の失敗)と起動時のログは残す。ログとトレースの紐付け(`trace_id`)は残す。
- CloudFront の定額プランは Pro のままにする。Bot Control(common-level)は、公式の機能表では Pro に含まれず Business と Premium に含まれる。2027-01-31 までは Bot Control の購読料とリクエスト料が別途かかる可能性が高いと見積もる。2027-02-01 以降は common-level が基本リクエスト料金に含まれるため、Pro の定額に含まれると見込む。

## 結果

- 正常時も、リクエストごとの Lambda のログと ALLOW の WAF ログが消える。CloudWatch Logs の取り込みは、Lambda のプラットフォームのログ(START / END / REPORT、1 呼び出しあたり約 0.25 KB と仮定)だけになる。
- 分散 IP の大量アクセス(129.6M リクエスト/月)での CloudWatch Logs は、約 $102.78 から約 $24.87(取り込み 32.4 GB × $0.76 + 7 日保存 7.56 GB × $0.033)に下がる。WAF ログの保存も、BLOCK だけになり、7 日保存で 1,000 万件あたり約 $0.15 に下がる。
- Bot Control(common-level)の料金: 2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)。正常時(100 万リクエスト)は約 $10/月、分散 IP の最大(129.6M)は約 $129.60/月が上乗せされる。2027-02-01 以降は基本リクエスト料金に含まれ、Pro の定額の対象なので追加 $0 と見込む。
- **不利益:** Bot Control の common-level は、ブラウザ以外の User-Agent(HTTP ライブラリや `curl`)や自動化ブラウザをブロックする。検証の API 呼び出しが `curl` で 403 になる可能性がある。必要ならブラウザから呼ぶか、ルールの上書き(Count)を検討する。
- **不利益:** リクエストごとの認可ログをやめたので、正常なリクエストの認可結果は CloudWatch Logs からは追えない。認可の失敗も Debug なので既定では出ない。必要なら環境変数でログレベルを Debug にする、または WAF のメトリクスと CloudFront のメトリクスで見る。
- **不利益:** ログの保持期間を 7 日に短くしたので、8 日以上前のログは調べられない。
- **未確認:** CloudFront の定額プラン Pro の WAF 料金に Bot Control の購読料が含まれるかは、公式ドキュメント上明確でない。「Costs covered by your plan」に "AWS Managed Rules" とある一方、機能表では Bot Control(common)は Business と Premium にだけ印がある。2027-01-31 までは別途課金として見積もる。2027-02-01 以降は common-level が基本リクエスト料金に含まれるため、追加 $0 と見込む。
- **未確認:** 本番で `curl` などのブラウザ以外のクライアントが Bot Control にブロックされるかは、検証項目 R12 で確かめる。
- 参考:[Bot Control のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)、[Bot Control の追加方法](https://docs.aws.amazon.com/waf/latest/developerguide/waf-bot-control-rg-using.html)、[IP reputation のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-ip-rep.html)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)、[CloudFront の定額プラン](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)、[WAF のログのフィルタ](https://docs.aws.amazon.com/waf/latest/developerguide/logging-filtering.html)
