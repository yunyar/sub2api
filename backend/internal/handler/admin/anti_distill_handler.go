package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AntiDistillHandler 防蒸馏（Claude 分组）配置与处置管理。
type AntiDistillHandler struct {
	service *service.AntiDistillService
}

func NewAntiDistillHandler(svc *service.AntiDistillService) *AntiDistillHandler {
	return &AntiDistillHandler{service: svc}
}

func (h *AntiDistillHandler) GetStatus(c *gin.Context) {
	status, err := h.service.Status(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

func (h *AntiDistillHandler) UpdateConfig(c *gin.Context) {
	var req service.AntiDistillConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	cfg, err := h.service.UpdateConfig(c.Request.Context(), req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, cfg)
}

func (h *AntiDistillHandler) ReleaseUser(c *gin.Context) {
	userID, err := strconv.ParseInt(strings.TrimSpace(c.Param("user_id")), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user_id")
		return
	}
	if err := h.service.ReleaseUser(c.Request.Context(), userID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"user_id": userID, "released": true})
}

type antiDistillFingerprintRequest struct {
	Fingerprint string `json:"fingerprint"`
}

func (h *AntiDistillHandler) DeleteFingerprint(c *gin.Context) {
	var req antiDistillFingerprintRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Fingerprint) == "" {
		response.BadRequest(c, "fingerprint is required")
		return
	}
	deleted, err := h.service.DeleteFingerprint(c.Request.Context(), req.Fingerprint)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": deleted})
}
