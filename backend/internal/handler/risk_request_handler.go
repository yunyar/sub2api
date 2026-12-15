package handler

import (
	"encoding/csv"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const riskRequestCSVMaxRows = 5000

// RiskRequestHandler 让下游（中转）按请求号查询自己名下被标记的风险请求：
// 用户后台走 JWT（/api/v1/user/risk-requests），程序拉取走 API Key（/v1/sub2api/risk-requests）。
type RiskRequestHandler struct {
	service *service.AntiDistillService
}

func NewRiskRequestHandler(svc *service.AntiDistillService) *RiskRequestHandler {
	return &RiskRequestHandler{service: svc}
}

func parseRiskRequestTime(v string) *time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return &t
		}
	}
	if sec, err := strconv.ParseInt(v, 10, 64); err == nil {
		t := time.Unix(sec, 0)
		return &t
	}
	return nil
}

func (h *RiskRequestHandler) List(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "unauthorized")
		return
	}
	q := service.AntiDistillRiskRequestQuery{
		UserID: subject.UserID,
		From:   parseRiskRequestTime(c.Query("since")),
		To:     parseRiskRequestTime(c.Query("until")),
		Search: strings.TrimSpace(c.Query("q")),
	}
	q.Page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	q.PageSize, _ = strconv.Atoi(c.DefaultQuery("page_size", "50"))
	if strings.EqualFold(c.Query("format"), "csv") {
		h.writeCSV(c, q)
		return
	}
	items, page, err := h.service.ListRiskRequests(c.Request.Context(), q)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if page == nil {
		response.Paginated(c, items, int64(len(items)), q.Page, q.PageSize)
		return
	}
	response.Paginated(c, items, page.Total, page.Page, page.PageSize)
}

func (h *RiskRequestHandler) writeCSV(c *gin.Context, q service.AntiDistillRiskRequestQuery) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="risk-requests.csv"`)
	_, _ = c.Writer.Write([]byte("\xEF\xBB\xBF")) // BOM，Excel 打开不乱码
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"time", "request_id", "kind", "score", "reason", "model", "api_key", "group", "device_id", "excerpt"})
	q.Page, q.PageSize = 1, 500
	rows := 0
	for rows < riskRequestCSVMaxRows {
		items, page, err := h.service.ListRiskRequests(c.Request.Context(), q)
		if err != nil || len(items) == 0 {
			break
		}
		for _, it := range items {
			_ = w.Write([]string{it.CreatedAt.Format(time.RFC3339), it.RequestID, it.Kind, strconv.Itoa(it.Score), it.Reason, it.Model, it.APIKeyName, it.GroupName, it.DeviceID, it.Excerpt})
			rows++
		}
		if page == nil || q.Page >= page.Pages {
			break
		}
		q.Page++
	}
	w.Flush()
}
