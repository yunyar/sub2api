//go:build unit

package service

import (
	"context"
	"fmt"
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
	require.Equal(t, StreamBillingWaiveUnverifiedDeliveredUsage, incompleteStreamWaiveReason(&streamingResult{clientDisconnect: true, contentDelivered: true}))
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

func TestPartialStreamUsage_ClientCancelRequiresVerifiedOutput(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	resp := &http.Response{Header: http.Header{}}
	sr := &streamingResult{usage: &ClaudeUsage{InputTokens: 10, OutputTokens: 500}, clientDisconnect: true, contentDelivered: true}
	result := partialStreamUsageResult(c, resp, sr, "m", "m", time.Now(), waiverErr("stream usage incomplete after disconnect"))
	require.NotNil(t, result)
	require.True(t, result.DownstreamBillingWaived)
	require.Equal(t, StreamBillingWaiveUnverifiedDeliveredUsage, result.DownstreamBillingWaiveReason)
	sr.deliveredOutputTokens = anthropicFinalOutputTokens(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":500}}`)
	require.NotNil(t, sr.deliveredOutputTokens)
	require.Empty(t, completedStreamWaiveReason(sr))
	sr.usage.OutputTokens++
	require.Equal(t, StreamBillingWaiveUnverifiedDeliveredUsage, completedStreamWaiveReason(sr))
}

func TestShouldWaiveDownstreamBilling_LegacySwitch(t *testing.T) {
	gone := &ForwardResult{DownstreamBillingWaived: true, DownstreamBillingWaiveReason: StreamBillingWaiveClientGoneBeforeContent}
	upstream := &ForwardResult{DownstreamBillingWaived: true, DownstreamBillingWaiveReason: StreamBillingWaiveUpstreamIncomplete}
	reason, inputOnly := resolveStreamDisconnectBilling(nil, gone, nil)
	require.Equal(t, StreamBillingWaiveClientGoneBeforeContent, reason)
	require.False(t, inputOnly)

	legacy := &config.Config{Gateway: config.GatewayConfig{BillIncompleteStreamWithoutContent: true}}
	reason, inputOnly = resolveStreamDisconnectBilling(legacy, gone, nil)
	require.Empty(t, reason)
	require.False(t, inputOnly)

	reason, inputOnly = resolveStreamDisconnectBilling(legacy, upstream, &ClientDisconnectBillingPolicy{})
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, reason)
	require.False(t, inputOnly)
}

func TestClientDisconnectBillingPolicy(t *testing.T) {
	ctx := context.Background()
	repo := &panelRateLimitSettingRepo{}
	cfg := &config.Config{Gateway: config.GatewayConfig{BillIncompleteStreamWithoutContent: true}}
	settings := NewSettingService(repo, cfg)

	// 数据库没有保存策略时回退到配置默认值（与结算路径一致）。
	waiveBeforeContent := func() bool {
		if policy := settings.clientDisconnectBillingPolicy(ctx); policy != nil {
			return policy.WaiveBeforeContent
		}
		return defaultClientDisconnectBillingPolicy(cfg).WaiveBeforeContent
	}
	defaults, err := settings.GetClientDisconnectBillingPolicy(ctx)
	require.NoError(t, err)
	require.Equal(t, ClientDisconnectBillingPolicy{WaiveUnverifiedOutput: true}, defaults)
	require.False(t, waiveBeforeContent())

	saved := ClientDisconnectBillingPolicy{WaiveBeforeContent: true, WaiveVerifiedOutput: true}
	require.NoError(t, settings.SetClientDisconnectBillingPolicy(ctx, saved))
	require.True(t, waiveBeforeContent())
	loaded := NewSettingService(repo, cfg).clientDisconnectBillingPolicy(ctx)
	require.Equal(t, &saved, loaded)

	delivered := 500
	result := &ForwardResult{Stream: true, ClientDisconnect: true, Usage: ClaudeUsage{OutputTokens: delivered}, DeliveredOutputTokens: &delivered}
	reason, inputOnly := resolveStreamDisconnectBilling(cfg, result, loaded)
	require.Equal(t, StreamBillingWaiveVerifiedDeliveredUsage, reason)
	require.False(t, inputOnly)
	result.ClientDisconnect = false
	reason, inputOnly = resolveStreamDisconnectBilling(cfg, result, loaded)
	require.Empty(t, reason)
	require.False(t, inputOnly)

	result.ClientDisconnect = true
	result.DeliveredOutputTokens = nil
	result.DownstreamBillingWaived = true
	result.DownstreamBillingWaiveReason = StreamBillingWaiveUnverifiedDeliveredUsage
	reason, inputOnly = resolveStreamDisconnectBilling(cfg, result, loaded)
	require.Empty(t, reason)
	require.True(t, inputOnly)
	result.DownstreamBillingWaiveReason = StreamBillingWaiveClientGoneBeforeContent
	reason, inputOnly = resolveStreamDisconnectBilling(cfg, result, &ClientDisconnectBillingPolicy{})
	require.Empty(t, reason)
	require.True(t, inputOnly)
}

func TestStreamDisconnectInputCost(t *testing.T) {
	cost := &CostBreakdown{
		InputCost: 2, CacheCreationCost: 4, CacheReadCost: 1, OutputCost: 20,
		TotalCost: 27, ActualCost: 54, BillingMode: string(BillingModeToken),
	}
	limited := streamDisconnectInputCost(cost, 2)
	require.Equal(t, 7.0, limited.TotalCost)
	require.Equal(t, 14.0, limited.ActualCost)
	require.Equal(t, 54.0, cost.ActualCost)
	cost.BillingMode = string(BillingModePerRequest)
	require.Zero(t, streamDisconnectInputCost(cost, 2).ActualCost)
}

func TestRecordUsage_ClientDisconnectPolicyLimitsBalanceDebit(t *testing.T) {
	for _, waive := range []bool{true, false} {
		name := "input and cache only"
		if waive {
			name = "full waiver"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			cfg := &config.Config{Default: config.DefaultConfig{RateMultiplier: 2}}
			settings := NewSettingService(&panelRateLimitSettingRepo{}, cfg)
			require.NoError(t, settings.SetClientDisconnectBillingPolicy(ctx, ClientDisconnectBillingPolicy{
				WaiveBeforeContent: true, WaiveUnverifiedOutput: waive,
			}))
			logRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			billingRepo := &openAIRecordUsageBillingRepoStub{}
			svc := &GatewayService{
				cfg: cfg, settingService: settings, billingService: NewBillingService(cfg, nil),
				usageLogRepo: logRepo, usageBillingRepo: billingRepo, deferredService: &DeferredService{},
			}
			result := &ForwardResult{
				RequestID: "disconnect-test", Model: "claude-opus-4.5",
				Stream: true, ClientDisconnect: true,
				DownstreamBillingWaived: true, DownstreamBillingWaiveReason: StreamBillingWaiveUnverifiedDeliveredUsage,
				Usage: ClaudeUsage{InputTokens: 100, CacheCreationInputTokens: 50, OutputTokens: 500},
			}
			require.NoError(t, svc.recordUsageCore(ctx, &recordUsageCoreInput{
				Result: result, APIKey: &APIKey{ID: 2}, User: &User{ID: 1}, Account: &Account{ID: 3},
			}))
			log := logRepo.lastLog
			require.NotNil(t, log)
			require.Equal(t, 500, log.OutputTokens)
			require.Positive(t, log.OutputCost)
			if waive {
				require.Zero(t, billingRepo.calls)
				require.Zero(t, log.ActualCost)
				require.NotNil(t, log.StreamBillingWaiveReason)
			} else {
				require.Equal(t, 1, billingRepo.calls)
				expected := (log.InputCost + log.CacheCreationCost) * 2
				require.Positive(t, expected)
				require.InDelta(t, expected, billingRepo.lastCmd.BalanceCost, 1e-12)
				require.InDelta(t, expected, log.ActualCost, 1e-12)
				require.Nil(t, log.StreamBillingWaiveReason)
			}
		})
	}
}

