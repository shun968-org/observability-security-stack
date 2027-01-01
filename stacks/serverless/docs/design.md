# 要件が緩い場合の構成(S3、CloudFront、Lambda、Aurora DSQL)

要件が緩い場合の構成を決める。
メインの構成(別のリポジトリ observability-security-stack の docs/design.md)は、
国内限定、実行環境を VPC のプライベートサブネットに置き外への通信を VPC エンドポイントだけにする、という条件の下で作った。
この構成は、その条件がない場合に、費用と運用をできるだけ軽くする。

## 前提

メインの構成との違いは次のとおりである。

| 条件 | ecs | serverless |
| --- | --- | --- |
| 通信の経路と処理の場所の国内限定 | ある。CloudFront を使わない(observability-security-stack の ADR-0006) | **ない。** CloudFront とパブリックエンドポイントを使う |
| 実行環境の置き場所と外への通信 | VPC のプライベートサブネットに置き、外への通信は VPC エンドポイントだけ(observability-security-stack の ADR-0004) | **VPC を置かない。** Lambda は VPC の外に置き、AWS のパブリックエンドポイントへインターネット経由で通信する |
| テレメトリをリージョンの外に出さない | 守る(observability-security-stack の ADR-0003) | 守る。AWS のマネージドサービスだけを使う |
| 本番の DB の中身をログに残さない | 守る(observability-security-stack の ADR-0009) | 守る。SQL と結果を CloudWatch Logs に出さない |
| 実行基盤 | ECS Fargate(observability-security-stack の ADR-0007) | Lambda |
| データベース | RDS for PostgreSQL(observability-security-stack の ADR-0008) | Aurora DSQL |
| 費用の目標 | 本番を想定し、固定費を受け入れる | 使わないときは 0 に近づける |

- 対象は、Lambda で動く Go の API と、S3 に置く静的のフロントエンドである。
- リージョンは東京(`ap-northeast-1`)とする。
- 検証は個人のアカウントで行い、終わったら `terraform destroy` で消す。

## 判断の基準

メインの構成と同じ 6 つを使う(observability-security-stack の docs/design.md の「判断の基準」)。
この構成では、基準 4(検証の費用を抑え、`destroy` で消せる)を特に重く見る。

### 譲れない条件

メインの構成の 4 つのうち、次の 2 つはこの構成でも守る。

| 条件 | なぜ |
| --- | --- |
| 本番のデータ(DB の中身、個人情報)を、ログや別の保存先に残さない | ログは見る人が多く、保存期間も長い。一度出ると取り消せない |
| テレメトリをリージョンの外に出さない | 外部の SaaS に送ると、量に比例してデータ転送料がかかる(基準 2) |

国内限定と、実行環境を VPC の外に出さない条件は、この構成では条件にしない。

## 結論(仮説)

| 役割 | 採用 | 主な理由 |
| --- | --- | --- |
| フロントエンドの配信 | Amazon S3 + Amazon CloudFront(OAC) | 計算資源を持たない。固定費がほぼない。[ADR-0002](adr/0002-serve-frontend-from-s3-and-cloudfront.md) |
| API | AWS Lambda(Function URL)+ CloudFront の OAC | VPC が要らない。使った分だけ。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| データベース | Amazon Aurora DSQL(パブリックエンドポイント) | 時間課金がない。IAM のトークンだけで認証し、Secrets Manager が要らない。[ADR-0001](adr/0001-use-lambda-and-dsql.md) |
| 計測(アプリ側) | OpenTelemetry SDK | 送り先に依存しない標準(基準 1) |
| 収集と振り分け | ADOT の Lambda レイヤー | Lambda にはサイドカーを置けない。[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) |
| トレース | AWS X-Ray | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| アプリのメトリクス | Amazon Managed Service for Prometheus(AMP) | PromQL で集計できる。最初の 40M サンプルと 10 GB の保存が無料 |
| AWS のサービスのメトリクスとログ | CloudWatch | 最初からここに出る(基準 3) |
| 可視化 | Amazon Managed Grafana(AMG) | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| アラート | CloudWatch アラーム、SNS、Amazon Q Developer、Slack | メインの構成と同じ仕組みを使い回す |
| 脅威検知 | Amazon GuardDuty(Lambda Protection) | Lambda のネットワーク活動を分析する |
| 費用の上限 | AWS WAF のマネージドルール(CommonRuleSet・IP reputation・Bot Control)とレートベースルール、Lambda の予約同時実行、CloudWatch アラーム、AWS Budgets、CloudFront の定額プラン(Pro)、ログの最小化(WAF は BLOCK のみ、Lambda はリクエストごとの info ログなし、保持 7 日) | 悪用・大量アクセス時の費用を抑える。完全な上限ではないことを明記する。[ADR-0007](adr/0007-add-abuse-protection-and-cost-cap.md)、[ADR-0008](adr/0008-add-bot-control-ip-reputation-and-log-minimization.md) |

