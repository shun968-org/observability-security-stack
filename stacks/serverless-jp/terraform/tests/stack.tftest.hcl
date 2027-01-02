# AWS に接続しないテスト。provider をすべてモックに替え、変数と式の評価、
# 国内限定(ADR-0002、ADR-0009)と費用の上限(ADR-0008)の設定が崩れていないことを確かめる。
# 実行: terraform init -backend=false && terraform test
mock_provider "aws" {
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "111122223333" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_iam_policy_document" {
    defaults = { json = "{}" }
  }
}

mock_provider "aws" {
  alias = "us_east_1"
  mock_data "aws_iam_policy_document" {
    defaults = { json = "{}" }
  }
}

mock_provider "aws" {
  alias = "chatbot"
}

# 証明書の検証レコードは for_each の鍵になるので、plan の時点で値が要る。
override_resource {
  target          = aws_acm_certificate.this
  override_during = plan
  values = {
    domain_validation_options = [{
      domain_name           = "jp.example.link"
      resource_record_name  = "_x.jp.example.link"
      resource_record_type  = "CNAME"
      resource_record_value = "_y.example.link"
    }]
  }
}

variables {
  hosted_zone_name = "example.link"
  slack_team_id    = "T0000000000"
  slack_channel_id = "C0000000000"
  lambda_dist_dir  = "tests/fixtures"
}

run "domestic_only" {
  command = plan

  assert {
    condition = (
      aws_api_gateway_rest_api.this.endpoint_configuration[0].types[0] == "REGIONAL" &&
      aws_api_gateway_domain_name.this.endpoint_configuration[0].types[0] == "REGIONAL"
    )
    error_message = "API Gateway は REGIONAL にする。既定のエッジ最適化は CloudFront を通る。"
  }

  assert {
    condition     = aws_wafv2_web_acl.this.scope == "REGIONAL"
    error_message = "WAF のスコープは REGIONAL にする。"
  }

  assert {
    condition     = aws_api_gateway_rest_api.this.disable_execute_api_endpoint
    error_message = "入口は独自ドメインの 1 つに絞る。"
  }
}

run "access_is_closed_by_default" {
  command = plan

  assert {
    condition     = aws_api_gateway_method.this["api"].authorization == "COGNITO_USER_POOLS"
    error_message = "API のルートには Cognito オーサライザーを付ける。"
  }

  assert {
    condition     = aws_cognito_user_pool.this.admin_create_user_config[0].allow_admin_create_user_only
    error_message = "セルフサインアップは無効にする。"
  }

  assert {
    condition     = aws_cognito_user_pool_client.spa.explicit_auth_flows == toset(["ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH"])
    error_message = "パスワードを送る認証フローを許可しない。"
  }

  assert {
    condition     = !contains(aws_cognito_user_pool_client.spa.write_attributes, "email") && length(aws_cognito_user_pool_client.spa.write_attributes) > 0
    error_message = "利用者に email を書き換えさせない。空にすると、すべての属性を書ける。"
  }

  assert {
    condition     = alltrue([for b in aws_s3_bucket_public_access_block.this : b.block_public_acls && b.block_public_policy && b.ignore_public_acls && b.restrict_public_buckets])
    error_message = "S3 バケットは公開しない。"
  }
}

run "cost_guardrails" {
  command = plan

  assert {
    condition     = alltrue([for f in ["api", "static"] : aws_lambda_function.this[f].reserved_concurrent_executions == 5])
    error_message = "利用者のリクエストで動く Lambda には、予約同時実行数を付ける。"
  }

  assert {
    condition     = alltrue([for s in aws_api_gateway_method_settings.this : s.settings[0].throttling_rate_limit == 5 && !s.settings[0].data_trace_enabled])
    error_message = "すべてのルートにスロットリングを付け、本文をログに出さない。"
  }

  assert {
    condition = { for r in aws_wafv2_web_acl.this.rule : r.priority => r.name } == {
      "0" = "AllowIpSet"
      "1" = "DenyIpSet"
      "2" = "RateBasedByIp"
      "3" = "AWSManagedRulesCommonRuleSet"
      "4" = "AWSManagedRulesAmazonIpReputationList"
      "5" = "AWSManagedRulesAnonymousIpList"
      "6" = "AWSManagedRulesBotControlRuleSet"
    }
    error_message = "WAF のルールの順番が ADR-0009 と違う。"
  }

  assert {
    condition     = toset(flatten([for c in one(one(aws_wafv2_web_acl_logging_configuration.this.logging_filter).filter).condition : c.action_condition[*].action])) == toset(["BLOCK"])
    error_message = "WAF のログは、既定ではブロックしたリクエストだけを残す。"
  }

  assert {
    condition     = length(aws_grafana_workspace.this) == 1 && jsondecode(aws_grafana_workspace.this[0].configuration).plugins.pluginAdminEnabled
    error_message = "Grafana は既定で作り、X-Ray のプラグインを入れられるようにする。"
  }
}

