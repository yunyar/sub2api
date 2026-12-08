package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
)

// 上游扣费审计：
//  1. 台账（upstream_billing_anomalies）：网关没有向下游扣费、但上游很可能已经计量的请求，
//     例如流在客户端收到内容前中断、上游原因导致流不完整、上游流内错误事件。
//     下游不被异常扣费，同时管理员能看到这些请求在上游侧产生的成本并据此向上游申诉。
//  2. 对账（upstream_billing_reconciliations）：对 sub2api 兼容上游，按自然日读取上游
//     /v1/usage 的 daily_usage，比对上游报告的请求数 / 标准成本 / 实扣金额与本地记录，
//     发现上游多算请求、多算 token 或倍率与约定不符时标记为异常。

const (
	UpstreamAnomalyWaivedIncomplete  = "waived_upstream_incomplete"
	UpstreamAnomalyWaivedClientGone  = "waived_client_gone"
	UpstreamAnomalyUnverifiedUsage   = "waived_unverified_usage"
	UpstreamAnomalyVerifiedUsage     = "waived_verified_usage"
	UpstreamAnomalyStreamErrorEvent  = "upstream_error_event"
	UpstreamAnomalyStatusOpen        = "open"
	UpstreamAnomalyStatusDisputed    = "disputed"
	UpstreamAnomalyStatusResolved    = "resolved"
	UpstreamAnomalyStatusIgnored     = "ignored"
	UpstreamReconcileStatusOK        = "ok"
	UpstreamReconcileStatusMismatch  = "mismatch"
	UpstreamReconcileStatusRate      = "rate_mismatch"
	UpstreamReconcileStatusPartial   = "in_progress"
	UpstreamReconcileStatusNoLocal   = "no_local_usage"
	upstreamReconcileDefaultDays     = 7
	upstreamReconcileMaxDays         = 60
	upstreamReconcileInterval        = time.Hour
	upstreamLowBalanceWarningUSD     = 5.0
	upstreamReconcileRequestTimeout  = 30 * time.Second
	upstreamReconcileMaxBody         = 4 << 20
	upstreamReconcileCostToleranceAb = 1.0  // 美元
	upstreamReconcileCostTolerancePc = 0.02 // 2%
	upstreamReconcileRateTolerance   = 0.02
	upstreamReconcileReqTolerancePc  = 0.01
)

// UpstreamBillingAnomaly 台账条目。
type UpstreamBillingAnomaly struct {
	ID                    int64                    `json:"id"`
	CreatedAt             time.Time                `json:"created_at"`
	AccountID             int64                    `json:"account_id"`
	AccountName           string                   `json:"account_name,omitempty"`
	UserID                *int64                   `json:"user_id,omitempty"`
	APIKeyID              *int64                   `json:"api_key_id,omitempty"`
	GroupID               *int64                   `json:"group_id,omitempty"`
	RequestID             string                   `json:"request_id"`
	UpstreamRequestID     string                   `json:"upstream_request_id"`
	Model                 string                   `json:"model"`
	Kind                  string                   `json:"kind"`
	Detail                string                   `json:"detail"`
	Timing                *StreamDisconnectReceipt `json:"timing,omitempty"`
	InputTokens           int64                    `json:"input_tokens"`
	OutputTokens          int64                    `json:"output_tokens"`
	CacheCreationTokens   int64                    `json:"cache_creation_tokens"`
	CacheReadTokens       int64                    `json:"cache_read_tokens"`
	EstimatedUpstreamCost *float64                 `json:"estimated_upstream_cost,omitempty"`
	SiteActualCost        *float64                 `json:"site_actual_cost,omitempty"`
	DeliveredOutputTokens *int64                   `json:"delivered_output_tokens,omitempty"`
	UsageLogID            *int64                   `json:"usage_log_id,omitempty"`
	RateMultiplier        *float64                 `json:"rate_multiplier,omitempty"`
	InputCost             *float64                 `json:"input_cost,omitempty"`
	CacheCreationCost     *float64                 `json:"cache_creation_cost,omitempty"`
	CacheReadCost         *float64                 `json:"cache_read_cost,omitempty"`
	OutputCost            *float64                 `json:"output_cost,omitempty"`
	WaivedDownstreamCost  float64                  `json:"waived_downstream_cost"`
	Status                string                   `json:"status"`
	Note                  string                   `json:"note"`
	ResolvedAt            *time.Time               `json:"resolved_at,omitempty"`
}

