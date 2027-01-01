# API のコンテナイメージを置く ECR リポジトリ。
# タグはイミュータブルにする。同じタグのイメージを上書きできないので、
# push のたびに新しいタグ(バージョンなど)を付ける。
# スキャンは push 時の基本スキャン(無料)だけを有効にする。
# Amazon Inspector による継続的なスキャンは入れていない。
resource "aws_ecr_repository" "api" {
  name                 = "${local.name}-api"
  image_tag_mutability = "IMMUTABLE"
  force_delete         = true

  image_scanning_configuration {
    scan_on_push = true
  }

  tags = {
    Name = "${local.name}-api"
  }
}

# ライフサイクルポリシー: 古いイメージを消して保存料を抑える。
# - タグのないイメージは 7 日で消す。
# - タグ付きのイメージは、新しいものから数えて 11 個目以降を消す。
resource "aws_ecr_lifecycle_policy" "api" {
  repository = aws_ecr_repository.api.name

  policy = jsonencode({
    rules = [
      {
        rulePriority = 1
        description  = "Expire untagged images after 7 days"
        selection = {
          tagStatus   = "untagged"
          countType   = "sinceImagePushed"
          countUnit   = "days"
          countNumber = 7
        }
        action = {
          type = "expire"
        }
      },
      {
        rulePriority = 2
        description  = "Keep only the 10 most recent tagged images"
        selection = {
          tagStatus   = "any"
          countType   = "imageCountMoreThan"
          countNumber = 10
        }
        action = {
          type = "expire"
        }
      },
    ]
  })
}

# ADOT Collector のイメージは public.ecr.aws にあり、NAT Gateway のない構成では
# タスクから直接は取れない。プルスルーキャッシュで自分の ECR に取り込む。
# 取り込みは ECR のサービスが行うため、タスクにインターネットへの経路は要らない。
resource "aws_ecr_pull_through_cache_rule" "ecr_public" {
  ecr_repository_prefix = "ecr-public"
  upstream_registry_url = "public.ecr.aws"
}
