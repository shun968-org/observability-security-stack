package denylist

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

var now = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

// ago は、now より前の時刻を並べて返す。
func ago(ds ...time.Duration) []time.Time {
	out := make([]time.Time, 0, len(ds))
	for _, d := range ds {
		out = append(out, now.Add(-d))
	}
	return out
}

func TestPolicyApply(t *testing.T) {
	sixMinutesApart := func(n int) []time.Time {
		var out []time.Time
		for i := range n {
			out = append(out, now.Add(-time.Duration(i)*6*time.Minute))
		}
		return out
	}
	cases := []struct {
		name        string
		prev        Entry
		blocks      []time.Time
		wantChanged bool
		wantDenied  bool
		wantExpires time.Time
	}{
		{"2 回では数えるだけ", Entry{}, ago(0, time.Minute), true, false, now.Add(time.Hour)},
		{"5 分で 3 回なら 24 時間拒否", Entry{}, ago(0, time.Minute, 5*time.Minute), true, true, now.Add(24 * time.Hour)},
		{"前の記録と合わせて 3 回",
			Entry{Recent: ago(2*time.Minute, time.Minute), ExpiresAt: now.Add(time.Minute), Version: 1}, ago(0), true, true, now.Add(24 * time.Hour)},
		{"再試行で同じログが届いても 2 度は数えない",
			Entry{Recent: ago(time.Minute, 0), ExpiresAt: now.Add(time.Hour), Version: 1}, ago(time.Minute, 0), false, false, now.Add(time.Hour)},
		{"5 分を超えて散らばれば拒否しない", Entry{}, sixMinutesApart(9), true, false, now.Add(time.Hour)},
		{"1 時間で 10 回なら拒否", Entry{}, sixMinutesApart(10), true, true, now.Add(24 * time.Hour)},
		{"拒否中は期限を延ばさない", Entry{Denied: true, ExpiresAt: now.Add(time.Minute)}, ago(0, 0, 0), false, true, now.Add(time.Minute)},
		{"期限が切れた記録は引き継がない",
			Entry{Denied: true, Recent: ago(time.Minute, time.Minute, time.Minute), ExpiresAt: now.Add(-time.Second), Version: 4}, ago(0), true, false, now.Add(time.Hour)},
		{"1 時間より古いログは数えない", Entry{}, ago(2*time.Hour, 2*time.Hour, 2*time.Hour), false, false, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got, changed := DefaultPolicy.Apply(tc.prev, tc.blocks, now)

			// Assert
			if changed != tc.wantChanged || got.Denied != tc.wantDenied || !got.ExpiresAt.Equal(tc.wantExpires) {
				t.Fatalf("changed=%v %+v", changed, got)
			}
			if got.Version != tc.prev.Version || len(got.Recent) > 10 {
				t.Fatalf("version を引き継ぎ、時刻は 10 件までのはず: %+v", got)
			}
		})
	}
}

// memRecords は RecordStore のテスト用の実装。
type memRecords struct {
	entries   map[string]Entry
	conflicts int
	puts      int
}

func (m *memRecords) Get(_ context.Context, ip string) (Entry, error) {
	if e, ok := m.entries[ip]; ok {
		return e, nil
	}
	return Entry{IP: ip}, nil
}

func (m *memRecords) Put(_ context.Context, e Entry) error {
	m.puts++
	if m.conflicts > 0 {
		m.conflicts--
		return ErrConflict
	}
	e.Version++
	m.entries[e.IP] = e
	return nil
}