// UpstreamBillingAnomalyFilter 台账查询条件。
type UpstreamBillingAnomalyFilter struct {
	AccountID *int64
	UserID    *int64
	Kind      string
	Status    string
	RequestID string
	BeforeID  *int64
	ScanByID  bool
	Start     *time.Time
	End       *time.Time
	Page      int
	PageSize  int
}

// UpstreamBillingAnomalySummary 按账号汇总。
type UpstreamBillingAnomalySummary struct {
	AccountID             int64   `json:"account_id"`
	AccountName           string  `json:"account_name"`
	Requests              int64   `json:"requests"`
	EstimatedUpstreamCost float64 `json:"estimated_upstream_cost"`
	WaivedDownstreamCost  float64 `json:"waived_downstream_cost"`
}

// UpstreamBillingReconciliation 对账结果（账号 + 自然日）。
type UpstreamBillingReconciliation struct {
	AccountID           int64     `json:"account_id"`
	AccountName         string    `json:"account_name,omitempty"`
	UsageDate           string    `json:"usage_date"`
	UpstreamRequests    int64     `json:"upstream_requests"`
	UpstreamCost        float64   `json:"upstream_cost"`
	UpstreamActualCost  float64   `json:"upstream_actual_cost"`
	UpstreamBalance     *float64  `json:"upstream_balance,omitempty"`
	LocalRequests       int64     `json:"local_requests"`
	LocalCost           float64   `json:"local_cost"`
	LocalWaivedRequests int64     `json:"local_waived_requests"`
	LocalWaivedCost     float64   `json:"local_waived_cost"`
	SiteActualCost      *float64  `json:"site_actual_cost,omitempty"`
	SiteWaivedCost      *float64  `json:"site_waived_cost,omitempty"`
	AnomalyRequests     int64     `json:"anomaly_requests"`
	ExpectedRate        *float64  `json:"expected_rate,omitempty"`
	ObservedRate        *float64  `json:"observed_rate,omitempty"`
	CostDiff            float64   `json:"cost_diff"`
	RequestDiff         int64     `json:"request_diff"`
	OverchargeEstimate  float64   `json:"overcharge_estimate"`
	Status              string    `json:"status"`
	Message             string    `json:"message"`
	CheckedAt           time.Time `json:"checked_at"`
}

// UpstreamBillingReconciliationFilter 对账结果查询条件。
type UpstreamBillingReconciliationFilter struct {
	AccountID *int64
	Start     *time.Time
	End       *time.Time
	OnlyIssue bool
}

// UpstreamLocalDailyUsage 本地按日聚合。
type UpstreamLocalDailyUsage struct {
	UsageDate             string
	Requests              int64
	Cost                  float64
	WaivedRequests        int64
	WaivedCost            float64
	AnomalyRequests       int64
	ChargedWaivedRequests int64
	SiteActualCost        float64
	SiteWaivedCost        float64
}

// UpstreamBillingAuditRepository 持久化接口。
type UpstreamBillingAuditRepository interface {
	InsertAnomaly(ctx context.Context, a *UpstreamBillingAnomaly) error
	ListAnomalies(ctx context.Context, f UpstreamBillingAnomalyFilter) ([]UpstreamBillingAnomaly, int64, error)
	SummarizeAnomalies(ctx context.Context, f UpstreamBillingAnomalyFilter) ([]UpstreamBillingAnomalySummary, error)
	UpdateAnomalyStatus(ctx context.Context, ids []int64, status, note string) (int64, error)
	LocalDailyUsage(ctx context.Context, accountID int64, start, end time.Time, tz string) ([]UpstreamLocalDailyUsage, error)
	UpsertReconciliation(ctx context.Context, r *UpstreamBillingReconciliation) error
	ListReconciliations(ctx context.Context, f UpstreamBillingReconciliationFilter) ([]UpstreamBillingReconciliation, error)
}

// UpstreamBillingAuditService 台账 + 对账。
type UpstreamBillingAuditService struct {
	repo           UpstreamBillingAuditRepository
	accountRepo    AccountRepository
	accountTestSvc *AccountTestService
	timezone       string

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	wg        sync.WaitGroup
	runMu     sync.Mutex
	now       func() time.Time
}

