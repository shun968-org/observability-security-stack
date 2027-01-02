# すべてのリソースは東京に置く。例外は下の 2 つの別名 provider だけである。
provider "aws" {
  region = "ap-northeast-1"

  default_tags {
    tags = local.tags
  }
}

# 請求のメトリクス(AWS/Billing)は us-east-1 にしか出ないので、概算料金のアラームと
# その通知の SNS トピックだけを置く。利用者の通信、データ、テレメトリは通らない(ADR-0008)。
provider "aws" {
  alias  = "us_east_1"
  region = "us-east-1"

  default_tags {
    tags = local.tags
  }
}

# Amazon Q Developer in chat applications(旧 AWS Chatbot)は東京にエンドポイントがない。
# Slack への通知だけは国外での処理を許容し、最も近い ap-southeast-1 で設定を作る(ADR-0005)。
provider "aws" {
  alias  = "chatbot"
  region = "ap-southeast-1"

  default_tags {
    tags = local.tags
  }
}
