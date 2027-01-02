# Web のコンテナイメージを置く ECR リポジトリ。
# タグはイミュータブルにする。同じタグのイメージを上書きできないので、
# push のたびに新しいタグ(バージョンなど)を付ける。
# スキャンは push 時の基本スキャン(無料)だけを有効にする。
# Amazon Inspector による継続的なスキャンは入れていない。
resource "aws_ecr_repository" "web" {
  name                 = "${local.name}-web"
  image_tag_mutability = "IMMUTABLE"
  force_delete         = true

  image_scanning_configuration {
    scan_on_push = true
  }

  tags = {
    Name = "${local.name}-web"
  }
}

# ライフサイクルポリシー: 古いイメージを消して保存料を抑える。
# - タグのないイメージは 7 日で消す。
# - タグ付きのイメージは、新しいものから数えて 11 個目以降を消す。
resource "aws_ecr_lifecycle_policy" "web" {
  repository = aws_ecr_repository.web.name

  policy = jsonencode({
    rules = [
      {
        rulePriority = 1
        description  = "Expire untagged images after 7 days"
        selection = {
          tagStatus   = "untagged"
          countType   = "sinceImagePushed"
          countUnit   = "days"
          countNumber = 7
        }
        action = {
          type = "expire"
        }
      },
      {
        rulePriority = 2
        description  = "Keep only the 10 most recent tagged images"
        selection = {
          tagStatus   = "any"
          countType   = "imageCountMoreThan"
          countNumber = 10
        }
        action = {
          type = "expire"
        }
      },
    ]
  })
}

# Web のターゲットグループ。API と同じく、ALB から HTTP 8080 で受ける。
resource "aws_lb_target_group" "web" {
  name        = "${local.name}-web"
  port        = 8080
  protocol    = "HTTP"
  vpc_id      = aws_vpc.this.id
  target_type = "ip"

  health_check {
    path                = "/healthz"
    protocol            = "HTTP"
    matcher             = "200"
    interval            = 30
    timeout             = 5
    healthy_threshold   = 2
    unhealthy_threshold = 2
  }

  tags = {
    Name = "${local.name}-web"
  }
}

# タスク定義: Web のコンテナと ADOT Collector のサイドカーを 1 つのタスクに置く。
# サイズは ADR-0006 の見積りに合わせて 0.25 vCPU(256)・0.5 GB(512) にする。
# ロールは API のタスクと同じものを共有する。
resource "aws_ecs_task_definition" "web" {
  family                   = "${local.name}-web"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.ecs_execution.arn
  task_role_arn            = aws_iam_role.ecs_task.arn

  container_definitions = jsonencode([
    {
      name      = "web"
      image     = local.web_image
      essential = true

      portMappings = [
        {
          containerPort = 8080
          protocol      = "tcp"
        },
      ]

      # ログアウトで消す Cookie の名前。リスナーの設定と同じ値を渡し、食い違わないようにする。
      environment = [
        {
          name  = "AUTH_SESSION_COOKIE_NAME"
          value = local.oidc_authenticate.session_cookie_name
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
          "awslogs-stream-prefix" = "web"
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

resource "aws_ecs_service" "web" {
  name            = "${local.name}-web"
  cluster         = aws_ecs_cluster.this.id
  task_definition = aws_ecs_task_definition.web.arn
  desired_count   = var.web_desired_count
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = [for subnet in aws_subnet.private : subnet.id]
    security_groups  = [aws_security_group.web.id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.web.arn
    container_name   = "web"
    container_port   = 8080
  }

  # リスナーができてからサービスを作る。
  depends_on = [aws_lb_listener.https]
}
