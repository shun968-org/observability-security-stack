# VPC、サブネット、アベイラビリティーゾーン

## 一言で

VPC はリージョンの中に作る仮想ネットワークで、AZ をまたぐ。
サブネットは 1 つの AZ に属し、リソースはサブネットの中に置く。

## 範囲の階層

![VPC、サブネット、アベイラビリティーゾーンの範囲。リージョンの中に AZ が 2 つあり、VPC は AZ をまたぎ、サブネットは 1 つの AZ に属する](images/vpc-scope.png)

図の元は [vpc-scope.drawio](images/vpc-scope.drawio) である。

| 範囲 | 何を決めるか | ecs 構成の例 |
| --- | --- | --- |
| リージョン | データセンターの地域。複数の AZ を持つ | 東京(`ap-northeast-1`) |
| アベイラビリティーゾーン(AZ) | 1 つ以上のデータセンターのまとまり。リージョンの中の独立した場所 | `ap-northeast-1a`、`ap-northeast-1c` |
| VPC | リージョンの中の仮想ネットワーク。CIDR を 1 つ決め、AZ をまたぐ | `10.0.0.0/16` |
| サブネット | 1 つの AZ に属する VPC の区画。VPC の CIDR を分けて割り当てる。AZ をまたげない | パブリック `10.0.1.0/24`(1a)、`10.0.2.0/24`(1c)。プライベート `10.0.11.0/24`(1a)、`10.0.12.0/24`(1c) |
| リソース(ENI) | サブネットの中に ENI を持って置かれる | ECS タスク、RDS、ALB、VPC エンドポイント |

## 用語

| 用語 | 意味 |
| --- | --- |
| リージョン | データセンターの地域。東京、大阪などの単位。複数の AZ を持つ |
| アベイラビリティーゾーン(AZ) | 1 つ以上のデータセンターのまとまり。リージョンの中で独立しており、1 つの AZ が落ちても他は動く |
| VPC | リージョンの中に作る仮想ネットワーク。CIDR(IP アドレスの範囲)を 1 つ決め、複数の AZ にまたがる |
| サブネット | VPC を AZ ごとに区切った区画。1 つの AZ に属し、AZ をまたげない。VPC の CIDR を分けて割り当てる |
| CIDR | IP アドレスの範囲の書き方。`10.0.0.0/16` は 10.0.0.0〜10.0.255.255 |
| パブリックサブネット | ルートテーブルが Internet Gateway を向いているサブネット |
| プライベートサブネット | Internet Gateway への経路を持たないサブネット |
| Internet Gateway | VPC とインターネットをつなぐ入口。VPC に 1 つ付き、AZ には属さない |
| ルートテーブル | 宛先ごとに次に送る先を決める表。サブネットに結び付ける |
| ENI | リソースに付く仮想のネットワークカード。サブネットの IP を持つ。セキュリティグループは ENI に付く |
| ロードバランサーのノード | ALB が有効にした AZ ごとに、その AZ のサブネットに作る ENI。実際にリクエストを受けるのはこの ENI である。ELB が管理し、付け外しはしない |
| セキュリティグループ | ENI に付く仮想ファイアウォール。VPC の単位で作り、ENI に付く |
| DB サブネットグループ | RDS を置くサブネットの組。2 つの AZ のサブネットを入れる |
| インターフェース型 VPC エンドポイント | AZ ごとにサブネットへ ENI を置く。AZ が落ちても、もう片方の ENI で届く |

## ecs 構成での範囲

- VPC は `10.0.0.0/16` を東京リージョンに 1 つ。AZ は 2 つ(`1a`、`1c`)。
- パブリックサブネットとプライベートサブネットを、AZ ごとに 1 つずつ置く。
- ALB は 1 つのリソースで、2 つの AZ のパブリックサブネットにノード(ENI)を持つ。図では「ALB のノード(ENI)」と書いている。
- ECS タスクは 2 つの AZ のプライベートサブネットに分散して置く。
- RDS は DB サブネットグループで 2 つの AZ のプライベートサブネットに置く(本番は Multi-AZ。検証は Single-AZ)。
- インターフェース型 VPC エンドポイントは 2 つの AZ に置く。
- セキュリティグループは VPC の単位で作り、ENI に付く。

