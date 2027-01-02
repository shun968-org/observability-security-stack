# 通信の経路とセキュリティグループ

選定の全体と判断の基準は [design.md](design.md) にある。

## プライベートサブネットから送る経路

本番を想定し、タスクはパブリック IP を付けずにプライベートサブネットに置く。
外への通信は VPC エンドポイントだけで行い、NAT Gateway は置かない。
インターネットから届くのは ALB だけである。
例外として、ALB の公開鍵(`https://public-keys.auth.elb.<region>.amazonaws.com/<kid>`)を取得して `x-amzn-oidc-data` の署名を検証するためのプロキシを 1 台だけパブリックサブネットに置く(ADR-0013)。
プロキシが通すのは公開鍵のホストだけで、タスクからインターネットへ直接は出られない。
経路の比較と判断の理由は [ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) に記録した。

置く VPC エンドポイントは次のとおりである。

| 用途 | エンドポイント | 種類 |
| --- | --- | --- |
| トレース | X-Ray(`com.amazonaws.ap-northeast-1.xray`) | インターフェース型 |
| メトリクス | AMP(`com.amazonaws.ap-northeast-1.aps-workspaces`) | インターフェース型 |
| ログ | CloudWatch Logs(`com.amazonaws.ap-northeast-1.logs`) | インターフェース型 |
| コンテナイメージの取得 | ECR(`ecr.api`、`ecr.dkr`) | インターフェース型 |
| イメージの本体の取得 | S3 | ゲートウェイ型(無料) |
| DB のパスワードの取得 | Secrets Manager(`secretsmanager`) | インターフェース型 |
| 招待メールの送信 | SES(`email`) | インターフェース型 |
| 踏み台への接続(SSM) | SSM(`ssm`、`ssmmessages`、`ec2messages`) | インターフェース型 |

- ECR、S3、CloudWatch Logs のエンドポイントをタスクの起動のたびに使う理由、ADOT Collector のイメージをプルスルーキャッシュで取り込む方法、固定費と損益分岐は、[ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) の「結果」にある。
- RDS for PostgreSQL は同じ VPC のプライベートサブネットに置くので、DB 自体へのエンドポイントは要らない(ADR-0008)。タスクからは、DB のセキュリティグループで 5432 だけを許可する。
- Secrets Manager と SSM のエンドポイントを足した理由と費用は、ADR-0004、[ADR-0008](adr/0008-use-rds-for-postgresql-in-private-subnets.md)、[ADR-0009](adr/0009-investigate-database-via-ssm-port-forwarding.md) の「結果」にある。

## セキュリティグループの設定

タスクをパブリックサブネットに置くと、守りはセキュリティグループ 1 枚だけになる。
プライベートサブネットに置けば、セキュリティグループを誤っても、インターネットからは届かない。
置き場所とセキュリティグループの組み合わせで、インターネットから届くかが決まる。

![セキュリティグループの付け方と通信の許可。赤い枠が 1 つのセキュリティグループで、ALB、タスク、Web、DB、VPC エンドポイント、踏み台、プロキシ、ローテーションの Lambda に付く](images/security-groups.png)

図の元は [security-groups.drawio](images/security-groups.drawio) である。
赤い枠が 1 つのセキュリティグループで、ENI に付く(タスク、Web、RDS、VPC エンドポイント、踏み台、ローテーションの Lambda、ALB、プロキシ)。
インバウンドとアウトバウンドで向きを分けて許可する通信を決め、送信元・送信先は IP ではなく相手のセキュリティグループで指定する。
許可した通信の返りは、ステートフルなので逆向きのルールがなくても通る。

| 置き場所 | セキュリティグループ | インターネットから |
| --- | --- | --- |
| パブリックサブネット、パブリック IP あり | 正しい | 届かない。ただし守りはセキュリティグループ 1 枚だけ |
| パブリックサブネット、パブリック IP あり | 誤り | **届く** |
| プライベートサブネット、パブリック IP なし | 正しい | 届かない。経路とセキュリティグループの 2 つで止まる |
| プライベートサブネット、パブリック IP なし | 誤り | 届かない。インターネットからの経路がない。VPC の中からは届く |

### 正しい設定

