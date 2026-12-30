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
    # アプリが 200 を返すのは GET /healthz だけなので、ここに合わせる。
    path                = "/healthz"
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

# ALB の OIDC 認証(Google)に使うクライアント ID とシークレットを読む。
# シークレットはこのモジュールでは作らず、手作業で作る(README の手順を参照)。
# 値は JSON で {"client_id":"...","client_secret":"..."} とする。
data "aws_secretsmanager_secret" "google_oauth" {
  name = local.google_oauth_secret_name
}

data "aws_secretsmanager_secret_version" "google_oauth" {
  secret_id = data.aws_secretsmanager_secret.google_oauth.id
}

locals {
  # secret_string は sensitive なので、jsondecode した値も sensitive のまま扱う。
  google_oauth = jsondecode(data.aws_secretsmanager_secret_version.google_oauth.secret_string)
}

# リスナー: HTTPS(443)だけを受ける。証明書は ACM(東京リージョン)のものを使う。
# まず ALB が Google の OIDC 認証を行い、認証済みのリクエストだけをタスクへ転送する。
resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.this.arn
  port              = 443
  protocol          = "HTTPS"
  certificate_arn   = aws_acm_certificate_validation.this.certificate_arn

  # 未ログインなら Google のログイン画面へリダイレクトする。
  # 認証後のセッションは ALB が Cookie で持ち、1 時間(3600 秒)で切れる。
  default_action {
    type = "authenticate-oidc"

    authenticate_oidc {
      authorization_endpoint     = "https://accounts.google.com/o/oauth2/v2/auth"
      client_id                  = local.google_oauth.client_id
      client_secret              = local.google_oauth.client_secret
      issuer                     = "https://accounts.google.com"
      token_endpoint             = "https://oauth2.googleapis.com/token"
      user_info_endpoint         = "https://openidconnect.googleapis.com/v1/userinfo"
      scope                      = "openid email profile"
      session_cookie_name        = "AWSELB_obs_sec_stack"
      session_timeout            = 3600
      on_unauthenticated_request = "authenticate"
    }
  }

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.api.arn
  }
}
