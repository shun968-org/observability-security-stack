output "amp_workspace_endpoint" {
  description = "AMP のクエリ用エンドポイント。Grafana のデータソースに使う"
  value       = aws_prometheus_workspace.this.prometheus_endpoint
}

output "api_url" {
  description = "API の URL(CloudFront に付けたドメイン)"
  value       = "https://${var.domain_name}"
}

output "cloudfront_domain_name" {
  description = "CloudFront のディストリビューションのドメイン名"
  value       = aws_cloudfront_distribution.this.domain_name
}

output "dsql_endpoint" {
  description = "Aurora DSQL のパブリックエンドポイント(ホスト名)"
  value       = local.dsql_endpoint
}

output "frontend_bucket_name" {
  description = "フロントエンドの S3 バケット名。npm run build の成果物を sync する"
  value       = aws_s3_bucket.frontend.bucket
}

output "function_url" {
  description = "Lambda の Function URL(IAM 認証。CloudFront の OAC からだけ呼べる)"
  value       = aws_lambda_function_url.api.function_url
}

output "grafana_workspace_endpoint" {
  description = "AMG のワークスペースの URL"
  value       = aws_grafana_workspace.this.endpoint
}

output "guardduty_detector_id" {
  description = "GuardDuty の検知器の ID"
  value       = aws_guardduty_detector.this.id
}

output "lambda_artifacts_bucket_name" {
  description = "Lambda のパッケージと Collector の設定を置く S3 バケット名"
  value       = aws_s3_bucket.artifacts.bucket
}

output "lambda_function_name" {
  description = "API の Lambda 関数の名前"
  value       = aws_lambda_function.api.function_name
}

output "sns_alarms_topic_arn" {
  description = "アラームの通知の SNS トピック ARN"
  value       = aws_sns_topic.alarms.arn
}

output "sns_findings_topic_arn" {
  description = "脅威検知の通知の SNS トピック ARN"
  value       = aws_sns_topic.findings.arn
}

output "waf_web_acl_arn" {
  description = "CloudFront に付けた WAF の Web ACL の ARN(us-east-1)"
  value       = aws_wafv2_web_acl.this.arn
}
