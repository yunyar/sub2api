package admin

import (
	"errors"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RequestContentHandler 请求内容留存：配置、占用统计与检索。
type RequestContentHandler struct {
	service *service.RequestContentService
}

func NewRequestContentHandler(svc *service.RequestContentService) *RequestContentHandler {
	return &RequestContentHandler{service: svc}
}

func (h *RequestContentHandler) GetStatus(c *gin.Context) {
	response.Success(c, h.service.Status(c.Request.Context()))
}

func (h *RequestContentHandler) UpdateConfig(c *gin.Context) {
	// 以当前配置为底，旧页面没带的字段保持不变。
	req := h.service.Status(c.Request.Context()).Config
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	cfg, err := h.service.UpdateConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

func requestContentQuery(c *gin.Context) service.RequestContentQuery {
	q := service.RequestContentQuery{
		Date:      strings.TrimSpace(c.Query("date")),
		Hour:      -1,
		RequestID: strings.TrimSpace(c.Query("request_id")),
		Keyword:   strings.TrimSpace(c.Query("keyword")),
		Refused:   c.Query("refused") == "true",
	}
	if v := strings.TrimSpace(c.Query("hour")); v != "" {
		if h, err := strconv.Atoi(v); err == nil {
			q.Hour = h
		} else {
			q.Hour = -2 // 非法值交给服务层拒绝
		}
	}
	q.UserID, _ = strconv.ParseInt(strings.TrimSpace(c.Query("user_id")), 10, 64)
	q.Limit, _ = strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	return q
}

func (h *RequestContentHandler) Search(c *gin.Context) {
	items, err := h.service.Search(requestContentQuery(c))
	if errors.Is(err, service.ErrRequestContentBadQuery) {
		response.BadRequest(c, "date (YYYY-MM-DD) is required; hour must be 0-23")
		return
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *RequestContentHandler) Get(c *gin.Context) {
	rec, err := h.service.Get(requestContentQuery(c))
	if errors.Is(err, service.ErrRequestContentBadQuery) {
		response.BadRequest(c, "date and request_id are required")
		return
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if rec == nil {
		response.NotFound(c, "request content not found")
		return
	}
	response.Success(c, rec)
}
