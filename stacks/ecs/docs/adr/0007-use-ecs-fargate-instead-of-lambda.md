# ADR-0007: 実行基盤に Lambda ではなく ECS Fargate を使う

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [ADR-0001](0001-use-opentelemetry-for-instrumentation.md)、[ADR-0003](0003-use-managed-services-for-observability.md)、[ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0006](0006-serve-frontend-from-ecs-without-cloudfront.md)、[design.md](../design.md)(判断の基準)、[selection.md](../selection.md)(実行基盤)

## コンテキスト

API と Web を動かす実行基盤の候補は、Lambda(Function URL や API Gateway の後ろ)と ECS Fargate である。
どちらもサーバーを管理しなくてよい。

このリポジトリの目的は、次の 3 つを本番を想定して作ることである。

- OpenTelemetry で計測し、Collector の設定で送り先を替えられるようにする(ADR-0001、ADR-0003)。
- タスクをプライベートサブネットに置き、外への通信を VPC エンドポイントだけにする(ADR-0004)。
- GuardDuty のランタイム監視を試す。
- API は RDS for PostgreSQL に接続する(ADR-0008)。

| 観点 | Lambda | ECS Fargate |
| --- | --- | --- |
| 実行時間 | 1 回 15 分まで | タスクは常時動き続ける |
| 常駐のサイドカー | 置けない。Collector はレイヤーやラッパーで呼び出しごとに動かす | ADOT Collector や GuardDuty のエージェントを同じタスクに置ける |
| 接続 | 実行環境は再利用されうるが、保証されない。同時実行ごとに別の環境になり、応答を返すと凍結される。DB の接続プールは前提にしにくい | タスクが続くので接続を使い回せる |
| スケール | リクエスト単位で自動。同時実行数の上限に当たる | タスク単位。オートスケールの設定が要る |
| 費用 | リクエストと実行時間に比例。使わないときはほぼ 0。検証の規模では桁違いに安い | タスクの時間に比例。常時動かすと最低でも月 $11.25(0.25 vCPU、0.5 GB) |
| 監視 | X-Ray へはレイヤーやラッパーで送る。GuardDuty は Lambda Protection(ネットワーク)が別のプランになる | サイドカーの Collector から送る。GuardDuty のランタイム監視の対象 |
| 向く処理 | 短い処理、イベント駆動、負荷の波が大きい処理 | 常時動く API、長い処理、常時接続、サイドカーが要る処理 |

### 理由にならないもの

ECS Fargate を選ぶときに、よく挙げられるが、このリポジトリでは理由にならないものがある。

| よく挙げられる理由 | なぜ理由にならないか |
| --- | --- |
| コールドスタートで初回の起動に時間がかかる | Go の冷起動は短く、プロビジョニング済み同時実行で緩和できる。Fargate にもタスクの起動とイメージの取得に時間がかかる。通常の API では ECS を選ぶ理由にならない |
| 1 回の実行が 15 分までに制限される | 通常の API のリクエストは数秒以下で、制約にならない。15 分を超える処理があるなら理由になる |
| 実行環境を使い回さない | 誤りである。Lambda の実行環境は再利用されうるが、保証されない。同時実行ごとに別の環境になり、応答を返すと凍結される。「接続プールを前提にしにくい」が正確で、RDS Proxy などで緩和できる |
| 費用が安い | 検証の規模では Lambda のほうが安い。256 MB、100 ms のリクエストで月 100 万回でも、無料枠を除いて約 $0.62 である(東京、2026-12-10 公開の Price List)。Fargate は最低でも月 $11.25 かかる。費用は ECS を選ぶ理由にならず、受け入れる不利益である |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| Lambda(Function URL や API Gateway)で API と Web を動かす | サイドカーの Collector を置けず、ADR-0001 と ADR-0003 の「アプリは Collector に送り、送り先は Collector の設定で替える」形にできない。GuardDuty のランタイム監視の対象外になる |
| Lambda と ECS を併用する | 計測と監視の入れ方が 2 つになる。このリポジトリの検証対象がぼやける |

## 決定

**API と Web は ECS Fargate で動かす。Lambda は使わない。**

判断の根拠:

1. **Collector をサイドカーにできる。** アプリは同じタスクの Collector に送るだけで、送り先は Collector の設定で替えられる(ADR-0001、ADR-0003)。
2. **GuardDuty のランタイム監視を試せる。** ランタイム監視の対象は EKS、ECS on Fargate、EC2 で、Lambda は対象外である。
3. **DB への接続を使い回せる。** RDS for PostgreSQL に接続し続けるので、タスクごとの接続プールをそのまま使える(ADR-0008)。Lambda で同じことをするなら RDS Proxy などが要る。
4. **本番を想定したネットワークとコンテナ運用を作れる。** プライベートサブネット、セキュリティグループ、VPC エンドポイントの構成を、コンテナのタスクに対して作れる(ADR-0004)。
5. **コンテナの運用は案件で求められている。** 身に付けた技能を実務で使える。

## 結果

- 費用は受け入れる不利益である。検証の規模では Lambda のほうが安い。Fargate は最低でも月 $11.25/タスク(0.25 vCPU、0.5 GB、東京、Linux x86)かかる。固定費で見通しは立てやすいが、安いとは限らない。検証のたびに `destroy` して止める。
- オートスケール、タスクサイズ、デプロイの設定を自分で決める。Lambda より設定は増える。
- 接続を使い回せることは ECS の利点である。RDS for PostgreSQL に接続し続けるecs 構成で効く(ADR-0008)。Lambda で同じことをするなら RDS Proxy などが要る。
- 短い処理やイベント駆動の処理を後で足すなら、Lambda のほうが向く。そのときは計測の入れ方(ADOT の Lambda レイヤーなど)を別に決める。
- 参考:[AWS Fargate の料金](https://aws.amazon.com/fargate/pricing/)、[AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)、[GuardDuty のランタイム監視](https://docs.aws.amazon.com/guardduty/latest/ug/runtime-monitoring.html)、[ADOT の Lambda レイヤー](https://aws-otel.github.io/docs/getting-started/lambda)
