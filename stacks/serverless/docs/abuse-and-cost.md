# 費用の上限(悪用・大量アクセスへの備え)

[design.md](design.md) の「結論(仮説)」の「費用の上限」を詳しく説明する。

インターネットに公開する入口を持つので、悪用や大量アクセスで費用が青天井にならないよう、
回数・同時実行数・請求額に上限を作る。使う仕組みと設定値を次に示す(ADR-0007、ADR-0008)。

| 仕組み | 設定 | 何を抑えるか |
| --- | --- | --- |
| AWS WAF のマネージドルール | `AWSManagedRulesCommonRuleSet`(優先度 1)、`AWSManagedRulesAmazonIpReputationList`(優先度 2)、`AWSManagedRulesBotControlRuleSet`(common-level、優先度 3) | よくある攻撃、Amazon の脅威情報で悪意あると判定された IP、自ら名乗るボット(スクレイパー、自動化ブラウザ、HTTP ライブラリなど)。`AWSManagedRulesAnonymousIpList` は VPN やプロキシの正規利用者を止めるため入れない |
| AWS WAF のレートベースルール | 送信元 IP ごとに 5 分(300 秒)で 200 リクエストを超えたらブロック(優先度 4) | 1 つの IP からの集中アクセス(HTTP flood)。超えた分は CloudFront に届く前にブロックされる |
| Lambda の予約同時実行数 | API 用の Lambda: 5 | 同時に動く実行環境の数。DSQL への接続(5 × 2 = 10 本)と Lambda の実行時間の費用を抑える |
| CloudWatch アラーム | CloudFront の `Requests`(5 分で 10 万)、`4xxErrorRate`(10%)、`5xxErrorRate`(5%)、WAF の `BlockedRequests`(5 分で 1,000)、Lambda の `Errors` / `Throttles`、DSQL の `TotalDPU` | 異常と費用の増加に気づく(合計 7 本、月 $0.70) |
| AWS Budgets | 月 $50。実績が 80%・100%、予測が 100% を超えたら SNS から Slack に通知する | 月額の見込みを超えたときに通知する。課金は止めない |
| CloudFront の定額プラン | Pro(月 $15。1,000 万リクエスト、50 TB のデータ転送。WAF の Web ACL・ルール・リクエスト料金と WAF ログの取り込みを含む) | CloudFront と WAF の費用を定額にし、超過課金をなくす |
| WAF ログの最小化 | `logging_filter` で BLOCK だけを残し、ALLOW・COUNT・CAPTCHA・CHALLENGE は CloudWatch Logs に送らない。保持期間は 7 日 | 大量アクセス時の WAF ログの取り込みと保存。フィルタで落とした分は課金されない |
| Lambda のログ最小化 | リクエストごとの info ログ(認可の結果、注文を保存した)をやめて Debug にする。エラーと起動時だけ残す。保持期間は 7 日 | 分散 IP の大量アクセス時に呼び出し回数に比例して増える CloudWatch Logs の取り込みと保存 |
| Shield Standard | 既定で有効。追加料金なし | 一般的な DDoS(L3/L4 と L7 の一部) |