type waiverErr string

func (e waiverErr) Error() string { return string(e) }

// 客户端在首包前就断开：网关继续把上游读完（中转上游不会因此停止计费），
// 拿到真实用量，由结算规则决定是否向下游免扣。
func TestHandleStreamingResponse_ClientGoneBeforeContentKeepsDraining(t *testing.T) {
	c := newBillingWaiverTestContext(t, true)
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		rateLimitService: &RateLimitService{},
	}
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"cache_creation_input_tokens\":900000}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":321}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}
	result, err := svc.handleStreamingResponse(context.Background(), resp, c, &Account{ID: 1}, time.Now(), "m", "m", false)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.True(t, result.clientDisconnect)
	require.False(t, result.contentDelivered)
	require.Equal(t, 900000, result.usage.CacheCreationInputTokens)
	require.Equal(t, 321, result.usage.OutputTokens, "上游完整生成的输出必须被记录，才能和上游账单对上")
	require.Equal(t, StreamBillingWaiveClientGoneBeforeContent, completedStreamWaiveReason(result))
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

func TestAnthropicPassthrough_DataOnlyErrorWithUsageIsWaived(t *testing.T) {
	c := newBillingWaiverTestContext(t, false)
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		rateLimitService: &RateLimitService{},
	}
	body := "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"cache_creation_input_tokens\":784315}}}\n\n" +
		"data: {\"type\":\"error\",\"error\":{\"type\":\"insufficient_quota\"}}\n\n" +
		"data: {\"type\":\"message_stop\"}\n\n"
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	result, err := svc.handleStreamingResponseAnthropicAPIKeyPassthrough(context.Background(), resp, c, &Account{ID: 1}, time.Now(), "m")
	var sseErr *sseStreamErrorEventError
	require.ErrorAs(t, err, &sseErr)
	require.NotNil(t, result)
	require.Equal(t, 784315, result.usage.CacheCreationInputTokens)
	partial := partialStreamUsageResult(c, resp, result, "m", "m", time.Now(), err)
	require.NotNil(t, partial)
	require.True(t, partial.DownstreamBillingWaived)
	require.Equal(t, StreamBillingWaiveUpstreamIncomplete, partial.DownstreamBillingWaiveReason)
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
	detail string
	calls  int
}

