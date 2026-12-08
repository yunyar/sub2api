package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// UpstreamBillingAuditHandler 管理端：上游扣费异常台账、上游对账、账号自动暂停探测状态。
type UpstreamBillingAuditHandler struct {
	audit     *service.UpstreamBillingAuditService
	autoPause *service.AccountAutoPauseProbeService
	settings  *service.SettingService
}

func NewUpstreamBillingAuditHandler(audit *service.UpstreamBillingAuditService, autoPause *service.AccountAutoPauseProbeService, settings *service.SettingService) *UpstreamBillingAuditHandler {
	return &UpstreamBillingAuditHandler{audit: audit, autoPause: autoPause, settings: settings}
}

func (h *UpstreamBillingAuditHandler) GetClientDisconnectBillingPolicy(c *gin.Context) {
	policy, err := h.settings.GetClientDisconnectBillingPolicy(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, policy)
}

func (h *UpstreamBillingAuditHandler) SetClientDisconnectBillingPolicy(c *gin.Context) {
	var req struct {
		UseLegacyRules        bool  `json:"use_legacy_rules"`
		WaiveBeforeContent    *bool `json:"waive_before_content" binding:"required"`
		WaiveUnverifiedOutput *bool `json:"waive_unverified_output" binding:"required"`
		WaiveVerifiedOutput   *bool `json:"waive_verified_output" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "all three waiver settings must be provided")
		return
	}
	policy := service.ClientDisconnectBillingPolicy{
		UseLegacyRules:        req.UseLegacyRules,
		WaiveBeforeContent:    *req.WaiveBeforeContent,
		WaiveUnverifiedOutput: *req.WaiveUnverifiedOutput,
		WaiveVerifiedOutput:   *req.WaiveVerifiedOutput,
	}
	if err := h.settings.SetClientDisconnectBillingPolicy(c.Request.Context(), policy); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, policy)
}

func parseOptionalInt64(c *gin.Context, key string) (*int64, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return nil, false
	}
	return &v, true
}

func parseDateRange(c *gin.Context) (*time.Time, *time.Time, bool) {
	var start, end *time.Time
	if s := strings.TrimSpace(c.Query("start_date")); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			return nil, nil, false
		}
		start = &t
	}
	if s := strings.TrimSpace(c.Query("end_date")); s != "" {
		t, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			return nil, nil, false
		}
		t = t.AddDate(0, 0, 1)
		end = &t
	}
	return start, end, start == nil || end == nil || start.Before(*end)
}

func (h *UpstreamBillingAuditHandler) anomalyFilter(c *gin.Context) (service.UpstreamBillingAnomalyFilter, bool) {
	var f service.UpstreamBillingAnomalyFilter
	accountID, ok := parseOptionalInt64(c, "account_id")
	if !ok {
		return f, false
	}
	userID, ok := parseOptionalInt64(c, "user_id")
	if !ok {
		return f, false
	}
	start, end, ok := parseDateRange(c)
	if !ok {
		return f, false
	}
	f.AccountID, f.UserID = accountID, userID
	f.Start, f.End = start, end
	f.Kind = strings.TrimSpace(c.Query("kind"))
	f.RequestID = strings.TrimSpace(c.Query("request_id"))
	f.ScanByID = c.Query("scan_by_id") == "true"
	f.BeforeID, ok = parseOptionalInt64(c, "before_id")
	if !ok || (f.BeforeID != nil && !f.ScanByID) {
		return f, false
	}
	f.Status = strings.TrimSpace(c.Query("status"))
	f.Page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	f.PageSize, _ = strconv.Atoi(c.DefaultQuery("page_size", "50"))
	return f, true
}

// ListAnomalies GET /admin/upstream-billing/anomalies
func (h *UpstreamBillingAuditHandler) ListAnomalies(c *gin.Context) {
	f, ok := h.anomalyFilter(c)
	if !ok {
		response.BadRequest(c, "invalid filter")
		return
	}
	items, total, err := h.audit.ListAnomalies(c.Request.Context(), f)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	if f.PageSize <= 0 || f.PageSize > 1000 {
		f.PageSize = 50
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	response.Paginated(c, items, total, f.Page, f.PageSize)
}

// SummarizeAnomalies GET /admin/upstream-billing/anomalies/summary
func (h *UpstreamBillingAuditHandler) SummarizeAnomalies(c *gin.Context) {
	f, ok := h.anomalyFilter(c)
	if !ok {
		response.BadRequest(c, "invalid filter")
		return
	}
	items, err := h.audit.SummarizeAnomalies(c.Request.Context(), f)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, items)
}

type updateAnomalyStatusRequest struct {
	IDs    []int64 `json:"ids" binding:"required"`
	Status string  `json:"status" binding:"required"`
	Note   string  `json:"note"`
}

// UpdateAnomalyStatus POST /admin/upstream-billing/anomalies/status
func (h *UpstreamBillingAuditHandler) UpdateAnomalyStatus(c *gin.Context) {
	var req updateAnomalyStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if len(req.IDs) > 1000 {
		response.BadRequest(c, "too many ids")
		return
	}
	n, err := h.audit.UpdateAnomalyStatus(c.Request.Context(), req.IDs, req.Status, req.Note)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"updated": n})
}

// ListReconciliations GET /admin/upstream-billing/reconciliations
func (h *UpstreamBillingAuditHandler) ListReconciliations(c *gin.Context) {
	accountID, ok := parseOptionalInt64(c, "account_id")
	if !ok {
		response.BadRequest(c, "invalid account_id")
		return
	}
	start, end, ok := parseDateRange(c)
	if !ok {
		response.BadRequest(c, "invalid date")
		return
	}
	if end != nil {
		t := end.AddDate(0, 0, -1)
		end = &t
	}
	items, err := h.audit.ListReconciliations(c.Request.Context(), service.UpstreamBillingReconciliationFilter{
		AccountID: accountID, Start: start, End: end, OnlyIssue: c.Query("only_issue") == "true",
	})
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, items)
}

// SiteRequests GET /admin/upstream-billing/site-requests
// 按本站请求逐条累计的上游扣额与用户扣款（按上游、按天）。
func (h *UpstreamBillingAuditHandler) SiteRequests(c *gin.Context) {
	start := strings.TrimSpace(c.Query("start_date"))
	end := strings.TrimSpace(c.Query("end_date"))
	if start == "" || end == "" {
		response.BadRequest(c, "start_date and end_date are required")
		return
	}
	items, err := h.audit.SiteRequestReconciliation(c.Request.Context(), start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, items)
}

type runReconcileRequest struct {
	AccountID int64 `json:"account_id"`
	Days      int   `json:"days"`
}

// RunReconcile POST /admin/upstream-billing/reconcile
func (h *UpstreamBillingAuditHandler) RunReconcile(c *gin.Context) {
	var req runReconcileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if req.AccountID > 0 {
		items, err := h.audit.ReconcileAccount(c.Request.Context(), req.AccountID, req.Days)
		if err != nil {
			response.BadRequest(c, err.Error())
			return
		}
		response.Success(c, gin.H{"accounts": 1, "items": items})
		return
	}
	n, err := h.audit.ReconcileAll(c.Request.Context(), req.Days)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, gin.H{"accounts": n})
}

// AutoPauseStatuses GET /admin/upstream-billing/auto-pause
func (h *UpstreamBillingAuditHandler) AutoPauseStatuses(c *gin.Context) {
	response.Success(c, h.autoPause.Statuses())
}
