package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

// 按本站请求逐条对账：
//
//	上游扣额（每条）= 该请求的标准成本 × 所属上游的倍率
//	用户扣款（每条）= 该请求实际向用户扣的钱
//
// 逐条比较后按上游、按天累计。只统计本站自己的请求，因此多个站点共用同一个上游 key 时，
// 其他站点的用量不会混进来（上游 /v1/usage 是整个 key 的汇总，只作参考）。

const (
	SiteRateSourceUpstream = "upstream_probe"
	SiteRateSourceAccount  = "account_multiplier"
	siteReconcileMaxDays   = 92
)

// SiteRequestUsageRow 仓储返回的单账号单日聚合。
type SiteRequestUsageRow struct {
	AccountID        int64
	UsageDate        string
	Requests         int64
	UserCharged      float64
	UpstreamCharged  float64
	LossRequests     int64
	LossAmount       float64
	WaivedRequests   int64
	WaivedUserAmount float64
	CutRequests      int64
}

// SiteRequestReconciliation 一个上游（同一「上游地址 + key」）一天的逐条累计结果。
type SiteRequestReconciliation struct {
	AccountID        int64   `json:"account_id"`
	MemberAccountIDs []int64 `json:"member_account_ids"`
	AccountName      string  `json:"account_name"`
	UsageDate        string  `json:"usage_date"`
	Rate             float64 `json:"rate"`
	RateSource       string  `json:"rate_source"`
	Requests         int64   `json:"requests"`
	// UserCharged 本站向用户实际扣款合计。
	UserCharged float64 `json:"user_charged"`
	// UpstreamCharged 本站这些请求逐条累计的上游扣额。
	UpstreamCharged float64 `json:"upstream_charged"`
	// Margin = 用户扣款 − 上游扣额。
	Margin float64 `json:"margin"`
	// LossRequests 用户扣款低于上游扣额的请求（免扣、少收等）及其差额合计。
	LossRequests int64   `json:"loss_requests"`
	LossAmount   float64 `json:"loss_amount"`
	// WaivedRequests / WaivedUserAmount 免扣台账里少收用户的请求与金额（用户侧金额）。
	WaivedRequests   int64   `json:"waived_requests"`
	WaivedUserAmount float64 `json:"waived_user_amount"`
	// CutRequests 已发往上游、没拿到用量就结束的请求（上游可能计费，本地无法逐条计价）。
	CutRequests int64 `json:"cut_requests"`
	// KeyBill* 上游 /v1/usage 整个 key 当天的账单，仅供参考：共用 key 的其他站点也包含在内。
	KeyBillActual   *float64 `json:"key_bill_actual,omitempty"`
	KeyBillRequests *int64   `json:"key_bill_requests,omitempty"`
}

// siteUpstreamGroup 本站所有账号按上游凭据分组；没有 API Key 的账号单独成组。
type siteUpstreamGroup struct {
	canonical  *Account
	members    []*Account
	rate       float64
	rateSource string
}

func (g siteUpstreamGroup) memberIDs() []int64 {
	ids := make([]int64, 0, len(g.members))
	for _, m := range g.members {
		ids = append(ids, m.ID)
	}
	return ids
}

// groupSiteAccounts 与对账分组规则一致：同一「上游地址 + key」合并，ID 最小的可对账账号作为代表。
func groupSiteAccounts(accounts []Account) []siteUpstreamGroup {
	byKey := map[string]*siteUpstreamGroup{}
	order := []string{}
	for i := range accounts {
		acc := &accounts[i]
		key := upstreamCredentialKey(acc)
		if key == "" {
			key = fmt.Sprintf("account:%d", acc.ID)
		}
		g, ok := byKey[key]
		if !ok {
			g = &siteUpstreamGroup{}
			byKey[key] = g
			order = append(order, key)
		}
		g.members = append(g.members, acc)
	}
	out := make([]siteUpstreamGroup, 0, len(order))
	for _, key := range order {
		g := byKey[key]
		sort.Slice(g.members, func(i, j int) bool { return g.members[i].ID < g.members[j].ID })
		for _, m := range g.members {
			if upstreamReconcileEligible(m) {
				g.canonical = m
				break
			}
		}
		if g.canonical == nil {
			g.canonical = g.members[0]
		}
		g.rate, g.rateSource = siteGroupRate(*g)
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].canonical.ID < out[j].canonical.ID })
	return out
}

