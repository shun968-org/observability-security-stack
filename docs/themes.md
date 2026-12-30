# 扱うテーマの決め方

## 目的

技術の水準を示すことと、公開した成果で知ってもらうことである。
そのため、次の条件をすべて満たすテーマを選ぶ。

1. 業務委託の案件で需要がある。
2. 誰でも同じ手順で確かめられる、一般的な技術である。
3. 業務で扱う特定の業界や、勤務先の情報を含まない。

## 決めたテーマ

| 優先 | テーマ | 状態 |
| --- | --- | --- |
| 1 | ECS Fargate の API を、OpenTelemetry で監視する(X-Ray、Managed Service for Prometheus、Managed Grafana、CloudWatch) | このリポジトリで進める |
| 2 | GuardDuty と Security Hub による脅威検知 | このリポジトリで進める |
| 3 | Organizations、SCP、IAM Identity Center による複数アカウントの統制 | 後で足す |
| 4 | AWS 上の AI エージェント基盤 | 保留 |

構成の判断は [architecture-decision.md](architecture-decision.md) に書いた。

## 外したもの

| 候補 | 外した理由 |
| --- | --- |
| Datadog | 費用が高い。テレメトリをリージョンの外へ送るため、量に比例して AWS のデータ転送料がかかる。実務で使った経験はあり、この構成には過剰である |
| Terraform を学ぶこと自体 | すでに実務で使っている。`practice-terraform` で 29 本の演習を済ませている |
| Kubernetes(EKS) | 需要はあるが、新着は減っている。まず Fargate で監視と検知の仕組みを固める |
| 業務の業界に固有の題材 | 条件 3 に反する |