func (p *probeTesterStub) RunAutoPauseProbe(context.Context, int64, string) (*ScheduledTestResult, error) {
	p.calls++
	return &ScheduledTestResult{Status: p.status, ErrorMessage: p.detail}, nil
}

func newAutoPauseAccount(enabled bool) *Account {
	return &Account{
		ID:          170,
		Name:        "ccmax",
		Status:      StatusActive,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Schedulable: true,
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
	require.Equal(t, "", ClassifyAutoPauseError(429, []byte("Too many concurrent requests")))
	require.Equal(t, AutoPauseKindQuota, ClassifyAutoPauseError(402, nil))
	require.Equal(t, "", ClassifyAutoPauseError(500, []byte(`{"error":{"message":"internal"}}`)))
	require.Equal(t, "", ClassifyAutoPauseError(400, []byte(`{"error":{"message":"bad request"}}`)))
}

func TestAutoPauseProbe_OnlyProbeFailuresCount(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed", detail: "insufficient_quota"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	svc.refreshAccounts()

	body := []byte(`{"error":{"message":"Insufficient balance, withholding failed","type":"insufficient_quota"}}`)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			rl.HandleUpstreamError(context.Background(), acc, http.StatusTooManyRequests, http.Header{}, body)
		})
	}
	wg.Wait()
	require.Zero(t, repo.setCalls)
	require.Zero(t, tester.calls)
	for i := 0; i < 2; i++ {
		svc.probe(acc.ID)
	}
	require.Equal(t, 0, repo.setCalls, "未达阈值不应暂停")
	svc.probe(acc.ID)
	require.Equal(t, 1, repo.setCalls)
	kind, paused := isAutoPausedByProbe(repo.account, time.Now())
	require.True(t, paused)
	require.Equal(t, AutoPauseKindQuota, kind)
	require.Len(t, svc.Statuses(), 1)
}

func TestAutoPauseProbe_SuccessAndGeneric429BreakFailureStreak(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed", detail: "No available accounts"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	svc.refreshAccounts()
	svc.probe(acc.ID)
	svc.probe(acc.ID)
	tester.status = "success"
	svc.probe(acc.ID)
	tester.status = "failed"
	svc.probe(acc.ID)
	svc.probe(acc.ID)
	require.Zero(t, repo.setCalls)
	tester.detail = "API returned 429: Too many concurrent requests"
	for i := 0; i < 4; i++ {
		svc.probe(acc.ID)
	}
	require.Zero(t, repo.setCalls)
}

func TestAutoPauseProbe_DisabledAccountIgnored(t *testing.T) {
	acc := newAutoPauseAccount(false)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "success"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	svc.refreshAccounts()
	require.Empty(t, svc.accounts)
	require.Zero(t, tester.calls)
	require.Equal(t, 0, repo.setCalls)
}

