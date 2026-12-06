//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// ---- 流计费免扣 ----

func newBillingWaiverTestContext(t *testing.T, failWrites bool) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	if failWrites {
		c.Writer = &failWriteResponseWriter{ResponseWriter: c.Writer}
	}
	return c
}

func TestIncompleteStreamWaiveReason(t *testing.T) {
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, incompleteStreamWaiveReason(nil))
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, incompleteStreamWaiveReason(&streamingResult{contentDelivered: true}))
	require.Equal(t, StreamBillingWaiveClientGoneBeforeContent, incompleteStreamWaiveReason(&streamingResult{clientDisconnect: true}))
	require.Equal(t, "", incompleteStreamWaiveReason(&streamingResult{clientDisconnect: true, contentDelivered: true}))
	require.Equal(t, "", completedStreamWaiveReason(&streamingResult{}))
	require.Equal(t, StreamBillingWaiveClientGoneBeforeContent, completedStreamWaiveReason(&streamingResult{clientDisconnect: true}))
}

// 事故样本：上游先发 message_start（携带 78 万缓存写），随后缺失结束事件。
// 旧逻辑按 message_start 的 usage 扣下游；新逻辑必须标记为下游免扣。
func TestPartialStreamUsage_UpstreamIncompleteIsWaived(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	resp := &http.Response{Header: http.Header{"X-Request-Id": []string{"up-1"}}}
	sr := &streamingResult{usage: &ClaudeUsage{CacheCreationInputTokens: 784315, OutputTokens: 24}}
	result := partialStreamUsageResult(c, resp, sr, "claude-opus-5-5", "claude-opus-5-5", time.Now(), waiverErr("stream usage incomplete: missing terminal event"))
	require.NotNil(t, result)
	require.True(t, result.DownstreamBillingWaived)
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, result.DownstreamBillingWaiveReason)
	require.Contains(t, result.StreamFailureDetail, "missing terminal event")
}

func TestPartialStreamUsage_ClientCancelAfterContentStillBilled(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	resp := &http.Response{Header: http.Header{}}
	sr := &streamingResult{usage: &ClaudeUsage{InputTokens: 10, OutputTokens: 500}, clientDisconnect: true, contentDelivered: true}
	result := partialStreamUsageResult(c, resp, sr, "m", "m", time.Now(), waiverErr("stream usage incomplete after disconnect"))
	require.NotNil(t, result)
	require.False(t, result.DownstreamBillingWaived)
}

func TestShouldWaiveDownstreamBilling_LegacySwitch(t *testing.T) {
	gone := &ForwardResult{DownstreamBillingWaived: true, DownstreamBillingWaiveReason: StreamBillingWaiveClientGoneBeforeContent}
	upstream := &ForwardResult{DownstreamBillingWaived: true, DownstreamBillingWaiveReason: StreamBillingWaiveUpstreamIncomplete}
	require.True(t, shouldWaiveDownstreamBilling(nil, gone))
	legacy := &config.Config{Gateway: config.GatewayConfig{BillIncompleteStreamWithoutContent: true}}
	require.False(t, shouldWaiveDownstreamBilling(legacy, gone))
	// 上游原因的中断无论开关如何都不向下游扣费。
	require.True(t, shouldWaiveDownstreamBilling(legacy, upstream))
	require.False(t, shouldWaiveDownstreamBilling(nil, &ForwardResult{}))
}

type waiverErr string

func (e waiverErr) Error() string { return string(e) }

// 客户端在首包前就断开：标准路径必须立即停止读取上游，并返回免扣原因。
func TestHandleStreamingResponse_ClientGoneBeforeContentStopsDraining(t *testing.T) {
	c := newBillingWaiverTestContext(t, true)
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		rateLimitService: &RateLimitService{},
	}
	pr, pw := io.Pipe()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: pr}
	go func() {
		_, _ = pw.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"cache_creation_input_tokens\":900000}}}\n\n"))
		// 上游继续生成很久；网关不应等待。
		time.Sleep(2 * time.Second)
		_ = pw.Close()
	}()
	start := time.Now()
	result, err := svc.handleStreamingResponse(context.Background(), resp, c, &Account{ID: 1}, time.Now(), "m", "m", false)
	_ = pr.Close()
	require.Error(t, err)
	require.ErrorIs(t, err, errClientGoneBeforeContent)
	require.Less(t, time.Since(start), 1500*time.Millisecond)
	require.NotNil(t, result)
	require.True(t, result.clientDisconnect)
	require.False(t, result.contentDelivered)
	require.Equal(t, StreamBillingWaiveClientGoneBeforeContent, incompleteStreamWaiveReason(result))
}

