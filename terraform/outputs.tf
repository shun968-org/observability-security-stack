output "alb_dns_name" {
  description = "ALB の DNS 名。API の入口である"
  value       = aws_lb.this.dns_name
}

output "amp_workspace_endpoint" {
  description = "AMP のクエリ用エンドポイント。Grafana のデータソースに使う"
  value       = aws_prometheus_workspace.this.prometheus_endpoint
}

output "api_image" {
  description = "タスクに指定した API のコンテナイメージ"
  value       = local.api_image
}

output "api_url" {
  description = "API の URL(ALB に付けたドメイン)"
  value       = "https://${var.domain_name}"
}

output "bastion_instance_id" {
  description = "踏み台の EC2 インスタンス ID(踏み台がないときは null)"

  # one() は要素が 0 個のリストを null に、1 個のリストをその要素に変える。
  # count で作ったリソースを output に出すときの定番である。
  value = one(aws_instance.bastion[*].id)
}

output "collector_image" {
  description = "タスクに指定した ADOT Collector のコンテナイメージ"
  value       = local.collector_image
}

output "db_endpoint" {
  description = "RDS for PostgreSQL の接続先(ホスト:ポート)"
  value       = aws_db_instance.this.endpoint
}

output "db_master_secret_arn" {
  description = "RDS が管理するマスターユーザーのパスワードのシークレット ARN"
  value       = aws_db_instance.this.master_user_secret[0].secret_arn
}

output "grafana_workspace_endpoint" {
  description = "AMG のワークスペースの URL"
  value       = aws_grafana_workspace.this.endpoint
}

output "guardduty_detector_id" {
  description = "GuardDuty の検知器の ID"
  value       = aws_guardduty_detector.this.id
}

output "local_port" {
  description = "ポート転送で手元の PC に開くポート番号"
  value       = var.local_port
}

output "private_subnet_ids" {
  description = "プライベートサブネットの ID(2 つの AZ)"
  value       = [for subnet in aws_subnet.private : subnet.id]
}

output "sns_alarms_topic_arn" {
  description = "アラームの通知の SNS トピック ARN"
  value       = aws_sns_topic.alarms.arn
}

output "sns_findings_topic_arn" {
  description = "脅威検知の通知の SNS トピック ARN"
  value       = aws_sns_topic.findings.arn
}

output "ssm_port_forward_command" {
  description = "手元の PC でそのまま実行できるポート転送開始コマンド(踏み台がないときは null)"
  value = var.bastion_enabled ? join(" ", [
    "aws ssm start-session",
    "--region ${data.aws_region.current.region}",
    "--target ${aws_instance.bastion[0].id}",
    "--document-name AWS-StartPortForwardingSessionToRemoteHost",
    "--parameters '${jsonencode({
      host            = [aws_db_instance.this.address]
      portNumber      = [tostring(aws_db_instance.this.port)]
      localPortNumber = [tostring(var.local_port)]
    })}'",
  ]) : null
}

output "vpc_id" {
  description = "VPC の ID"
  value       = aws_vpc.this.id
}

output "waf_web_acl_arn" {
  description = "ALB に付けた WAF の Web ACL の ARN"
  value       = aws_wafv2_web_acl.this.arn
}

output "web_image" {
  description = "タスクに指定した Web のコンテナイメージ"
  value       = local.web_image
}
