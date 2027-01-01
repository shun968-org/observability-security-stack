# フロントエンド(React の SPA のビルド成果物)を置く S3 バケット。
# 直接は公開せず、CloudFront の OAC で読む(ADR-0002)。
resource "aws_s3_bucket" "frontend" {
  bucket        = local.frontend_bucket_name
  force_destroy = true

  tags = {
    Name = local.frontend_bucket_name
  }
}

# パブリックアクセスをすべてブロックする。
resource "aws_s3_bucket_public_access_block" "frontend" {
  bucket                  = aws_s3_bucket.frontend.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# 保存時の暗号化(SSE-S3)。
resource "aws_s3_bucket_server_side_encryption_configuration" "frontend" {
  bucket = aws_s3_bucket.frontend.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# バケットポリシー: この CloudFront のディストリビューションからの読み取りだけを許可する。
# 発行元をディストリビューションの ARN に絞る(混乱した代理問題への対策)。
data "aws_iam_policy_document" "frontend_bucket" {
  statement {
    sid       = "AllowCloudFrontOAC"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.frontend.arn}/*"]

    principals {
      type        = "Service"
      identifiers = ["cloudfront.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "AWS:SourceArn"
      values   = [aws_cloudfront_distribution.this.arn]
    }
  }
}

resource "aws_s3_bucket_policy" "frontend" {
  bucket = aws_s3_bucket.frontend.id
  policy = data.aws_iam_policy_document.frontend_bucket.json

  # パブリックアクセスのブロックより後にポリシーを付ける。
  depends_on = [aws_s3_bucket_public_access_block.frontend]
}

# Lambda のパッケージ(zip)と Collector の設定を置く S3 バケット。
# Lambda はこのバケットからパッケージを読む(ADR-0004)。
resource "aws_s3_bucket" "artifacts" {
  bucket        = local.artifacts_bucket_name
  force_destroy = true

  tags = {
    Name = local.artifacts_bucket_name
  }
}

resource "aws_s3_bucket_public_access_block" "artifacts" {
  bucket                  = aws_s3_bucket.artifacts.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "artifacts" {
  bucket = aws_s3_bucket.artifacts.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# Lambda のパッケージ。scripts/build-lambda.sh で作った zip をアップロードする。
resource "aws_s3_object" "lambda_package" {
  bucket = aws_s3_bucket.artifacts.id
  key    = "lambda/orders-api.zip"
  source = var.lambda_zip_path
  etag   = filemd5(var.lambda_zip_path)
}

# ADOT の Lambda レイヤーが読む Collector の設定。Terraform が中身を管理する。
resource "aws_s3_object" "collector_config" {
  bucket       = aws_s3_bucket.artifacts.id
  key          = "collector.yaml"
  content      = local.collector_config
  content_type = "application/yaml"
  etag         = md5(local.collector_config)
}
