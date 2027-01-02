package denylist

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// maxAddresses は WAF の IP セットに入る CIDR の上限(変更できない)。
const maxAddresses = 10000

// DeniedLister は、拒否中の記録の一覧を返す。本番は DynamoDB、テストはメモリ。
type DeniedLister interface {
	// ListDenied は、now より後に期限が来る拒否中の記録を返す。
	ListDenied(ctx context.Context, now time.Time) ([]Entry, error)
}

// IPSet は WAF の IP セット 1 つ。
type IPSet interface {
	// Get は今のアドレスと、更新に使う LockToken を返す。
	Get(ctx context.Context) (addresses []string, lockToken string, err error)
	// Replace はアドレスをすべて置き換える。LockToken が古ければ失敗する。
	Replace(ctx context.Context, addresses []string, lockToken string) error
}

// Syncer は、拒否中の IP を WAF の IP セットに反映する(sync-ipset の Lambda)。
type Syncer struct {
	Lister DeniedLister
	IPv4   IPSet
	IPv6   IPSet
	Now    func() time.Time
	// Wait は更新と更新のあいだに待つ。WAF の更新系 API は 1 秒に 1 回までである。
	Wait func(context.Context) error
}

// Handle は、拒否中の IP で 2 つの IP セットを置き換える。
// 失敗したら次の回(5 分後)にもう一度全体を反映するので、ここではやり直さない。
func (s *Syncer) Handle(ctx context.Context) error {
	entries, err := s.Lister.ListDenied(ctx, s.Now())
	if err != nil {
		return fmt.Errorf("拒否中の IP の取得に失敗した: %w", err)
	}
	// 上限を超えたら、期限が遠い(最近拒否した)ものを残す。
	slices.SortFunc(entries, func(a, b Entry) int { return b.ExpiresAt.Compare(a.ExpiresAt) })

	var v4, v6 []string
	for _, e := range entries {
		cidr, isIPv6, err := toCIDR(e.IP)
		if err != nil {
			slog.WarnContext(ctx, "IP として読めない記録を飛ばした")
			continue
		}
		if isIPv6 {
			v6 = append(v6, cidr)
		} else {
			v4 = append(v4, cidr)
		}
	}

	updated4, err4 := replaceIfChanged(ctx, s.IPv4, v4)
	if updated4 {
		if err := s.Wait(ctx); err != nil {
			return err
		}
	}
	_, err6 := replaceIfChanged(ctx, s.IPv6, v6)
	return errors.Join(err4, err6)
}

// replaceIfChanged は、中身が変わるときだけ IP セットを置き換える。
func replaceIfChanged(ctx context.Context, set IPSet, want []string) (updated bool, err error) {
	if len(want) > maxAddresses {
		slog.WarnContext(ctx, "IP セットの上限を超えたので、古い分を入れない", "count", len(want))
		want = want[:maxAddresses]
	}
	current, token, err := set.Get(ctx)
	if err != nil {
		return false, fmt.Errorf("IP セットの取得に失敗した: %w", err)
	}
	slices.Sort(current)
	slices.Sort(want)
	if slices.Equal(current, want) {
		return false, nil
	}
	if err := set.Replace(ctx, want, token); err != nil {
		return true, fmt.Errorf("IP セットの更新に失敗した: %w", err)
	}
	slog.InfoContext(ctx, "IP セットを更新した", "before", len(current), "after", len(want))
	return true, nil
}