## 構成

![S3 と CloudFront のフロントエンド、Lambda の API、Aurora DSQL を OpenTelemetry で計測し、X-Ray、AMP、Managed Grafana と GuardDuty で監視する構成](images/observability-security-stack-serverless.png)

図の元は [observability-security-stack-serverless.drawio](images/observability-security-stack-serverless.drawio) である。

VPC を置かない。Lambda は VPC の外で動き、DSQL のパブリックエンドポイントへ TLS と IAM のトークンで接続する。
インターネットから届くのは CloudFront だけで、S3 と Lambda の Function URL は OAC で非公開にする。
VPC エンドポイントも NAT Gateway もセキュリティグループも要らない。

### 集める、保存する、見る

| データ | 集める経路 | 保存先 | 見る場所 |
| --- | --- | --- | --- |
| トレース | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| アプリのメトリクス | アプリの OpenTelemetry SDK から ADOT の Lambda レイヤーへ | AMP | Grafana |
| DB のスパン | アプリの OpenTelemetry SDK(`pgx` の計装)から ADOT の Lambda レイヤーへ | AWS X-Ray | Grafana |
| ログ | アプリが標準出力に書き、Lambda が送る | CloudWatch Logs | Grafana |
| AWS のサービスのメトリクス(Lambda、CloudFront、API Gateway、DSQL) | AWS が自動で出す | CloudWatch | Grafana |

- トレースとメトリクスは、同じレイヤーが保存先ごとに振り分ける。送り先は Collector の設定で替えられる。
- ログは OpenTelemetry を通さない。ログに書いたトレース ID でトレースと結び付ける。
- DSQL のメトリクスは DPU 中心(ComputeDPU、ReadDPU、WriteDPU)である。
- アラートは Grafana ではなく、CloudWatch アラームで出す。

## 領域ごとの選定

### 実行基盤(Lambda)

メインの構成では ECS Fargate を選んだ(observability-security-stack の ADR-0007)。その理由(サイドカーの Collector、GuardDuty のランタイム監視、接続の使い回し、プライベートサブネット)は、この構成では要件にしない。
Lambda を選ぶ理由は、VPC が要らないことと、使わないときの費用がほぼ 0 になることである。

| 観点 | Lambda(採用) | ECS Fargate |
| --- | --- | --- |
| VPC | 要らない。VPC の外で動かせる | 要る。プライベートサブネットに置く |
| 費用 | リクエストと実行時間に比例。無料枠は月 100 万リクエストと 40 万 GB 秒 | タスクの時間に比例。最低でも月 $11.25 |
| 常駐のサイドカー | 置けない。ADOT の Lambda レイヤーを使う | 置ける |
| DB の接続 | 実行環境ごとにモジュールスコープのプール。1〜3 本 | タスクごとにプールを持てる |
| 脅威検知 | GuardDuty の Lambda Protection(ネットワーク活動) | GuardDuty のランタイム監視 |

- メインの構成の ADR-0007 に書いた「理由にならないもの」(コールドスタート、15 分の制限、実行環境の再利用)は、ここでも理由にしない。Lambda を選ぶのは、VPC が要らず費用が使った分だけだからである。
- 接続プールは実行環境ごとに 1〜3 本にする。同時実行が増えると接続も増えるので、DSQL の接続数の上限と合わせて同時実行数の上限を決める。

### フロントエンドと入口(S3、CloudFront、Function URL)

