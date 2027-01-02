# 動的 IP 拒否リスト(ADR-0010)。
#   WAF のログ → サブスクリプションフィルタ → record-blocked → DynamoDB
#   EventBridge(5 分ごと) → sync-ipset → WAF の Deny IP セット

resource "aws_dynamodb_table" "waf_deny" {
  name         = "${local.name}-waf-deny"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "ip"

  attribute {
    name = "ip"
    type = "S"
  }

  # 期限が切れた記録は自動で消える。削除は遅れるので、Lambda でも期限を確かめる。
  ttl {
    attribute_name = "expiresAt"
    enabled        = true
  }
}

resource "aws_cloudwatch_log_subscription_filter" "waf_blocked" {
  name           = "${local.name}-record-blocked"
  log_group_name = aws_cloudwatch_log_group.waf.name
  # 拒否リストで止めた分は数えないので、関数にも渡さない。渡すと、攻撃のあいだ起動し続ける。
  filter_pattern  = "{ $.action = \"BLOCK\" && $.terminatingRuleId != \"${local.deny_rule_name}\" }"
  destination_arn = aws_lambda_function.this["record-blocked"].arn

  depends_on = [aws_lambda_permission.waf_logs]
}

resource "aws_lambda_permission" "waf_logs" {
  statement_id   = "AllowWafLogs"
  action         = "lambda:InvokeFunction"
  function_name  = aws_lambda_function.this["record-blocked"].function_name
  principal      = "logs.amazonaws.com"
  source_arn     = "${aws_cloudwatch_log_group.waf.arn}:*"
  source_account = local.account_id
}

resource "aws_cloudwatch_event_rule" "sync_ipset" {
  name                = "${local.name}-sync-ipset"
  description         = "拒否中の IP を WAF の IP セットに反映する"
  schedule_expression = "rate(5 minutes)"
}

resource "aws_cloudwatch_event_target" "sync_ipset" {
  rule = aws_cloudwatch_event_rule.sync_ipset.name
  arn  = aws_lambda_function.this["sync-ipset"].arn
}

resource "aws_lambda_permission" "sync_ipset" {
  statement_id  = "AllowSchedule"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.this["sync-ipset"].function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.sync_ipset.arn
}