// 没有 event: 行、只有 data 的错误事件也必须识别为上游错误事件。
func TestHandleStreamingResponse_DataOnlyErrorEventIsTyped(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		rateLimitService: &RateLimitService{},
	}
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"cache_creation_input_tokens\":784315}}}\n\n" +
		"data: {\"error\":{\"message\":\"Insufficient balance, withholding failed\",\"type\":\"insufficient_quota\"},\"type\":\"error\"}\n\n"
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	result, err := svc.handleStreamingResponse(context.Background(), resp, c, &Account{ID: 1}, time.Now(), "m", "m", false)
	require.Error(t, err)
	var sseErr *sseStreamErrorEventError
	require.ErrorAs(t, err, &sseErr)
	require.NotNil(t, result)
	require.Equal(t, 784315, result.usage.CacheCreationInputTokens)
	require.False(t, result.contentDelivered)
}

func TestHandleStreamingResponse_ContentDeliveredFlag(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		rateLimitService: &RateLimitService{},
	}
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":3}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n"
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	result, err := svc.handleStreamingResponse(context.Background(), resp, c, &Account{ID: 1}, time.Now(), "m", "m", false)
	require.Error(t, err) // 缺少 message_stop
	require.NotNil(t, result)
	require.True(t, result.contentDelivered)
	// 上游原因中断，即使已下发内容也免扣。
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, incompleteStreamWaiveReason(result))
}

// ---- 自动暂停 + 主动探测 ----

type autoPauseRepoStub struct {
	AccountRepository
	mu       sync.Mutex
	account  *Account
	setCalls int
	clears   int
}

func (r *autoPauseRepoStub) SetTempUnschedulable(_ context.Context, _ int64, until time.Time, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setCalls++
	u := until
	r.account.TempUnschedulableUntil = &u
	r.account.TempUnschedulableReason = reason
	return nil
}

func (r *autoPauseRepoStub) ClearTempUnschedulable(_ context.Context, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clears++
	r.account.TempUnschedulableUntil = nil
	r.account.TempUnschedulableReason = ""
	return nil
}

func (r *autoPauseRepoStub) ClearModelRateLimits(context.Context, int64) error { return nil }

func (r *autoPauseRepoStub) GetByID(_ context.Context, _ int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *r.account
	return &cp, nil
}

func (r *autoPauseRepoStub) ListActive(context.Context) ([]Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return []Account{*r.account}, nil
}

type probeTesterStub struct {
	status string
	calls  int
}

func (p *probeTesterStub) RunTestBackground(context.Context, int64, string) (*ScheduledTestResult, error) {
	p.calls++
	return &ScheduledTestResult{Status: p.status, ErrorMessage: "still broke"}, nil
}

func newAutoPauseAccount(enabled bool) *Account {
	return &Account{
		ID:       170,
		Name:     "ccmax",
		Status:   StatusActive,
		Platform: PlatformAnthropic,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"pool_mode":                         true,
			"auto_pause_probe_enabled":          enabled,
			"auto_pause_probe_threshold":        float64(3),
			"auto_pause_probe_interval_seconds": float64(30),
		},
	}
}

func TestClassifyAutoPauseError(t *testing.T) {
	require.Equal(t, AutoPauseKindNoAvailable, ClassifyAutoPauseError(503, []byte(`{"error":{"message":"No available accounts: no available accounts"}}`)))
	require.Equal(t, AutoPauseKindQuota, ClassifyAutoPauseError(0, []byte(`{"error":{"message":"Insufficient balance, withholding failed","type":"insufficient_quota"}}`)))
	require.Equal(t, AutoPauseKindQuota, ClassifyAutoPauseError(429, nil))
	require.Equal(t, AutoPauseKindQuota, ClassifyAutoPauseError(402, nil))
	require.Equal(t, "", ClassifyAutoPauseError(500, []byte(`{"error":{"message":"internal"}}`)))
	require.Equal(t, "", ClassifyAutoPauseError(400, []byte(`{"error":{"message":"bad request"}}`)))
}

func TestAutoPauseProbe_PausesPoolModeAccountAfterThreshold(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	svc := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "success"})
	rl.SetAutoPauseProbeService(svc)

	body := []byte(`{"error":{"message":"Insufficient balance, withholding failed","type":"insufficient_quota"}}`)
	// 池模式账号：HandleUpstreamError 在池模式早退之前就要计数。
	for i := 0; i < 2; i++ {
		rl.HandleUpstreamError(context.Background(), acc, http.StatusTooManyRequests, http.Header{}, body)
	}
	require.Equal(t, 0, repo.setCalls, "未达阈值不应暂停")
	rl.HandleUpstreamError(context.Background(), acc, http.StatusTooManyRequests, http.Header{}, body)
	require.Equal(t, 1, repo.setCalls)
	kind, paused := isAutoPausedByProbe(repo.account, time.Now())
	require.True(t, paused)
	require.Equal(t, AutoPauseKindQuota, kind)
	require.Len(t, svc.Statuses(), 1)
}

