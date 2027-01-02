# CloudWatch アラーム 13 本。値と目的は docs/abuse-and-cost.md の表と同じである(ADR-0008)。

# 1. リクエスト数。既定の 1,200 は、rate 5 rps × 300 秒の 80% に当たる。
# Count には WAF が止めた分も入る(検証 R16)ので、WAF が攻撃を止めている間も鳴る。
resource "aws_cloudwatch_metric_alarm" "api_requests" {
  alarm_name        = "${local.name}-api-requests"
  alarm_description = "API Gateway のリクエスト数がスロットリングの上限に近づいた"

  namespace   = "AWS/ApiGateway"
  metric_name = "Count"
  dimensions = {
    ApiName = aws_api_gateway_rest_api.this.name
    Stage   = aws_api_gateway_stage.this.stage_name
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.api_requests_alarm_threshold
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 2. 4XX。429 と WAF のブロックも含まれる(検証 R12、R16 の実測。公式ドキュメントには記載がない)。
resource "aws_cloudwatch_metric_alarm" "api_4xx" {
  alarm_name        = "${local.name}-api-4xx"
  alarm_description = "API Gateway の 4XX(認証エラーやスロットリング)が増えた"

  namespace   = "AWS/ApiGateway"
  metric_name = "4XXError"
  dimensions = {
    ApiName = aws_api_gateway_rest_api.this.name
    Stage   = aws_api_gateway_stage.this.stage_name
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.api_4xx_alarm_threshold
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 3. 5XX。Lambda のエラー、スロットル、タイムアウトで増える。
resource "aws_cloudwatch_metric_alarm" "api_5xx" {
  alarm_name        = "${local.name}-api-5xx"
  alarm_description = "API Gateway の 5XX(Lambda の障害など)が増えた"

  namespace   = "AWS/ApiGateway"
  metric_name = "5XXError"
  dimensions = {
    ApiName = aws_api_gateway_rest_api.this.name
    Stage   = aws_api_gateway_stage.this.stage_name
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 5
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 4・5. API と静的配信の Lambda の Throttles。予約同時実行数に達すると増える。
resource "aws_cloudwatch_metric_alarm" "lambda_throttles" {
  for_each = toset(["api", "static"])

  alarm_name        = "${local.name}-${each.key}-throttles"
  alarm_description = "Lambda(${each.key})が予約同時実行数に達してスロットルされた"

  namespace   = "AWS/Lambda"
  metric_name = "Throttles"
  dimensions = {
    FunctionName = local.function_names[each.key]
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 0
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 6. API の Lambda の同時実行。上限は DSQL への接続数の保護にもなっている。
resource "aws_cloudwatch_metric_alarm" "api_concurrency" {
  alarm_name        = "${local.name}-api-concurrency"
  alarm_description = "API の Lambda の同時実行が上限の目安(予約同時実行数)に達した"

  namespace   = "AWS/Lambda"
  metric_name = "ConcurrentExecutions"
  dimensions = {
    FunctionName = local.function_names.api
  }

  statistic           = "Maximum"
  period              = 60
  evaluation_periods  = 1
  comparison_operator = "GreaterThanOrEqualToThreshold"
  threshold           = var.lambda_reserved_concurrency
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 7. Aurora DSQL の DPU(1 時間の合計)。
resource "aws_cloudwatch_metric_alarm" "dsql_dpu" {
  alarm_name        = "${local.name}-dsql-dpu"
  alarm_description = "Aurora DSQL の DPU の使用量が大きい"

  namespace   = "AWS/AuroraDSQL"
  metric_name = "TotalDPU"
  dimensions = {
    ClusterId = aws_dsql_cluster.this.identifier
  }

  statistic           = "Sum"
  period              = 3600
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.dsql_dpu_alarm_threshold
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 8. Cognito のスロットリング。サインインとサインアップの急増に気づく。
# AWS/Cognito のメトリクスは、ユーザープールとアプリクライアントの組ごとに出る。
resource "aws_cloudwatch_metric_alarm" "cognito_throttles" {
  alarm_name        = "${local.name}-cognito-throttles"
  alarm_description = "Cognito のサインインかサインアップがスロットルされた"

  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 0
  treat_missing_data  = "notBreaching"

  metric_query {
    id          = "total"
    expression  = "FILL(signin, 0) + FILL(signup, 0)"
    label       = "サインインとサインアップのスロットル"
    return_data = true
  }

  dynamic "metric_query" {
    for_each = { signin = "SignInThrottles", signup = "SignUpThrottles" }

    content {
      id = metric_query.key

      metric {
        namespace   = "AWS/Cognito"
        metric_name = metric_query.value
        stat        = "Sum"
        period      = 300
        dimensions = {
          UserPool       = aws_cognito_user_pool.this.id
          UserPoolClient = aws_cognito_user_pool_client.spa.id
        }
      }
    }
  }

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 9. WAF のブロック数。リージョナルの Web ACL では Region のディメンションも要る。
resource "aws_cloudwatch_metric_alarm" "waf_blocked" {
  alarm_name        = "${local.name}-waf-blocked"
  alarm_description = "AWS WAF がブロックしたリクエストが多い"

  namespace   = "AWS/WAFV2"
  metric_name = "BlockedRequests"
  dimensions = {
    WebACL = local.name
    Region = data.aws_region.current.region
    Rule   = "ALL"
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.waf_blocked_alarm_threshold
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 10・11. 動的 IP 拒否リストの 2 つの Lambda のエラー(例外とタイムアウト)。
# 利用者のリクエストでは動かないので、API Gateway の 5XX には出ない(ADR-0010)。
resource "aws_cloudwatch_metric_alarm" "denylist_errors" {
  for_each = toset(["record-blocked", "sync-ipset"])

  alarm_name        = "${local.name}-${each.key}-errors"
  alarm_description = "動的 IP 拒否リストの Lambda(${each.key})が失敗した"

  namespace   = "AWS/Lambda"
  metric_name = "Errors"
  dimensions = {
    FunctionName = local.function_names[each.key]
  }

  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = 0
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 12. sync-ipset が動いていない。起動しなければ Errors も出ず、期限の切れた IP が拒否されたままになる。
# 5 分ごとに動くので、15 分に 1 回もなければ止まっている。データがないことを異常とみなす。
resource "aws_cloudwatch_metric_alarm" "sync_ipset_stopped" {
  alarm_name        = "${local.name}-sync-ipset-stopped"
  alarm_description = "動的 IP 拒否リストの同期(sync-ipset)が 15 分間動いていない"

  namespace   = "AWS/Lambda"
  metric_name = "Invocations"
  dimensions = {
    FunctionName = local.function_names["sync-ipset"]
  }

  # 5 分 × 3 回で見る。欠損データを breaching として扱っても、CloudWatch の評価範囲に
  # 古いデータが残っている場合はその値で評価されることがあるため、15 分 × 1 回にはしない。
  # https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/alarms-and-missing-data.html
  statistic           = "Sum"
  period              = 300
  evaluation_periods  = 3
  comparison_operator = "LessThanThreshold"
  threshold           = 1
  treat_missing_data  = "breaching"

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
  depends_on    = [aws_sns_topic_policy.alarms]
}

# 13. 概算料金。請求のメトリクスは us-east-1 にしかなく、アカウント全体の当月の累計である。
# 同じ月にほかの構成で使った分も含む。事前に請求アラートの有効化が要る(README)。
resource "aws_cloudwatch_metric_alarm" "estimated_charges" {
  provider = aws.us_east_1

  alarm_name        = "${local.name}-estimated-charges"
  alarm_description = "アカウント全体の当月の概算料金がしきい値を超えた"

  namespace   = "AWS/Billing"
  metric_name = "EstimatedCharges"
  dimensions = {
    Currency = "USD"
  }

  statistic           = "Maximum"
  period              = 21600
  evaluation_periods  = 1
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.estimated_charges_alarm_usd
  treat_missing_data  = "notBreaching"

  alarm_actions = [aws_sns_topic.billing.arn]
  ok_actions    = [aws_sns_topic.billing.arn]
  depends_on    = [aws_sns_topic_policy.billing]
}