func NewUpstreamBillingAuditService(repo UpstreamBillingAuditRepository, accountRepo AccountRepository, accountTestSvc *AccountTestService, timezone string) *UpstreamBillingAuditService {
	if strings.TrimSpace(timezone) == "" {
		timezone = "Asia/Shanghai"
	}
	return &UpstreamBillingAuditService{
		repo:           repo,
		accountRepo:    accountRepo,
		accountTestSvc: accountTestSvc,
		timezone:       timezone,
		stopCh:         make(chan struct{}),
		now:            time.Now,
	}
}

// RecordAnomaly 异步写入台账（不阻塞请求路径）。
func (s *UpstreamBillingAuditService) RecordAnomaly(ctx context.Context, a *UpstreamBillingAnomaly) {
	if s == nil || s.repo == nil || a == nil || a.AccountID <= 0 {
		return
	}
	if a.Status == "" {
		a.Status = UpstreamAnomalyStatusOpen
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = s.now()
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		writeCtx, cancel := context.WithTimeout(bg, 10*time.Second)
		defer cancel()
		if err := s.repo.InsertAnomaly(writeCtx, a); err != nil {
			slog.Warn("upstream_billing_anomaly_insert_failed", "account_id", a.AccountID, "request_id", a.RequestID, "kind", a.Kind, "error", err)
		}
	}()
	slog.Warn("upstream_billing_anomaly", "account_id", a.AccountID, "request_id", a.RequestID, "upstream_request_id", a.UpstreamRequestID,
		"kind", a.Kind, "cache_creation_tokens", a.CacheCreationTokens, "output_tokens", a.OutputTokens, "waived_downstream_cost", a.WaivedDownstreamCost)
}

func (s *UpstreamBillingAuditService) ListAnomalies(ctx context.Context, f UpstreamBillingAnomalyFilter) ([]UpstreamBillingAnomaly, int64, error) {
	if f.PageSize <= 0 || f.PageSize > 1000 {
		f.PageSize = 50
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	items, total, err := s.repo.ListAnomalies(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	s.fillAnomalyAccountNames(ctx, items)
	for i := range items {
		if strings.HasPrefix(items[i].Detail, `{"version":2,"decision":`) {
			var receipt StreamDisconnectReceipt
			if json.Unmarshal([]byte(items[i].Detail), &receipt) == nil && receipt.Observed != "" {
				items[i].Timing = &receipt
				items[i].Detail = receipt.Error
			}
		}
	}
	return items, total, nil
}

func (s *UpstreamBillingAuditService) SummarizeAnomalies(ctx context.Context, f UpstreamBillingAnomalyFilter) ([]UpstreamBillingAnomalySummary, error) {
	items, err := s.repo.SummarizeAnomalies(ctx, f)
	if err != nil {
		return nil, err
	}
	names := s.accountNames(ctx)
	for i := range items {
		items[i].AccountName = names[items[i].AccountID]
	}
	return items, nil
}

func (s *UpstreamBillingAuditService) UpdateAnomalyStatus(ctx context.Context, ids []int64, status, note string) (int64, error) {
	switch status {
	case UpstreamAnomalyStatusOpen, UpstreamAnomalyStatusDisputed, UpstreamAnomalyStatusResolved, UpstreamAnomalyStatusIgnored:
	default:
		return 0, fmt.Errorf("invalid status %q", status)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return s.repo.UpdateAnomalyStatus(ctx, ids, status, strings.TrimSpace(note))
}

func (s *UpstreamBillingAuditService) ListReconciliations(ctx context.Context, f UpstreamBillingReconciliationFilter) ([]UpstreamBillingReconciliation, error) {
	items, err := s.repo.ListReconciliations(ctx, f)
	if err != nil {
		return nil, err
	}
	names := s.accountNames(ctx)
	for i := range items {
		items[i].AccountName = names[items[i].AccountID]
		finalizeReconciliationDerived(&items[i])
	}
	return items, nil
}

func (s *UpstreamBillingAuditService) accountNames(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	if s.accountRepo == nil {
		return out
	}
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		return out
	}
	for i := range accounts {
		out[accounts[i].ID] = accounts[i].Name
	}
	return out
}

func (s *UpstreamBillingAuditService) fillAnomalyAccountNames(ctx context.Context, items []UpstreamBillingAnomaly) {
	names := s.accountNames(ctx)
	for i := range items {
		items[i].AccountName = names[items[i].AccountID]
	}
}

// Start 启动周期对账。
func (s *UpstreamBillingAuditService) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			// 启动后稍等再跑，避开启动期高峰。
			select {
			case <-time.After(2 * time.Minute):
			case <-s.stopCh:
				return
			}
			s.runAll()
			ticker := time.NewTicker(upstreamReconcileInterval)
			defer ticker.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				case <-ticker.C:
					s.runAll()
				}
			}
		}()
	})
}

