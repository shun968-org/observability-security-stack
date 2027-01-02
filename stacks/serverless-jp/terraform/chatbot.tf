# Slack への通知(ADR-0005)。Amazon Q Developer in chat applications は東京にないので、
# 通知の文面だけは国外で処理される。通知に DB の中身や個人情報は入らない。
data "aws_iam_policy_document" "chatbot_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["chatbot.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "chatbot" {
  name_prefix        = "${local.name}-chatbot-"
  assume_role_policy = data.aws_iam_policy_document.chatbot_assume_role.json
}

# アラームの通知にグラフを添えるための読み取りだけを許可する。
data "aws_iam_policy_document" "chatbot" {
  statement {
    actions = [
      "cloudwatch:Describe*",
      "cloudwatch:Get*",
      "cloudwatch:List*",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role_policy" "chatbot" {
  name   = "notifications-only"
  role   = aws_iam_role.chatbot.id
  policy = data.aws_iam_policy_document.chatbot.json
}

resource "aws_chatbot_slack_channel_configuration" "this" {
  provider = aws.chatbot

  configuration_name = "${local.name}-alarms"
  iam_role_arn       = aws_iam_role.chatbot.arn
  slack_team_id      = var.slack_team_id
  slack_channel_id   = var.slack_channel_id

  sns_topic_arns = [
    aws_sns_topic.alarms.arn,
    aws_sns_topic.billing.arn,
    aws_sns_topic.findings.arn,
  ]

  # 省略すると AdministratorAccess になるので、チャンネルからの操作を読み取りに絞る。
  guardrail_policy_arns = ["arn:aws:iam::aws:policy/CloudWatchReadOnlyAccess"]
}