- レートベースルールは厳密な上限ではない。公式ドキュメントに "AWS WAF will apply rate limiting near the limit that you set, but does not guarantee an exact limit match." とあり、"it's possible for requests to be coming in at too high a rate for up to several minutes before AWS WAF detects and rate limits them" ともある。評価ウィンドウは 60、120、300、600 秒のどれかで、既定は 300 秒、上限の最小値は 10 である。
- 集計は送信元 IP である。プロキシやロードバランサーを経由すると最後のプロキシのアドレスになる。SPA の 1 回の表示で、静的ファイル 4 本(`index.html`、CSS、JS、favicon)と API 2〜3 回の約 6〜7 リクエストが発生する。200 回/5 分は初回表示 30 回分程度に当たり、1 人の利用には十分な余裕がある。100 回/5 分(初回表示 14〜16 回分)も 1 人なら足りるが、NAT や携帯の CGNAT で複数人が同じ IP を共有すると詰めすぎになるため 200 を既定にした。値は変数 `waf_rate_limit` で変えられる(最小値は 10)。
- 予約同時実行は上限と下限の両方になる("Reserved concurrency sets the maximum and minimum number of concurrent instances that you want to allocate to your Event Function.")。設定に追加料金はかからない("There is no charge for configuring reserved concurrency for an Event Function.")。また Lambda は同時実行数の 10 倍のリクエスト数の上限を設ける("Lambda also enforces a requests per second limit of equal to 10 times the corresponding concurrency quota.")。5 なら 50 rps である。
- AWS Budgets は通知の仕組みで、課金をその場で止める上限ではない。予算と通知は無料である("You can monitor and receive notifications on your budgets free of charge.")。最初の 2 つ(アクション付き)も無料で、3 つ目からは 1 日 $0.10 である("Your first two action-enabled budgets are free ... Additional action-enabled budgets cost $0.10 daily.")。
- CloudFront の定額プランは超過課金がない("Most importantly: you will not incur overage charges, regardless of how much you exceed your allowance.")。ただし使用量の枠は厳密な上限ではない("Usage allowances are not hard limits")。枠を大きく超え続けると配信が調整されることがある("your traffic might be served from fewer or more distant edge locations, or performance might be adjusted.")。WAF でブロックされたリクエストと DDoS は枠に数えない("Blocked DDoS attacks and requests blocked by AWS WAF never count against your usage allowance.")。
- CloudFront の定額プランは、provider v6.75.0 の `aws_cloudfront_distribution` に引数がないため Terraform では設定できない。`apply` のあとにコンソールで選ぶ(手順は [terraform/README.md](../terraform/README.md))。
- Bot Control(common-level)の料金は、2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)である。2027-02-01 以降は common-level が基本リクエスト料金($0.60/100 万)に含まれ、購読料はなくなる。targeted は 2027-01-31 まで $10/100 万リクエスト(最初の 100 万は無料)で、2027-02-01 以降は追加 $5/100 万リクエストになる。検証では common-level だけを使う。
- CloudFront の定額プラン Pro に Bot Control(common-level)が含まれるかは公式ドキュメント上明確でない。機能表では「Bot management and analytics (+AI bots)」は Business と Premium にだけ印があり、Pro にはない。「Costs covered by your plan」には "AWS Managed Rules" とある。そのため 2027-01-31 までは Bot Control の料金を別途として見積もり、2027-02-01 以降は基本リクエスト料金に含まれるので Pro の定額の対象と見込む。
- WAF のログは `logging_filter` で BLOCK のリクエストだけを CloudWatch Logs に送る(ALLOW はメトリクスで足りる)。フィルタで落としたログは取り込みも保存も課金されない。保持期間は WAF と Lambda のどちらも 7 日にした。
- Lambda のアプリはリクエストごとの info ログを出さない(Debug にした)。Lambda のプラットフォームのログ(START / END / REPORT)は残り、1 呼び出しあたり約 0.25 KB と仮定する。

## CloudFront の料金の比較

| 案 | 月額 | 含まれる使用量 | 上限の観点 | 判定 |
| --- | --- | --- | --- | --- |
| 従量課金 | 日本向け $0.114/GB、$0.012/1 万 HTTPS リクエスト + WAF の料金 | なし | リクエスト数と転送量に比例して増える。上限がない | 外す |
| Free 定額 | $0 | 100 万リクエスト、100 GB、WAF 5 ルール | 超過課金なし。通常の想定(月 100 万)で枠いっぱい | 検証の初期だけ可 |
| Pro 定額 | $15 | 1,000 万リクエスト、50 TB、WAF 25 ルール | 超過課金なし | 採用。通常の 10 倍、単一 IP の最悪(1.728M)も枠内 |
| Business 定額 | $200 | 1.25 億リクエスト、50 TB、WAF 50 ルール | 超過課金なし | 外す。検証の規模に合わない |

Pro を採る。Free は通常の想定(月 100 万リクエスト)で枠いっぱいになり、単一 IP の最悪(1.728M リクエスト)を超える。Pro ならその範囲が枠に収まり、費用は月 $15 の定額で済む。
WAF の料金は、2027-01-31 までは $5/WebACL + $1/ルール + $0.60/100 万リクエスト、2027-02-01 以降は $0.01/時間/リソース(約 $7.30/月) + $0.60/100 万リクエストである。Pro の定額は、この WAF の Web ACL・ルール・リクエスト料金を含む。

## 悪用時の費用の見積もり