国内限定の条件がないので、CloudFront を使える。フロントエンドは S3 に置き、CloudFront から OAC で配信する(ADR-0002)。
1 つのディストリビューションで、`/` は S3、`/api/*` は Lambda の Function URL に振り分ける。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| S3 + CloudFront(OAC) | 採用 | 計算資源が要らない。固定費がほぼない |
| ECS + ALB(メイン) | 外す | 計算資源の管理と常時の費用がかかる |
| CloudFront を使わず Function URL を直接公開 | 外す | CORS が要る。WAF も入口ごとに付けることになる |

OAC の付け方、POST と PUT の `x-amz-content-sha256` の制約、WAF と証明書(ACM は us-east-1)の置き場所、CORS が要らない理由は、[ADR-0002](adr/0002-serve-frontend-from-s3-and-cloudfront.md) の「決定」にある。

### 費用の上限(悪用・大量アクセスへの備え)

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

#### CloudFront の料金の比較

| 案 | 月額 | 含まれる使用量 | 上限の観点 | 判定 |
| --- | --- | --- | --- | --- |
| 従量課金 | 日本向け $0.114/GB、$0.012/1 万 HTTPS リクエスト + WAF の料金 | なし | リクエスト数と転送量に比例して増える。上限がない | 外す |
| Free 定額 | $0 | 100 万リクエスト、100 GB、WAF 5 ルール | 超過課金なし。通常の想定(月 100 万)で枠いっぱい | 検証の初期だけ可 |
| Pro 定額 | $15 | 1,000 万リクエスト、50 TB、WAF 25 ルール | 超過課金なし | 採用。通常の 10 倍、単一 IP の最悪(1.728M)も枠内 |
| Business 定額 | $200 | 1.25 億リクエスト、50 TB、WAF 50 ルール | 超過課金なし | 外す。検証の規模に合わない |

Pro を採る。Free は通常の想定(月 100 万リクエスト)で枠いっぱいになり、単一 IP の最悪(1.728M リクエスト)を超える。Pro ならその範囲が枠に収まり、費用は月 $15 の定額で済む。
WAF の料金は、2027-01-31 までは $5/WebACL + $1/ルール + $0.60/100 万リクエスト、2027-02-01 以降は $0.01/時間/リソース(約 $7.30/月) + $0.60/100 万リクエストである。Pro の定額は、この WAF の Web ACL・ルール・リクエスト料金を含む。

#### 悪用時の費用の見積もり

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

### データベース(Aurora DSQL)

メインの構成では RDS for PostgreSQL を VPC のプライベートサブネットに置いた(observability-security-stack の ADR-0008)。
この構成では、VPC を置かないので RDS(`publicly_accessible = false`)には届かない。DSQL はパブリックエンドポイントを持つので、VPC の外の Lambda から接続できる。

| 観点 | Aurora DSQL(採用) | RDS for PostgreSQL |
| --- | --- | --- |
| VPC | 要らない。パブリックエンドポイント | 要る。プライベートサブネット |
| 費用 | DPU $0.00001、ストレージ $0.40/GB・月。無料枠は月 10 万 DPU と 1 GB | db.t4g.micro で月 $18.25、ストレージ 20 GB で $2.76 |
| 認証 | IAM のトークンのみ。トークンは既定 15 分、接続は最長 1 時間 | パスワード。Secrets Manager とローテーションの Lambda が要る |
| アクセスの制御 | セキュリティグループを持たない。IAM とスキーマの GRANT | セキュリティグループとサブネットグループ |
| 可用性 | 3 つの AZ に分散する構成が標準 | Multi-AZ を選ぶ |

- 接続プールの持ち方(モジュールスコープ、最大接続数 1〜3、最大寿命 55 分、公式の Go 向けコネクタ)と、DB の中身を調べるときの手順は、[ADR-0001](adr/0001-use-lambda-and-dsql.md) の「結果」にある。
- 実行ロールに `dsql:DbConnect` の権限を付ける。接続は TLS が必須(`sslmode=require` 以上)。
- 20 GB のストレージで、DPU が無料枠に収まるなら月 $7.60(19 GB × $0.40)である。

### 計測と収集(OpenTelemetry、ADOT の Lambda レイヤー)