func TestAutoPauseProbe_ProbeResumesOnSuccess(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed", detail: "No available accounts"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	svc.refreshAccounts()
	for i := 0; i < 3; i++ {
		svc.probe(acc.ID)
	}
	require.Equal(t, 1, repo.setCalls)

	// 探测失败：保持暂停并续期。
	svc.probe(acc.ID)
	require.Equal(t, 4, tester.calls)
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

func TestAutoPauseProbe_ManualClearStartsNewFailureStreak(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	tester := &probeTesterStub{status: "failed", detail: "No available accounts"}
	svc := NewAccountAutoPauseProbeService(rl, repo, tester)
	svc.refreshAccounts()
	for i := 0; i < 3; i++ {
		svc.probe(acc.ID)
	}
	// 管理员手动解除。
	_ = repo.ClearTempUnschedulable(context.Background(), acc.ID)
	svc.probe(acc.ID)
	require.Equal(t, 4, tester.calls)
	require.Equal(t, 1, repo.setCalls)
	require.Empty(t, svc.Statuses())
}

func TestAutoPauseProbe_RestoreAfterRestart(t *testing.T) {
	acc := newAutoPauseAccount(true)
	repo := &autoPauseRepoStub{account: acc}
	rl := &RateLimitService{accountRepo: repo}
	first := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "failed", detail: "insufficient_quota"})
	first.refreshAccounts()
	for i := 0; i < 3; i++ {
		first.probe(acc.ID)
	}
	second := NewAccountAutoPauseProbeService(rl, repo, &probeTesterStub{status: "success"})
	second.refreshAccounts()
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
	// 12-07 账号 166 的真实数据：上游实扣比按本地记录应扣多出约 626，且上游多 2439 次请求。
	rate := 0.8
	r := &UpstreamBillingReconciliation{UpstreamRequests: 158037, LocalRequests: 155598, UpstreamCost: 13126.03, LocalCost: 12342.85,
		UpstreamActualCost: 10500.83, ObservedRate: &rate, LocalWaivedRequests: 323, LocalWaivedCost: 111.51, CutRequests: 2100}
	status, msg := evaluateReconciliation(r, false)
	require.Equal(t, UpstreamReconcileStatusMismatch, status)
	require.Contains(t, msg, "上游多扣 626.55")
	require.Contains(t, msg, "上游多 2439 次请求")
	require.Contains(t, msg, "其中 2100 次")
	require.Contains(t, msg, "上游已收 89.21")
	finalizeReconciliationDerived(r)
	require.InDelta(t, 9874.28, *r.ShouldPay, 1e-6)
	require.InDelta(t, 626.55, r.OverchargeEstimate, 1e-6)
	require.InDelta(t, 89.208, r.WaivedUpstreamCost, 1e-6)
	require.EqualValues(t, 2439, r.RequestDiff)

	// 上游倍率与本地一致：不再单独判「倍率不符」，同口径无差额即一致。
	expected := 0.7
	same := &UpstreamBillingReconciliation{UpstreamRequests: 100, LocalRequests: 100, UpstreamCost: 100, LocalCost: 99.5, UpstreamActualCost: 73, ExpectedRate: &expected}
	same.ObservedRate = ptrFloat(0.73)
	status, _ = evaluateReconciliation(same, false)
	require.Equal(t, UpstreamReconcileStatusOK, status)

	over := &UpstreamBillingReconciliation{UpstreamRequests: 200, LocalRequests: 100, UpstreamCost: 150, LocalCost: 100, UpstreamActualCost: 150}
	status, msg = evaluateReconciliation(over, false)
	require.Equal(t, UpstreamReconcileStatusMismatch, status)
	require.Contains(t, msg, "上游多 100 次请求没有本地用量记录")

	status, _ = evaluateReconciliation(over, true)
	require.Equal(t, UpstreamReconcileStatusPartial, status)

	// 上游少扣不算多扣。
	under := &UpstreamBillingReconciliation{UpstreamCost: 90, LocalCost: 100, UpstreamActualCost: 72, ObservedRate: &rate}
	finalizeReconciliationDerived(under)
	require.Zero(t, under.OverchargeEstimate)
	require.InDelta(t, -8, under.CostDiff, 1e-6)
}

