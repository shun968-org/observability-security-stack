# state の保存先。バケット名は環境ごとに違い、backend ブロックでは variable を使えないので、
# init のときに -backend-config="bucket=<バケット名>" で渡す(partial configuration)。
#
# key は ecs 構成と serverless 構成のどちらとも重ならない。同じバケットを使ってよい。
# ロックは S3 だけで完結する use_lockfile を使う(Terraform 1.10 以降)。
terraform {
  backend "s3" {
    key          = "serverless-jp/terraform.tfstate"
    region       = "ap-northeast-1"
    encrypt      = true
    use_lockfile = true
  }
}