送り元は IP アドレスではなく、相手のセキュリティグループで指定する。
タスクが受けるのは ALB からのアプリのポートだけで、外へ出るのは VPC エンドポイントと S3 への HTTPS だけである。
ALB は、OIDC 認証(Google)のために Google のエンドポイントへ HTTPS(443)で出る(ADR-0010)。
Web タスク用のセキュリティグループ(`aws_security_group.web`)も置き、ALB からの 8080 だけを受けて、外へは VPC エンドポイントと S3 への HTTPS だけを出す(ADR-0011)。S3 への経路は、ECR のイメージのレイヤーを取るために要る。
タスクは、ALB の公開鍵を取るプロキシ(`aws_security_group.oidc_proxy`)への 3128 番だけを追加で許可する(ADR-0013)。プロキシはタスクからの接続だけを受け、公開鍵の配布先(CloudFront)へ HTTPS で出る。

```hcl
# ALB:インターネットから届くのはここだけ。HTTPS だけを受ける。
resource "aws_security_group" "alb" {
  name   = "orders-api-alb"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "alb_https" {
  security_group_id = aws_security_group.alb.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

resource "aws_vpc_security_group_egress_rule" "alb_to_task" {
  security_group_id            = aws_security_group.alb.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# ALB の OIDC 認証(Google)のために、ALB から Google のエンドポイントへ HTTPS で出る(ADR-0010)。
resource "aws_vpc_security_group_egress_rule" "alb_to_google_oidc" {
  security_group_id = aws_security_group.alb.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# ALB から Web タスクへは、nginx の 8080 だけ(ADR-0011)。
resource "aws_vpc_security_group_egress_rule" "alb_to_web" {
  security_group_id            = aws_security_group.alb.id
  referenced_security_group_id = aws_security_group.web.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスク:ALB からのアプリのポートだけを受ける。送り元は IP ではなく ALB のセキュリティグループで指定する。
# Collector の 4317、4318 は同じタスクの中(localhost)でしか使わないので、開けない。
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "task_from_alb" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスクから外へは、VPC エンドポイントと S3(ゲートウェイ型)への HTTPS だけ。
resource "aws_vpc_security_group_egress_rule" "task_to_endpoints" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_egress_rule" "task_to_s3" {
  security_group_id = aws_security_group.task.id
  prefix_list_id    = var.s3_prefix_list_id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# タスクから DB へは、PostgreSQL の 5432 だけ。送り先は DB のセキュリティグループで指定する。
resource "aws_vpc_security_group_egress_rule" "task_to_db" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# タスクからは、ALB の公開鍵を取るプロキシへだけ接続する(ADR-0013)。
resource "aws_vpc_security_group_egress_rule" "task_to_oidc_proxy" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.oidc_proxy.id
  ip_protocol                  = "tcp"
  from_port                    = 3128
  to_port                      = 3128
}

# プロキシ: タスクからの接続だけを受ける。インターネットからは受け付けない。
resource "aws_security_group" "oidc_proxy" {
  name   = "orders-api-oidc-proxy"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "oidc_proxy_from_task" {
  security_group_id            = aws_security_group.oidc_proxy.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 3128
  to_port                      = 3128
}

# プロキシから外へは、公開鍵の配布先(CloudFront)への HTTPS だけ。Squid でも宛先を公開鍵のホスト名に限る。
resource "aws_vpc_security_group_egress_rule" "oidc_proxy_to_keys" {
  security_group_id = aws_security_group.oidc_proxy.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# GuardDuty のランタイム監視のエージェントが、GuardDuty が自動作成する VPC エンドポイント
# (guardduty-data)へテレメトリを送るための HTTPS。そのエンドポイントの SG は VPC の CIDR からの 443 を許可する。
resource "aws_vpc_security_group_egress_rule" "task_to_guardduty" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = var.vpc_cidr
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# Web タスク:ALB からの 8080 だけを受ける。SPA を nginx で配る(ADR-0011)。
resource "aws_security_group" "web" {
  name   = "orders-web"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "web_from_alb" {
  security_group_id            = aws_security_group.web.id
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# Web タスクから外へは、VPC エンドポイントと S3 への HTTPS だけ。
resource "aws_vpc_security_group_egress_rule" "web_to_endpoints" {
  security_group_id            = aws_security_group.web.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# ECR のイメージのレイヤーは S3 にあるため、Web のタスクからも S3 のプレフィックスリストへ許可する。
resource "aws_vpc_security_group_egress_rule" "web_to_s3" {
  security_group_id = aws_security_group.web.id
  prefix_list_id    = var.s3_prefix_list_id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# Web のタスクの GuardDuty のエージェントも、同じ VPC エンドポイント(guardduty-data)へ送る。
resource "aws_vpc_security_group_egress_rule" "web_to_guardduty" {
  security_group_id = aws_security_group.web.id
  cidr_ipv4         = var.vpc_cidr
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# DB:RDS for PostgreSQL。プライベートサブネットに置き、タスクからの 5432 だけを受ける。
resource "aws_security_group" "db" {
  name   = "orders-db"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_task" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# パスワードを入れ替える Secrets Manager のローテーションの Lambda からも 5432 を許可する。
resource "aws_security_group" "rotation" {
  name   = "orders-db-rotation"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_rotation" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_db" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_endpoints" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# DB の中身を調べる踏み台(SSM のポート転送)。インバウンドのルールは置かない。
resource "aws_security_group" "bastion" {
  name   = "orders-db-bastion"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_bastion" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_db" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_endpoints" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_db_instance" "orders" {
  identifier                      = "orders-db"
  engine                          = "postgres"
  instance_class                  = "db.t4g.micro"
  allocated_storage               = 20
  storage_type                    = "gp3"
  storage_encrypted               = true
  publicly_accessible             = false
  manage_master_user_password     = true # マスターのパスワードは RDS が Secrets Manager で管理し、7 日ごとにローテーションする
  db_subnet_group_name            = aws_db_subnet_group.private.name
  vpc_security_group_ids          = [aws_security_group.db.id]
  backup_retention_period         = 7
  skip_final_snapshot             = false
  multi_az                        = false # 本番は true。検証は費用を抑えて Single-AZ
}

# VPC エンドポイント:タスク、Web、ローテーションの Lambda、踏み台からの HTTPS だけを受ける。
resource "aws_security_group" "endpoints" {
  name   = "orders-api-endpoints"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_task" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_web" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.web.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_rotation" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_bastion" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# ECS サービス:プライベートサブネットに置き、パブリック IP を付けない。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.private_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = false
  }
}
```