アプリは OpenTelemetry SDK で計測し、ADOT の Lambda レイヤーに OTLP で送る(ADR-0003)。
レイヤーが呼び出しごとに動いて X-Ray、AMP、CloudWatch Logs へ振り分けること、Collector の設定の渡し方は、[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) の「決定」にある。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| ADOT の Lambda レイヤー | 採用 | AWS が配布する。X-Ray、AMP、CloudWatch への送信を含む |
| X-Ray SDK や CloudWatch エージェント | 外す | アプリが送り先に依存する(基準 1) |
| Collector を別の Lambda で動かす | 外す | 呼び出しごとのレイヤーで足りる。部品が増える |

### 保存先と画面

メインの構成と同じく、X-Ray、AMP、CloudWatch、AMG を使う(observability-security-stack の ADR-0003)。
Lambda からはパブリックエンドポイント経由で送るので、VPC エンドポイントは要らない。

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| AWS X-Ray | 採用 | マネージド。OpenTelemetry のトレースをそのまま受け取れる |
| Amazon Managed Service for Prometheus | 採用 | PromQL で集計できる |
| Amazon Managed Grafana | 採用 | X-Ray、AMP、CloudWatch を 1 つの画面で見られる |
| CloudWatch ダッシュボードだけにする | 予備 | 構成は最も簡単になる。メインの構成と見え方が変わる |

### ログ

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| CloudWatch Logs | 採用 | Lambda の標準の出力先である。取り込み $0.76/GB、保存 $0.033/GB・月 |
| その他(Loki、OpenSearch など) | 外す | 保存先と運用を自分で持つ |

### 脅威検知

| 候補 | 判定 | 理由 |
| --- | --- | --- |
| GuardDuty の Lambda Protection | 採用 | Lambda のネットワーク活動のログ(VPC の外の Lambda も含む)を分析する |
| GuardDuty のランタイム監視 | 対象外 | Lambda は対象外である |
| AWS Security Hub | 次の段階 | 検知結果を集めて評価する役割である |

- Lambda Protection の料金と無料試用は、[ADR-0003](adr/0003-send-lambda-telemetry-with-adot-layer.md) の「結果」にある。
- 検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。

## メインの構成との比較

| 観点 | ecs | serverless |
| --- | --- | --- |
| VPC | プライベートサブネットと VPC エンドポイント(9 種、月 $184.0) | なし |
| 実行基盤 | ECS Fargate(タスク 2 サービス、最低月 $11.25/タスク) | Lambda(無料枠内なら $0) |
| 入口 | ALB(月 $17.74) | CloudFront + Function URL(Pro 定額 $15) |
| フロントエンド | ECS の Web サービス | S3 + CloudFront |
| DB | RDS for PostgreSQL(月 $21.0〜) | Aurora DSQL(20 GB で月 $7.60〜) |
| DB の認証 | Secrets Manager のパスワードとローテーション | IAM のトークン |
| サイドカー | ADOT Collector と GuardDuty のエージェント | なし(レイヤーと Lambda Protection) |
| 常時かかる費用 | 月 $240 を超える(エンドポイント $184.0、RDS $21.0、Fargate $44.98〜、ALB $17.74、AMG $9 など) | 月 $35〜40 程度(下の表) |
| 悪用時の費用の上限 | 固定費として把握できる | CloudFront と WAF は Pro の定額、Lambda は予約同時実行 5 で最悪約 $188/月(ログ込み。2027-01-31 までは Bot Control のリクエスト料で約 $317/月)。完全な上限ではない |
| 国内限定 | 満たす | 満たさない |

### 費用の目安(東京、2027-01-01 確認の Price List と料金ページ)

検証の規模(月 100 万リクエスト、512 MB、100 ms、DB 20 GB、ログ 0.25 GB/月)を想定する。