// logsEvent は、WAF のログをサブスクリプションフィルタのイベント(gzip と base64)にする。
func logsEvent(t *testing.T, messageType string, messages ...string) events.CloudwatchLogsEvent {
	t.Helper()
	data := events.CloudwatchLogsData{MessageType: messageType}
	for _, m := range messages {
		data.LogEvents = append(data.LogEvents, events.CloudwatchLogsLogEvent{Message: m})
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return events.CloudwatchLogsEvent{AWSLogs: events.CloudwatchLogsRawData{Data: base64.StdEncoding.EncodeToString(buf.Bytes())}}
}

func blocked(ip, rule string) string {
	return fmt.Sprintf(`{"timestamp":%d,"action":"BLOCK","terminatingRuleId":%q,"httpRequest":{"clientIp":%q}}`, now.UnixMilli(), rule, ip)
}

func newRecorder(store RecordStore) *Recorder {
	return &Recorder{Store: store, Policy: DefaultPolicy, DenyRuleID: "DenyIpSet", Now: func() time.Time { return now }}
}

func TestRecorderCountsBlocksPerIP(t *testing.T) {
	// Arrange
	store := &memRecords{entries: map[string]Entry{}}
	event := logsEvent(t, "DATA_MESSAGE",
		blocked("203.0.113.1", "RateBasedByIp"), blocked("203.0.113.1", "RateBasedByIp"), blocked("203.0.113.1", "RateBasedByIp"),
		blocked("2001:db8::1", "RateBasedByIp"),
		blocked("203.0.113.2", "DenyIpSet"), blocked("203.0.113.2", "DenyIpSet"), blocked("203.0.113.2", "DenyIpSet"),
		`{"action":"ALLOW","httpRequest":{"clientIp":"203.0.113.3"}}`,
		blocked("not-an-ip", "RateBasedByIp"), `broken`,
	)

	// Act
	err := newRecorder(store).Handle(context.Background(), event)

	// Assert
	if err != nil {
		t.Fatalf("処理できるはず: %v", err)
	}
	if len(store.entries) != 2 || store.puts != 2 {
		t.Fatalf("2 つの IP を 1 回ずつ書くはず: puts=%d %+v", store.puts, store.entries)
	}
	if !store.entries["203.0.113.1"].Denied || store.entries["2001:db8::1"].Denied {
		t.Fatalf("3 回ブロックされた IP だけを拒否するはず: %+v", store.entries)
	}
}

func TestRecorderRetriesOnConflict(t *testing.T) {
	// Arrange
	recovers := &memRecords{entries: map[string]Entry{}, conflicts: 2}
	givesUp := &memRecords{entries: map[string]Entry{}, conflicts: maxAttempts}
	event := logsEvent(t, "DATA_MESSAGE", blocked("203.0.113.1", "RateBasedByIp"))

	// Act
	err1 := newRecorder(recovers).Handle(context.Background(), event)
	err2 := newRecorder(givesUp).Handle(context.Background(), event)

	// Assert
	if err1 != nil || len(recovers.entries) != 1 {
		t.Fatalf("読み直して保存できるはず: %v", err1)
	}
	if !errors.Is(err2, ErrConflict) {
		t.Fatalf("上限まで競合したらエラーのはず: %v", err2)
	}
}

func TestRecorderIgnoresControlMessage(t *testing.T) {
	// Arrange
	store := &memRecords{entries: map[string]Entry{}}

	// Act
	err := newRecorder(store).Handle(context.Background(), logsEvent(t, "CONTROL_MESSAGE", "CWL CONTROL MESSAGE"))

	// Assert
	if err != nil || store.puts != 0 {
		t.Fatalf("何もしないはず: %v", err)
	}
}

type fakeLister []Entry

func (f fakeLister) ListDenied(context.Context, time.Time) ([]Entry, error) { return f, nil }

// fakeIPSet は IPSet のテスト用の実装。
type fakeIPSet struct {
	addresses  []string
	replaced   int
	replaceErr error
}

func (f *fakeIPSet) Get(context.Context) ([]string, string, error) {
	return slices.Clone(f.addresses), "token", nil
}

func (f *fakeIPSet) Replace(_ context.Context, addresses []string, token string) error {
	if token != "token" {
		return errors.New("LockToken が違う")
	}
	f.replaced++
	if f.replaceErr == nil {
		f.addresses = addresses
	}
	return f.replaceErr
}

func newSyncer(l DeniedLister, v4, v6 *fakeIPSet, waits *int) *Syncer {
	return &Syncer{Lister: l, IPv4: v4, IPv6: v6, Now: func() time.Time { return now },
		Wait: func(context.Context) error { *waits++; return nil }}
}

func TestSyncerReplacesSets(t *testing.T) {
	// Arrange: 期限切れの 198.51.100.9 は一覧にないので、置き換えで消える。
	v4 := &fakeIPSet{addresses: []string{"198.51.100.9/32"}}
	v6 := &fakeIPSet{}
	waits := 0
	s := newSyncer(fakeLister{{IP: "203.0.113.2"}, {IP: "2001:db8::1"}, {IP: "203.0.113.1"}, {IP: "broken"}}, v4, v6, &waits)

	// Act
	err1 := s.Handle(context.Background())
	err2 := s.Handle(context.Background())

	// Assert
	if err := errors.Join(err1, err2); err != nil {
		t.Fatalf("反映できるはず: %v", err)
	}
	if !slices.Equal(v4.addresses, []string{"203.0.113.1/32", "203.0.113.2/32"}) || !slices.Equal(v6.addresses, []string{"2001:db8::1/128"}) {
		t.Fatalf("IP セットの中身が違う: %v %v", v4.addresses, v6.addresses)
	}
	if v4.replaced != 1 || v6.replaced != 1 || waits != 1 {
		t.Fatalf("中身が同じなら更新しないはず: %d %d waits=%d", v4.replaced, v6.replaced, waits)
	}
}

func TestSyncerContinuesAfterFailure(t *testing.T) {
	// Arrange
	boom := errors.New("テスト用のエラー")
	v4 := &fakeIPSet{replaceErr: boom}
	v6 := &fakeIPSet{}
	waits := 0

	// Act
	err := newSyncer(fakeLister{{IP: "203.0.113.1"}, {IP: "2001:db8::1"}}, v4, v6, &waits).Handle(context.Background())

	// Assert
	if !errors.Is(err, boom) || len(v6.addresses) != 1 {
		t.Fatalf("IPv4 が失敗しても IPv6 は反映し、エラーを返すはず: %v %v", err, v6.addresses)
	}
}

func TestSyncerKeepsNewestWithinLimit(t *testing.T) {
	// Arrange
	var entries fakeLister
	for i := range maxAddresses + 1 {
		entries = append(entries, Entry{IP: fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), ExpiresAt: now.Add(time.Duration(i) * time.Second)})
	}
	v4 := &fakeIPSet{}
	waits := 0

	// Act
	err := newSyncer(entries, v4, &fakeIPSet{}, &waits).Handle(context.Background())

	// Assert
	if err != nil || len(v4.addresses) != maxAddresses || slices.Contains(v4.addresses, "10.0.0.0/32") {
		t.Fatalf("期限が最も近い 1 件だけを外すはず: %d %v", len(v4.addresses), err)
	}
}
