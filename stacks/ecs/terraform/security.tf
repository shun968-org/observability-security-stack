# セキュリティグループは許可のルールだけを書き、どれにも当てはまらない通信は
# 拒否される。接続ごとに、送信元のアウトバウンドと送信先のインバウンドを対で書く。
# 送信元・送信先は IP ではなく、相手のセキュリティグループで指定する。

# --- ALB のセキュリティグループ ---

resource "aws_security_group" "alb" {
  name_prefix = "${local.name}-alb-"
  description = "Internet-facing ALB. HTTPS from anywhere only"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-alb"
  }
}

# インターネットから届くのは、この 443 番だけである。
resource "aws_vpc_security_group_ingress_rule" "alb_https" {
  security_group_id = aws_security_group.alb.id
  description       = "HTTPS from anywhere"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# ALB の OIDC 認証(Google)のために、ALB から Google のエンドポイントへ HTTPS で出る。
resource "aws_vpc_security_group_egress_rule" "alb_to_google_oidc" {
  security_group_id = aws_security_group.alb.id
  description       = "HTTPS to Google for OIDC authentication"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# タスクのアプリのポートへ転送する。
resource "aws_vpc_security_group_egress_rule" "alb_to_task" {
  security_group_id            = aws_security_group.alb.id
  description                  = "HTTP to the API task"
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# Web のタスクへ転送する。
resource "aws_vpc_security_group_egress_rule" "alb_to_web" {
  security_group_id            = aws_security_group.alb.id
  description                  = "HTTP to the Web task"
  referenced_security_group_id = aws_security_group.web.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# --- タスクのセキュリティグループ ---

resource "aws_security_group" "task" {
  name_prefix = "${local.name}-task-"
  description = "ECS Fargate task (API and ADOT Collector)"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-task"
  }
}

# ALB からのアプリのポートだけを受ける。
# Collector の 4317、4318 は同じタスクの中(localhost)でしか使わないので開けない。
resource "aws_vpc_security_group_ingress_rule" "task_from_alb" {
  security_group_id            = aws_security_group.task.id
  description                  = "HTTP from the ALB"
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# 外へ出るのは、VPC エンドポイントへの HTTPS だけである。
resource "aws_vpc_security_group_egress_rule" "task_to_endpoints" {
  security_group_id            = aws_security_group.task.id
  description                  = "HTTPS to the VPC endpoints"
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# S3 のゲートウェイ型エンドポイントはセキュリティグループを持たないため、
# S3 のプレフィックスリストで宛先を指定する。
resource "aws_vpc_security_group_egress_rule" "task_to_s3" {
  security_group_id = aws_security_group.task.id
  description       = "HTTPS to S3"
  prefix_list_id    = data.aws_ec2_managed_prefix_list.s3.id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# DB へは PostgreSQL の 5432 だけを許可する。
resource "aws_vpc_security_group_egress_rule" "task_to_db" {
  security_group_id            = aws_security_group.task.id
  description                  = "PostgreSQL to the database"
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# x-amzn-oidc-data の署名を検証するため、ALB の公開鍵を取るプロキシへ接続する(ADR-0013)。
resource "aws_vpc_security_group_egress_rule" "task_to_oidc_proxy" {
  security_group_id            = aws_security_group.task.id
  description                  = "Proxy to fetch the ALB public keys"
  referenced_security_group_id = aws_security_group.oidc_proxy.id
  ip_protocol                  = "tcp"
  from_port                    = 3128
  to_port                      = 3128
}

# GuardDuty のランタイム監視のエージェントは、GuardDuty が自動作成する VPC エンドポイント
# (guardduty-data)へテレメトリを送る。そのエンドポイントの SG は VPC の CIDR からの 443 を
# 許可するため、タスクの SG から VPC の CIDR への 443 を許可する。
resource "aws_vpc_security_group_egress_rule" "task_to_guardduty" {
  security_group_id = aws_security_group.task.id
  description       = "HTTPS to the GuardDuty runtime monitoring endpoint"
  cidr_ipv4         = var.vpc_cidr
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# --- ALB の公開鍵を取得するプロキシのセキュリティグループ ---

resource "aws_security_group" "oidc_proxy" {
  name_prefix = "${local.name}-oidc-proxy-"
  description = "Proxy that fetches the ALB public keys for the API task"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-oidc-proxy"
  }
}

# タスクからのプロキシの接続だけを受ける。インターネットからは受け付けない。
resource "aws_vpc_security_group_ingress_rule" "oidc_proxy_from_task" {
  security_group_id            = aws_security_group.oidc_proxy.id
  description                  = "Proxy from the API task"
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 3128
  to_port                      = 3128
}

# 公開鍵の配布先(CloudFront)へ HTTPS で出る。
resource "aws_vpc_security_group_egress_rule" "oidc_proxy_to_keys" {
  security_group_id = aws_security_group.oidc_proxy.id
  description       = "HTTPS to the ALB public key endpoint"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# --- Web のタスクのセキュリティグループ ---

resource "aws_security_group" "web" {
  name_prefix = "${local.name}-web-"
  description = "ECS Fargate task (Web and ADOT Collector)"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-web"
  }
}

# ALB からのアプリのポートだけを受ける。
resource "aws_vpc_security_group_ingress_rule" "web_from_alb" {
  security_group_id            = aws_security_group.web.id
  description                  = "HTTP from the ALB"
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# 外へ出るのは、CloudWatch Logs などの VPC エンドポイントへの HTTPS だけである。
# Collector がログを CloudWatch Logs のエンドポイントへ送るために使う。
# Web のタスクは Secrets Manager や DB へは行かない。
resource "aws_vpc_security_group_egress_rule" "web_to_endpoints" {
  security_group_id            = aws_security_group.web.id
  description                  = "HTTPS to the VPC endpoints"
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# ECR のイメージのレイヤーは S3 に置かれている。タスクと同じく、S3 のゲートウェイ型
# エンドポイントへ HTTPS で出られるようにする(プレフィックスリストで宛先を指定する)。
resource "aws_vpc_security_group_egress_rule" "web_to_s3" {
  security_group_id = aws_security_group.web.id
  description       = "HTTPS to S3"
  prefix_list_id    = data.aws_ec2_managed_prefix_list.s3.id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# Web のタスクにも GuardDuty のエージェントのサイドカーが追加されるため、
# GuardDuty の VPC エンドポイント(guardduty-data)へ 443 で送れるようにする。
resource "aws_vpc_security_group_egress_rule" "web_to_guardduty" {
  security_group_id = aws_security_group.web.id
  description       = "HTTPS to the GuardDuty runtime monitoring endpoint"
  cidr_ipv4         = var.vpc_cidr
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# --- DB のセキュリティグループ ---

resource "aws_security_group" "db" {
  name_prefix = "${local.name}-db-"
  description = "RDS PostgreSQL. PostgreSQL from the task and the bastion only"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-db"
  }
}

resource "aws_vpc_security_group_ingress_rule" "db_from_task" {
  security_group_id            = aws_security_group.db.id
  description                  = "PostgreSQL from the API task"
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_ingress_rule" "db_from_bastion" {
  security_group_id            = aws_security_group.db.id
  description                  = "PostgreSQL from the bastion"
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# --- 踏み台のセキュリティグループ ---

# インバウンドのルールは置かない。Session Manager は踏み台の中の SSM Agent から
# Systems Manager へ接続しに行く仕組みのため、外から入る穴は要らない。
resource "aws_security_group" "bastion" {
  name_prefix = "${local.name}-bastion-"
  description = "Bastion host. No inbound rules"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-bastion"
  }
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_db" {
  security_group_id            = aws_security_group.bastion.id
  description                  = "PostgreSQL to the database"
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# SSM Agent が Systems Manager のエンドポイントへ HTTPS で接続するために使う。
resource "aws_vpc_security_group_egress_rule" "bastion_to_endpoints" {
  security_group_id            = aws_security_group.bastion.id
  description                  = "HTTPS to the VPC endpoints"
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# --- VPC エンドポイントのセキュリティグループ ---

resource "aws_security_group" "endpoints" {
  name_prefix = "${local.name}-endpoints-"
  description = "Interface VPC endpoints. HTTPS from the task and the bastion only"
  vpc_id      = aws_vpc.this.id

  tags = {
    Name = "${local.name}-endpoints"
  }
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_task" {
  security_group_id            = aws_security_group.endpoints.id
  description                  = "HTTPS from the API task"
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_web" {
  security_group_id            = aws_security_group.endpoints.id
  description                  = "HTTPS from the Web task"
  referenced_security_group_id = aws_security_group.web.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_bastion" {
  security_group_id            = aws_security_group.endpoints.id
  description                  = "HTTPS from the bastion"
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}