// siteGroupRate 上游倍率：优先用上游计费探测到的实际倍率（上游倍率与本地约定一致），
// 探测不到时用本地账号倍率。
func siteGroupRate(g siteUpstreamGroup) (float64, string) {
	for _, m := range g.members {
		if r := upstreamExpectedRate(m); r != nil && *r > 0 {
			return *r, SiteRateSourceUpstream
		}
	}
	if g.canonical != nil {
		if r := g.canonical.BillingRateMultiplier(); r > 0 {
			return r, SiteRateSourceAccount
		}
	}
	return 1, SiteRateSourceAccount
}

// SiteRequestReconciliation 返回 [startDate, endDate]（含）期间每个上游每天的逐条累计结果。
func (s *UpstreamBillingAuditService) SiteRequestReconciliation(ctx context.Context, startDate, endDate string) ([]SiteRequestReconciliation, error) {
	if s == nil || s.repo == nil || s.accountRepo == nil {
		return nil, errors.New("upstream billing audit unavailable")
	}
	loc, err := time.LoadLocation(s.timezone)
	if err != nil {
		loc = time.Local
	}
	start, err := time.ParseInLocation("2006-01-02", startDate, loc)
	if err != nil {
		return nil, fmt.Errorf("invalid start_date")
	}
	endDay, err := time.ParseInLocation("2006-01-02", endDate, loc)
	if err != nil || endDay.Before(start) {
		return nil, fmt.Errorf("invalid end_date")
	}
	if endDay.Sub(start) > siteReconcileMaxDays*24*time.Hour {
		return nil, fmt.Errorf("date range exceeds %d days", siteReconcileMaxDays)
	}
	end := endDay.AddDate(0, 0, 1)

	accounts, err := s.accountRepo.ListAllWithFilters(ctx, "", "", "", "", 0, "")
	if err != nil {
		return nil, err
	}
	groups := groupSiteAccounts(accounts)
	groupOf := map[int64]int{}
	ids := make([]int64, 0, len(accounts))
	rates := make([]float64, 0, len(accounts))
	for gi, g := range groups {
		for _, m := range g.members {
			groupOf[m.ID] = gi
			ids = append(ids, m.ID)
			rates = append(rates, g.rate)
		}
	}
	rows, err := s.repo.SiteRequestDailyUsage(ctx, ids, rates, start, end, s.timezone)
	if err != nil {
		return nil, err
	}

	type dayKey struct {
		group int
		date  string
	}
	agg := map[dayKey]*SiteRequestReconciliation{}
	for _, r := range rows {
		gi, ok := groupOf[r.AccountID]
		if !ok {
			continue
		}
		k := dayKey{gi, r.UsageDate}
		x := agg[k]
		if x == nil {
			g := groups[gi]
			x = &SiteRequestReconciliation{
				AccountID:        g.canonical.ID,
				MemberAccountIDs: g.memberIDs(),
				UsageDate:        r.UsageDate,
				Rate:             g.rate,
				RateSource:       g.rateSource,
			}
			agg[k] = x
		}
		x.Requests += r.Requests
		x.UserCharged += r.UserCharged
		x.UpstreamCharged += r.UpstreamCharged
		x.LossRequests += r.LossRequests
		x.LossAmount += r.LossAmount
		x.WaivedRequests += r.WaivedRequests
		x.WaivedUserAmount += r.WaivedUserAmount
		x.CutRequests += r.CutRequests
	}

	// 上游整个 key 的账单（参考）。
	keyBills, err := s.repo.ListReconciliations(ctx, UpstreamBillingReconciliationFilter{Start: &start, End: &endDay})
	if err != nil {
		return nil, err
	}
	billByDay := map[string]UpstreamBillingReconciliation{}
	for _, b := range keyBills {
		billByDay[fmt.Sprintf("%d|%s", b.AccountID, b.UsageDate)] = b
	}

	names := s.accountNames(ctx)
	out := make([]SiteRequestReconciliation, 0, len(agg))
	for _, x := range agg {
		x.UserCharged = round6(x.UserCharged)
		x.UpstreamCharged = round6(x.UpstreamCharged)
		x.LossAmount = round6(x.LossAmount)
		x.WaivedUserAmount = round6(x.WaivedUserAmount)
		x.Margin = round6(x.UserCharged - x.UpstreamCharged)
		x.AccountName = groupDisplayName(x.AccountID, x.MemberAccountIDs, names)
		if b, ok := billByDay[fmt.Sprintf("%d|%s", x.AccountID, x.UsageDate)]; ok {
			actual, req := b.UpstreamActualCost, b.UpstreamRequests
			x.KeyBillActual, x.KeyBillRequests = &actual, &req
		}
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UsageDate != out[j].UsageDate {
			return out[i].UsageDate > out[j].UsageDate
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out, nil
}
