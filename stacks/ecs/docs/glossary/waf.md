# AWS WAF

## 一言で

Web アプリに届く HTTP のリクエストを、ルールで許可・拒否・数える WAF(Web Application Firewall)である。

## 何を解決するか

SQL インジェクションやクロスサイトスクリプティング、既知の攻撃、ボット、特定の国からのアクセス、大量のリクエストを、アプリに届く前に止める。
セキュリティグループがポートと送信元で絞るのに対し、WAF は HTTP の中身(URL、ヘッダ、本文、送信元の IP、国)で絞る。

## 用語

| 用語 | 意味 |
| --- | --- |
| Web ACL | ルールのまとまり。付ける先(ALB、CloudFront など)の単位で作る |
| ルール(rule) | 条件とアクションの組。優先度の順に評価する |
| マネージドルールグループ | AWS や Marketplace が提供するルールの集まり。AWS Managed Rules など |
| カスタムルール | 自分で書くルール。IP セット、レートベース、地理一致、文字列・正規表現一致など |
| アクション | Allow、Block、Count、CAPTCHA、Challenge |
| WCU | ルールの処理量の単位。ルールの料金と上限に効く |
| ログ | リクエストの記録。CloudWatch Logs、S3、Firehose に出せる |
| サンプルリクエスト | ルールに一致したリクエストの見本。ルールの調整に使う |

## 付けられる先

CloudFront、ALB、API Gateway(REST API)、AppSync、Cognito、App Runner、Verified Access などに付けられる。

- CloudFront に付けると、エッジで止められる。証明書は us-east-1 の ACM になる。
- ALB に付けると、リージョンの中で止める。
- 1 つの Web ACL を複数のリソースに付けられる。CloudFront 用の Web ACL は us-east-1 に作る。

## このリポジトリでの位置づけ

- メインの構成(`observability-security-stack`): ALB に WAF を付ける。ALB 単位で 1 つの Web ACL になる。ホストごとにルールを分けるなら、ルールの条件にホストヘッダーを入れるか、ALB を分ける。CloudFront は使わないので、WAF も ALB に付く。
- サーバーレスの構成(`observability-security-stack-serverless`): CloudFront に WAF を付ける。

## 費用(東京、2026-12-03 公開の Price List)

| 項目 | 単価 |
| --- | --- |
| Web ACL | $5/月 |
| ルール | $1/月 |
| リクエスト | $0.60/100 万リクエスト(48 KB まで)。64 KB まで $0.90/100 万 |
| Bot Control | $10/月(管理ルールグループ 1 つ) |
| Challenge | $0.40/100 万 |
| CAPTCHA | $0.40/1000 回 |

CloudFront の Free プランには、基本の WAF(5 ルール)が含まれる(CloudFront の料金ページ)。

DDoS への守り(Shield)は WAF とは別のサービスである。[shield.md](shield.md) に書いた。

## 確かめた結果

まだ確かめていない。

- 単価は AWS Price List(2026-12-03 公開、東京)で確かめた。
- 実際にルールを設定し、正当なリクエストが通ることと、攻撃が止まることはまだ確かめていない。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| 正当なリクエストが 403 になる | マネージドルールが正当なリクエストに当たっている | 最初は Count で様子を見てから Block にする。サンプルリクエストで中身を見る |
| 費用が読めない | WCU の大きいルールや Bot Control で単価が上がる | ルールを絞る。WCU を確認する |
| CloudFront に付けた WAF が ALB に効かない | Web ACL は付けた先の単位である | 付ける先ごとに Web ACL を作る(CloudFront 用は us-east-1) |
| セキュリティグループとの違い | セキュリティグループはポートと送信元、WAF は HTTP の中身 | 両方を使う。セキュリティグループで届く相手を絞り、WAF で中身を絞る |

## 参考

- [AWS WAF とは](https://docs.aws.amazon.com/waf/latest/developerguide/what-is-aws-waf.html)
- [Web ACL](https://docs.aws.amazon.com/waf/latest/developerguide/web-acl.html)
- [ルールの条件(rule statement)](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type.html)
- [WAF のログ](https://docs.aws.amazon.com/waf/latest/developerguide/logging.html)
- [CloudFront での AWS WAF](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/distribution-web-awaf.html)
- [AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