func TestAutoPauseProbe_SuccessResetsCounter(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	svc := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "success"})
	rl.SetAutoPauseProbeService(svc)
	body := []byte(`No available accounts`)
	svc.RecordFailure(context.Background(), acc, 503, body)
	svc.RecordFailure(context.Background(), acc, 503, body)
	svc.RecordSuccess(acc.ID)
	svc.RecordFailure(context.Background(), acc, 503, body)
	svc.RecordFailure(context.Background(), acc, 503, body)
	require.Equal(t, 0, repo.setCalls, "成功请求应清零连续计数")
}

func TestAutoPauseProbe_DisabledAccountIgnored(t *testing.T) {
	acc := newAutoPauseAccount(false)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	svc := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "success"})
	for i := 0; i < 10; i++ {
		svc.RecordFailure(context.Background(), acc, 429, nil)
	}
	require.Equal(t, 0, repo.setCalls)
}

func TestAutoPauseProbe_ProbeResumesOnSuccess(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	for i := 0; i < 3; i++ {
		svc.RecordFailure(context.Background(), acc, 429, nil)
	}
	require.Equal(t, 1, repo.setCalls)

	// 探测失败：保持暂停并续期。
	svc.probe(acc.ID)
	require.Equal(t, 1, tester.calls)
	require.Equal(t, 2, repo.setCalls)
	_, paused := isAutoPausedByProbe(repo.account, time.Now())
	require.True(t, paused)
	require.Len(t, svc.Statuses(), 1)
	require.Equal(t, 1, svc.Statuses()[0].ProbeAttempts)

	// 探测成功：解除暂停。
	tester.status = "success"
	svc.probe(acc.ID)
	require.Equal(t, 1, repo.clears)
	require.Nil(t, repo.account.TempUnschedulableUntil)
	require.Empty(t, svc.Statuses())
}

func TestAutoPauseProbe_ManualClearStopsTracking(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	for i := 0; i < 3; i++ {
		svc.RecordFailure(context.Background(), acc, 429, nil)
	}
	// 管理员手动解除。
	_ = repo.ClearTempUnschedulable(context.Background(), acc.ID)
	svc.probe(acc.ID)
	require.Equal(t, 0, tester.calls)
	require.Empty(t, svc.Statuses())
}

func TestAutoPauseProbe_RestoreAfterRestart(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	first := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "failed"})
	for i := 0; i < 3; i++ {
		first.RecordFailure(context.Background(), acc, 429, nil)
	}
	second := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "success"})
	second.restore()
	require.Len(t, second.Statuses(), 1)
}

func TestAutoPauseConfigParsing(t *testing.T) {
	acc := &Account{Credentials: map[string]any{"auto_pause_probe_threshold": "0", "auto_pause_probe_interval_seconds": float64(1)}}
	require.Equal(t, autoPauseProbeDefaultThreshold, acc.GetAutoPauseProbeThreshold())
	require.Equal(t, autoPauseProbeMinInterval, acc.GetAutoPauseProbeInterval())
	acc.Credentials["auto_pause_probe_interval_seconds"] = float64(999999)
	require.Equal(t, autoPauseProbeMaxInterval, acc.GetAutoPauseProbeInterval())
	require.False(t, acc.IsAutoPauseProbeEnabled())
}

// ---- 上游对账判定 ----

func TestEvaluateReconciliation(t *testing.T) {
	rate := 0.8
	expected := 0.7
	r := &UpstreamBillingReconciliation{UpstreamRequests: 12303, LocalRequests: 12307, UpstreamCost: 2659.97, LocalCost: 2628.85, UpstreamActualCost: 1942.69, ObservedRate: &rate, ExpectedRate: &expected}
	status, msg := evaluateReconciliation(r, false)
	require.Equal(t, UpstreamReconcileStatusRate, status)
	require.Contains(t, msg, "倍率")

	ok := &UpstreamBillingReconciliation{UpstreamRequests: 100, LocalRequests: 100, UpstreamCost: 100, LocalCost: 99.5}
	status, _ = evaluateReconciliation(ok, false)
	require.Equal(t, UpstreamReconcileStatusOK, status)

	over := &UpstreamBillingReconciliation{UpstreamRequests: 200, LocalRequests: 100, UpstreamCost: 150, LocalCost: 100}
	status, msg = evaluateReconciliation(over, false)
	require.Equal(t, UpstreamReconcileStatusMismatch, status)
	require.Contains(t, msg, "请求数")

	status, _ = evaluateReconciliation(over, true)
	require.Equal(t, UpstreamReconcileStatusPartial, status)

	r2 := &UpstreamBillingReconciliation{UpstreamCost: 150, LocalCost: 100, LocalWaivedCost: 10, ObservedRate: &rate}
	finalizeReconciliationDerived(r2)
	require.InDelta(t, 50*0.8+10*0.8, r2.OverchargeEstimate, 1e-6)
}
