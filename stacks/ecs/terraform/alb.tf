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
# パスが /api/* のときは API へ、それ以外(/ を含む)は Web へ振り分ける。
# ログアウトの 2 つのパスだけは認証を通さない(下の logout のルール)。
resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.this.arn
  port              = 443
  protocol          = "HTTPS"
  certificate_arn   = aws_acm_certificate_validation.this.certificate_arn

  # 未ログインなら Google のログイン画面へリダイレクトする。
  # 認証後のセッションは ALB が Cookie で持ち、1 時間(3600 秒)で切れる。
  dynamic "default_action" {
    for_each = [local.oidc_authenticate]

    content {
      type = "authenticate-oidc"

      authenticate_oidc {
        authorization_endpoint     = default_action.value.authorization_endpoint
        client_id                  = default_action.value.client_id
        client_secret              = default_action.value.client_secret
        issuer                     = default_action.value.issuer
        token_endpoint             = default_action.value.token_endpoint
        user_info_endpoint         = default_action.value.user_info_endpoint
        scope                      = default_action.value.scope
        session_cookie_name        = default_action.value.session_cookie_name
        session_timeout            = default_action.value.session_timeout
        on_unauthenticated_request = default_action.value.on_unauthenticated_request
      }
    }
  }

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.web.arn
  }
}

# パスが /api/* のリクエストは API へ振り分ける。
# ALB はパスを書き換えないので、API は /api 配下のルートで受ける。
# Web と同じく、まず ALB の OIDC 認証を通す。
resource "aws_lb_listener_rule" "api" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 1

  dynamic "action" {
    for_each = [local.oidc_authenticate]

    content {
      type = "authenticate-oidc"

      authenticate_oidc {
        authorization_endpoint     = action.value.authorization_endpoint
        client_id                  = action.value.client_id
        client_secret              = action.value.client_secret
        issuer                     = action.value.issuer
        token_endpoint             = action.value.token_endpoint
        user_info_endpoint         = action.value.user_info_endpoint
        scope                      = action.value.scope
        session_cookie_name        = action.value.session_cookie_name
        session_timeout            = action.value.session_timeout
        on_unauthenticated_request = action.value.on_unauthenticated_request
      }
    }
  }

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.api.arn
  }

  condition {
    path_pattern {
      values = ["/api/*"]
    }
  }
}

# ログアウトの処理と、ログアウト後の画面は、認証を通さずに Web へ振り分ける(ADR-0016)。
# 認証を通すと、ログアウト後の画面を開いた時点で Google へリダイレクトされ、再ログインしてしまう。
# 利用者の情報を返さないこの 2 つのパスだけに限り、ワイルドカードは使わない。
resource "aws_lb_listener_rule" "logout" {
  listener_arn = aws_lb_listener.https.arn
  priority     = 2

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.web.arn
  }

  condition {
    path_pattern {
      values = ["/logout", "/signed-out"]
    }
  }
}
