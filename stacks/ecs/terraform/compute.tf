# アプリと Collector のログの出力先。awslogs ドライバが CloudWatch Logs に送る。
resource "aws_cloudwatch_log_group" "ecs" {
  name              = "/ecs/${local.name}"
  retention_in_days = 30
}

resource "aws_ecs_cluster" "this" {
  name = local.name

  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

# タスク定義: API のコンテナと ADOT Collector のサイドカーを 1 つのタスクに置く。
# GuardDuty のランタイム監視のエージェントは、GuardDuty がサイドカーとして自動で足す。
resource "aws_ecs_task_definition" "api" {
  family                   = "${local.name}-api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "512"
  memory                   = "1024"
  execution_role_arn       = aws_iam_role.ecs_execution.arn
  task_role_arn            = aws_iam_role.ecs_task.arn

  container_definitions = jsonencode([
    {
      name      = "api"
      image     = local.api_image
      essential = true

      portMappings = [
        {
          containerPort = 8080
          protocol      = "tcp"
        },
      ]

      environment = [
        {
          name  = "DB_HOST"
          value = aws_db_instance.this.address
        },
        {
          name  = "DB_NAME"
          value = "orders"
        },
        {
          name  = "DB_SECRET_ARN"
          value = aws_db_instance.this.master_user_secret[0].secret_arn
        },
        # 最初の admin ユーザのメールアドレス。users テーブルが空のときだけ使う。
        # 未指定(null)のときは空文字を渡す。
        {
          name  = "INITIAL_ADMIN_EMAIL"
          value = coalesce(var.initial_admin_email, "")
        },
        # 招待メールの送信元と、メールに載せるログイン画面の URL。
        {
          name  = "MAIL_FROM"
          value = "noreply@${var.domain_name}"
        },
        {
          name  = "APP_BASE_URL"
          value = "https://${var.domain_name}"
        },
        # x-amzn-oidc-data の署名を検証する(ADR-0013)。ALB の ARN と、公開鍵を配る場所を渡す。
        # ALB_ARN が空のときは検証しない。ここでは必ず設定する。
        {
          name  = "ALB_ARN"
          value = aws_lb.this.arn
        },
        {
          name  = "OIDC_KEYS_URL"
          value = local.oidc_keys_url
        },
        # 公開鍵はインターネット上の URL で配られるため、プロキシ経由で取る。
        # ほかの通信に影響させないよう、環境変数の HTTPS_PROXY ではなく専用の値にする。
        {
          name  = "OIDC_KEYS_PROXY"
          value = "http://${aws_instance.oidc_proxy.private_ip}:${local.oidc_proxy_port}"
        },
        # アプリは Collector の OTLP の受け口だけを知る。送り先は Collector が決める。
        {
          name  = "OTEL_EXPORTER_OTLP_ENDPOINT"
          value = "http://127.0.0.1:4317"
        },
        {
          name  = "OTEL_SERVICE_NAME"
          value = "orders-api"
        },
      ]

      dependsOn = [
        {
          containerName = "adot-collector"
          condition     = "START"
        },
      ]

      logConfiguration = {
        logDriver = "awslogs"
        options = {
          "awslogs-group"         = aws_cloudwatch_log_group.ecs.name
          "awslogs-region"        = data.aws_region.current.region
          "awslogs-stream-prefix" = "api"
        }
      }
    },
    {
      name      = "adot-collector"
      image     = local.collector_image
      essential = false

      environment = [
        {
          name  = "AOT_CONFIG_CONTENT"
          value = local.collector_config
        },
        {
          name  = "AWS_REGION"
          value = data.aws_region.current.region
        },
      ]

      logConfiguration = {
        logDriver = "awslogs"
        options = {
          "awslogs-group"         = aws_cloudwatch_log_group.ecs.name
          "awslogs-region"        = data.aws_region.current.region
          "awslogs-stream-prefix" = "collector"
        }
      }
    },
  ])
}

resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = aws_ecs_cluster.this.id
  task_definition = aws_ecs_task_definition.api.arn
  desired_count   = var.api_desired_count
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = [for subnet in aws_subnet.private : subnet.id]
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.api.arn
    container_name   = "api"
    container_port   = 8080
  }

  # リスナーができてからサービスを作る。
  depends_on = [aws_lb_listener.https]
}