| 項目 | 単価 | 月額の目安 |
| --- | --- | --- |
| Lambda | $0.0000002/リクエスト、$0.0000166667/GB 秒 | 無料枠(月 100 万リクエスト、40 万 GB 秒)内で $0 |
| Function URL | 無料 | $0 |
| Aurora DSQL | DPU $0.00001、ストレージ $0.40/GB・月 | 20 GB で $7.60(DPU は無料枠の 10 万以内) |
| CloudFront | Pro 定額 $15/月(月 1,000 万リクエスト、50 TB。WAF の Web ACL・ルール・リクエスト料金と WAF ログの取り込みを含む)。Free は $0(月 100 万リクエスト、100 GB)。従量なら日本向け $0.114/GB、$0.012/1 万 HTTPS リクエスト | $15(Pro) |
| S3 | $0.025/GB・月 | 1 GB で $0.03 |
| WAF | Pro の定額に含まれる。従量なら $5/WebACL + $1/ルール + $0.60/100 万リクエスト(2027-02-01 以降は $0.01/時間/リソースで約 $7.30/月 + $0.60/100 万リクエスト) | $0 |
| Bot Control(common-level) | 2027-01-31 までは $10/WebACL/月 + $1/100 万リクエスト(最初の 1,000 万は無料)。2027-02-01 以降は基本リクエスト料金に含まれる | 2027-01-31 までは $10(Pro に含まれない場合)。2027-02-01 以降は $0 |
| X-Ray | $5/100 万トレースの保存(10 万トレースまで無料) | $0 |
| AMP | 最初の 40M サンプルと 10 GB の保存が無料 | $0 |
| AMG | Editor $9/月、Viewer $5/月 | $9 |
| CloudWatch Logs | 取り込み $0.76/GB、保存 $0.033/GB・月。保持期間 7 日。WAF ログは BLOCK だけ | 約 $0.20(0.25 GB/月) |
| CloudWatch アラーム | $0.10/アラーム・月 | $0.70(7 本) |
| AWS Budgets | 通知のみは無料 | $0 |
| GuardDuty | CloudTrail のイベント $4.72/100 万、Lambda Protection $1.18/GB | 数ドル |
| 合計 | | 2027-01-31 までは月 $45 程度、2027-02-01 以降は月 $35 程度 |

固定費の大半は CloudFront の Pro 定額、AMG、DSQL のストレージである。Free プランのままなら、2027-02-01 以降は月 $20〜25 程度になる。
VPC エンドポイント($184.0)と常時起動のタスク($44.98〜)が消えるのが大きい。

## 検証項目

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

## 構築の順番

| 段階 | 内容 | 主に確かめる検証項目 |
| --- | --- | --- |
| 1 | DSQL のクラスタを作り、Lambda を VPC の外に置いて公式の Go コネクタで接続する | R3、R7 |
| 2 | S3 にフロントエンドを置き、CloudFront の OAC で配信する。`/api/*` を Function URL に向ける | R1、R2 |
| 3 | WAF のマネージドルール(IP reputation・Bot Control)とレートベースルール、WAF ログのフィルタ、Lambda の予約同時実行とログ最小化、CloudWatch アラーム、AWS Budgets を設定する。CloudFront の定額プラン(Pro)をコンソールで選ぶ | R9、R10、R11、R12、R13 |
| 4 | OpenTelemetry で計測し、ADOT の Lambda レイヤーから X-Ray へ送る | R4 |
| 5 | AMP と AMG を作り、メトリクスと画面を足す | R4、R6 |
| 6 | GuardDuty の Lambda Protection を有効にし、検知結果を Slack に通知する | R5 |
| 7 | 何も呼ばない月の費用を測る | R6 |

## 未確認の点