func TestGroupUpstreamAccountsBySameCredential(t *testing.T) {
	probeOK := map[string]any{"upstream_billing_probe": map[string]any{"status": "ok", "data": map[string]any{"effective_rate_multiplier": 0.7}}}
	acc := func(id int64, base, key string, extra map[string]any) Account {
		return Account{ID: id, Status: StatusActive, Credentials: map[string]any{"base_url": base, "api_key": key}, Extra: extra}
	}
	accounts := []Account{
		acc(171, "https://vip.hsnb.fun/", "sk-shared", nil),    // 同 key，未开探测，也要并进来
		acc(170, "https://VIP.hsnb.fun", "sk-shared", probeOK), // 地址大小写、末尾斜杠不同也算同一上游
		acc(166, "https://lolawa.com", "sk-lolawa", probeOK),
		acc(200, "https://other.example", "sk-x", nil), // 无人可对账：整组跳过
		acc(201, "https://lolawa.com", "sk-different", probeOK),
	}
	accounts[0].Status = StatusDisabled
	groups := groupUpstreamAccounts(accounts)
	require.Len(t, groups, 3)
	require.Equal(t, int64(166), groups[0].canonical.ID)
	require.Equal(t, []int64{166}, groups[0].memberIDs())
	require.Equal(t, int64(170), groups[1].canonical.ID)
	require.Equal(t, []int64{170, 171}, groups[1].memberIDs())
	require.Equal(t, int64(201), groups[2].canonical.ID)
	require.Equal(t, "claude-ccmax + ccmax", groupDisplayName(166, []int64{166, 170}, map[int64]string{166: "claude-ccmax", 170: "ccmax"}))
	require.Equal(t, "solo", groupDisplayName(9, []int64{9}, map[int64]string{9: "solo"}))
}

func TestClassifyUpstreamCut(t *testing.T) {
	live := newBillingWaiverTestContext(t, false)
	cause, ok := classifyUpstreamCut(live, waiverErr("stream data interval timeout"))
	require.True(t, ok)
	require.Equal(t, upstreamCutStreamIdleTimeout, cause)
	_, ok = classifyUpstreamCut(live, &UpstreamFailoverError{StatusCode: 503})
	require.False(t, ok, "上游明确拒绝的请求不计入切断")
	_, ok = classifyUpstreamCut(live, &sseStreamErrorEventError{RawData: "{}"})
	require.False(t, ok)
	_, ok = classifyUpstreamCut(live, context.Canceled)
	require.False(t, ok, "客户端仍在线时的取消不是切断")

	gone := newBillingWaiverTestContext(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gone.Request = gone.Request.WithContext(ctx)
	cause, ok = classifyUpstreamCut(gone, fmt.Errorf("stream usage incomplete after disconnect: %w", context.Canceled))
	require.True(t, ok)
	require.Equal(t, upstreamCutClientDisconnected, cause)
}

type cutAuditRepoStub struct {
	UpstreamBillingAuditRepository
	mu   sync.Mutex
	rows []UpstreamBillingAnomaly
}

func (r *cutAuditRepoStub) InsertAnomaly(_ context.Context, a *UpstreamBillingAnomaly) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, *a)
	return nil
}

func (r *cutAuditRepoStub) snapshot() []UpstreamBillingAnomaly {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]UpstreamBillingAnomaly(nil), r.rows...)
}

func TestRecordUpstreamCutWithoutUsageRequiresDispatch(t *testing.T) {
	repo := &cutAuditRepoStub{}
	rl := &RateLimitService{}
	rl.SetUpstreamBillingAuditService(NewUpstreamBillingAuditService(repo, nil, nil, ""))
	svc := &GatewayService{rateLimitService: rl}
	c := newBillingWaiverTestContext(t, false)
	attempt := time.Now()

	// 还没发往上游就失败：不记。
	svc.recordUpstreamCutWithoutUsage(context.Background(), c, &Account{ID: 166}, "claude-opus-5-5", attempt, waiverErr("stream data interval timeout"))
	time.Sleep(50 * time.Millisecond)
	require.Empty(t, repo.snapshot())

	markUpstreamDispatched(c)
	svc.recordUpstreamCutWithoutUsage(context.Background(), c, &Account{ID: 166}, "claude-opus-5-5", attempt, waiverErr("stream data interval timeout"))
	require.Eventually(t, func() bool { return len(repo.snapshot()) == 1 }, time.Second, 10*time.Millisecond)
	row := repo.snapshot()[0]
	require.Equal(t, UpstreamAnomalyCutWithoutUsage, row.Kind)
	require.Equal(t, int64(166), row.AccountID)
	require.Contains(t, row.Detail, "cause=stream_idle_timeout")
}
