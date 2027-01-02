# Amazon GuardDuty

## 一言で

アカウントの中で起きた不審な動きを、複数のログを自動で分析して見つける、AWS のマネージドの脅威検知サービスである。

## 何を解決するか

脅威を自分で見つけるには、CloudTrail や VPC フローログ、DNS のログを集め、ルールを書いて、更新し続ける必要がある。
GuardDuty は、これらのログを自分で集めなくても分析し、検知結果(finding)を出す。
基本の機能にはエージェントもルールの管理も要らない。ランタイム監視だけは、GuardDuty のセキュリティエージェントを実行環境に入れる。

## 用語

| 用語 | 意味 |
| --- | --- |
| 検知結果(finding) | 不審な動き 1 件の記録。種別、重要度(severity)、対象のリソース、時系列を持つ |
| データソース | 分析に使うログ。CloudTrail の管理イベント、VPC フローログ、DNS ログ、S3 のデータイベント、Lambda のネットワーク活動、ランタイムのイベントなど |
| 保護プラン(protection plan) | 機能ごとの単位。S3 Protection、Lambda Protection、RDS Protection、マルウェア保護、ランタイム監視など |
| ランタイム監視(Runtime Monitoring) | EKS、ECS on Fargate、EC2 の実行時イベント(プロセス、ファイル、ネットワーク接続)を見る機能。エージェントを入れる。Lambda は対象外 |
| Lambda Protection | Lambda のネットワーク活動のログを分析する機能。VPC の外の Lambda も対象 |
| サンプル検知結果 | `aws guardduty create-sample-findings` で作れる見本の検知結果。通知の経路を試すのに使う |
| EventBridge 連携 | 検知結果を EventBridge のイベントとして出す。SNS などへ通知するのに使う |
| Security Hub | 検知結果を集めて基準で評価するサービス。検知はしない |
| 30 日の無料試用 | 新しく有効にした機能やアカウントで 30 日間無料になる |

## データソースと機能

| 機能 | 見るもの | 対象 |
| --- | --- | --- |
| 基本 | CloudTrail の管理イベント、VPC フローログ、DNS ログ | アカウント全体 |
| S3 Protection | S3 のデータイベント | S3 バケット |
| Lambda Protection | Lambda のネットワーク活動のログ(VPC の外の Lambda も含む) | Lambda |
| RDS Protection | RDS のログイン活動 | RDS |
| ランタイム監視 | プロセス、ファイル、ネットワーク接続などの実行時イベント | EKS、ECS on Fargate、EC2 |
| マルウェア保護 | EBS や S3 のデータのマルウェア | EC2、S3 |

- ランタイム監視の ECS Fargate は、セキュリティエージェントがタスクのサイドカーとして自動で追加される。
- Lambda Protection は、Lambda@Edge と Lambda MicroVM の関数は対象外である。

## このリポジトリでの位置づけ

- ecs 構成(stacks/ecs): GuardDuty を有効にし、ECS Fargate のランタイム監視を使う。検知結果は EventBridge のルールで拾い、SNS から Amazon Q Developer in chat applications で Slack に通知する。
- serverless 構成(stacks/serverless): Lambda なのでランタイム監視は使えない。代わりに Lambda Protection を有効にする(serverless 構成の ADR-0003)。
- Security Hub は、検知結果を集めて評価する次の段階として残している。

## 費用(東京、2026-12-16 公開の Price List)

| 項目 | 単価 |
| --- | --- |
| CloudTrail の管理イベント | $4.72/100 万イベント |
| VPC フローログ・DNS ログ | $1.18/GB(最初の 500 GB/月)。次は $0.59、$0.29、$0.17 |
| S3 のデータイベント | $1.04/100 万イベント(最初の 5 億/月) |
| Lambda Protection | $1.18/GB(最初の 500 GB/月) |
| ランタイム監視(ECS Fargate、EKS、EC2) | $2/vCPU・月(最初の 500 vCPU)。次は $1、$0.33 |
| RDS Protection | $1.33/vCPU・月 |

## 確かめた結果

見本の検知結果が Slack に届くことは、検証 V6 で確かめた(合格。[verification.md](../verification.md))。検知の作成から 1 分以内に届いた。

- 単価は AWS Price List(2026-12-16 公開、東京)で確かめた。
- ランタイム監視の対象(EKS、ECS on Fargate、EC2 で、Lambda は対象外)と、Lambda Protection が VPC の外の Lambda も対象であることは、ドキュメントで確かめた。
- 見本ではない、実際の脅威の検知は確かめていない。

## はまりどころ

| 起きうること | 原因 | 対処 |
| --- | --- | --- |
| 検知結果が届かない | EventBridge のルールや SNS の購読が未設定 | サンプル検知結果で経路を先に試す(検証 V6) |
| ランタイム監視の費用が読めない | 監視する vCPU の量に比例する。タスクを増やすと増える | タスクを止める。30 日の無料試用の期間を記録する |
| Lambda でランタイム監視が使えない | Lambda はランタイム監視の対象外 | Lambda Protection を使う |
| VPC の外の Lambda は検知されないと思う | Lambda Protection は VPC の外の Lambda も対象 | ドキュメントの記載を確かめて有効にする |
| Security Hub と混同する | Security Hub は検知しない | 検知は GuardDuty。Security Hub は検知結果を集めて評価する |

## 参考

- [Amazon GuardDuty とは](https://docs.aws.amazon.com/guardduty/latest/ug/what-is-guardduty.html)
- [GuardDuty の検知結果(finding)](https://docs.aws.amazon.com/guardduty/latest/ug/guardduty_findings.html)
- [GuardDuty の EventBridge 連携](https://docs.aws.amazon.com/guardduty/latest/ug/guardduty_findings_eventbridge.html)
- [GuardDuty のランタイム監視](https://docs.aws.amazon.com/guardduty/latest/ug/runtime-monitoring.html)
- [GuardDuty の Lambda Protection](https://docs.aws.amazon.com/guardduty/latest/ug/lambda-protection.html)
- [GuardDuty の料金](https://aws.amazon.com/guardduty/pricing/)
