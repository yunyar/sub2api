package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAnthropicRequestPrecheckRejectsKnownMalformedShapes(t *testing.T) {
	cases := []struct {
		name string
		body string
		beta string
		want string
	}{
		{"vllm chat_template_kwargs", `{"model":"claude-opus-5","max_tokens":10,"thinking":{"type":"disabled"},"chat_template_kwargs":{"enable_thinking":false},"messages":[{"role":"user","content":"hi"}]}`, "", "chat_template_kwargs: Extra inputs are not permitted"},
		{"openai stream_options", `{"model":"claude-sonnet-5-5","stream":true,"stream_options":{"include_usage":true},"messages":[]}`, "", "stream_options: Extra inputs are not permitted"},
		{"openai response_format", `{"model":"claude-opus-5-5","response_format":{"type":"json_object"},"messages":[]}`, "", "response_format: Extra inputs are not permitted"},
		{"disabled thinking with display", `{"model":"claude-opus-5","thinking":{"type":"disabled","display":"omitted"},"messages":[]}`, "", "thinking.disabled.display: Extra inputs are not permitted"},
		{"mcp without beta", `{"model":"claude-opus-5-5","mcp_servers":[{"type":"url","url":"https://x","name":"x"}],"messages":[]}`, "context-1m-2025-08-07", "mcp_servers: this parameter requires anthropic-beta"},
		{"effort minimal", `{"model":"claude-opus-5-5","output_config":{"effort":"minimal"},"messages":[]}`, "", "output_config.effort: Input should be"},
		{"temperature out of range", `{"model":"claude-sonnet-5","temperature":1.36,"messages":[]}`, "", "temperature: range: 0..1"},
		{"schema object without additionalProperties", `{"model":"claude-opus-5-5","output_config":{"format":{"type":"json_schema","schema":{"type":"object","properties":{"a":{"type":"string"}}}}},"messages":[]}`, "", "For 'object' type, 'additionalProperties' must be explicitly set to false"},
		{"nested schema maxItems", `{"model":"claude-opus-5-5","output_config":{"format":{"type":"json_schema","schema":{"type":"object","additionalProperties":false,"properties":{"q":{"type":"array","maxItems":3,"items":{"type":"string"}}}}}},"messages":[]}`, "", "property 'maxItems' is not supported"},
		{"schema minItems 6", `{"model":"claude-opus-5-5","output_config":{"format":{"type":"json_schema","schema":{"type":"array","minItems":6,"items":{"type":"string"}}}},"messages":[]}`, "", "'minItems' values other than 0 or 1"},
		{"schema integer bounds in defs", `{"model":"claude-opus-5-5","output_config":{"format":{"type":"json_schema","schema":{"$defs":{"n":{"type":"integer","minimum":1}},"type":"object","additionalProperties":false,"properties":{}}}},"messages":[]}`, "", "properties maximum, minimum are not supported"},
		{"openai function tool", `{"model":"claude-sonnet-5-5","tools":[{"type":"function","function":{"name":"x"}}],"messages":[]}`, "", "tools.0: Input tag 'function'"},
		{"tool schema top-level anyOf", `{"model":"claude-sonnet-5-5","tools":[{"name":"a","input_schema":{"type":"object"}},{"name":"b","input_schema":{"anyOf":[{"type":"object"}]}}],"messages":[]}`, "", "tools.1.custom.input_schema: input_schema does not support oneOf"},
		{"tool property key", `{"model":"claude-sonnet-5-5","tools":[{"name":"a","input_schema":{"type":"object","properties":{"bad key":{"type":"string"}}}}],"messages":[]}`, "", "tools.0.custom.input_schema.properties: Property keys"},
		{"system as first message", `{"model":"claude-opus-5-5","max_tokens":10,"messages":[{"role":"system","content":"You are a trader"},{"role":"user","content":"go"}]}`, "", "messages.0: use the top-level 'system' parameter"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, ok := anthropicRequestPrecheck([]byte(tc.body), tc.beta)
			require.False(t, ok)
			require.Contains(t, msg, tc.want)
		})
	}
}