- 料金はリージョンと時期で変わる。検証の前に料金ページで確かめ、結果の欄に日付と一緒に書く。
- CloudFront の OAC を Lambda の Function URL に使ったとき、POST と PUT がフロントエンドから通るかは R2 で確かめる。
- Lambda の実行環境ごとのプールが DSQL の接続数の上限に収まるか、同時実行数をいくつにするかは R3 で確かめる。
- ADOT の Lambda レイヤーから AMP へ SigV4 の署名付きで送れるかは R4 で確かめる。
- WAF のレートベースルールの値(1 IP あたり 5 分で 200 回)と予約同時実行数(5)は仮の値である。検証 R9・R10 の結果と通常時の利用量で調整する。レートベースルールは厳密な上限ではなく、検知までに数分かかることがある。
- WAF のログは BLOCK だけにフィルタし、保持期間を 7 日にした(ADR-0008)。それでもブロックされたリクエストの量に比例して保存料は増える(1,000 万件あたり約 $0.15)。Lambda のログも保持期間を 7 日にし、リクエストごとの info ログをやめた。Lambda のプラットフォームのログ(START / END / REPORT)が 1 呼び出しあたり何 KB になるかは、検証 R13 で実測して見積もりを見直す。
- Bot Control(common-level)はブラウザ以外の User-Agent(HTTP ライブラリや `curl`)や自動化ブラウザをブロックする。検証の API 呼び出しが 403 になる可能性があるので、R12 で確かめる。
- CloudFront の定額プラン Pro に Bot Control(common-level)の購読料が含まれるかは、公式ドキュメント上明確でない(機能表では Business と Premium にだけ印がある)。2027-01-31 までは別途として見積もっている。
- CloudFront の定額プランは Terraform では設定できない。`apply` のあとにコンソールで Pro を選ぶ。プランを変えると WAF の Web ACL を外せなくなるので、WAF を残す前提で選ぶ。
- CloudFront の定額プランの使用量の枠は厳密な上限ではない。大きく超え続けると配信が調整されることがあるが、超過課金はない。
- AWS Budgets は通知の仕組みで、課金を止める上限ではない。予算のアクション(SCP や IAM ポリシーで止めるなど)は必要になったら足す。
- WAF の料金は 2027-02-01 に変わる。定額プランを使わない場合は、構築前に料金ページで確かめる。

## 実装の結果(2027-01-01 追記)

この設計を、`terraform/`(ルートモジュール)と `examples/`(Go の API、React の SPA)に実装した。
設計書の決定を変えた箇所はない(悪用・大量アクセスへの対策は ADR-0007 と ADR-0008 で追加した)。実装で決めたことを次に記録する。

| 決めたこと | 内容 | 記録 |
| --- | --- | --- |
| Lambda のパッケージ | zip にして S3 のバケットに置く。Collector の設定も Terraform が同じバケットに書き、`OPENTELEMETRY_COLLECTOR_CONFIG_URI` で読む | [ADR-0004](adr/0004-deploy-lambda-from-s3-zip.md) |
| 認証 | 検証用に `X-User-Email` ヘッダと `AUTH_DEFAULT_EMAIL` を使う。認可のルールはメインの構成と同じ | [ADR-0005](adr/0005-verify-with-header-auth.md) |
| SPA の配信 | ハッシュルーティング(`#orders` / `#users`)のまま配信し、CloudFront のパスごとのフォールバックを置かない | [ADR-0006](adr/0006-serve-spa-with-hash-routing.md) |
| 悪用・大量アクセスへの対策と費用の上限 | WAF のレートベースルール(IP 単位 5 分 200 回)、Lambda の予約同時実行 5、CloudFront と WAF のアラーム、AWS Budgets(月 $50)、CloudFront の定額プラン(Pro) | [ADR-0007](adr/0007-add-abuse-protection-and-cost-cap.md) |
| ボット対策とログの最小化 | WAF に Amazon IP reputation list と Bot Control(common-level)を追加、WAF ログは BLOCK だけにフィルタ、Lambda のリクエストごとの info ログをやめて Debug、ログの保持期間を 7 日に短縮 | [ADR-0008](adr/0008-add-bot-control-ip-reputation-and-log-minimization.md) |

### Terraform で作るもの

