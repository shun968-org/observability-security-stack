# アラームの通知を受け取るトピック。CloudWatch がここに発行し、
# Amazon Q Developer in chat applications が購読して Slack に流す。
resource "aws_sns_topic" "alarms" {
  name = "${local.name}-alarms"
}

# トピックポリシー: CloudWatch アラームからの発行を許可する。
# 発行元を自アカウントのアラームに絞る(混乱した代理問題への対策)。
data "aws_iam_policy_document" "alarms_topic" {
  statement {
    sid       = "AllowCloudWatchAlarms"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]

    principals {
      type        = "Service"
      identifiers = ["cloudwatch.amazonaws.com"]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values = [
        "arn:aws:cloudwatch:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:alarm:*",
      ]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }

  # AWS Budgets の通知もこのトピックに発行する(ADR-0007)。
  # 発行元を自アカウントの予算に絞る(公式ドキュメントの条件と同じ)。
  statement {
    sid       = "AllowBudgets"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]

    principals {
      type        = "Service"
      identifiers = ["budgets.amazonaws.com"]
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
        "arn:aws:budgets::${data.aws_caller_identity.current.account_id}:*",
      ]
    }
  }
}

resource "aws_sns_topic_policy" "alarms" {
  arn    = aws_sns_topic.alarms.arn
  policy = data.aws_iam_policy_document.alarms_topic.json
}

# 脅威検知(GuardDuty の検知結果)を受け取るトピック。
# EventBridge のルールがここに発行し、Slack に流す。
resource "aws_sns_topic" "findings" {
  name = "${local.name}-findings"
}

# トピックポリシー: この EventBridge のルールからの発行だけを許可する。
data "aws_iam_policy_document" "findings_topic" {
  statement {
    sid       = "AllowEventBridgeRule"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.findings.arn]

    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }

    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.guardduty.arn]
    }
  }
}

resource "aws_sns_topic_policy" "findings" {
  arn    = aws_sns_topic.findings.arn
  policy = data.aws_iam_policy_document.findings_topic.json
}
