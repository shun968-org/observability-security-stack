# ADR-0004: Lambda は S3 の zip でデプロイし、Collector の設定も S3 に置く

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0001](0001-use-lambda-and-dsql.md)、[ADR-0003](0003-send-lambda-telemetry-with-adot-layer.md)、[design.md](../design.md)(要件が緩い構成)

## コンテキスト

API は AWS Lambda(`provided.al2023`、arm64)で動かす(ADR-0001)。Go のバイナリは約 8 MB で、
コンテナイメージ(ECR)にしなくても Lambda のパッケージ上限(直接アップロード 50 MB、S3 経由 250 MB)に収まる。
ecs 構成では ECS のコンテナイメージを ECR に push したが、serverless 構成には ECR のリポジトリもイメージのビルドも要らない。

また、ADOT の Lambda レイヤーは Collector の設定を `OPENTELEMETRY_COLLECTOR_CONFIG_URI` で受け取る(ADR-0003)。
設定には AMP のワークスペース ID が入るため、ワークスペースを作る Terraform の後でなければ確定しない。
設定を zip に入れると、`terraform apply` のたびに zip を作り直すことになる。

| 観点 | S3 の zip(採用) | ECR のコンテナイメージ |
| --- | --- | --- |
| 用意する部品 | S3 バケット 1 つ | ECR のリポジトリ、Dockerfile、イメージのライフサイクル |
| ビルド | `scripts/build-lambda.sh` で zip を作る | マルチステージの Docker ビルド |
| 設定の更新 | S3 のオブジェクトを差し替えるだけ | イメージを再ビルドして push する |
| 費用 | S3 の保存料のみ | ECR の保存料のみ |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| ECR のコンテナイメージ | 小さなバイナリにリポジトリとイメージの管理が増える。設定の変更にも再ビルドが要る |
| zip に Collector の設定を同梱する | ワークスペース ID が `apply` の後に決まるため、zip の再ビルドと再アップロードが要る |
| Terraform の `archive_file` で zip を作る | 手元に Go のツールチェーンがないので、Terraform の実行時にバイナリをビルドできない |

## 決定

**Lambda のパッケージは zip にして S3 のバケットに置き、Collector の設定も同じバケットに Terraform が置く。**

- `scripts/build-lambda.sh` が Docker の `golang:1.27-bookworm` で arm64 向けの `bootstrap` をビルドし、
  `examples/otel-go/dist/orders-api.zip` を作る。zip は Lambda の `provided.al2023` が起動する名前(`bootstrap`)に合わせる。
- Terraform は `aws_s3_object` で zip をアップロードし、`aws_lambda_function` は `s3_bucket` / `s3_key` で読む。
  変更の検知は `source_code_hash = filebase64sha256(var.lambda_zip_path)` で行う。
- Collector の設定は Terraform が `collector.yaml` として同じバケットに書き込み、
  `OPENTELEMETRY_COLLECTOR_CONFIG_URI` に `s3://<バケット>.s3.<リージョン>.amazonaws.com/collector.yaml` を渡す。
  ADOT の Lambda レイヤーは起動時に S3 から読むため、実行ロールに `s3:GetObject` を付ける。

## 結果

- ECR のリポジトリと Dockerfile が不要になり、部品が減る。
- `terraform plan` と `apply` の前に `scripts/build-lambda.sh` を実行し、zip を用意する必要がある
  (zip がないと `filemd5` / `filebase64sha256` でエラーになる)。
- パッケージを更新するときは、zip を作り直して `apply` する。タグやイミュータビリティの管理は要らない。
- 参考:[AWS Lambda のデプロイパッケージ](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-package.html)、
  [OpenTelemetry Lambda の Collector の設定](https://github.com/open-telemetry/opentelemetry-lambda/blob/main/collector/README.md)
