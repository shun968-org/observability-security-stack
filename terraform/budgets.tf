# AWS Budgets: 月額の予算を決め、見込みを超えたらアラートを出す(ADR-0007)。
# Budgets は通知の仕組みで、課金を止める上限ではない。費用の上限は
# WAF のレートベースルール、Lambda の予約同時実行、CloudFront の定額プランで作る。
# 通知はアラームと同じ SNS トピックに送り、Slack に届ける。
# 予算と通知(アクションなし)は無料である。
resource "aws_budgets_budget" "monthly" {
  name         = "${local.name}-monthly"
  budget_type  = "COST"
  limit_amount = tostring(var.monthly_budget_usd)
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  # 実績が予算の 80% を超えたら通知する。
  notification {
    comparison_operator       = "GREATER_THAN"
    threshold                 = 80
    threshold_type            = "PERCENTAGE"
    notification_type         = "ACTUAL"
    subscriber_sns_topic_arns = [aws_sns_topic.alarms.arn]
  }

  # 実績が予算の 100% を超えたら通知する。
  notification {
    comparison_operator       = "GREATER_THAN"
    threshold                 = 100
    threshold_type            = "PERCENTAGE"
    notification_type         = "ACTUAL"
    subscriber_sns_topic_arns = [aws_sns_topic.alarms.arn]
  }

  # 予測が予算の 100% を超える見込みになったら通知する。
  notification {
    comparison_operator       = "GREATER_THAN"
    threshold                 = 100
    threshold_type            = "PERCENTAGE"
    notification_type         = "FORECASTED"
    subscriber_sns_topic_arns = [aws_sns_topic.alarms.arn]
  }

  tags = {
    Name = "${local.name}-monthly"
  }
}
