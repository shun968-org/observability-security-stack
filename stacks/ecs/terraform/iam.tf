# --- ECS のタスク実行ロール ---
# ECS がイメージを取ったり、ログを CloudWatch Logs に書いたりするために使う。

data "aws_iam_policy_document" "ecs_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "ecs_execution" {
  name_prefix        = "${local.name}-execution-"
  assume_role_policy = data.aws_iam_policy_document.ecs_assume_role.json
}

resource "aws_iam_role_policy_attachment" "ecs_execution" {
  role       = aws_iam_role.ecs_execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

# --- タスクロール ---
# タスクの中のアプリと Collector が使う。Collector の sigv4auth は起動時に
# 認証情報を取りにいくため、権限がないと Collector が起動しない。

resource "aws_iam_role" "ecs_task" {
  name_prefix        = "${local.name}-task-"
  assume_role_policy = data.aws_iam_policy_document.ecs_assume_role.json
}

# AMP への書き込み(aps:RemoteWrite)。
resource "aws_iam_role_policy_attachment" "task_amp" {
  role       = aws_iam_role.ecs_task.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonPrometheusRemoteWriteAccess"
}

# X-Ray への送信。
resource "aws_iam_role_policy_attachment" "task_xray" {
  role       = aws_iam_role.ecs_task.name
  policy_arn = "arn:aws:iam::aws:policy/AWSXRayDaemonWriteAccess"
}

# DB のパスワードを Secrets Manager から取得する。
data "aws_iam_policy_document" "task_db_secret" {
  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = [aws_db_instance.this.master_user_secret[0].secret_arn]
  }
}

resource "aws_iam_role_policy" "task_db_secret" {
  name   = "db-secret"
  role   = aws_iam_role.ecs_task.id
  policy = data.aws_iam_policy_document.task_db_secret.json
}

# 招待メールを Amazon SES で送る。検証したドメインのアドレスからの送信だけを許す。
data "aws_iam_policy_document" "task_ses" {
  statement {
    actions   = ["ses:SendEmail"]
    resources = [aws_ses_domain_identity.this.arn]
  }
}

resource "aws_iam_role_policy" "task_ses" {
  name   = "ses-send-email"
  role   = aws_iam_role.ecs_task.id
  policy = data.aws_iam_policy_document.task_ses.json
}

# --- AMG(Managed Grafana)のロール ---
# Grafana が X-Ray、AMP、CloudWatch を読むために引き受ける。

data "aws_iam_policy_document" "grafana_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["grafana.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "grafana" {
  name_prefix        = "${local.name}-grafana-"
  assume_role_policy = data.aws_iam_policy_document.grafana_assume_role.json
}

resource "aws_iam_role_policy_attachment" "grafana_cloudwatch" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchReadOnlyAccess"
}

resource "aws_iam_role_policy_attachment" "grafana_xray" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/AWSXrayReadOnlyAccess"
}

resource "aws_iam_role_policy_attachment" "grafana_amp" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonPrometheusQueryAccess"
}

# --- 踏み台のロール ---
# Session Manager で踏み台につなぐために使う。

data "aws_iam_policy_document" "ec2_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "bastion" {
  name_prefix        = "${local.name}-bastion-"
  assume_role_policy = data.aws_iam_policy_document.ec2_assume_role.json
}

resource "aws_iam_role_policy_attachment" "bastion_ssm" {
  role       = aws_iam_role.bastion.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "bastion" {
  name_prefix = "${local.name}-bastion-"
  role        = aws_iam_role.bastion.name
}
