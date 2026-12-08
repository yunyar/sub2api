package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
)

// UpstreamAnomalyCutWithoutUsage 请求已经发往上游，但在拿到任何用量之前就结束了（客户端离开且
// drain 预算用尽、上游长时间无数据被超时切断等）。本地没有 usage_log，中转上游却可能把请求跑完
// 并计费；这类请求是「上游实扣 > 本地应扣」差额的主要来源，必须进入台账供管理员核对与申诉。
const UpstreamAnomalyCutWithoutUsage = "cut_without_usage"

const upstreamDispatchedAtKey = "upstream_billing_dispatched_at"

// Cut causes recorded in the anomaly detail.
const (
	upstreamCutClientDisconnected = "client_disconnected"
	upstreamCutStreamIdleTimeout  = "stream_idle_timeout"
	upstreamCutFirstOutput        = "first_output_deadline"
)

// markUpstreamDispatched 在把请求交给上游传输层之前调用。
func markUpstreamDispatched(c *gin.Context) {
	if c != nil {
		c.Set(upstreamDispatchedAtKey, time.Now())
	}
}

// upstreamDispatchedSince 返回本次尝试（since 之后）是否已把请求发往上游。
func upstreamDispatchedSince(c *gin.Context, since time.Time) (time.Time, bool) {
	if c == nil {
		return time.Time{}, false
	}
	v, ok := c.Get(upstreamDispatchedAtKey)
	if !ok {
		return time.Time{}, false
	}
	at, ok := v.(time.Time)
	if !ok || at.Before(since) {
		return time.Time{}, false
	}
	return at, true
}

// classifyUpstreamCut 判断一个没有产出用量的失败是否属于「我方或客户端一侧结束」。
// 上游明确返回的错误（HTTP 错误、流内错误事件）不算：上游不会为被拒绝的请求计费。
func classifyUpstreamCut(c *gin.Context, err error) (string, bool) {
	if err == nil {
		return "", false
	}
	var failoverErr *UpstreamFailoverError
	if errors.As(err, &failoverErr) {
		return "", false
	}
	var sseErr *sseStreamErrorEventError
	if errors.As(err, &sseErr) {
		return "", false
	}
	if errors.Is(err, pkghttputil.ErrUpstreamFirstOutputTimeout) {
		return upstreamCutFirstOutput, true
	}
	msg := err.Error()
	if strings.Contains(msg, "stream data interval timeout") || strings.Contains(msg, "after timeout") {
		return upstreamCutStreamIdleTimeout, true
	}
	clientGone := c != nil && c.Request != nil && c.Request.Context().Err() != nil
	if clientGone && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "stream usage incomplete")) {
		return upstreamCutClientDisconnected, true
	}
	return "", false
}

// recordUpstreamCutWithoutUsage 由 Forward 在返回 (nil, err) 时调用。
func (s *GatewayService) recordUpstreamCutWithoutUsage(ctx context.Context, c *gin.Context, account *Account, model string, attemptStart time.Time, err error) {
	if s == nil || account == nil {
		return
	}
	audit := s.rateLimitService.UpstreamBillingAudit()
	if audit == nil {
		return
	}
	dispatchedAt, dispatched := upstreamDispatchedSince(c, attemptStart)
	if !dispatched {
		return
	}
	cause, ok := classifyUpstreamCut(c, err)
	if !ok {
		return
	}
	a := &UpstreamBillingAnomaly{
		AccountID: account.ID,
		Model:     model,
		Kind:      UpstreamAnomalyCutWithoutUsage,
		Detail: fmt.Sprintf("cause=%s waited_ms=%d error=%s", cause, time.Since(dispatchedAt).Milliseconds(),
			truncateString(sanitizeUpstreamErrorMessage(err.Error()), 300)),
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
	audit.RecordAnomaly(ctx, a)
}
