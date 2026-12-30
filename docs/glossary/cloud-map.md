# AWS Cloud Map

## 一言で

アプリやサービスの場所(IP アドレス、ポート、DNS 名)を、**名前で引けるようにする AWS のサービス検出のサービス**である。
ECS のタスクは起動のたびに IP が変わるが、名前で相手を見つけられるようにする。

## 何を解決するか

コンテナは起動、入れ替え、スケールのたびに IP アドレスが変わる。
IP アドレスを設定ファイルに書くと、タスクが入れ替わるたびに書き換えることになる。

Cloud Map では、役割ごとに名前(サービス)を決めておき、タスクが起動したら自分の IP とポートを登録し、止まったら外す。
呼ぶ側は IP ではなく名前を指定する。名前を引くと、今動いている健全なインスタンスの IP が返る。

```text
Web のタスク --(名前で問い合わせ)--> Cloud Map --> API のタスクの IP、ポート
```

## 用語

| 用語 | 意味 |
| --- | --- |
| 名前空間(namespace) | 名前のまとまり。例: `orders.local`。名前の引き方(API、VPC 内の DNS、パブリック DNS)を決める |
| サービス(service) | 同じ役割のインスタンスのまとまり。例: `api`、`web` |
| インスタンス(instance) | 1 つのリソース(1 つのタスクなど)。IP、ポート、属性を持つ |
| 登録と登録解除 | タスクの起動時にインスタンスを登録し、停止時に外すこと |
| DiscoverInstances | AWS SDK や API で名前を引く方法。DNS を使わずに引ける |
| DNS クエリ | 名前を DNS で引く方法。プライベートな名前空間は VPC の中だけで引ける |
| ヘルスチェック | 任意。異常なインスタンスを名前の答えから外す |
| インスタンス属性 | インスタンスに付けるキーと値の組。絞り込みに使う |
| ECS のサービス検出 | ECS のサービスの機能。タスクの起動と停止に合わせて、Cloud Map への登録と解除を ECS が行う |
| ECS Service Connect | ECS のサービス間通信の機能。名前空間に Cloud Map を使い、追加料金はない |

## ECS との組み合わせ

- ECS のサービスで「サービス検出」を有効にすると、ECS が Cloud Map の名前空間とサービスを作り、
  タスクの起動時に IP とポートを登録し、停止時に外す。タスクの側で登録のコードは書かない。
- 名前空間の種類は、HTTP(API で引く)、プライベート DNS(VPC の中で DNS で引く)、パブリック DNS(インターネットから引く)がある。
  このリポジトリのようにプライベートサブネットのタスク同士で使うなら、プライベート DNS の名前空間にする。
- プライベート DNS の名前空間を引くには、VPC の DNS 解決と DNS ホスト名を有効にする。名前の裏側では Route 53 のプライベートホストゾーンが使われる(Cloud Map が管理する)。
- ECS Service Connect を使うと、名前空間は Cloud Map のものを内部で使うが、設定は ECS のサービスに付けるだけで済む。
  Service Connect には追加料金がなく、Service Connect が使う Cloud Map の利用料もかからない。

## このリポジトリでの位置づけ

今の構成では使っていない。ブラウザが同じ ALB の `/` と `/api` を呼ぶので、タスクからタスクを呼ぶ経路が要らないためである。

タスクから別のタスクを呼ぶとき(SSR のサーバー側から API を呼ぶ、など)の候補になる。
内部向けの ALB と比べた採用基準は [architecture-decision.md の「内部向けの ALB を使うか」](../architecture-decision.md#内部向けの-alb-を使うか)に書いた。

| 案 | 向くとき | 費用 |
| --- | --- | --- |
| ECS Service Connect(Cloud Map を内部で使う) | 1 対 1 の呼び出し。名前で相手を見つけられれば足りる | 追加料金なし(Cloud Map の利用料もかからない) |
| Cloud Map のサービス検出を直接使う | Service Connect を使わず、アプリから DiscoverInstances や DNS で引く | $0.10/リソース・月、API 呼び出し $1.00/百万回 |
| 内部向けの ALB | パスやホストでの振り分け、TLS の終端、ヘルスチェックによる切り離しが要る | $0.0243/時間(月約 $17.74)+ LCU $0.008/時間 |

料金は東京リージョン、2026-12-10 公開の AWS Price List による。

## 確かめた結果

まだ確かめていない。

- 単価は AWS Price List(2026-12-10 公開、東京)で確かめた。
- Service Connect に追加料金がなく、Service Connect が使う Cloud Map の利用料もかからないことは、ECS のドキュメントで確かめた。
- 実際に名前空間とサービスを作り、タスクの登録と名前の解決はまだ確かめていない。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| プライベート DNS の名前が VPC の中から引けない | VPC の DNS 解決か DNS ホスト名が無効 | VPC の設定を有効にする。プライベート DNS の名前空間は VPC の中でしか引けない |
| 古い IP に届き続ける | DNS の答えを呼ぶ側がキャッシュしている | TTL を短くする。API(DiscoverInstances)で引くなら DNS のキャッシュは関係ない |
| Service Connect と Cloud Map を直接使う場合で料金が違う | Service Connect は追加料金なし。Cloud Map を直接使うとリソースと API 呼び出しに料金がかかる | 1 対 1 の呼び出しなら Service Connect にする |
| ALB のターゲット登録と混同する | ALB は ECS のサービスからターゲットグループに登録する。Cloud Map とは別の仕組みである | ALB を使うなら Cloud Map は要らない。Cloud Map は ALB を通さない呼び出しに使う |

## 参考

- [AWS Cloud Map とは](https://docs.aws.amazon.com/cloud-map/latest/dg/what-is-cloud-map.html)
- [Cloud Map の名前空間](https://docs.aws.amazon.com/cloud-map/latest/dg/working-with-namespaces.html)
- [Cloud Map のサービス](https://docs.aws.amazon.com/cloud-map/latest/dg/working-with-services.html)
- [Cloud Map のインスタンス](https://docs.aws.amazon.com/cloud-map/latest/dg/working-with-instances.html)
- [Amazon ECS のサービス検出(Cloud Map)](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-discovery.html)
- [Amazon ECS Service Connect](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/service-connect.html)
- [AWS Cloud Map の料金](https://aws.amazon.com/cloud-map/pricing/)
