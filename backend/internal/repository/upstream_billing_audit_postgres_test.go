package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// TestUpstreamBillingAuditRepositoryWithPostgres 在隔离数据库上跑完整迁移，并覆盖台账 / 对账仓储的全部 SQL。
func TestUpstreamBillingAuditRepositoryWithPostgres(t *testing.T) {
	dsn := os.Getenv("PLAYGROUND_BILLING_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set PLAYGROUND_BILLING_POSTGRES_DSN to an isolated PostgreSQL server")
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	databaseName := fmt.Sprintf("upstream_billing_audit_%d", time.Now().UnixNano())
	_, err = root.ExecContext(t.Context(), "CREATE DATABASE "+databaseName)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, cleanupErr := root.ExecContext(context.Background(), "DROP DATABASE "+databaseName+" WITH (FORCE)")
		require.NoError(t, cleanupErr)
	})
	connectionURL, err := url.Parse(dsn)
	require.NoError(t, err)
	connectionURL.Path = "/" + databaseName
	db, err := sql.Open("postgres", connectionURL.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, ApplyMigrations(t.Context(), db))

	ctx := t.Context()
	repo := NewUpstreamBillingAuditRepository(db)
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	day := time.Date(2026, 12, 2, 10, 0, 0, 0, loc)

	userID, keyID := int64(374), int64(598)
	est := 6.6587
	require.NoError(t, repo.InsertAnomaly(ctx, &service.UpstreamBillingAnomaly{
		CreatedAt: day, AccountID: 170, UserID: &userID, APIKeyID: &keyID, RequestID: "client:a",
		UpstreamRequestID: "up-a", Model: "claude-opus-5-5", Kind: service.UpstreamAnomalyWaivedIncomplete,
		Detail: "stream usage incomplete: missing terminal event", CacheCreationTokens: 830460, OutputTokens: 755,
		EstimatedUpstreamCost: &est, WaivedDownstreamCost: 53.27, Status: service.UpstreamAnomalyStatusOpen,
	}))
	require.NoError(t, repo.InsertAnomaly(ctx, &service.UpstreamBillingAnomaly{
		CreatedAt: day.Add(time.Hour), AccountID: 170, Kind: service.UpstreamAnomalyStreamErrorEvent,
		Status: service.UpstreamAnomalyStatusOpen, CacheCreationTokens: 1000,
	}))

	acc := int64(170)
	items, total, err := repo.ListAnomalies(ctx, service.UpstreamBillingAnomalyFilter{AccountID: &acc, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 2)
	require.Equal(t, "up-a", items[1].UpstreamRequestID)
	require.NotNil(t, items[1].EstimatedUpstreamCost)
	require.Nil(t, items[0].UserID)
	require.Nil(t, items[0].SiteActualCost)
	require.Nil(t, items[1].SiteActualCost, "missing site usage must not be reported as a zero charge")
	require.Nil(t, items[1].DeliveredOutputTokens)
	for _, requestID := range []string{"client:a", "up-a"} {
		found, count, lookupErr := repo.ListAnomalies(ctx, service.UpstreamBillingAnomalyFilter{RequestID: requestID, Page: 1, PageSize: 30})
		require.NoError(t, lookupErr)
		require.EqualValues(t, 1, count)
		require.Equal(t, items[1].ID, found[0].ID)
	}
	next, _, err := repo.ListAnomalies(ctx, service.UpstreamBillingAnomalyFilter{BeforeID: &items[0].ID, ScanByID: true, Page: 1, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, next, 1)
	require.Equal(t, items[1].ID, next[0].ID)

	summary, err := repo.SummarizeAnomalies(ctx, service.UpstreamBillingAnomalyFilter{})
	require.NoError(t, err)
	require.Len(t, summary, 1)
	require.EqualValues(t, 2, summary[0].Requests)
	require.InDelta(t, 53.27, summary[0].WaivedDownstreamCost, 1e-6)

	n, err := repo.UpdateAnomalyStatus(ctx, []int64{items[0].ID, items[1].ID}, service.UpstreamAnomalyStatusDisputed, "submitted to upstream")
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	items, _, err = repo.ListAnomalies(ctx, service.UpstreamBillingAnomalyFilter{Status: service.UpstreamAnomalyStatusDisputed, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "submitted to upstream", items[0].Note)

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	end := time.Date(2026, 12, 4, 0, 0, 0, 0, loc)
	daily, err := repo.LocalDailyUsage(ctx, []int64{170}, start, end, "Asia/Shanghai")
	require.NoError(t, err)
	require.Len(t, daily, 1)
	require.Equal(t, "2026-12-02", daily[0].UsageDate)
	require.EqualValues(t, 1, daily[0].WaivedRequests)
	require.EqualValues(t, 2, daily[0].AnomalyRequests)
	require.InDelta(t, est, daily[0].WaivedCost, 1e-6)
	require.InDelta(t, 53.27, daily[0].SiteWaivedCost, 1e-6)

	require.NoError(t, repo.InsertAnomaly(ctx, &service.UpstreamBillingAnomaly{
		CreatedAt: day.Add(2 * time.Hour), AccountID: 170, RequestID: "client:new-timed-charge",
		Kind: "disconnect_timing_verified", EstimatedUpstreamCost: &est, Status: service.UpstreamAnomalyStatusResolved,
	}))
	daily, err = repo.LocalDailyUsage(ctx, []int64{170}, start, end, "Asia/Shanghai")
	require.NoError(t, err)
	require.EqualValues(t, 1, daily[0].WaivedRequests)
	require.InDelta(t, 53.27, daily[0].SiteWaivedCost, 1e-6)
	// 我方已发出、未拿到用量就结束的请求单独计数，且不算作免扣请求；同一上游的其他账号一起汇总。
	require.NoError(t, repo.InsertAnomaly(ctx, &service.UpstreamBillingAnomaly{
		CreatedAt: day.Add(3 * time.Hour), AccountID: 171, RequestID: "client:cut-1",
		Kind: service.UpstreamAnomalyCutWithoutUsage, Status: service.UpstreamAnomalyStatusOpen,
	}))
	grouped, err := repo.LocalDailyUsage(ctx, []int64{170, 171}, start, end, "Asia/Shanghai")
	require.NoError(t, err)
	require.Len(t, grouped, 1)
	require.EqualValues(t, 1, grouped[0].CutRequests)
	require.EqualValues(t, 1, grouped[0].WaivedRequests)
	// 已核实结算、无减免的计时记录仍算台账条目，但不算免扣请求。
	require.EqualValues(t, 3, grouped[0].AnomalyRequests)
	single, err := repo.LocalDailyUsage(ctx, []int64{170}, start, end, "Asia/Shanghai")
	require.NoError(t, err)
	require.EqualValues(t, 0, single[0].CutRequests)
	historical, _, err := repo.ListAnomalies(ctx, service.UpstreamBillingAnomalyFilter{RequestID: "client:a", Page: 1, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, historical, 1)
	require.InDelta(t, 53.27, historical[0].WaivedDownstreamCost, 1e-6)
	require.Equal(t, "submitted to upstream", historical[0].Note)

	rate, expected, bal := 0.73, 0.7, 268.87
	rec := &service.UpstreamBillingReconciliation{
		AccountID: 170, UsageDate: "2026-12-02", UpstreamRequests: 12303, UpstreamCost: 2659.97, UpstreamActualCost: 1942.69,
		UpstreamBalance: &bal, LocalRequests: 12307, LocalCost: 2628.85, ObservedRate: &rate, ExpectedRate: &expected,
		Status: service.UpstreamReconcileStatusRate, Message: "rate", CheckedAt: time.Now(),
	}
	rec.MemberAccountIDs = []int64{170, 171}
	rec.CutRequests = 7
	require.NoError(t, repo.UpsertReconciliation(ctx, rec))
	stale := &service.UpstreamBillingReconciliation{AccountID: 171, UsageDate: "2026-12-02", Status: service.UpstreamReconcileStatusNoLocal, CheckedAt: time.Now()}
	require.NoError(t, repo.UpsertReconciliation(ctx, stale))
	require.NoError(t, repo.DeleteReconciliations(ctx, []int64{171}))
	merged := int64(171)
	gone, err := repo.ListReconciliations(ctx, service.UpstreamBillingReconciliationFilter{AccountID: &merged})
	require.NoError(t, err)
	require.Empty(t, gone)
	rec.UpstreamBalance = nil
	rec.Status = service.UpstreamReconcileStatusMismatch
	siteCharge, siteWaiver := 12.5, 53.27
	rec.SiteActualCost, rec.SiteWaivedCost = &siteCharge, &siteWaiver
	require.NoError(t, repo.UpsertReconciliation(ctx, rec))

	recs, err := repo.ListReconciliations(ctx, service.UpstreamBillingReconciliationFilter{AccountID: &acc, OnlyIssue: true})
	require.NoError(t, err)
	require.Len(t, recs, 1)
	require.Equal(t, service.UpstreamReconcileStatusMismatch, recs[0].Status)
	require.NotNil(t, recs[0].UpstreamBalance, "balance from an earlier check must be preserved")
	require.InDelta(t, bal, *recs[0].UpstreamBalance, 1e-6)
	require.InDelta(t, siteCharge, *recs[0].SiteActualCost, 1e-6)
	require.InDelta(t, siteWaiver, *recs[0].SiteWaivedCost, 1e-6)
	require.Equal(t, []int64{170, 171}, recs[0].MemberAccountIDs)
	require.EqualValues(t, 7, recs[0].CutRequests)
}
