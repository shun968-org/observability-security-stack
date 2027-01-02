# AWS Budgets(ADR-0008)。通知の仕組みで、課金を止める上限ではない。
# アカウント全体の費用を見るので、同じ月に使ったほかの構成の分も含む。
# 更新は 1 日に最大 3 回なので、急な増加は CloudWatch アラームで先に気づく。
locals {
  budgets = {
    monthly = {
      time_unit = "MONTHLY"
      limit     = var.monthly_budget_usd
      notifications = {
        actual-50    = { type = "ACTUAL", threshold = 50 }
        actual-80    = { type = "ACTUAL", threshold = 80 }
        actual-100   = { type = "ACTUAL", threshold = 100 }
        forecast-100 = { type = "FORECASTED", threshold = 100 }
      }
    }
    daily = {
      time_unit = "DAILY"
      limit     = var.daily_budget_usd
      notifications = {
        actual-100 = { type = "ACTUAL", threshold = 100 }
      }
    }
  }
}

resource "aws_budgets_budget" "this" {
  for_each = local.budgets

  name         = "${local.name}-${each.key}"
  budget_type  = "COST"
  limit_amount = tostring(each.value.limit)
  limit_unit   = "USD"
  time_unit    = each.value.time_unit

  dynamic "notification" {
    for_each = each.value.notifications

    content {
      comparison_operator        = "GREATER_THAN"
      threshold                  = notification.value.threshold
      threshold_type             = "PERCENTAGE"
      notification_type          = notification.value.type
      subscriber_sns_topic_arns  = [aws_sns_topic.alarms.arn]
      subscriber_email_addresses = var.budget_notification_emails
    }
  }

  depends_on = [aws_sns_topic_policy.alarms]
}
