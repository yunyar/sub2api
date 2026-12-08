//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTimedDisconnectBoundaries(t *testing.T) {
	start := time.Now()
	for _, tc := range []struct {
		name    string
		content []time.Duration
		end     time.Duration
		err     error
		want    string
	}{
		{"early close", nil, 59 * time.Second, syscall.EPIPE, timingInputOnly},
		{"exact first limit", nil, 60 * time.Second, syscall.EPIPE, timingExceeded},
		{"late first then recovery", []time.Duration{61 * time.Second}, 62 * time.Second, syscall.ECONNRESET, timingExceeded},
		{"exact tail gap", []time.Duration{time.Second}, 46 * time.Second, syscall.EPIPE, timingExceeded},
		{"historical gap", []time.Duration{time.Second, 46 * time.Second, 47 * time.Second}, 48 * time.Second, syscall.EPIPE, timingExceeded},
		{"continuous", []time.Duration{40 * time.Second, 80 * time.Second, 120 * time.Second}, 150 * time.Second, syscall.EPIPE, timingVerified},
		{"cancel alone", nil, time.Second, context.Canceled, timingReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &streamTiming{start: start}
			for _, d := range tc.content {
				s.content(start.Add(d))
			}
			s.disconnect(start.Add(tc.end), tc.err)
			s.content(start.Add(20 * time.Minute))
			s.disconnect(start.Add(time.Hour), syscall.EPIPE)
			n := 42
			r := &ForwardResult{ClientDisconnect: true, disconnectTiming: s, DeliveredOutputTokens: &n, Usage: ClaudeUsage{OutputTokens: n}}
			require.Equal(t, tc.want, s.decision(r))
			r.DownstreamBillingWaiveReason = StreamBillingWaiveUpstreamIncomplete
			require.Equal(t, StreamBillingWaiveUpstreamIncomplete, s.decision(r))
			require.Contains(t, s.receipt(tc.want, ""), `"max_gap_ms":`)
		})
	}
}

type failedTimingFlush struct{ *httptest.ResponseRecorder }

func TestTimedDisconnectActualDebit(t *testing.T) {
	for _, tc := range []struct {
		name              string
		wait              time.Duration
		err               error
		content, verified bool
		want              string
	}{
		{"early large input", 20 * time.Second, syscall.EPIPE, false, false, timingInputOnly},
		{"unverified output", 20 * time.Second, syscall.EPIPE, true, false, timingInputOnly},
		{"verified output", 20 * time.Second, syscall.EPIPE, true, true, timingVerified},
		{"late first", 60 * time.Second, syscall.EPIPE, false, false, timingExceeded},
		{"ambiguous", 20 * time.Second, context.Canceled, false, false, timingReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			cfg := &config.Config{Default: config.DefaultConfig{RateMultiplier: 2}}
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			debits := &openAIRecordUsageBillingRepoStub{}
			svc := &GatewayService{cfg: cfg, billingService: NewBillingService(cfg, nil), usageLogRepo: logs, usageBillingRepo: debits, deferredService: &DeferredService{}}
			start := time.Now()
			s := &streamTiming{start: start}
			if tc.content {
				s.content(start.Add(time.Second))
			}
			s.disconnect(start.Add(tc.wait), tc.err)
			r := &ForwardResult{RequestID: "timed", Model: "claude-opus-4.5", Stream: true, ClientDisconnect: true, disconnectTiming: s, Usage: ClaudeUsage{InputTokens: 10, CacheCreationInputTokens: 50000, OutputTokens: 100}}
			if tc.verified {
				n := 100
				r.DeliveredOutputTokens = &n
			}
			require.NoError(t, svc.recordUsageCore(ctx, &recordUsageCoreInput{Result: r, APIKey: &APIKey{ID: 2}, User: &User{ID: 1}, Account: &Account{ID: 3}}))
			l := logs.lastLog
			require.NotNil(t, l)
			if tc.want == timingReview || tc.want == timingExceeded {
				require.Zero(t, debits.calls)
				require.Zero(t, l.ActualCost)
				require.Equal(t, tc.want, *l.StreamBillingWaiveReason)
				return
			}
			want := (l.InputCost + l.CacheCreationCost) * 2
			if tc.verified {
				want += l.OutputCost * 2
			}
			require.Equal(t, 1, debits.calls)
			require.Positive(t, want)
			require.InDelta(t, want, debits.lastCmd.BalanceCost, 1e-12)
			require.InDelta(t, want, l.ActualCost, 1e-12)
		})
	}
}

func BenchmarkTimedDisconnectContent(b *testing.B) {
	const payload = `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"sample"}}`
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		s := &streamTiming{start: time.Now()}
		for pb.Next() {
			if billableStreamContent(payload) {
				s.content(time.Now())
			}
		}
	})
}

func (f *failedTimingFlush) FlushError() error { return syscall.EPIPE }

func TestTimedDisconnectBothTransports(t *testing.T) {
	for _, passthrough := range []bool{true, false} {
		c, _ := gin.CreateTestContext(&failedTimingFlush{httptest.NewRecorder()})
		c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
		c.Set("disconnect_billing_ingress", time.Now().Add(-61*time.Second))
		c.Set("disconnect_billing_v2", true)
		svc := &GatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
		resp := &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"cache_creation_input_tokens\":55}}}\n\n"))}
		var sr *streamingResult
		var err error
		if passthrough {
			sr, err = svc.handleStreamingResponseAnthropicAPIKeyPassthrough(context.Background(), resp, c, &Account{}, time.Now(), "m")
		} else {
			sr, err = svc.handleStreamingResponse(context.Background(), resp, c, &Account{}, time.Now(), "m", "m", false)
		}
		require.Error(t, err)
		r := partialStreamUsageResult(c, resp, sr, "m", "m", time.Now(), err)
		require.NotNil(t, r)
		reason, inputOnly := resolveStreamDisconnectBilling(nil, r, nil)
		require.Equal(t, timingExceeded, reason)
		require.False(t, inputOnly)
	}
	for _, payload := range []string{`{"type":"ping"}`, `{"type":"message_start"}`, `{"type":"content_block_start","content_block":{"type":"text","text":""}}`, `{"type":"content_block_delta","delta":{"type":"text_delta","text":""}}`} {
		require.False(t, billableStreamContent(payload))
	}
	require.True(t, billableStreamContent(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"hello"}}`))
}
