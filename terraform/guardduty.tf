# GuardDuty の検知を有効にする。CloudTrail、VPC フローログ、DNS のログを
# 自分で集めなくても分析する。
resource "aws_guardduty_detector" "this" {
  enable = true

  tags = {
    Name = local.name
  }
}

# ランタイム監視: タスクの中で何が起きたかを見る。
# ECS on Fargate のエージェントの管理を有効にすると、GuardDuty がサイドカーを
# 自動で足し、専用の VPC エンドポイントも自動で作る。
resource "aws_guardduty_detector_feature" "runtime_monitoring" {
  detector_id = aws_guardduty_detector.this.id
  name        = "RUNTIME_MONITORING"
  status      = "ENABLED"

  additional_configuration {
    name   = "ECS_FARGATE_AGENT_MANAGEMENT"
    status = "ENABLED"
  }
}

# GuardDuty の検知結果を拾い、SNS へ渡す EventBridge のルール。
resource "aws_cloudwatch_event_rule" "guardduty" {
  name        = "${local.name}-guardduty-findings"
  description = "GuardDuty の検知結果を SNS に渡す"

  event_pattern = jsonencode({
    source      = ["aws.guardduty"]
    detail-type = ["GuardDuty Finding"]
  })

  tags = {
    Name = "${local.name}-guardduty-findings"
  }
}

resource "aws_cloudwatch_event_target" "findings" {
  rule = aws_cloudwatch_event_rule.guardduty.name
  arn  = aws_sns_topic.findings.arn
}
