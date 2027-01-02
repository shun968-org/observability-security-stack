package denylist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

// ErrConflict は、読んでから書くまでのあいだに、ほかの実行が同じ記録を書き換えたことを表す。
var ErrConflict = errors.New("記録が書き換えられた")

// maxAttempts は、競合したときに読み直してやり直す回数の上限。
const maxAttempts = 5

// RecordStore は記録の保存先。本番は DynamoDB、テストはメモリ。
type RecordStore interface {
	// Get は IP の記録を返す。なければ IP だけが入った記録を返す。
	Get(ctx context.Context, ip string) (Entry, error)
	// Put は記録を保存する。e.Version が保存済みの番号と違えば ErrConflict。
	Put(ctx context.Context, e Entry) error
}

// Recorder は、WAF のログからブロックされた IP を数える(record-blocked の Lambda)。
type Recorder struct {
	Store  RecordStore
	Policy Policy
	// DenyRuleID は、拒否リスト自身の WAF ルールの名前。このルールのブロックは数えない。
	DenyRuleID string
	Now        func() time.Time
}

// wafLog は WAF のログのうち使う部分。
type wafLog struct {
	Timestamp         int64  `json:"timestamp"`
	Action            string `json:"action"`
	TerminatingRuleID string `json:"terminatingRuleId"`
	HTTPRequest       struct {
		ClientIP string `json:"clientIp"`
	} `json:"httpRequest"`
}

// Handle は、CloudWatch Logs のサブスクリプションフィルタから届いたログを処理する。
func (r *Recorder) Handle(ctx context.Context, event events.CloudwatchLogsEvent) error {
	data, err := event.AWSLogs.Parse()
	if err != nil {
		return fmt.Errorf("ログのイベントを解釈できない: %w", err)
	}
	if data.MessageType != "DATA_MESSAGE" {
		return nil
	}

	// 1 回のイベントには同じ IP のログがまとまって届くので、IP ごとに 1 回だけ書く。
	blocks := map[string][]time.Time{}
	broken := 0
	for _, e := range data.LogEvents {
		var log wafLog
		if err := json.Unmarshal([]byte(e.Message), &log); err != nil {
			broken++
			continue
		}
		if log.Action != "BLOCK" || log.TerminatingRuleID == r.DenyRuleID {
			continue
		}
		if _, _, err := toCIDR(log.HTTPRequest.ClientIP); err != nil {
			broken++
			continue
		}
		blocks[log.HTTPRequest.ClientIP] = append(blocks[log.HTTPRequest.ClientIP], time.UnixMilli(log.Timestamp))
	}
	if broken > 0 {
		slog.WarnContext(ctx, "解釈できない WAF のログを飛ばした", "count", broken)
	}

	var errs []error
	for ip, times := range blocks {
		if err := r.record(ctx, ip, times); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// record は 1 つの IP の記録を更新する。競合したら読み直してやり直す。
func (r *Recorder) record(ctx context.Context, ip string, times []time.Time) error {
	for range maxAttempts {
		prev, err := r.Store.Get(ctx, ip)
		if err != nil {
			return fmt.Errorf("記録の取得に失敗した: %w", err)
		}
		next, changed := r.Policy.Apply(prev, times, r.Now())
		if !changed {
			return nil
		}
		err = r.Store.Put(ctx, next)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return fmt.Errorf("記録の保存に失敗した: %w", err)
		}
		if next.Denied {
			slog.InfoContext(ctx, "拒否リストに入れる", "until", next.ExpiresAt.UTC().Format(time.RFC3339))
		}
		return nil
	}
	return fmt.Errorf("%d 回やり直しても記録を保存できない: %w", maxAttempts, ErrConflict)
}