東京リージョン(`ap-northeast-1`)の単価で計算する(2027-01-01 に [AWS Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/index.json) と各料金ページで確認)。前提は次のとおりである。

- 1 か月 = 30 日 = 2,592,000 秒。
- Lambda は 512 MB(実装の既定)、平均 100 ms。無料枠は月 100 万リクエストと 40 万 GB 秒。予約同時実行 5 と rps 上限 50 で、1 か月に出せるリクエストは最大 129.6M、実行時間は最大 6.48M GB 秒である。
- レスポンスの平均は 10 KB。WAF のログは BLOCK のリクエストだけ残し、1 リクエスト 2 KB と仮定する。
- Lambda のログは、アプリのリクエストごとの info ログをやめたので、プラットフォームのログ(START / END / REPORT)の 1 呼び出し 0.25 KB と仮定する。エラー時のログは少ないので含めない。
- CloudWatch Logs は取り込み $0.76/GB、保存 $0.033/GB・月。保持期間は 7 日なので、保存量は 1 か月分の 7/30 と仮定する。
- CloudFront は Pro の定額 $15。DSQL は 1 リクエスト 1 DPU と仮定し、無料枠は月 10 万 DPU。
- Bot Control(common-level)は、2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)、2027-02-01 以降は基本リクエスト料金に含まれる(Pro の定額の対象と見込む)。
- 固定費は AMG Editor $9.00、DSQL のストレージ 20 GB $7.60、S3 1 GB $0.03、CloudWatch アラーム 7 本 $0.70、GuardDuty 約 $2 である。

**① 正常時**(月 100 万リクエスト、データ転送 10 GB、ログ 0.25 GB)

| 項目 | 月額 |
| --- | --- |
| Lambda(無料枠内) | $0 |
| Function URL | $0 |
| Aurora DSQL(20 GB、DPU は無料枠内) | $7.60 |
| CloudFront Pro(定額。WAF の Web ACL・ルール・リクエスト料金を含む) | $15.00 |
| S3(1 GB) | $0.03 |
| WAF(Pro に含まれる) | $0 |
| Bot Control(common-level。2027-01-31 まで。Pro に含まれない場合は別途) | $10.00(2027-02-01 以降は $0) |
| X-Ray / AMP | $0 |
| AMG Editor | $9.00 |
| CloudWatch Logs(0.25 GB/月。WAF ログはブロックがないので 0) | $0.19 |
| CloudWatch アラーム(7 本 × $0.10) | $0.70 |
| AWS Budgets(通知のみ) | $0 |
| GuardDuty | 数ドル(約 $2) |
| 合計 | 2027-01-31 までは月 $45 程度、2027-02-01 以降は月 $35 程度 |

Free プランのままなら CloudFront と WAF が $0 なので、2027-02-01 以降は月 $20〜25 程度である。

**② 単一 IP からの集中アクセス**(WAF のレートベースルールで遮断)

- 5 分間に 10,000 リクエストを 1 つの IP から送る場合、200 回を超えた分はブロックされる。ブロックされたリクエストは Pro の使用量に数えず、WAF の料金も Pro に含まれる。Lambda に届くのは 200 回以下で無料枠内、DSQL も無料枠内なので、追加の費用はほぼ $0 である(従量課金でも WAF のリクエスト料 $0.006 と CloudFront の $0.002 程度)。WAF ログはブロックされた 9,800 件(約 19.6 MB)が残るが、7 日保存で数セント未満である。
- 1 つの IP が 1 か月ずっと上限に張り付いた場合(200 回/5 分 × 12 × 24 × 30 日 = 1.728M リクエストが通り、9,800 回/5 分 × 12 × 24 × 30 日 = 84.672M リクエストがブロックされる)は次のとおりである。

