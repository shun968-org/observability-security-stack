# Lambda のエラー: 関数がエラーを返したら ALARM にする。
resource "aws_cloudwatch_metric_alarm" "lambda_errors" {
  alarm_name        = "${local.name}-lambda-errors"
  alarm_description = "API の Lambda がエラーを返した"

  namespace   = "AWS/Lambda"
  metric_name = "Errors"
  dimensions = {
    FunctionName = aws_lambda_function.api.function_name
  }

  statistic           = "Sum"
  period              = 60
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 0

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# Lambda のスロットル: 同時実行数の上限で呼び出しが抑えられたら ALARM にする。
resource "aws_cloudwatch_metric_alarm" "lambda_throttles" {
  alarm_name        = "${local.name}-lambda-throttles"
  alarm_description = "API の Lambda がスロットルされた"

  namespace   = "AWS/Lambda"
  metric_name = "Throttles"
  dimensions = {
    FunctionName = aws_lambda_function.api.function_name
  }

  statistic           = "Sum"
  period              = 60
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 0

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# CloudFront のリクエスト数: 5 分間の合計が普段より大きくなったら ALARM にする。
# CloudFront のメトリクスは us-east-1 に出るため、別名 provider を使う(ADR-0007)。
resource "aws_cloudwatch_metric_alarm" "cloudfront_requests" {
  provider = aws.us_east_1

  alarm_name        = "${local.name}-cloudfront-requests"
  alarm_description = "CloudFront のリクエスト数が大きい(大量アクセスの可能性)"

  namespace   = "AWS/CloudFront"
  metric_name = "Requests"
  dimensions = {
    DistributionId = aws_cloudfront_distribution.this.id
    Region         = "Global"
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.cloudfront_requests_alarm_threshold

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# CloudFront の 4xx エラー率: ブロックや不正なリクエストが増えたら ALARM にする。
resource "aws_cloudwatch_metric_alarm" "cloudfront_4xx_error_rate" {
  provider = aws.us_east_1

  alarm_name        = "${local.name}-cloudfront-4xx-error-rate"
  alarm_description = "CloudFront の 4xx エラー率が高い"

  namespace   = "AWS/CloudFront"
  metric_name = "4xxErrorRate"
  dimensions = {
    DistributionId = aws_cloudfront_distribution.this.id
    Region         = "Global"
  }

  statistic           = "Average"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.cloudfront_4xx_error_rate_threshold

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# CloudFront の 5xx エラー率: オリジンの障害やスロットルで 5xx が増えたら ALARM にする。
resource "aws_cloudwatch_metric_alarm" "cloudfront_5xx_error_rate" {
  provider = aws.us_east_1

  alarm_name        = "${local.name}-cloudfront-5xx-error-rate"
  alarm_description = "CloudFront の 5xx エラー率が高い"

  namespace   = "AWS/CloudFront"
  metric_name = "5xxErrorRate"
  dimensions = {
    DistributionId = aws_cloudfront_distribution.this.id
    Region         = "Global"
  }

  statistic           = "Average"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.cloudfront_5xx_error_rate_threshold

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# AWS WAF の BlockedRequests: ルールでブロックされたリクエストが増えたら ALARM にする。
# CloudFront に付ける WAF のメトリクスは us-east-1 に出る。WebACL のディメンションは
# visibility_config の metric_name(local.name)、Rule の "ALL" は Web ACL の全ルールの合計である。
resource "aws_cloudwatch_metric_alarm" "waf_blocked_requests" {
  provider = aws.us_east_1

  alarm_name        = "${local.name}-waf-blocked-requests"
  alarm_description = "AWS WAF がブロックしたリクエストが多い"

  namespace   = "AWS/WAFV2"
  metric_name = "BlockedRequests"
  dimensions = {
    WebACL = local.name
    Rule   = "ALL"
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.waf_blocked_requests_alarm_threshold

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}

# Aurora DSQL の TotalDPU: DPU の使用量が普段より大きくなったら ALARM にする。
# メトリクスは AWS/AuroraDSQL の TotalDPU、ディメンションは ClusterId(公式ドキュメント)。
# しきい値は検証の規模に合わせた仮の値である。費用の目安は terraform/README.md を見て決める。
resource "aws_cloudwatch_metric_alarm" "dsql_total_dpu" {
  alarm_name        = "${local.name}-dsql-total-dpu"
  alarm_description = "Aurora DSQL の DPU の使用量が大きい"

  namespace   = "AWS/AuroraDSQL"
  metric_name = "TotalDPU"
  dimensions = {
    ClusterId = aws_dsql_cluster.this.identifier
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.dsql_dpu_alarm_threshold

  treat_missing_data = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]

  depends_on = [aws_sns_topic_policy.alarms]
}