### ALB は AZ ごとに置くか

- ALB は 1 つのリソースである。作成時に 2 つ以上の AZ のサブネットを選ぶと、ELB が有効にした AZ ごとにロードバランサーのノードを作る。AZ ごとに別の ALB を作るのではない。
- ロードバランサーのノードは、ELB がその AZ のサブネットの中に作る ENI(サブネットのプライベート IP を持つ)である。ALB は見えない論理的なリソースで、実際にリクエストを受けるのは各 AZ のノードの ENI である。
- この ENI は ELB が管理する。EC2 のインスタンスに ENI を付けるのと同じ形ではなく、こちらで付け外しはしない。ALB に付けたセキュリティグループは、すべてのノードの ENI に効く。
- ALB の DNS 名は、有効な AZ ごとのノードの IP を返す(1 つの AZ に 1 つの IP)。クライアントがその中から 1 つを選んで接続する。
- どちらの AZ のノードで受けるかは、DNS とクライアントが決める。こちらで AZ を指定して制御するものではない。
- リクエストを受けたノードは、リスナーのルールを評価し、健全なターゲットを選んで転送する(既定はラウンドロビン)。
- ALB は cross-zone load balancing が既定で有効で、ロードバランサー単位では変えられない。1a のノードで受けたリクエストも、1c のタスクへ配れる。
- 1 つの AZ が使えなくなると、もう片方の AZ の健全なターゲットへ流れる。
- ターゲットグループの属性で cross-zone load balancing を無効にすると、各ノードは自分の AZ のターゲットにだけ配る。AZ 間のデータ転送料を抑えたいときの選択肢だが、AZ が落ちると残った AZ に寄る。今回は既定のままにする。

## 確かめた結果

まだ確かめていない。CIDR の割り当ては例である。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| サブネットを AZ をまたいで作れない | サブネットは 1 つの AZ に属する | AZ ごとにサブネットを作る |
| 1 つの AZ が落ちると止まる | リソースを 1 つの AZ のサブネットにだけ置いた | 2 つの AZ のサブネットに同じものを置く(ALB、タスク、VPC エンドポイント、RDS の DB サブネットグループ) |
| RDS が Multi-AZ にできない | DB サブネットグループが 2 つの AZ のサブネットを持っていない | 2 つの AZ のサブネットを DB サブネットグループに入れる |
| CIDR が重なる | VPC やサブネットの CIDR が重なっている | 重ならないように分ける。VPC ピアリングや Transit Gateway を使うときは特に |
| プライベートサブネットから外に出られない | ルートテーブルに Internet Gateway への経路がない(設計どおり) | 外へ出す必要があれば、VPC エンドポイントか NAT Gateway を足す |

## 参考

- [Amazon VPC とは](https://docs.aws.amazon.com/vpc/latest/userguide/what-is-amazon-vpc.html)
- [サブネットの設定](https://docs.aws.amazon.com/vpc/latest/userguide/configure-subnets.html)
- [リージョンとアベイラビリティーゾーン](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/using-regions-availability-zones.html)
- [ルートテーブル](https://docs.aws.amazon.com/vpc/latest/userguide/VPC_Route_Tables.html)
- [Internet Gateway](https://docs.aws.amazon.com/vpc/latest/userguide/VPC_Internet_Gateway.html)
- [DB サブネットグループ(RDS を VPC に置く)](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_VPC.WorkingWithRDSInstanceinaVPC.html)
- [AWS PrivateLink とは](https://docs.aws.amazon.com/vpc/latest/privatelink/what-is-privatelink.html)
- [Elastic Load Balancing の仕組み(AZ とロードバランサーのノード、DNS、cross-zone)](https://docs.aws.amazon.com/elasticloadbalancing/latest/userguide/how-elastic-load-balancing-works.html)
- [Application Load Balancer(AZ、DNS 名、cross-zone)](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/application-load-balancers.html)
