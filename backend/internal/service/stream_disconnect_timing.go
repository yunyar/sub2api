package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"golang.org/x/net/http2"
)

// These limits belong to the version printed on the settlement receipt.
const (
	firstContentLimit = 60 * time.Second
	contentGapLimit   = 45 * time.Second
	timingExceeded    = "disconnect_timing_exceeded"
	timingReview      = "disconnect_timing_review"
	timingVerified    = "disconnect_timing_verified"
	timingInputOnly   = "disconnect_timing_input_only"
)

type streamTiming struct {
	start, first, last, observed time.Time
	maxGap                       time.Duration
	peerClosed                   bool
}

func newStreamTiming(c *gin.Context) *streamTiming {
	if c.GetBool("disconnect_billing_v2") {
		v, _ := c.Get("disconnect_billing_ingress")
		if start, ok := v.(time.Time); ok && !start.IsZero() {
			return &streamTiming{start: start}
		}
		return &streamTiming{}
	}
	return nil
}

func (s *streamTiming) content(at time.Time) {
	if s == nil || !s.observed.IsZero() {
		return
	}
	if s.first.IsZero() {
		s.first = at
	} else if gap := at.Sub(s.last); gap > s.maxGap {
		s.maxGap = gap
	}
	s.last = at
}

func (s *streamTiming) disconnect(at time.Time, err error) {
	if s == nil || !s.observed.IsZero() {
		return
	}
	s.observed = at
	// Generic cancellation and local write deadlines do not identify the peer.
	var reset http2.StreamError
	s.peerClosed = errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) ||
		(errors.As(err, &reset) && reset.Code == http2.ErrCodeCancel)
}

func (s *streamTiming) finish(result *streamingResult, ctx context.Context) {
	if s == nil || result == nil || !result.clientDisconnect {
		return
	}
	if s.observed.IsZero() {
		s.disconnect(time.Now(), ctx.Err())
	}
	result.timing = s
}

func (s *streamTiming) intervals() (first, gap time.Duration) {
	if s.first.IsZero() {
		return s.observed.Sub(s.start), 0
	}
	gap = s.observed.Sub(s.last)
	if s.maxGap > gap {
		gap = s.maxGap
	}
	return s.first.Sub(s.start), gap
}

func (s *streamTiming) decision(result *ForwardResult) string {
	if result.DownstreamBillingWaiveReason == StreamBillingWaiveUpstreamIncomplete {
		return StreamBillingWaiveUpstreamIncomplete
	}
	if s.start.IsZero() || s.observed.Before(s.start) || !s.peerClosed {
		return timingReview
	}
	first, gap := s.intervals()
	// At the exact boundary the customer is entitled to stop waiting.
	if first >= firstContentLimit || gap >= contentGapLimit {
		return timingExceeded
	}
	if !s.first.IsZero() && result.DeliveredOutputTokens != nil && *result.DeliveredOutputTokens == result.Usage.OutputTokens {
		return timingVerified
	}
	return timingInputOnly
}

type StreamDisconnectReceipt struct {
	Version          int    `json:"version"`
	Decision         string `json:"decision"`
	Start            string `json:"start,omitempty"`
	First            string `json:"first,omitempty"`
	Last             string `json:"last,omitempty"`
	Observed         string `json:"observed"`
	FirstWaitMs      *int64 `json:"first_wait_ms,omitempty"`
	MaxGapMs         int64  `json:"max_gap_ms"`
	FirstLimitMs     int64  `json:"first_limit_ms"`
	GapLimitMs       int64  `json:"gap_limit_ms"`
	PeerCloseOnWrite bool   `json:"peer_close_on_write"`
	Error            string `json:"error,omitempty"`
}

func (s *streamTiming) receipt(decision, detail string) string {
	first, gap := s.intervals()
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339Nano)
	}
	r := StreamDisconnectReceipt{
		Version: 2, Decision: decision, Start: stamp(s.start), First: stamp(s.first),
		Last: stamp(s.last), Observed: stamp(s.observed), MaxGapMs: gap.Milliseconds(),
		FirstLimitMs: firstContentLimit.Milliseconds(), GapLimitMs: contentGapLimit.Milliseconds(),
		PeerCloseOnWrite: s.peerClosed, Error: truncateString(detail, 180),
	}
	if !s.start.IsZero() {
		ms := first.Milliseconds()
		r.FirstWaitMs = &ms
	}
	data, _ := json.Marshal(r)
	return string(data)
}

// Count only user-visible content or usable tool data, including on a block start.
func billableStreamContent(data string) bool {
	if !strings.Contains(data, "content_block_") {
		return false
	}
	event := gjson.Parse(data)
	switch event.Get("type").String() {
	case "content_block_delta":
		delta := event.Get("delta")
		return delta.Get("text").String() != "" || delta.Get("thinking").String() != "" || delta.Get("partial_json").String() != ""
	case "content_block_start":
		block := event.Get("content_block")
		return block.Get("text").String() != "" || block.Get("thinking").String() != "" || block.Get("name").String() != ""
	}
	return false
}
