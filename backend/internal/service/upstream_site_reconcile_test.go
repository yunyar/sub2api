//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type siteAccountRepoStub struct {
	AccountRepository
	accounts []Account
}

func (r *siteAccountRepoStub) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return r.accounts, nil
}

type siteAuditRepoStub struct {
	UpstreamBillingAuditRepository
	gotIDs   []int64
	gotRates []float64
	rows     []SiteRequestUsageRow
	bills    []UpstreamBillingReconciliation
}

func (r *siteAuditRepoStub) SiteRequestDailyUsage(_ context.Context, ids []int64, rates []float64, _, _ time.Time, _ string) ([]SiteRequestUsageRow, error) {
	r.gotIDs, r.gotRates = ids, rates
	return r.rows, nil
}

func (r *siteAuditRepoStub) ListReconciliations(context.Context, UpstreamBillingReconciliationFilter) ([]UpstreamBillingReconciliation, error) {
	return r.bills, nil
}

func TestGroupSiteAccountsRates(t *testing.T) {
	probe := func(rate float64) map[string]any {
		return map[string]any{"upstream_billing_probe": map[string]any{"status": "ok", "data": map[string]any{"effective_rate_multiplier": rate}}}
	}
	mult := 0.5
	groups := groupSiteAccounts([]Account{
		{ID: 171, Credentials: map[string]any{"base_url": "https://vip.hsnb.fun", "api_key": "k"}},
		{ID: 170, Credentials: map[string]any{"base_url": "https://vip.hsnb.fun/", "api_key": "k"}, Extra: probe(0.7)},
		{ID: 5, Credentials: map[string]any{"access_token": "oauth"}, RateMultiplier: &mult}, // 没有 API Key：单独成组，用本地倍率
	})
	require.Len(t, groups, 2)
	require.Equal(t, int64(5), groups[0].canonical.ID)
	require.Equal(t, SiteRateSourceAccount, groups[0].rateSource)
	require.InDelta(t, 0.5, groups[0].rate, 1e-9)
	require.Equal(t, int64(170), groups[1].canonical.ID)
	require.Equal(t, []int64{170, 171}, groups[1].memberIDs())
	require.Equal(t, SiteRateSourceUpstream, groups[1].rateSource)
	require.InDelta(t, 0.7, groups[1].rate, 1e-9)
}

func TestSiteRequestReconciliationAggregatesOurRequestsOnly(t *testing.T) {
	probe := map[string]any{"upstream_billing_probe": map[string]any{"status": "ok", "data": map[string]any{"effective_rate_multiplier": 0.7}}}
	accounts := &siteAccountRepoStub{accounts: []Account{
		{ID: 170, Name: "ccmax", Credentials: map[string]any{"base_url": "https://vip.hsnb.fun", "api_key": "k"}, Extra: probe},
		{ID: 171, Name: "ccmax (Fable)", Credentials: map[string]any{"base_url": "https://vip.hsnb.fun", "api_key": "k"}},
	}}
	keyActual := 99.0
	repo := &siteAuditRepoStub{
		rows: []SiteRequestUsageRow{
			{AccountID: 170, UsageDate: "2026-12-07", Requests: 10, UserCharged: 80, UpstreamCharged: 7, WaivedRequests: 1, WaivedUserAmount: 8},
			{AccountID: 171, UsageDate: "2026-12-07", Requests: 2, UserCharged: 0, UpstreamCharged: 3.5, LossRequests: 2, LossAmount: 3.5, CutRequests: 4},
		},
		// 整个 key 的上游账单包含另一个站点的用量，只作参考，不参与逐条对账。
		bills: []UpstreamBillingReconciliation{{AccountID: 170, UsageDate: "2026-12-07", UpstreamActualCost: keyActual, UpstreamRequests: 900}},
	}
	svc := NewUpstreamBillingAuditService(repo, accounts, nil, "Asia/Shanghai")
	items, err := svc.SiteRequestReconciliation(context.Background(), "2026-12-07", "2026-12-07")
	require.NoError(t, err)
	require.Len(t, items, 1)
	it := items[0]
	require.Equal(t, int64(170), it.AccountID)
	require.Equal(t, []int64{170, 171}, it.MemberAccountIDs)
	require.Equal(t, "ccmax + ccmax (Fable)", it.AccountName)
	require.EqualValues(t, 12, it.Requests)
	require.InDelta(t, 80, it.UserCharged, 1e-9)
	require.InDelta(t, 10.5, it.UpstreamCharged, 1e-9)
	require.InDelta(t, 69.5, it.Margin, 1e-9)
	require.EqualValues(t, 2, it.LossRequests)
	require.InDelta(t, 3.5, it.LossAmount, 1e-9)
	require.EqualValues(t, 4, it.CutRequests)
	require.InDelta(t, 8, it.WaivedUserAmount, 1e-9)
	require.NotNil(t, it.KeyBillActual)
	require.InDelta(t, keyActual, *it.KeyBillActual, 1e-9)
	require.Equal(t, SiteRateSourceUpstream, it.RateSource)
	require.Equal(t, []float64{0.7, 0.7}, repo.gotRates, "共用 key 的账号使用同一个上游倍率")

	_, err = svc.SiteRequestReconciliation(context.Background(), "2026-12-08", "2026-12-01")
	require.Error(t, err)
	_, err = svc.SiteRequestReconciliation(context.Background(), "2026-01-01", "2026-12-01")
	require.Error(t, err, "范围过大")
}
