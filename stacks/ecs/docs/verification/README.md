# 検証の画面キャプチャ(マスク済み)

sandbox アカウント(東京)で行った検証の画面キャプチャを、外部公開用にマスクして置く。

## 2027-01-01

- 6 枚とも PNG に再保存し、メタデータ(PNG のテキストチャンク・EXIF・作成時刻など)を除去している
- マスクしたもの: AWS アカウント ID、ユーザー名、検出結果 ID、通知ヘッダーのアカウント ID

| ファイル | 内容 | マスクしたもの |
| --- | --- | --- |
| `screenshots/grafana-dashboard.png` | Grafana のダッシュボード | なし(個人情報の表示なし) |
| `screenshots/guardduty-finding-detail.png` | GuardDuty 検出結果の詳細 | ヘッダーのアカウント ID・ユーザー名、検出結果 ID・アカウント ID などの概要欄 |
| `screenshots/guardduty-findings-list.png` | GuardDuty 検出結果一覧 | アカウント列 |
| `screenshots/guardduty-summary.png` | GuardDuty 要約 | アカウント ID のセル |
| `screenshots/slack-cloudwatch-alarms.png` | Slack の CloudWatch アラーム 3 件 | 各通知のヘッダー(アカウント ID を含む) |
| `screenshots/slack-guardduty-finding.png` | Slack の GuardDuty 通知 | 通知ヘッダーのアカウント ID |

## 2027-01-02(再検証)

- 17 枚とも実際の画面で、加工は切り抜きと塗りつぶしだけである。値は書き換えていない。
- PNG に再保存し、画素のデータ以外(テキスト、EXIF、作成時刻など)を除いた。
- コマンドと出力は [cli-log-2027-01-02.txt](cli-log-2027-01-02.txt)、手順と合格の基準は [plan-2027-01-02.md](plan-2027-01-02.md) にある。

| ファイル(`screenshots/2027-01-02/`) | 内容 | マスクしたもの |
| --- | --- | --- |
| `grafana-dashboard.png` | 修正後のダッシュボードの全体。「注文件数」の 14:17 までの値は、修正前のタスクが書いた分を含む | RDS の識別子 |
| `grafana-nodata-causes.png` | RDS CPU と ECS CPU が空になる条件(左)と、値が出る条件(右) | なし |
| `grafana-rds-cpu.png` | AMG で見た RDS の CPU | RDS の識別子 |
| `grafana-rds-log.png` | AMG で見た PostgreSQL のログ | なし |
| `grafana-alb-5xx.png` | ALB に 503 を 20 件と 48 件返させたときの表示 | なし |
| `trace-1-error-rate.png` | たどる手順 1: API の 5xx エラー率 | なし |
| `trace-2-error-traces.png` | たどる手順 2: 失敗したトレースの一覧 | URL、接続元の IP アドレス |
| `trace-3-trace.png` | たどる手順 3: 失敗したトレース | RDS のホスト名 |
| `trace-4-log.png` | たどる手順 4: 同じ `trace_id` のログ | なし |
| `grafana-orders-before.png` | 系列が混ざっていたときの注文件数(13:23〜13:34 の注文は 0 件) | なし |
| `grafana-orders-after.png` | 系列を分けた後の注文件数(14:17:45 に 10 件) | なし |
| `grafana-guardduty-memory.png` | ランタイム監視の有無による Web タスクのメモリ(8 タスクの平均。起動直後の値を含む) | なし |
| `grafana-xray-sampling.png` | サンプリング率ごとの、X-Ray に届いたトレースの件数 | なし |
| `slack-alarm.png` | Slack に届いた ALARM の通知 | アカウント ID |
| `slack-alarm-parent.png` | 前日の投稿の「Latest Update」が ALARM に変わったところ | アカウント ID |
| `logout-before.png` | 修正前の `/logout`(AWS 上でローカル開発用のページが出る) | なし |
| `logout-after.png` | 修正後の `/logout` | なし |