func (s *UpstreamBillingAuditService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		done := make(chan struct{})
		go func() { s.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
}

func (s *UpstreamBillingAuditService) runAll() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if _, err := s.ReconcileAll(ctx, 3); err != nil {
		slog.Warn("upstream_billing_reconcile_all_failed", "error", err)
	}
}

// ReconcileAll 对所有可对账账号执行对账，返回成功处理的账号数。
func (s *UpstreamBillingAuditService) ReconcileAll(ctx context.Context, days int) (int, error) {
	if s.accountRepo == nil {
		return 0, errors.New("account repository unavailable")
	}
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	for i := range accounts {
		acc := &accounts[i]
		if !upstreamReconcileEligible(acc) {
			continue
		}
		if _, err := s.ReconcileAccount(ctx, acc.ID, days); err != nil {
			slog.Info("upstream_billing_reconcile_account_skipped", "account_id", acc.ID, "error", err)
			continue
		}
		done++
	}
	return done, nil
}

// upstreamReconcileEligible 只对已确认是 sub2api 兼容上游（计费探测成功）的 API Key 账号对账，
// 避免拿账号 Key 去请求官方 API 不存在的路径。
func upstreamReconcileEligible(acc *Account) bool {
	if acc == nil || acc.GetCredential("api_key") == "" || acc.GetCredential("base_url") == "" {
		return false
	}
	if upstreamBillingProbeTargetIsOfficialAPI(acc.GetCredential("base_url")) {
		return false
	}
	if acc.Extra == nil {
		return false
	}
	probe, ok := acc.Extra["upstream_billing_probe"].(map[string]any)
	if !ok {
		return false
	}
	status, _ := probe["status"].(string)
	return status == "ok"
}

func upstreamExpectedRate(acc *Account) *float64 {
	if acc == nil || acc.Extra == nil {
		return nil
	}
	probe, ok := acc.Extra["upstream_billing_probe"].(map[string]any)
	if !ok {
		return nil
	}
	data, ok := probe["data"].(map[string]any)
	if !ok {
		return nil
	}
	if v, ok := data["effective_rate_multiplier"].(float64); ok && v > 0 {
		return &v
	}
	return nil
}

type upstreamUsageReply struct {
	Balance    *float64 `json:"balance"`
	Remaining  *float64 `json:"remaining"`
	DailyUsage []struct {
		Date       string  `json:"date"`
		Requests   int64   `json:"requests"`
		Cost       float64 `json:"cost"`
		ActualCost float64 `json:"actual_cost"`
	} `json:"daily_usage"`
}

