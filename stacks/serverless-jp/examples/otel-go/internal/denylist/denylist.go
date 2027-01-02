// Package denylist は、AWS WAF に繰り返しブロックされた送信元 IP を数え、
// 期限付きの拒否リスト(WAF の IP セット)に反映する(ADR-0010)。
package denylist

import (
	"net/netip"
	"slices"
	"time"
)

// Policy は、拒否リストに入れる条件と期間。
type Policy struct {
	// ShortWindow のあいだに ShortCount 回、または LongWindow のあいだに LongCount 回
	// ブロックされたら、Deny のあいだ拒否する。
	ShortWindow time.Duration
	ShortCount  int
	LongWindow  time.Duration
	LongCount   int
	Deny        time.Duration
}

// DefaultPolicy は ADR-0010 の値。検証 R17 で調整する。
var DefaultPolicy = Policy{
	ShortWindow: 5 * time.Minute,
	ShortCount:  3,
	LongWindow:  time.Hour,
	LongCount:   10,
	Deny:        24 * time.Hour,
}

// Entry は 1 つの送信元 IP の記録。
type Entry struct {
	IP string
	// Recent はブロックされた時刻(古い順)。判定に要る件数だけを残す。
	Recent []time.Time
	// Denied は拒否リストに入っているか。ExpiresAt が未来のあいだだけ有効である。
	Denied bool
	// ExpiresAt は、拒否中なら拒否の期限、数えている途中なら記録を捨てる時刻。
	// どちらも DynamoDB の TTL に使うので、記録は必ずいつか消える。
	ExpiresAt time.Time
	// Version は楽観ロックの番号。まだ保存していなければ 0。
	Version int64
}

// active は、記録がまだ有効かを返す。TTL の削除は遅れるので、期限切れは「ない」とみなす。
func (e Entry) active(now time.Time) bool {
	return e.ExpiresAt.After(now)
}

// Apply は、ブロックされた時刻を足した記録を返す。保存が要らなければ changed が false。
// 拒否中の IP は期限を延ばさない。延ばすと、期限付きの拒否が無期限になりうる。
func (p Policy) Apply(prev Entry, blocks []time.Time, now time.Time) (next Entry, changed bool) {
	if prev.active(now) && prev.Denied {
		return prev, false
	}
	next = Entry{IP: prev.IP, Version: prev.Version}
	if prev.active(now) {
		next.Recent = slices.Clone(prev.Recent)
	}
	saved := len(next.Recent)
	for _, t := range blocks {
		// 遅れて届いた古い記録は数えない。Lambda の再試行では同じログがもう一度届くので、
		// 保存済みの時刻も数えない。
		if now.Sub(t) <= p.LongWindow && !slices.ContainsFunc(next.Recent[:saved], t.Equal) {
			next.Recent = append(next.Recent, t)
		}
	}
	if len(next.Recent) == saved {
		return prev, false
	}
	slices.SortFunc(next.Recent, time.Time.Compare)

	if within(next.Recent, p.ShortCount, p.ShortWindow) || within(next.Recent, p.LongCount, p.LongWindow) {
		next.Denied = true
		next.ExpiresAt = now.Add(p.Deny)
	} else {
		next.ExpiresAt = next.Recent[len(next.Recent)-1].Add(p.LongWindow)
	}
	if keep := max(p.ShortCount, p.LongCount); len(next.Recent) > keep {
		next.Recent = next.Recent[len(next.Recent)-keep:]
	}
	return next, true
}

// within は、古い順の時刻の中に、window に収まる count 個の並びがあるかを返す。
func within(times []time.Time, count int, window time.Duration) bool {
	for i := count - 1; i < len(times); i++ {
		if times[i].Sub(times[i-count+1]) <= window {
			return true
		}
	}
	return false
}

// toCIDR は、IP アドレスを WAF の IP セットの形(/32 か /128)に変える。
func toCIDR(ip string) (cidr string, isIPv6 bool, err error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", false, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()).String(), addr.Is6(), nil
}
