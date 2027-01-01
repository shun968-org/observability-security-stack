# AWS Shield

## 一言で

AWS のリソースに対する DDoS 攻撃を吸収するサービスである。
Shield Standard と Shield Advanced の 2 つがある。

## 何を解決するか

L3/L4(ネットワーク層・トランスポート層)の DDoS 攻撃(SYN フラッド、UDP リフレクションなど)を、リソースに届く前に吸収する。
WAF(L7、HTTP の中身)とは別のサービスで、補い合う関係にある。

## 用語

| 用語 | 意味 |
| --- | --- |
| Shield Standard | 全アカウントで自動的に有効な、無償の DDoS 対策。よくある L3/L4 の攻撃を吸収する |
| Shield Advanced | 有償の契約。より大きく高度な攻撃、L7 の自動緩和、専門チーム、費用の保障が付く |
| Shield Response Team(SRT) | Shield Advanced で 24 時間 365 日相談できる AWS の専門チーム |
| DDoS cost protection | 攻撃によるスケールの費用を補償する仕組み(Shield Advanced) |
| L3/L4 | ネットワーク層・トランスポート層。IP や TCP/UDP のレベル |
| L7 | アプリケーション層。HTTP の中身。WAF が見る層 |

## Shield Standard と Shield Advanced の区別

| 観点 | Shield Standard | Shield Advanced |
| --- | --- | --- |
| 費用 | 追加料金なし。設定も要らない | 月 $3,000 から。1 年の契約が要る。ほかにデータ転送料がかかる |
| 守る層 | よくある L3/L4 の DDoS(SYN フラッド、UDP リフレクションなど) | L3/L4 に加え、より大きく高度な攻撃。L7 の自動緩和(AWS Managed Rule group)を含む |
| 守れるリソース | AWS のリソース全般 | EC2、ELB、CloudFront、Global Accelerator、Route 53 |
| 攻撃の見える化 | ない | リアルタイムの攻撃の可視化、24 時間 365 日の Shield Response Team(SRT) |
| 費用の保障 | ない | DDoS cost protection(攻撃によるスケールの費用を補償する) |
| WAF との関係 | 別のサービス | L7 の緩和は WAF のマネージドルールグループで行う。保護したリソースの WAF の利用は一定量まで購読に含まれる |

- Shield Standard は、WAF を付けるかどうかに関係なく、すべてのアカウントで常に有効である。WAF を紐付けたときに有効になるものではない。
- Shield Advanced は、契約したうえで守るリソースを指定して有効にする。
- CloudFront の定額プラン(Free、Pro、Business、Premium)は、DDoS 対策と WAF のルール数をあらかじめ含む。従量課金と混同しない。

## WAF との関係

- WAF は L7(HTTP の中身)、Shield は L3/L4(ネットワーク層の攻撃)を見る。別のサービスで、料金も別に決まる。
- Shield Advanced の L7 の自動緩和は、WAF の AWS Managed Rule group で行う。保護したリソースの WAF の利用は一定量まで購読に含まれる(月 500 億リクエストまで。既定の 1,500 WCU の Web ACL、ルール、リクエストの料金)。Bot Control や Fraud Control、WCU を増やした場合、Marketplace のルールは別料金になる。
- WAF は [waf.md](waf.md) に書いた。

## このリポジトリでの位置づけ

- メインの構成(`observability-security-stack`): Shield Standard(無償)を使う。ALB の前で Standard が L3/L4 の攻撃を吸収し、HTTP の攻撃は ALB の WAF で止める。
- サーバーレスの構成(`observability-security-stack-serverless`): Shield Standard(無償)を使う。CloudFront の前で Standard が L3/L4 の攻撃を吸収し、HTTP の攻撃は CloudFront の WAF で止める。
- Shield Advanced は月 $3,000 からなので、個人での検証や小さい構成では外す。L7 の守りは WAF で足りる。

## 費用

| 項目 | 単価 |
| --- | --- |
| Shield Standard | $0。全アカウントで自動的に有効 |
| Shield Advanced | 月 $3,000 から(1 年の契約)。ほかにデータ転送料(DTO)に応じた料金 |

## 確かめた結果

まだ確かめていない。

- Standard と Advanced の違いと料金は、AWS Shield の料金ページで確かめた(2026-12-30)。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| Shield が WAF の機能だと思う | 別のサービスである | 層が違う。WAF は L7、Shield は L3/L4。両方を使う |
| WAF を付けたら Shield Standard が有効になると思う | Standard は全アカウントで常に有効。WAF とは無関係 | 何も設定しなくてよい。Advanced だけ契約とリソースの指定が要る |
| 個人の検証で Shield Advanced を有効にする | 月 $3,000 から | Standard と WAF で始める |

## 参考

- [AWS Shield](https://aws.amazon.com/shield/)
- [AWS Shield の料金(Standard と Advanced の違い)](https://aws.amazon.com/shield/pricing/)
- [AWS Shield とは](https://docs.aws.amazon.com/waf/latest/developerguide/shield-chapter.html)
