# CloudFront に付ける AWS WAF の Web ACL。
# scope が CLOUDFRONT の Web ACL は us-east-1 で作る決まりなので、別名 provider を使う。
# マネージドルール(CommonRuleSet、AmazonIpReputationList、BotControlRuleSet)で
# よくある攻撃・評判の悪い IP・ボットをブロックし、レートベースルールで
# 1 つの送信元 IP からの集中アクセスをブロックする(ADR-0007、ADR-0008)。
# ルールは 4 つで、CloudFront の定額プラン Pro の枠(25 ルール)に収まる。
resource "aws_wafv2_web_acl" "this" {
  provider = aws.us_east_1

  name  = local.name
  scope = "CLOUDFRONT"

  default_action {
    allow {}
  }

  rule {
    name     = "AWSManagedRulesCommonRuleSet"
    priority = 1

    override_action {
      none {}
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
      sampled_requests_enabled   = true
    }
  }

  # Amazon IP reputation list: Amazon の脅威情報で、悪意ある活動をしていると
  # 判定された IP からのリクエストをブロックする(ADR-0008)。
  rule {
    name     = "AWSManagedRulesAmazonIpReputationList"
    priority = 2

    override_action {
      none {}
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
      sampled_requests_enabled   = true
    }
  }

  # Bot Control(common-level): 自ら名乗るボット(スクレイパー、検索エンジン、
  # 自動化ブラウザなど)を検出し、検証できないボットをブロックする(ADR-0008)。
  # common-level の指定は managed_rule_group_configs の inspection_level = "COMMON"。
  rule {
    name     = "AWSManagedRulesBotControlRuleSet"
    priority = 3

    override_action {
      none {}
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
      sampled_requests_enabled   = true
    }
  }

  # レートベースルール: 1 つの送信元 IP からのリクエストが、評価ウィンドウ(既定 5 分)で
  # limit 回を超えたらブロックする。評価は best-effort で、厳密な上限ではない(ADR-0007)。
  # マネージドルールの後に評価する(優先度 4)。
  rule {
    name     = "RateBasedByIp"
    priority = 4

    action {
      block {}
    }

    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit
        evaluation_window_sec = var.waf_rate_limit_evaluation_window_sec
        aggregate_key_type    = "IP"
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "rate-based-by-ip"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = local.name
    sampled_requests_enabled   = true
  }

  tags = {
    Name = local.name
  }
}

# WAF のログを CloudWatch Logs に出力する。
# ロググループの名前は aws-waf-logs- で始める必要がある。us-east-1 に作る。
# 保存料を抑えるため、保持期間は 7 日にする(ADR-0008)。
resource "aws_cloudwatch_log_group" "waf" {
  provider = aws.us_east_1

  name              = "aws-waf-logs-${local.name}"
  retention_in_days = 7
}

# ログ配信サービスがこのロググループに書き込めるようにするリソースポリシー。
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
      values   = [data.aws_caller_identity.current.account_id]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values = [
        "arn:aws:logs:us-east-1:${data.aws_caller_identity.current.account_id}:*",
      ]
    }
  }
}

resource "aws_cloudwatch_log_resource_policy" "waf" {
  provider = aws.us_east_1

  policy_name     = "${local.name}-waf-logs"
  policy_document = data.aws_iam_policy_document.waf_logs.json
}

resource "aws_wafv2_web_acl_logging_configuration" "this" {
  provider = aws.us_east_1

  resource_arn            = aws_wafv2_web_acl.this.arn
  log_destination_configs = [aws_cloudwatch_log_group.waf.arn]

  # ログを減らすため、ブロックしたリクエスト(BLOCK)だけを残し、それ以外
  # (ALLOW、COUNT、CAPTCHA、CHALLENGE)は CloudWatch Logs に送らない(ADR-0008)。
  # フィルタで落とした分は取り込みも保存も課金されない。
  logging_filter {
    default_behavior = "DROP"

    filter {
      behavior = "KEEP"

      condition {
        action_condition {
          action = "BLOCK"
        }
      }

      requirement = "MEETS_ALL"
    }
  }

  # 書き込み許可ができてからログ出力を有効にする。
  depends_on = [aws_cloudwatch_log_resource_policy.waf]
}