run "denylist_is_watched" {
  command = plan

  assert {
    condition = alltrue([
      for f in ["record-blocked", "sync-ipset"] :
      aws_cloudwatch_metric_alarm.denylist_errors[f].metric_name == "Errors" &&
      aws_cloudwatch_metric_alarm.denylist_errors[f].dimensions.FunctionName == aws_lambda_function.this[f].function_name &&
      aws_cloudwatch_metric_alarm.denylist_errors[f].threshold == 0 &&
      length(aws_cloudwatch_metric_alarm.denylist_errors[f].alarm_actions) == 1
    ])
    error_message = "動的 IP 拒否リストの Lambda の失敗を通知する。"
  }

  assert {
    condition     = strcontains(aws_cloudwatch_log_subscription_filter.waf_blocked.filter_pattern, "$.terminatingRuleId != \"DenyIpSet\"")
    error_message = "拒否リストで止めた分は record-blocked に渡さない。攻撃のあいだ関数を起動し続けてしまう。"
  }

  assert {
    condition     = aws_cloudwatch_metric_alarm.sync_ipset_stopped.period == 300 && aws_cloudwatch_metric_alarm.sync_ipset_stopped.evaluation_periods == 3
    error_message = "15 分の停止は、5 分 × 3 回で見る。15 分 × 1 回にすると、評価範囲に残る古いデータで OK と判定され続ける。"
  }

  assert {
    condition     = aws_cloudwatch_metric_alarm.sync_ipset_stopped.treat_missing_data == "breaching"
    error_message = "sync-ipset が起動しないとメトリクスが出ないので、データなしを異常とみなす。"
  }
}

run "waf_block_is_distinguishable" {
  command = plan

  assert {
    condition = (
      aws_api_gateway_gateway_response.waf_blocked.response_type == "WAF_FILTERED" &&
      aws_api_gateway_gateway_response.waf_blocked.status_code == "403" &&
      jsondecode(aws_api_gateway_gateway_response.waf_blocked.response_templates["application/json"]).code == "WAF_BLOCKED"
    )
    error_message = "SPA が WAF の 403 を見分けるコードを返す。"
  }
}

run "options" {
  command = plan

  variables {
    enable_grafana             = false
    waf_managed_rules_mode     = "count"
    budget_notification_emails = ["admin@example.com"]

    enable_lambda_reserved_concurrency = false
  }

  assert {
    condition     = alltrue([for f in aws_lambda_function.this : f.reserved_concurrent_executions == -1])
    error_message = "enable_lambda_reserved_concurrency = false なら同時実行を予約しない。"
  }

  assert {
    condition     = toset(flatten([for c in one(one(aws_wafv2_web_acl_logging_configuration.this.logging_filter).filter).condition : c.action_condition[*].action])) == toset(["BLOCK", "COUNT"])
    error_message = "count のあいだは、誤検知を追えるように COUNT もログに残す。"
  }

  assert {
    condition     = length(aws_grafana_workspace.this) == 0 && length(aws_iam_role.grafana) == 0 && output.grafana_workspace_endpoint == null
    error_message = "enable_grafana = false なら Grafana 関連を作らない。"
  }

  assert {
    condition     = alltrue([for r in aws_wafv2_web_acl.this.rule : length(r.override_action[0].count) == 1 if startswith(r.name, "AWSManagedRules")])
    error_message = "count ではマネージドルールがブロックしない。"
  }
}

run "rejects_wrong_mode" {
  command = plan

  variables {
    waf_managed_rules_mode = "off"
  }

  expect_failures = [var.waf_managed_rules_mode]
}
