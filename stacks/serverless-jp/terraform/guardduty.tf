# GuardDuty の検知器。1 つのアカウントのリージョンごとに 1 つしか作れないので、
# ecs 構成や serverless 構成の検知器が残っていると失敗する(README の「準備」)。
resource "aws_guardduty_detector" "this" {
  enable = true
}

# Lambda Protection。VPC の外の Lambda も含めて、ネットワーク活動のログを分析する。
resource "aws_guardduty_detector_feature" "lambda_protection" {
  detector_id = aws_guardduty_detector.this.id
  name        = "LAMBDA_NETWORK_LOGS"
  status      = "ENABLED"
}

resource "aws_cloudwatch_event_rule" "guardduty" {
  name        = "${local.name}-guardduty-findings"
  description = "GuardDuty の検知結果を SNS に渡す"

  event_pattern = jsonencode({
    source      = ["aws.guardduty"]
    detail-type = ["GuardDuty Finding"]
  })
}

resource "aws_cloudwatch_event_target" "findings" {
  rule = aws_cloudwatch_event_rule.guardduty.name
  arn  = aws_sns_topic.findings.arn
}