| 項目 | 計算 | 月額(追加分) |
| --- | --- | --- |
| CloudFront / WAF | Pro の枠内(1.728M リクエスト < 10M、17.28 GB < 50 TB) | $0 |
| Lambda のリクエスト | (1.728M - 1M) × $0.20/M | $0.15 |
| Lambda の実行時間 | 1.728M × 0.1 秒 × 0.5 GB = 86,400 GB 秒(無料枠 40 万 GB 秒の内側) | $0 |
| DSQL の DPU | (1.728M - 100,000) × $0.00001 | $0.02 |
| CloudWatch Logs(Lambda) | 1.728M × 0.25 KB = 0.43 GB × $0.76 + 7 日保存 0.10 GB × $0.033 | $0.33 |
| WAF ログの保存 | 84.672M 件 × 2 KB = 169.3 GB(取り込みは Pro に含まれる)。7 日保存 39.5 GB × $0.033 | $1.30 |
| Bot Control(common-level) | 1.728M は最初の 1,000 万の無料枠内。2027-01-31 までは購読料 $10、2027-02-01 以降は $0 | $10.00(〜2027-01-31) |
| 合計 | | 約 $34/月(2027-02-01 以降)、約 $44/月(2027-01-31 まで) |

**③ 分散 IP からの大量アクセス**(レートベースルールをすり抜ける場合)

予約同時実行 5 と rps 上限 50 で Lambda が処理できる最大(50 rps × 30 日 = 129.6M リクエスト)を 1 か月続けた場合である。

| 項目 | 計算 | 月額 |
| --- | --- | --- |
| CloudFront / WAF | Pro の定額(超過課金なし。129.6M は 10M の約 13 倍、1,296 GB は 50 TB の内側) | $15.00 |
| Lambda のリクエスト | (129.6M - 1M) × $0.20/M | $25.72 |
| Lambda の実行時間 | (6.48M - 400,000) × $0.0000166667 = 6.08M GB 秒 | $101.33 |
| DSQL の DPU | (129.6M - 100,000) × $0.00001 | $1.30 |
| CloudWatch Logs(Lambda) | 129.6M × 0.25 KB = 32.4 GB × $0.76 + 7 日保存 7.56 GB × $0.033 = $24.62 + $0.25 | $24.87 |
| WAF ログの保存 | WAF をすべてすり抜けた場合 0。ブロックした分は 1,000 万件あたり 20 GB を取り込み(Pro に含まれる)、7 日保存 4.67 GB × $0.033 = $0.15 | $0〜$2.00 |
| Bot Control(common-level) | 2027-01-31 まで: $10 + (129.6M - 10M) × $1/M = $129.60。2027-02-01 以降: 基本リクエスト料金に含まれ $0 | $129.60(〜2027-01-31) / $0(2027-02-01 以降) |
| 固定費 | AMG $9.00 + DSQL ストレージ $7.60 + S3 $0.03 + アラーム $0.70 + GuardDuty 約 $2 | $19.33 |
| 合計 | | 約 $188/月(2027-02-01 以降)、約 $317/月(2027-01-31 まで) |

- 分散 IP ではレートベースルールをすり抜けるが、Lambda の予約同時実行 5 が同時実行数と rps の上限を作る。CloudFront と WAF は Pro の定額で追加課金がない。最大の費用は Lambda と、2027-01-31 までは Bot Control のリクエスト料である。
- ログの最小化で、CloudWatch Logs は $102.78 から $24.87 に下がった。WAF ログは BLOCK だけになり、7 日保存で、すべてブロックしても最大約 $2.00 である。
- **2027-01-31 までは Bot Control のリクエスト料($1/100 万)が大きい。** 129.6M リクエストで約 $129.60 になる。2027-02-01 以降は common-level が基本リクエスト料金に含まれるので、この費用は消える。
- 129.6M リクエストは Pro の使用量の枠(1,000 万)を大きく超える。超過課金はないが、続くと配信が調整されることがある(前述)。
- リクエスト数がもっと少なく、Lambda が上限に届かない場合は、Lambda とログの費用はリクエスト数に比例して小さくなる。

**④ 何も使わない月**(固定費)

| 項目 | 月額 |
| --- | --- |
| CloudFront Pro の定額 | $15.00 |
| Bot Control(common-level。WebACL に紐づく購読料。2027-01-31 まで) | $10.00(2027-02-01 以降は $0) |
| AMG Editor | $9.00 |
| Aurora DSQL のストレージ 20 GB | $7.60 |
| S3 1 GB | $0.03 |
| CloudWatch アラーム 7 本 × $0.10 | $0.70 |
| 合計 | 2027-01-31 までは約 $42/月、2027-02-01 以降は約 $32/月 |

Free プランなら CloudFront が $0 なので、2027-02-01 以降は約 $17/月である。