### 誤った設定

どれも Terraform としては正しく、`terraform validate` も通る。書いた時点では誤りに気づけない。

```hcl
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

# 誤り 1:アプリのポートをインターネット全体に開けている。ALB と WAF を通らずに届く。
resource "aws_vpc_security_group_ingress_rule" "task_app_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 8080
  to_port           = 8080
}

# 誤り 2:全ポートを開けている。Collector の 4317、4318 にも誰でも送り込める。
resource "aws_vpc_security_group_ingress_rule" "task_all_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 3:外へはどこへでも出られる。侵入されたときに持ち出しを止められない。
resource "aws_vpc_security_group_egress_rule" "task_all_out" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 4:パブリックサブネットに置き、パブリック IP を付けている。上の誤りがそのままインターネットに公開される。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.public_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = true
  }
}
```

| 誤り | 何が起きるか |
| --- | --- |
| 1. アプリのポートを `0.0.0.0/0` に開ける | ALB と WAF を通らずにアプリへ届く。WAF の検査も ALB のログも通らない |
| 2. 全ポート(`ip_protocol = "-1"`)を `0.0.0.0/0` に開ける | Collector の 4317、4318 にも届き、誰でも偽のトレースやメトリクスを送り込める |
| 3. 外へ全部許可する | 侵入されたとき、インターネットの任意の宛先へ出られ、持ち出しを止められない |
| 4. パブリックサブネットに置き、`assign_public_ip = true` にする | 1〜3 の誤りが、そのままインターネットに公開される |
| 5. DB のセキュリティグループを `0.0.0.0/0` に開ける(または `publicly_accessible = true` にする) | VPC 内の任意のリソースから DB に届く。パブリックサブネットに置くとインターネットからも届く。DB の SG はタスクの SG からの 5432 だけを許可する |

- 例は Terraform 1.17.3、AWS provider 6.75.0 で `terraform validate` と `terraform fmt -check` が通ることを確かめた(2026-12-29)。実際の AWS には作っていない。
- `aws_security_group` で作ると、AWS が既定で付ける「外へ全部許可」のルールを Terraform が消す。外への通信は、必要なものを明示して足す。
- ルールは `aws_security_group` の中に書かず、`aws_vpc_security_group_ingress_rule` と `aws_vpc_security_group_egress_rule` で 1 つずつ書く。AWS provider の推奨の書き方である。

- GuardDuty のランタイム監視のエージェントが作る VPC エンドポイントは、[ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) の「結果」にある。
- AMG から X-Ray、AMP、CloudWatch への問い合わせは、AWS のサービス同士の通信であり、VPC の経路は要らない。