- S3 バケット 2 つ(フロントエンド、Lambda のパッケージと Collector の設定)。どちらもパブリックアクセスをブロックし、SSE-S3 で暗号化する
- CloudFront のディストリビューション 1 つ(OAC 2 つ: S3 用と Lambda 用。`/` は S3、`/api/*` は Function URL。セキュリティヘッダーのレスポンスヘッダーポリシー。PriceClass_200)
- Lambda の Function URL(`AWS_IAM`)と、CloudFront からの呼び出しを許可する `aws_lambda_permission` 2 つ
- Lambda 関数(`provided.al2023`、arm64、`bootstrap`、ADOT の Lambda レイヤー `aws-otel-collector-arm64-ver-1-166-0:1`、アクティブトレース)
- Aurora DSQL のクラスタ(削除保護は無効。検証後に `destroy` で消せるようにする)
- ACM の証明書(us-east-1)、DNS 検証、Route 53 のエイリアス A と AAAA レコード
- AWS WAF の Web ACL(scope は `CLOUDFRONT`、us-east-1、マネージドルール `AWSManagedRulesCommonRuleSet`・`AWSManagedRulesAmazonIpReputationList`・`AWSManagedRulesBotControlRuleSet`(common-level)とレートベースルール)と CloudWatch Logs へのログ出力(BLOCK だけを `logging_filter` で残す)
- Lambda の予約同時実行数(既定 5)
- AMP と AMG のワークスペース、AMG のロール
- CloudWatch Logs のロググループ(Lambda と WAF。保持期間は 7 日)
- SNS トピック 2 つ、Amazon Q Developer in chat applications の Slack チャンネル設定(ap-southeast-1)
- CloudWatch アラーム 7 つ(Lambda の Errors、Throttles、Aurora DSQL の TotalDPU、CloudFront の Requests・4xxErrorRate・5xxErrorRate、WAF の BlockedRequests)
- AWS Budgets(月 $50。実績 80%・100%、予測 100% で SNS に通知)
- GuardDuty の検知器と Lambda Protection(`LAMBDA_NETWORK_LOGS`)、EventBridge のルール

CloudFront の定額プラン(Pro)は、provider v6.75.0 の `aws_cloudfront_distribution` に引数がないため Terraform では設定しない。`apply` のあとにコンソールで選ぶ。

### 実装で分かったこと・設計書に追記する点

- Aurora DSQL は 1 つのトランザクションに DDL を 1 つだけ実行でき、DDL と DML を同じトランザクションに混ぜられない。
  また、トリガーと外部キーを使えない。マイグレーションは 1 ファイル 1 文にし、SQL の実行と `schema_migrations` への記録を別のトランザクションにした。
  `users.updated_at` はアプリが UPDATE の文で更新し、ユーザを消すときはアプリが `user_groups` も消す。
  ([Aurora DSQL の CloudWatch メトリクス](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/cloudwatch-monitoring.html)に、
  `AWS/AuroraDSQL` 名前空間の `TotalDPU` と `ClusterId` ディメンションがある。アラームはこれを使う)
- Aurora DSQL のクラスタのエンドポイントは、Terraform の `aws_dsql_cluster` が属性として出さないため、
  `identifier` から `<クラスタ ID>.dsql.<リージョン>.on.aws` を組み立てる。
- 招待メールはこの構成では送らない(`NoopInviteMailer`)。SES のドメイン検証を置いていないため、
  新規登録の応答の `invite_sent` は `false` になり、再送(`POST /api/users/{email}/invite`)は 502 を返す。
- 注文の保存先をメモリから Aurora DSQL に変えた(`orders` テーブル)。id は `gen_random_uuid()` で作る。
- Go の DB の計測には `github.com/exaring/otelpgx` を使い、SQL と結果はスパンの属性にもログにも載せない。
- `aws_dsql_cluster` の削除保護は既定で無効である。検証後に `terraform destroy` で消せるよう、明示的に `false` にしている。
- CloudFront のメトリクス(`AWS/CloudFront`)と、CloudFront に付ける WAF のメトリクス(`AWS/WAFV2`)は us-east-1 に出る。
  CloudWatch アラームは `provider = aws.us_east_1` で作り、CloudFront のディメンションには `DistributionId` と `Region = "Global"` を付ける。
  WAF の `BlockedRequests` は `WebACL`(Web ACL の `visibility_config` の `metric_name`)と `Rule = "ALL"` で引く。
- AWS Budgets の通知をアラームと同じ SNS トピックに送るため、トピックポリシーに `budgets.amazonaws.com` の発行を許す文を足した
  (条件は公式ドキュメントの例と同じ `aws:SourceAccount` と `arn:aws:budgets::<アカウント>:*`)。
- Lambda の予約同時実行は `reserved_concurrent_executions` で設定する。DSQL の最大接続数(`dsql_max_conns` = 2)と合わせて、
  同時接続は最大 5 × 2 = 10 本になる。
- Bot Control(common-level)は `managed_rule_group_statement` の `managed_rule_group_configs` に
  `aws_managed_rules_bot_control_rule_set { inspection_level = "COMMON" }` を書く(provider v6.75.0 のスキーマで確認)。
