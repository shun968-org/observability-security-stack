# 検証の画面キャプチャ(マスク済み)

sandbox アカウント(東京)で行った検証のうち、監視に関連する画面キャプチャを外部公開用にマスクして置く。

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
