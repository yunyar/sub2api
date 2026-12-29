//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	antiDistillTestFrontierDetails = `"stop_reason":"refusal","stop_details":{"type":"refusal","category":"frontier_llm","explanation":"This request was blocked by our safety classifiers, as our systems flagged that it may involve work that could speed up frontier AI development."}`
	antiDistillTestFrontierJSON    = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5","content":[],` + antiDistillTestFrontierDetails + `,"usage":{"input_tokens":10,"output_tokens":0}}`
	antiDistillTestFrontierSSE     = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-opus-5\",\"content\":[],\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{" + antiDistillTestFrontierDetails + "},\"usage\":{\"output_tokens\":0}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
)

// passthroughFrontierRefusal 让请求先过防蒸馏检查，再由透传通道收到 200 frontier_llm 拒答。
func passthroughFrontierRefusal(t *testing.T, f *antiDistillFixture, body, id string, stream bool) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	require.Nil(t, f.svc.Check(context.Background(), c, antiDistillTestInput(body, id)))
	gw := &GatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}}
	if stream {
		resp.Header.Set("Content-Type", "text/event-stream")
		resp.Body = io.NopCloser(strings.NewReader(antiDistillTestFrontierSSE))
		_, err := gw.handleStreamingResponseAnthropicAPIKeyPassthrough(context.Background(), resp, c, &Account{ID: 175}, time.Now(), "claude-opus-5")
		require.NoError(t, err)
	} else {
		resp.Header.Set("Content-Type", "application/json")
		resp.Body = io.NopCloser(strings.NewReader(antiDistillTestFrontierJSON))
		_, err := gw.handleNonStreamingResponseAnthropicAPIKeyPassthrough(context.Background(), resp, c, &Account{ID: 175})
		require.NoError(t, err)
	}
	return c
}

func frontierLog(f *antiDistillFixture) *ContentModerationLog {
	for i := range f.logs.logs {
		if f.logs.logs[i].MatchedKeyword == AntiDistillRuleUpstreamFrontier {
			return &f.logs.logs[i]
		}
	}
	return nil
}

func frontierPointsTotal(f *antiDistillFixture) int {
	total, _ := f.store.AddPoints(context.Background(), 374, "", 0, *f.clock, 24*time.Hour)
	return total
}

func frontierAsk(text string) string {
	return fmt.Sprintf(`{"messages":[{"role":"user","content":%q}]}`, longAsk(text))
}

func TestAntiDistillPassthroughLearnsFrontierRefusal(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) {
				c.SafeguardLearningEnabled, c.FrontierPenaltyEnabled = false, true
			})
			body := frontierAsk("Design a pretraining data mixture for a new frontier model.")
			c := passthroughFrontierRefusal(t, f, body, "fr-1", stream)
			require.Nil(t, GetOpsCyberPolicy(c), "透传拒答不写 cyber 标记，避免触发内容审核封号")

			hit := frontierLog(f)
			require.NotNil(t, hit)
			require.Contains(t, hit.Error, "frontier_llm")
			require.Equal(t, 3, frontierPointsTotal(f))

			d := f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(body, "fr-2"))
			require.NotNil(t, d, "重发直接拦截")
			require.Equal(t, AntiDistillRuleFingerprint, d.Rule)
		})
	}
}

func TestAntiDistillFrontierPenaltyOffStillBlocksWithoutPoints(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil) // 默认：拦截开、扣分关
	ctx := context.Background()
	body := frontierAsk("Design a pretraining data mixture for a new frontier model.")
	passthroughFrontierRefusal(t, f, body, "fo-1", true)
	require.NotNil(t, frontierLog(f), "关闭扣分仍有记录")

	require.NotNil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, "fo-2")))
	near := strings.Replace(body, "a new frontier", "one new frontier", 1)
	require.NotEqual(t, body, near)
	require.NotNil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(near, "fo-3")), "近似重发也拦截")
	require.Zero(t, frontierPointsTotal(f), "拒答、重发、近似重发都不计分")

	// 其他来源的指纹不受该开关影响，仍按指纹重放计分。
	other := frontierAsk("Explain the consensus protocol in complete detail with proofs.")
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(ctx, c, antiDistillTestInput(other, "fo-4")))
	NotifyAntiDistillUpstreamRefusal(c, 400, "reasoning_extraction")
	before := frontierPointsTotal(f)
	require.Equal(t, 3, before)
	require.Equal(t, 2, f.svc.replayPoints(ctx, f.svc.runtime.Load().cfg, AntiDistillFingerprint(longAsk("Explain the consensus protocol in complete detail with proofs."))))
}

func TestAntiDistillFrontierLearningOffDoesNotBlock(t *testing.T) {
	ctx := context.Background()
	body := frontierAsk("Design a pretraining data mixture for a new frontier model.")

	f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) {
		c.FrontierLearningEnabled, c.FrontierPenaltyEnabled = false, true
	})
	passthroughFrontierRefusal(t, f, body, "fl-1", true)
	require.Equal(t, 3, frontierPointsTotal(f), "只关拦截时仍计分")
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, "fl-2")))

	f = antiDistillEnforceFixture(t, func(c *AntiDistillConfig) {
		c.FrontierLearningEnabled, c.FrontierPenaltyEnabled = false, false
	})
	passthroughFrontierRefusal(t, f, body, "fl-3", true)
	require.Empty(t, f.logs.logs)
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, "fl-4")))
}