- WAF のログのフィルタは `aws_wafv2_web_acl_logging_configuration` の `logging_filter` で、`default_behavior = "DROP"`、
  `action_condition { action = "BLOCK" }` を `MEETS_ALL` で `KEEP` する。
- Go の API の認可の結果(`logAuthz`)と注文の保存(`order.Create`)のログは `slog.DebugContext` に下げた。
  既定のログレベル(Info)では出力しない。エラー(500 になる失敗、テレメトリを送り切れないとき、初期化の失敗)は残し、
  ログとトレースの紐付け(`trace_id`)も残す。

### 検証したこと(2027-01-01)

| 確かめたこと | コマンド | 結果 |
| --- | --- | --- |
| Terraform の書式 | `terraform fmt -check -recursive` | 成功 |
| Terraform の構文と参照 | `terraform init -backend=false && terraform validate` | 成功 |
| Go のビルドとテスト | Docker の `golang:1.27-bookworm` で `go build ./... && go vet ./... && go test ./...` | 成功 |
| Web のテストとビルド | `npm ci && npm test -- --run && npm run build` | 成功 |
| Go と Web の依存の向き | `scripts/check-go-layering.sh`、`scripts/check-web-layering.sh` | 成功 |
| ADR の書式 | `scripts/check-adr-format.sh docs/adr/*.md` | 成功 |
| 構成図の検証 | `post_process_drawio.py`、`validate_drawio.py`、`fix_step_badges.py` | VALIDATION PASSED |
| AWS への `apply` と検証項目 R1〜R11 | — | 未実施(AWS のリソースは作っていない) |

## 参考

- observability-security-stack(メインの構成のリポジトリ。docs/design.md がある)
- [Amazon Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)
- [Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)
- [Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)
- [Aurora DSQL の接続プールの戦略(AWS のブログ)](https://aws.amazon.com/blogs/database/connection-pooling-strategies-in-amazon-aurora-dsql/)
- [Aurora DSQL の Go 向けコネクタ](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)
- [Aurora DSQL の Go 向けの手順](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_program-with-go.html)
- [AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
- [CloudFront の料金](https://aws.amazon.com/cloudfront/pricing/)
- [Lambda の Function URL のオリジンに OAC を付ける](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-lambda.html)
- [API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)
- [AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- [ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
- [ADOT Lambda の Go 向けの手順](https://aws-otel.github.io/docs/getting-started/lambda/lambda-go/)
- [aws-otel-lambda の README](https://github.com/aws-observability/aws-otel-lambda/blob/main/README.md)
- [GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
- [Amazon Managed Service for Prometheus](https://aws.amazon.com/prometheus/)
- [Amazon Managed Grafana](https://aws.amazon.com/grafana/)
- [AWS WAF のレートベースルール](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html)
- [AWS WAF のレートベースルールの注意点](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-caveats.html)
- [AWS WAF のレートベースルールの設定](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)
- [AWS WAF Bot Control のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)
- [AWS WAF Bot Control の追加方法](https://docs.aws.amazon.com/waf/latest/developerguide/waf-bot-control-rg-using.html)
- [AWS WAF IP reputation のルールグループ](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-ip-rep.html)
- [AWS WAF のログのフィルタ](https://docs.aws.amazon.com/waf/latest/developerguide/logging-filtering.html)
- [AWS WAF のメトリクスとディメンション](https://docs.aws.amazon.com/waf/latest/developerguide/waf-metrics.html)
- [CloudFront の定額プラン](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/flat-rate-pricing-plan.html)
- [CloudFront の CloudWatch メトリクス](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/programming-cloudwatch-metrics.html)
- [CloudFront の CloudWatch による監視](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/monitoring-using-cloudwatch.html)
- [AWS Shield と Shield Advanced](https://docs.aws.amazon.com/waf/latest/developerguide/ddos-overview.html)
- [Lambda の同時実行](https://docs.aws.amazon.com/lambda/latest/dg/lambda-concurrency.html)
- [AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)
- [AWS Budgets の SNS トピックのポリシー](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-sns-policy.html)
- [AWS Price List](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/index.json)