// ReconcileAccount 对单个账号最近 days 天对账并写入结果。
func (s *UpstreamBillingAuditService) ReconcileAccount(ctx context.Context, accountID int64, days int) ([]UpstreamBillingReconciliation, error) {
	if days <= 0 {
		days = upstreamReconcileDefaultDays
	}
	if days > upstreamReconcileMaxDays {
		days = upstreamReconcileMaxDays
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil {
		return nil, fmt.Errorf("account %d not found", accountID)
	}
	if !upstreamReconcileEligible(account) {
		return nil, errors.New("account upstream does not expose sub2api billing endpoints (upstream billing probe must succeed first)")
	}
	reply, err := s.fetchUpstreamUsage(ctx, account, days)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(s.timezone)
	if err != nil {
		loc = time.Local
	}
	now := s.now().In(loc)
	today := now.Format("2006-01-02")
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	local, err := s.repo.LocalDailyUsage(ctx, accountID, start, end, s.timezone)
	if err != nil {
		return nil, err
	}
	localByDate := map[string]UpstreamLocalDailyUsage{}
	for _, l := range local {
		localByDate[l.UsageDate] = l
		if l.ChargedWaivedRequests > 0 {
			slog.Error("upstream_billing_waived_request_charged", "account_id", accountID,
				"usage_date", l.UsageDate, "requests", l.ChargedWaivedRequests)
		}
	}
	var balance *float64
	if reply.Balance != nil {
		balance = reply.Balance
	} else if reply.Remaining != nil {
		balance = reply.Remaining
	}
	if balance != nil {
		threshold := upstreamLowBalanceWarningUSD
		if configured, ok := resolveAccountExtraNumber(account.Extra, "upstream_billing_low_balance_usd"); ok && configured >= 0 {
			threshold = configured
		}
		if threshold > 0 && *balance < threshold {
			slog.Warn("upstream_billing_low_balance", "account_id", accountID, "balance", *balance, "threshold", threshold)
		}
	}
	expectedRate := upstreamExpectedRate(account)

	out := make([]UpstreamBillingReconciliation, 0, len(reply.DailyUsage))
	for _, d := range reply.DailyUsage {
		if d.Date == "" {
			continue
		}
		if t, err := time.ParseInLocation("2006-01-02", d.Date, loc); err != nil || t.Before(start) {
			continue
		}
		l := localByDate[d.Date]
		r := UpstreamBillingReconciliation{
			AccountID:           accountID,
			UsageDate:           d.Date,
			UpstreamRequests:    d.Requests,
			UpstreamCost:        d.Cost,
			UpstreamActualCost:  d.ActualCost,
			LocalRequests:       l.Requests,
			LocalCost:           l.Cost,
			LocalWaivedRequests: l.WaivedRequests,
			LocalWaivedCost:     l.WaivedCost,
			SiteActualCost:      &l.SiteActualCost,
			SiteWaivedCost:      &l.SiteWaivedCost,
			AnomalyRequests:     l.AnomalyRequests,
			ExpectedRate:        expectedRate,
			CheckedAt:           s.now(),
		}
		if d.Date == today {
			r.UpstreamBalance = balance
		}
		if d.Cost > 0 {
			rate := d.ActualCost / d.Cost
			r.ObservedRate = &rate
		}
		r.Status, r.Message = evaluateReconciliation(&r, d.Date == today)
		if err := s.repo.UpsertReconciliation(ctx, &r); err != nil {
			return nil, err
		}
		finalizeReconciliationDerived(&r)
		r.AccountName = account.Name
		out = append(out, r)
	}
	return out, nil
}

func finalizeReconciliationDerived(r *UpstreamBillingReconciliation) {
	r.CostDiff = round6(r.UpstreamCost - r.LocalCost)
	r.RequestDiff = r.UpstreamRequests - r.LocalRequests
	over := 0.0
	if r.CostDiff > 0 && r.ObservedRate != nil {
		over += r.CostDiff * *r.ObservedRate
	}
	if r.ExpectedRate != nil && r.ObservedRate != nil && *r.ObservedRate > *r.ExpectedRate {
		over += (*r.ObservedRate - *r.ExpectedRate) * math.Min(r.UpstreamCost, r.LocalCost)
	}
	// 本地免扣、但上游已计量的请求成本（按上游实际倍率折算）也是可向上游申诉的金额。
	if r.LocalWaivedCost > 0 && r.ObservedRate != nil {
		over += r.LocalWaivedCost * *r.ObservedRate
	}
	r.OverchargeEstimate = round6(over)
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// evaluateReconciliation 判定对账状态。今天的数据仍在累计，只提示不告警。
func evaluateReconciliation(r *UpstreamBillingReconciliation, isToday bool) (string, string) {
	if isToday {
		return UpstreamReconcileStatusPartial, "当日数据仍在累计，次日再判定"
	}
	if r.LocalRequests == 0 && r.UpstreamRequests > 0 {
		return UpstreamReconcileStatusNoLocal, fmt.Sprintf("上游记录 %d 次请求 / 成本 %.4f，本地无任何记录", r.UpstreamRequests, r.UpstreamCost)
	}
	var issues []string
	status := UpstreamReconcileStatusOK
	costDiff := r.UpstreamCost - r.LocalCost
	tolerance := math.Max(upstreamReconcileCostToleranceAb, r.LocalCost*upstreamReconcileCostTolerancePc)
	if costDiff > tolerance {
		status = UpstreamReconcileStatusMismatch
		issues = append(issues, fmt.Sprintf("上游标准成本比本地多 %.4f (%.2f%%)", costDiff, pct(costDiff, r.LocalCost)))
	}
	reqDiff := r.UpstreamRequests - r.LocalRequests
	if float64(reqDiff) > math.Max(5, float64(r.LocalRequests)*upstreamReconcileReqTolerancePc) {
		status = UpstreamReconcileStatusMismatch
		issues = append(issues, fmt.Sprintf("上游请求数比本地多 %d", reqDiff))
	}
	if r.ExpectedRate != nil && r.ObservedRate != nil && *r.ObservedRate-*r.ExpectedRate > upstreamReconcileRateTolerance {
		if status == UpstreamReconcileStatusOK {
			status = UpstreamReconcileStatusRate
		}
		issues = append(issues, fmt.Sprintf("上游实际倍率 %.4f 高于约定倍率 %.4f", *r.ObservedRate, *r.ExpectedRate))
	}
	if r.LocalWaivedRequests > 0 {
		issues = append(issues, fmt.Sprintf("含 %d 笔本地免扣请求（标准成本 %.4f），上游仍计费，可申诉", r.LocalWaivedRequests, r.LocalWaivedCost))
	}
	if r.AnomalyRequests > r.LocalWaivedRequests {
		issues = append(issues, fmt.Sprintf("另有 %d 笔上游错误事件请求未进入本地用量", r.AnomalyRequests-r.LocalWaivedRequests))
	}
	if len(issues) == 0 {
		return status, "一致"
	}
	return status, strings.Join(issues, "；")
}

func pct(a, b float64) float64 {
	if b == 0 {
		return 100
	}
	return a / b * 100
}

func (s *UpstreamBillingAuditService) fetchUpstreamUsage(ctx context.Context, account *Account, days int) (*upstreamUsageReply, error) {
	if s.accountTestSvc == nil || s.accountTestSvc.httpUpstream == nil {
		return nil, errors.New("upstream transport unavailable")
	}
	apiKey := account.GetCredential("api_key")
	baseURL, err := s.accountTestSvc.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, errors.New("invalid base_url")
	}
	proxyURL := ""
	if account.ProxyID != nil {
		if account.Proxy == nil {
			return nil, errors.New("proxy unavailable")
		}
		proxyURL = account.Proxy.URL()
	}
	reqCtx, cancel := context.WithTimeout(ctx, upstreamReconcileRequestTimeout)
	defer cancel()
	q := url.Values{}
	q.Set("days", fmt.Sprintf("%d", days))
	q.Set("timezone", s.timezone)
	endpoint := buildOpenAIEndpointURL(baseURL, "/v1/usage") + "?" + q.Encode()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req = req.WithContext(WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileDefault)))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	var tlsProfile *tlsfingerprint.Profile
	if s.accountTestSvc.tlsFPProfileService != nil {
		tlsProfile = s.accountTestSvc.tlsFPProfileService.ResolveTLSProfile(account)
	}
	resp, err := s.accountTestSvc.httpUpstream.DoWithTLS(req, proxyURL, account.ID, account.Concurrency, tlsProfile)
	if err != nil {
		return nil, errors.New("upstream usage request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, upstreamReconcileMaxBody))
	if err != nil {
		return nil, errors.New("upstream usage read failed")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream usage http %d", resp.StatusCode)
	}
	var reply upstreamUsageReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, errors.New("upstream usage response is not valid JSON")
	}
	if reply.DailyUsage == nil {
		return nil, errors.New("upstream usage response has no daily_usage")
	}
	return &reply, nil
}

