provider "aws" {
  region = "ap-northeast-1"

  # この provider で作るすべてのリソースに共通のタグを付ける。
  default_tags {
    tags = {
      Project  = "observability-security-stack"
      Exercise = "terraform"
    }
  }
}

# Amazon Q Developer in chat applications(旧 AWS Chatbot)はグローバルサービスで、
# API のエンドポイントは us-east-2、us-west-2、eu-west-1、ap-southeast-1 にしかない。
# 東京にはないため、東京に最も近い ap-southeast-1 で呼ぶ。
# 購読する SNS トピックは東京のものを使ってよい(複数リージョンの SNS を 1 つの設定にできる)。
provider "aws" {
  alias  = "chatbot"
  region = "ap-southeast-1"

  default_tags {
    tags = {
      Project  = "observability-security-stack"
      Exercise = "terraform"
    }
  }
}
