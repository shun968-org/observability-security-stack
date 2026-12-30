# backend は state の保存先を決める設定である。
# backend ブロックがないときは、ローカルの terraform.tfstate に保存される。
#
# bucket はここに書かない。バケット名は環境ごとに違い、backend ブロックでは
# variable やリソースの参照も使えないためである。
# init のときに -backend-config="bucket=<バケット名>" で渡す(partial configuration)。
#
# state を置くバケットは、このモジュールの外で先に作る(README の手順を参照)。
# ロックは S3 だけで完結する use_lockfile を使う(Terraform 1.10 以降)。
# 操作中だけ、state と同じ場所に <key>.tflock というオブジェクトが置かれる。
terraform {
  backend "s3" {
    key          = "terraform/terraform.tfstate"
    region       = "ap-northeast-1"
    encrypt      = true
    use_lockfile = true
  }
}