// ---- 网关侧写台账 ----

// recordWaivedUsageAnomaly records full or partial waivers in the upstream audit.
func (s *GatewayService) recordWaivedUsageAnomaly(ctx context.Context, result *ForwardResult, usageLog *UsageLog, account *Account, reason string, waivedDownstream float64) {
	audit := s.rateLimitService.UpstreamBillingAudit()
	if audit == nil || result == nil || usageLog == nil || account == nil {
		return
	}
	kind := UpstreamAnomalyWaivedIncomplete
	switch reason {
	case timingReview, timingExceeded, timingInputOnly, timingVerified:
		kind = reason
	case StreamBillingWaiveClientGoneBeforeContent:
		kind = UpstreamAnomalyWaivedClientGone
	case StreamBillingWaiveUnverifiedDeliveredUsage:
		kind = UpstreamAnomalyUnverifiedUsage
	case StreamBillingWaiveVerifiedDeliveredUsage:
		kind = UpstreamAnomalyVerifiedUsage
	}
	est := usageLog.TotalCost
	detail := result.StreamFailureDetail
	if timing := result.disconnectTiming; timing != nil {
		detail = timing.receipt(reason, detail)
	}
	a := &UpstreamBillingAnomaly{
		AccountID:             account.ID,
		UserID:                &usageLog.UserID,
		APIKeyID:              &usageLog.APIKeyID,
		GroupID:               usageLog.GroupID,
		RequestID:             usageLog.RequestID,
		Model:                 usageLog.Model,
		Kind:                  kind,
		Detail:                detail,
		InputTokens:           int64(usageLog.InputTokens),
		OutputTokens:          int64(usageLog.OutputTokens),
		CacheCreationTokens:   int64(usageLog.CacheCreationTokens),
		CacheReadTokens:       int64(usageLog.CacheReadTokens),
		EstimatedUpstreamCost: &est,
		WaivedDownstreamCost:  waivedDownstream,
	}
	if (kind == timingVerified || kind == timingInputOnly) && waivedDownstream == 0 {
		a.Status = UpstreamAnomalyStatusResolved
	}
	if usageLog.UpstreamRequestID != nil {
		a.UpstreamRequestID = *usageLog.UpstreamRequestID
	}
	audit.RecordAnomaly(ctx, a)
}

