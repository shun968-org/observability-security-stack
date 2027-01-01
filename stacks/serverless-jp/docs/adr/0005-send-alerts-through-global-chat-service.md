# ADR-0005: アラートの Slack 通知は Amazon Q Developer in chat applications を使い、リージョン外の処理を受け入れる

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0003](0003-use-api-gateway-as-api-entry.md)、[ADR-0004](0004-send-lambda-telemetry-with-adot-layer.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

serverless-jp 構成は「通信の経路と処理の場所を国内リージョンに限定する」を守る。
テレメトリの保存先(X-Ray、AMP、CloudWatch、AMG)は東京リージョンのサービスで、リージョンの外に出ない(ADR-0004)。

アラートは、CloudWatch アラームから SNS を経由し、Amazon Q Developer in chat applications(旧 AWS Chatbot)で Slack に通知する。ecs 構成と同じ仕組みである。
このサービスはグローバルサービスで、東京リージョンにエンドポイントがない。
公式ドキュメント(Administrator Guide)には、リソースが US East (Ohio)、US West (Oregon)、Asia Pacific (Singapore)、Europe (Ireland) の 4 リージョンに保存・複製され、通知もそのいずれかで処理されるとある。ecs 構成では、プロバイダを `ap-southeast-1` にして設定している。

つまり、このサービスを使うと、検知結果の通知だけは東京リージョンの外を通る。

| 案 | 国内限定 | 費用 | 運用 |
| --- | --- | --- | --- |
| Amazon Q Developer in chat applications で Slack に通知 | 通知はリージョン外(4 リージョンのいずれか) | 無料 | ecs 構成と同じ仕組みを使い回せる |
| CloudWatch アラーム → SNS → メール(SES 東京) | 満たす(SNS も SES も東京) | ほぼ 0 | Slack ではなくメールになる。見落としやすい |
| Lambda から Slack の Webhook を直接呼ぶ | 満たさない(外部の Slack に直接出る) | Lambda の実行分 | Webhook の秘密の管理が増える。Chatbot より手間が多い |
| 通知を出さない(CloudWatch アラームの画面だけ見る) | 満たす | 0 | 気づくのが遅れる |

## 決定

**アラートの Slack 通知は Amazon Q Developer in chat applications を使い、通知が東京リージョンの外で処理されることを受け入れる。国内限定の対象は、利用者からのリクエストの経路と、TLS の終端・処理の場所(API Gateway、Lambda、DSQL、S3)とし、運用通知は対象外とする。**

判断の根拠:

1. **国内限定の本体は、利用者のデータの経路と処理の場所である。** 通知に載るのは検知結果の要約(リソース名、Finding の種類など)で、DB の中身や個人情報は入れない。
2. **ecs 構成と同じ仕組みを使い回せる。** EventBridge のルール、SNS、Chatbot のつなぎ方は ecs 構成のままだ。比較の対象を監視の構成に絞れる。
3. **Slack に届くので、気づくのが早い。** メールより見落としにくい。

受け入れた不利益:

- 通知の経路は国内に限定できない。検知結果の要約が東京リージョンの外で処理される。
- 運用通知も国内に限定する要件があるなら、この決定は使えない。その場合は SNS のメール通知(SES 東京)に替える。

## 結果

- 通知に DB の中身、個人情報、認証情報を入れない決まりを守る。検知結果の要約だけを送る。
- 監視データ(トレース、メトリクス、ログ)は東京リージョンのままで、リージョンの外に出ない。
- 検証 R5 では、見本の検知結果から Slack に届くまでの時間を記録する。
- 参考:[Amazon Q Developer in chat applications の Administrator Guide](https://docs.aws.amazon.com/pdfs/chatbot/latest/adminguide/qdev-in-chat-applications-ag.pdf)、[Amazon Q Developer in chat applications endpoints and quotas](https://docs.aws.amazon.com/general/latest/gr/chatbot.html)、[Amazon SNS の料金](https://aws.amazon.com/sns/pricing/)、[Amazon SES の料金](https://aws.amazon.com/ses/pricing/)
