# API Gateway のステージに付けるリージョナル AWS WAF(東京)。ルールの順番と値は
# ADR-0009 と docs/abuse-and-cost.md のとおり。
#
# サンプリングしたリクエストはパスとヘッダーを伏せられないので、残さない
# (ユーザ管理の API のパスには email が入る)。

# 許可リスト。入れた IP は、以降のルールをすべて飛ばす。管理用の最小限だけにする。
resource "aws_wafv2_ip_set" "allow" {
  for_each = { IPV4 = var.waf_allowed_ipv4_cidrs, IPV6 = var.waf_allowed_ipv6_cidrs }

  name               = "${local.name}-allow-${lower(each.key)}"
  scope              = "REGIONAL"
  ip_address_version = each.key
  addresses          = each.value
}

# 動的な拒否リスト。中身は sync-ipset の Lambda が 5 分ごとに置き換える(ADR-0010)ので、
# Terraform は箱だけを作り、中身の変化を差分とみなさない。
resource "aws_wafv2_ip_set" "deny" {
  for_each = toset(["IPV4", "IPV6"])

  name               = "${local.name}-deny-${lower(each.key)}"
  scope              = "REGIONAL"
  ip_address_version = each.key
  addresses          = []

  lifecycle {
    ignore_changes = [addresses]
  }
}

resource "aws_wafv2_web_acl" "this" {
  name  = local.name
  scope = "REGIONAL"

  default_action {
    allow {}
  }

  # 優先度 0: 許可リスト。
  rule {
    name     = "AllowIpSet"
    priority = 0

    action {
      allow {}
    }

    statement {
      or_statement {
        dynamic "statement" {
          for_each = aws_wafv2_ip_set.allow
          content {
            ip_set_reference_statement {
              arn = statement.value.arn
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "allow-ip-set"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 1: 動的な拒否リスト。
  rule {
    name     = local.deny_rule_name
    priority = 1

    action {
      block {}
    }

    statement {
      or_statement {
        dynamic "statement" {
          for_each = aws_wafv2_ip_set.deny
          content {
            ip_set_reference_statement {
              arn = statement.value.arn
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "deny-ip-set"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 2: 1 つの送信元 IP からの集中を止める。厳密な上限ではない。
  rule {
    name     = "RateBasedByIp"
    priority = 2

    action {
      block {}
    }

    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit
        evaluation_window_sec = 300
        aggregate_key_type    = "IP"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-based-by-ip"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 3: よくある攻撃。8 KB を超える本文もブロックする。
  rule {
    name     = "AWSManagedRulesCommonRuleSet"
    priority = 3

    override_action {
      dynamic "none" {
        for_each = var.waf_managed_rules_mode == "block" ? [1] : []
        content {}
      }
      dynamic "count" {
        for_each = var.waf_managed_rules_mode == "count" ? [1] : []
        content {}
      }
    }

    statement {
      managed_rule_group_statement {
        name        = "AWSManagedRulesCommonRuleSet"
        vendor_name = "AWS"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "common-rule-set"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 4: Amazon の脅威情報で評判の悪い IP。
  rule {
    name     = "AWSManagedRulesAmazonIpReputationList"
    priority = 4

    override_action {
      dynamic "none" {
        for_each = var.waf_managed_rules_mode == "block" ? [1] : []
        content {}
      }
      dynamic "count" {
        for_each = var.waf_managed_rules_mode == "count" ? [1] : []
        content {}
      }
    }

    statement {
      managed_rule_group_statement {
        name        = "AWSManagedRulesAmazonIpReputationList"
        vendor_name = "AWS"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "amazon-ip-reputation-list"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 5: Tor、プロキシ、VPN、ホスティング事業者の IP。
  rule {
    name     = "AWSManagedRulesAnonymousIpList"
    priority = 5

    override_action {
      dynamic "none" {
        for_each = var.waf_managed_rules_mode == "block" ? [1] : []
        content {}
      }
      dynamic "count" {
        for_each = var.waf_managed_rules_mode == "count" ? [1] : []
        content {}
      }
    }

    statement {
      managed_rule_group_statement {
        name        = "AWSManagedRulesAnonymousIpList"
        vendor_name = "AWS"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "anonymous-ip-list"
      sampled_requests_enabled   = false
    }
  }

  # 優先度 6: 名乗るボット。curl などの HTTP ライブラリもブロックする。
  rule {
    name     = "AWSManagedRulesBotControlRuleSet"
    priority = 6

    override_action {
      dynamic "none" {
        for_each = var.waf_managed_rules_mode == "block" ? [1] : []
        content {}
      }
      dynamic "count" {
        for_each = var.waf_managed_rules_mode == "count" ? [1] : []
        content {}
      }
    }

    statement {
      managed_rule_group_statement {
        name        = "AWSManagedRulesBotControlRuleSet"
        vendor_name = "AWS"

        managed_rule_group_configs {
          aws_managed_rules_bot_control_rule_set {
            inspection_level = "COMMON"
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "bot-control-common"
      sampled_requests_enabled   = false
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = local.name
    sampled_requests_enabled   = false
  }
}

resource "aws_wafv2_web_acl_association" "api" {
  resource_arn = aws_api_gateway_stage.this.arn
  web_acl_arn  = aws_wafv2_web_acl.this.arn
}

# --- ログ ---

# WAF のログのロググループは、名前を aws-waf-logs- で始める決まりである。
resource "aws_cloudwatch_log_group" "waf" {
  name              = "aws-waf-logs-${local.name}"
  retention_in_days = 7
}

data "aws_iam_policy_document" "waf_logs" {
  statement {
    sid       = "AllowWafLogDelivery"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.waf.arn}:*"]

    principals {
      type        = "Service"
      identifiers = ["delivery.logs.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = ["arn:aws:logs:${data.aws_region.current.region}:${local.account_id}:*"]
    }
  }
}

resource "aws_cloudwatch_log_resource_policy" "waf" {
  policy_name     = "${local.name}-waf-logs"
  policy_document = data.aws_iam_policy_document.waf_logs.json
}

resource "aws_wafv2_web_acl_logging_configuration" "this" {
  resource_arn            = aws_wafv2_web_acl.this.arn
  log_destination_configs = [aws_cloudwatch_log_group.waf.arn]

  # ブロックしたリクエストだけを残し、ログの量を抑える。
  # count のあいだは、どのルールがどのリクエストに当たったかを追えるように COUNT も残す。
  logging_filter {
    default_behavior = "DROP"

    filter {
      behavior    = "KEEP"
      requirement = "MEETS_ANY"

      dynamic "condition" {
        for_each = var.waf_managed_rules_mode == "count" ? ["BLOCK", "COUNT"] : ["BLOCK"]
        content {
          action_condition {
            action = condition.value
          }
        }
      }
    }
  }

  # トークンと Cookie を伏せる。パスとクエリにも email などが入りうるので伏せる。
  redacted_fields {
    single_header {
      name = "authorization"
    }
  }
  redacted_fields {
    single_header {
      name = "cookie"
    }
  }
  redacted_fields {
    uri_path {}
  }
  redacted_fields {
    query_string {}
  }

  depends_on = [aws_cloudwatch_log_resource_policy.waf]
}