func TestAnthropicRequestPrecheckAllowsValidRequests(t *testing.T) {
	bodies := []string{
		// 普通 Claude Code 请求：adaptive thinking + display、服务端工具、自定义工具。
		`{"model":"claude-opus-5-5","max_tokens":32000,"stream":true,"system":[{"type":"text","text":"x"}],"thinking":{"type":"adaptive","display":"summarized"},"output_config":{"effort":"high"},"tools":[{"type":"bash_20250124","name":"bash"},{"name":"Read","input_schema":{"type":"object","properties":{"file_path":{"type":"string"}},"required":["file_path"]}}],"messages":[{"role":"user","content":"hi"}]}`,
		// 合法的结构化输出，enum/const 中的值不会被误当作 schema。
		`{"model":"claude-opus-5-5","output_config":{"format":{"type":"json_schema","schema":{"anyOf":[{"type":"object","properties":{"result":{"const":"continue"},"tags":{"type":"array","minItems":1,"items":{"type":"string","enum":["object","array"]}}},"required":["result"],"additionalProperties":false}]}}},"messages":[]}`,
		// MCP 带正确 beta。
		`{"model":"claude-opus-5-5","mcp_servers":[{"type":"url","url":"https://x","name":"x"}],"messages":[]}`,
		// directive-only 形式的 system 消息和 temperature 边界值。
		`{"model":"claude-opus-5-5","temperature":1,"messages":[{"role":"system","content":[]},{"role":"user","content":"hi"}]}`,
		// 未知 display 取值交给上游判断（新版客户端可能先于上游文档使用新取值）。
		`{"model":"claude-opus-5-5","thinking":{"type":"adaptive","display":"updates"},"messages":[]}`,
		// 非 JSON 交给原有解析逻辑处理。
		`not json`,
	}
	for _, body := range bodies {
		msg, ok := anthropicRequestPrecheck([]byte(body), "mcp-client-2026-09-15")
		require.True(t, ok, "body=%s msg=%s", body, msg)
	}
}

func TestIsClaudePrecheckModel(t *testing.T) {
	require.True(t, isClaudePrecheckModel("claude-opus-5-5", ""))
	require.True(t, isClaudePrecheckModel("Claude-Sonnet-5", "claude-sonnet-5-20261001"))
	require.False(t, isClaudePrecheckModel("deepseek-v4", ""))
	require.False(t, isClaudePrecheckModel("glm-5", ""))
	// 渠道把 claude 名称映射到国产模型时，不按 Claude 规则校验。
	require.False(t, isClaudePrecheckModel("claude-opus-5-5", "kimi-k3"))
}

func TestRejectMalformedAnthropicRequestScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bad := []byte(`{"model":"claude-opus-5","chat_template_kwargs":{},"messages":[]}`)
	newCtx := func() (*gin.Context, *httptest.ResponseRecorder) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(string(bad)))
		return c, rec
	}
	anthropicKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformAnthropic}}

	h := &GatewayHandler{cfg: &config.Config{}}
	c, rec := newCtx()
	require.True(t, h.rejectMalformedAnthropicRequest(c, nil, anthropicKey, "claude-opus-5", "", bad))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"type":"invalid_request_error"`)
	require.Contains(t, rec.Body.String(), "chat_template_kwargs: Extra inputs are not permitted")

	// 非 Claude 模型（Anthropic 兼容的国产模型）不校验。
	c, _ = newCtx()
	require.False(t, h.rejectMalformedAnthropicRequest(c, nil, anthropicKey, "deepseek-v4", "", bad))

	// 其他平台分组不校验。
	c, _ = newCtx()
	openaiKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformOpenAI}}
	require.False(t, h.rejectMalformedAnthropicRequest(c, nil, openaiKey, "claude-opus-5", "", bad))

	// 配置关闭时不校验。
	disabled := &GatewayHandler{cfg: &config.Config{}}
	disabled.cfg.Gateway.DisableAnthropicRequestPrecheck = true
	c, _ = newCtx()
	require.False(t, disabled.rejectMalformedAnthropicRequest(c, nil, anthropicKey, "claude-opus-5", "", bad))
}
