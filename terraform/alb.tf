# ALB 本体。internal = false でインターネット向けになる。
# パブリックサブネットの 2 つの AZ に置かれ、AZ ごとにノードが作られる。
resource "aws_lb" "this" {
  load_balancer_type = "application"
  internal           = false
  security_groups    = [aws_security_group.alb.id]
  subnets            = [for subnet in aws_subnet.public : subnet.id]

  enable_deletion_protection = false

  # IGW へのルートができてから ALB を作る。
  depends_on = [aws_route_table_association.public]

  tags = {
    Name = local.name
  }
}

# ターゲットグループ: リクエストの転送先の集まりである。
# Fargate のタスクは IP アドレスで登録されるため target_type = "ip" にする。
resource "aws_lb_target_group" "api" {
  name        = "${local.name}-api"
  port        = 8080
  protocol    = "HTTP"
  vpc_id      = aws_vpc.this.id
  target_type = "ip"

  health_check {
    path                = "/"
    protocol            = "HTTP"
    matcher             = "200"
    interval            = 30
    timeout             = 5
    healthy_threshold   = 2
    unhealthy_threshold = 2
  }

  tags = {
    Name = "${local.name}-api"
  }
}

# リスナー: HTTPS(443)だけを受ける。証明書は ACM(東京リージョン)のものを使う。
resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.this.arn
  port              = 443
  protocol          = "HTTPS"
  certificate_arn   = aws_acm_certificate_validation.this.certificate_arn

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.api.arn
  }
}