// recordUpstreamBillingAnomaly 用于没有 usage_log 的失败请求（例如上游流内错误事件后走 failover）。
func (s *GatewayService) recordUpstreamBillingAnomaly(ctx context.Context, c *gin.Context, account *Account, model, mappedModel string, resp *http.Response, usage *ClaudeUsage, kind, detail string) {
	audit := s.rateLimitService.UpstreamBillingAudit()
	if audit == nil || account == nil || usage == nil || !usage.hasObservedTokens() {
		return
	}
	a := &UpstreamBillingAnomaly{
		AccountID:           account.ID,
		Model:               model,
		Kind:                kind,
		Detail:              detail,
		InputTokens:         int64(usage.InputTokens),
		OutputTokens:        int64(usage.OutputTokens),
		CacheCreationTokens: int64(usage.CacheCreationInputTokens),
		CacheReadTokens:     int64(usage.CacheReadInputTokens),
	}
	if resp != nil {
		a.UpstreamRequestID = resp.Header.Get("x-request-id")
	}
	if v, ok := ctx.Value(ctxkey.ClientRequestID).(string); ok && v != "" {
		a.RequestID = "client:" + v
	} else if v, ok := ctx.Value(ctxkey.RequestID).(string); ok {
		a.RequestID = v
	}
	if v, ok := ctx.Value(ctxkey.UserID).(int64); ok && v > 0 {
		a.UserID = &v
	}
	if c != nil {
		if v, ok := c.Get("api_key_id"); ok {
			if id, ok := v.(int64); ok {
				a.APIKeyID = &id
			}
		}
	}
	if s.billingService != nil {
		pricingModel := mappedModel
		if pricingModel == "" {
			pricingModel = model
		}
		if cost, err := s.billingService.CalculateCost(pricingModel, UsageTokens{
			InputTokens:           usage.InputTokens,
			OutputTokens:          usage.OutputTokens,
			CacheCreationTokens:   usage.CacheCreationInputTokens,
			CacheReadTokens:       usage.CacheReadInputTokens,
			CacheCreation5mTokens: usage.CacheCreation5mTokens,
			CacheCreation1hTokens: usage.CacheCreation1hTokens,
		}, 1); err == nil && cost != nil {
			v := cost.TotalCost
			a.EstimatedUpstreamCost = &v
		}
	}
	audit.RecordAnomaly(ctx, a)
}
