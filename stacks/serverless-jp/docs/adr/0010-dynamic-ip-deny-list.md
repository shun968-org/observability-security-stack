# ADR-0010: 動的 IP 拒否リストで継続的な上限超過を止める

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0008](0008-abuse-and-cost-guardrails.md)、[ADR-0009](0009-use-rest-api-and-regional-waf.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

API Gateway の REST API に関連付けたリージョナル AWS WAF のレートベースルール(送信元 IP、300 秒で 200 リクエスト)で、1 つの IP からの集中アクセスは止められる(ADR-0009)。
しかし、レートベースルールは評価ウィンドウ(300 秒)ごとに自動で解除される。同じ IP が何度も上限を超えてくる場合、ウィンドウごとに最初の数百リクエストを通してしまい、その分が API Gateway・Lambda・DSQL に届く。
WAF が使えるようになったので、繰り返しブロックされた IP を IP セットに入れて一定時間まとめて拒否する仕組みを追加する。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| WAF の IP セット + EventBridge + Lambda + DynamoDB で期限付き登録(採用) | 採用 | レートベースのウィンドウをまたいで同じ IP を止められる。拒否は期限付きで自動解除でき、Allow リストで上書きできる。月 $1 未満で済む |
| レートベースルールだけで受ける | 外す | ウィンドウごとに解除されるので、繰り返す IP を毎回数百リクエスト通す。IP を名指しで止める手段がない |
| 拒否を無期限にする | 外す | 誤検知や共有 IP(NAT、CGNAT)の巻き添えで、正当な利用者を永久に締め出し得る。解除の運用手順も要る |
| 拒否リストをアプリ(Lambda)で持つ | 外す | 拒否するリクエストでも Lambda が起動する。入口の WAF で止めるほうが費用と可用性の面で有利 |

## 決定

**WAF のログ(Block のみ)を CloudWatch Logs のサブスクリプションフィルタで Lambda に渡して送信元 IP ごとのブロック回数を数え、閾値を超えた IP を DynamoDB に期限付き(24 時間)で登録する。EventBridge の 5 分ごとのスケジュールルールで Lambda を起動し、有効な IP を WAF の Deny IP セット(`DenyIpSet`)にまとめて反映する。Allow IP セット(`AllowIpSet`)のルールを最も高い優先度に置き、Allow に一致する IP は拒否しない。**

- 構成:
  - WAF ログ(CloudWatch Logs、`aws-waf-logs-` で始まるロググループ、Block のみ、`Authorization` と Cookie は伏せる)→ CloudWatch Logs のサブスクリプションフィルタ → Lambda `record-blocked` → DynamoDB テーブル `waf-deny`(IP をキー、`count`、`lastBlockedAt`、`expiresAt`。TTL に `expiresAt` を指定)。
  - 閾値は、5 分で 3 回、または 1 時間で 10 回ブロックされたら、`expiresAt` を now + 24 時間にする。
  - EventBridge のスケジュールルール(5 分ごと)→ Lambda `sync-ipset` → DynamoDB の `expiresAt > now` の項目を全部読み、WAF の `GetIPSet` で得た LockToken を使って `UpdateIPSet` で Deny IP セットを全置換する。
- 拒否は無期限にしない。期限(24 時間)が切れれば自動で解除される。DynamoDB の TTL の削除は遅延するので、同期 Lambda は `expiresAt > now` の項目だけを使う。手動で解除するときは、項目の `expiresAt` を過去にする(または項目を消す)。
- Allow リストで上書きできる。WAF のルール優先度 0 の Allow IP セットが一致すると Allow(終了アクション)になり、後続の Deny・レートベース・マネージドルールを評価しない。Allow は最小限の IP(管理用など)に限り、追加と削除を記録する。
- IP セットは 1 セットあたり 10,000 CIDR まで(変更不可)。IPv4 と IPv6 は別のセットにする。`UpdateIPSet` は全置換で、WAF の更新系 API はアカウント・リージョンあたり 1 秒 1 回に制限される。1 IP ずつ更新せず、5 分ごとにまとめて 1 回だけ更新する。

判断の根拠:

1. **繰り返す超過をまとめて止められる。** レートベースルールが 5 分ごとに解除しても、同じ IP は 24 時間 Deny IP セットで止まる。API Gateway・Lambda・DSQL に届くリクエストを減らせる。
2. **誤検知の影響を限られる。** 期限付きにして自動で解除し、Allow リストで上書きできるので、正当な利用者を永久に締め出さない。
3. **費用が小さい。** Lambda 2 関数、DynamoDB、EventBridge のスケジュールルール、CloudWatch Logs のサブスクリプションフィルタで月 $1 未満である。WAF の IP セット自体は 2027-02-01 以降は追加料金なし(基本料に含まれる)。

受け入れた不利益:

- **WAF のリクエスト料は減らない。** Deny IP セットでブロックしても WAF はリクエストを評価するので、$0.60/100 万のリクエスト料はかかる。この仕組みが減らすのは、API Gateway・Lambda・DSQL に届くリクエストと、その費用である。
- **同期に最大 5 分の遅れがある。** ブロックされてから Deny IP セットに入るまで最大 5 分かかる。その間はレートベースルールが受け持つ。
- **DynamoDB の TTL は即時ではない。** 期限切れの項目が残ることがあるので、同期 Lambda が `expiresAt` で絞る。
- **IP セットの更新は全体を置き換える。** 同時に更新すると LockToken の不一致で失敗するので、更新は同期 Lambda の 1 経路に集約し、失敗したら次の 5 分で再試行する。
- **2027-01-31 まではルール料がかかる。** IP セットのルール 2 本(Allow と Deny)は、旧料金では $1/本・月 のルール料に含まれる。
- **閾値と期限は仮の値である。** 5 分で 3 回、1 時間で 10 回、拒否 24 時間、同期 5 分は、検証 R17 の結果と通常時の利用量で調整する。

## 結果

- WAF のルールは、優先度 0 が Allow IP セット、優先度 1 が Deny IP セット、優先度 2 がレートベース、優先度 3〜6 がマネージドルールと Bot Control になる(ADR-0009)。
- 期限付きの拒否と Allow リストによる上書きで、誤検知の影響を抑えつつ、繰り返す超過を止められる。
- 追加する部品は、DynamoDB テーブル 1 つ、Lambda 2 関数、EventBridge のスケジュールルール 1 つ、CloudWatch Logs のサブスクリプションフィルタ 1 つ、WAF の IP セット 2 つである。費用は月 $1 未満。
- 検証は R17(登録と解除、Allow の優先、`UpdateIPSet` のレート)で確かめる。
- 2027-01-02 追記: 実装で次のことを決めた。(1) 拒否リスト自身のルール(`DenyIpSet`)によるブロックは数えず、拒否中は期限を延ばさない。数えると、送り続ける限り拒否が無期限になる。(2) まだ拒否していない記録も、最後のブロックから 1 時間で消す。(3) 同時に届いたログで回数を失わないよう、DynamoDB には条件付きで書き、競合したら読み直す。(4) IP セットは Allow と Deny を IPv4 と IPv6 に分けるので、合計 4 つになる。(5) 10,000 件を超えたら、期限が遠い(最近拒否した)ものを残す。
- 参考:[IP set match rule statement](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-ipset-match.html)、[Using rule actions in AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-action.html)、[AWS WAF quotas](https://docs.aws.amazon.com/waf/latest/developerguide/limits.html)、[UpdateIPSet](https://docs.aws.amazon.com/waf/latest/APIReference/API_waf_UpdateIPSet.html)、[Sending web ACL traffic logs to a CloudWatch Logs log group](https://docs.aws.amazon.com/waf/latest/developerguide/logging-cw-logs.html)、[Amazon DynamoDB の料金](https://aws.amazon.com/dynamodb/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
- 2027-01-02 追記: 2 つの Lambda の `Errors` と、`sync-ipset` が 15 分間動いていないことをアラームで知らせる。同期が止まると、新しい IP が拒否されないだけでなく、期限の切れた IP も拒否されたままになるためである。
