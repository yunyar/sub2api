package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type prefillRejectingUpstream struct {
	anthropicHTTPUpstreamRecorder
	attempts int
}

func (u *prefillRejectingUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.attempts++
	resp, err := u.anthropicHTTPUpstreamRecorder.DoWithTLS(req, proxyURL, accountID, concurrency, profile)
	messages := gjson.GetBytes(u.lastBody, "messages").Array()
	if len(messages) > 0 && messages[len(messages)-1].Get("role").String() == "assistant" {
		return &http.Response{
			StatusCode: http.StatusBadRequest,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"invalid_request_error","message":"This model does not support assistant message prefill. The conversation must end with a user message."}}`)),
		}, nil
	}
	return resp, err
}

func TestGatewayAnthropicPrefillCompatibility(t *testing.T) {
	const messages = `[{"role":"user","content":"Write a greeting"},{"role":"assistant","content":"Hello"}]`
	for _, tc := range []struct {
		name string
		path string
		body string
		pass bool
	}{
		{"native", "/v1/messages", `{"model":"client-alias","max_tokens":64,"stream":true,"messages":` + messages + `}`, false},
		{"passthrough", "/v1/messages", `{"model":"client-alias","max_tokens":64,"stream":true,"messages":` + messages + `}`, true},
		{"chat_completions", "/v1/chat/completions", `{"model":"client-alias","stream":true,"messages":` + messages + `}`, false},
		{"responses", "/v1/responses", `{"model":"client-alias","stream":true,"input":` + messages + `}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			upstream := &prefillRejectingUpstream{}
			upstream.resp = &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(`event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-6","content":[],"usage":{"input_tokens":12,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" there!"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}

event: message_stop
data: {"type":"message_stop"}

`)),
			}
			svc := &GatewayService{cfg: &config.Config{}, httpUpstream: upstream, settingService: &SettingService{settingRepo: &gatewayTTLSettingRepo{}}}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			account := newAnthropicAPIKeyAccountForTest()
			account.Extra["anthropic_passthrough"] = tc.pass
			account.Credentials["model_mapping"] = map[string]any{"client-alias": "claude-sonnet-4-6"}
			body := []byte(tc.body)
			var result *ForwardResult
			var err error
			switch tc.path {
			case "/v1/messages":
				parsed := &ParsedRequest{Body: NewRequestBodyRef(body), Model: "client-alias", Stream: true}
				result, err = svc.Forward(c.Request.Context(), c, account, parsed)
				if err == nil {
					require.Equal(t, upstream.lastBody, parsed.Body.Bytes())
				}
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(c.Request.Context(), c, account, body, nil)
			case "/v1/responses":
				result, err = svc.ForwardAsResponses(c.Request.Context(), c, account, body, nil)
			}
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, 1, upstream.attempts)
			require.Contains(t, rec.Body.String(), " there!")
			require.Equal(t, 3, result.Usage.OutputTokens)
			wire := gjson.ParseBytes(upstream.lastBody)
			require.Equal(t, "claude-sonnet-4-6", wire.Get("model").String())
			require.Equal(t, "assistant", wire.Get("messages.1.role").String())
			require.Contains(t, wire.Get("messages.1.content").Raw, "Hello")
			require.Equal(t, "user", wire.Get("messages.2.role").String())
		})
	}
}

func TestNormalizeAssistantPrefill(t *testing.T) {
	const user = `{"role":"user","content":"hello"}`
	const assistant = `{"role":"assistant","content":[{"type":"text","text":"Hello","cache_control":{"type":"ephemeral"}}]}`
	const empty = `{"role":"assistant","content":[]}`
	const thinking = `{"role":"assistant","content":[{"type":"thinking","thinking":"reasoning","signature":"signature"},{"type":"text","text":"Hello"}]}`
	const toolCall = `{"role":"assistant","content":[{"type":"tool_use","id":"tool_1","name":"lookup","input":{}}]}`
	const toolResult = `{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_1","content":"result"}]}`

	for _, tc := range []struct {
		name     string
		model    string
		messages string
		want     string
		append   bool
	}{
		{"opus55", "claude-opus-5-5", user + "," + assistant, user + "," + assistant, true},
		{"sonnet55", "claude-sonnet-5-5", user + "," + assistant, user + "," + assistant, true},
		{"haiku55", "claude-haiku-5-5", user + "," + assistant, user + "," + assistant, true},
		{"signed_thinking", "claude-opus-5-5", user + "," + thinking, user + "," + thinking, true},
		{"empty_placeholder", "claude-opus-5-5", user + "," + empty, user, false},
		{"empty_after_text", "claude-opus-5-5", user + "," + assistant + "," + empty, user + "," + assistant, true},
		{"completed_tool_round", "claude-opus-5-5", user + "," + toolCall + "," + toolResult, user + "," + toolCall + "," + toolResult, false},
		{"pending_tool_call", "claude-opus-5-5", user + "," + toolCall + "," + assistant, user + "," + toolCall + "," + assistant, false},
		{"old_model", "claude-opus-4-5", user + "," + assistant, user + "," + assistant, false},
		{"third_party", "deepseek-chat", user + "," + assistant, user + "," + assistant, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"client-alias","messages":[` + tc.messages + `],"max_tokens":64}`)
			normalized := normalizeAssistantPrefill(body, tc.model)
			got := gjson.GetBytes(normalized, "messages").Array()
			want := gjson.Parse("[" + tc.want + "]").Array()
			if tc.append {
				require.Len(t, got, len(want)+1)
				require.Equal(t, "user", got[len(got)-1].Get("role").String())
				require.NotEmpty(t, got[len(got)-1].Get("content").String())
				got = got[:len(want)]
			}
			require.Len(t, got, len(want))
			for i := range want {
				require.JSONEq(t, want[i].Raw, got[i].Raw)
			}
			require.Equal(t, "client-alias", gjson.GetBytes(normalized, "model").String())
			require.Equal(t, int64(64), gjson.GetBytes(normalized, "max_tokens").Int())
			require.Equal(t, normalized, normalizeAssistantPrefill(normalized, tc.model))
		})
	}
}
