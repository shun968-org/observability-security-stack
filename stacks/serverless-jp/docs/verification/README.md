# 検証の証拠(マスク済み)

sandbox のアカウント(東京)で行った検証のログと画面を、外部公開用にマスクして置く。

## 2027-01-02

- 結果の一覧は [verification.md](../verification.md)、コマンドと出力は [cli-log-2027-01-02.txt](cli-log-2027-01-02.txt)、手順と合格の基準は [plan-2027-01-02.md](plan-2027-01-02.md) にある。
- 画像は 16 枚とも実際の画面で、加工は切り抜きと塗りつぶしだけである。値は書き換えていない。
- PNG に再保存し、画素のデータ以外(テキスト、EXIF、作成時刻など)を除いた。
- 画面に出る `verify-*@example.com` と `new-member@example.com` は、検証用の架空のアドレスである。

| ファイル(`screenshots/2027-01-02/`) | 項目 | 内容 | マスクしたもの |
| --- | --- | --- | --- |
| `login.png` | R14 | 自作のログイン画面 | なし |
| `login-new-password.png` | R14 | 初回のパスワードの変更 | なし |
| `orders.png` | R2、R10 | 注文の画面(15:12) | なし |
| `users.png` | R10 | `/#users` を直接開いて再読み込みした画面(17:38) | 管理者のメールアドレス |
| `orders-500.png` | R4 | わざと 500 を起こしたときの画面 | なし |
| `grafana-dashboard.png` | R4 | ダッシュボードの全体(15:05〜15:35)。単一 IP の試験中、API Gateway の 4xx が WAF のブロックと同じ数になっている(R16) | URL、DSQL のホスト名 |
| `trace-1-error-traces.png` | R4 | 500 になったトレースの一覧 | URL |
| `trace-2-trace.png` | R4 | ログの `trace_id` から引いたトレース | DSQL のホスト名 |
| `blocked-retry.png` | R16 | 画面を開いたままブロックされ、注文を作ろうとしたとき | なし |
| `blocked-reload.png` | R16 | ブロックされたまま読み込み直したとき | なし |
| `slack-budget-guardduty.png` | R5、R15 | 予算と GuardDuty の見本の通知 | アカウント ID |
| `slack-estimated-charges.png` | R15 | us-east-1 の概算料金のアラーム(`set-alarm-state`) | アカウント ID |
| `slack-api-concurrency.png` | R12、R15 | 予約同時実行(5)に達したときの API の同時実行のアラーム(実際の負荷) | アカウント ID |
| `slack-record-blocked-errors.png` | R17 | `record-blocked` の失敗のアラーム | アカウント ID |
| `slack-sync-errors.png` | R17 | `sync-ipset` の失敗のアラーム | アカウント ID |
| `slack-sync-stopped.png` | R17 | 同期の停止のアラーム(5 分 × 3 回に直したあと) | アカウント ID |
