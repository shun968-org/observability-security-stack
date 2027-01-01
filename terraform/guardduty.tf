# GuardDuty の検知を有効にする。
resource "aws_guardduty_detector" "this" {
  enable = true

  tags = {
    Name = local.name
  }
}

# Lambda Protection: Lambda のネットワーク活動のログ(VPC の外の Lambda も含む)を分析する。
# GuardDuty の機能名は LAMBDA_NETWORK_LOGS である(ADR-0003)。
resource "aws_guardduty_detector_feature" "lambda_protection" {
  detector_id = aws_guardduty_detector.this.id
  name        = "LAMBDA_NETWORK_LOGS"
  status      = "ENABLED"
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
