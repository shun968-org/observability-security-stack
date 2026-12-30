# API のコンテナイメージを置く ECR リポジトリ。
resource "aws_ecr_repository" "api" {
  name                 = "${local.name}-api"
  image_tag_mutability = "MUTABLE"
  force_delete         = true

  image_scanning_configuration {
    scan_on_push = true
  }

  tags = {
    Name = "${local.name}-api"
  }
}

# ADOT Collector のイメージは public.ecr.aws にあり、NAT Gateway のない構成では
# タスクから直接は取れない。プルスルーキャッシュで自分の ECR に取り込む。
# 取り込みは ECR のサービスが行うため、タスクにインターネットへの経路は要らない。
resource "aws_ecr_pull_through_cache_rule" "ecr_public" {
  ecr_repository_prefix = "ecr-public"
  upstream_registry_url = "public.ecr.aws"
}
