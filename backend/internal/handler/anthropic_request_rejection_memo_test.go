package handler

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func pngBase64(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))))
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func imageBlock(data string) string {
	return `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + data + `"}}`
}

func TestAnthropicPrecheckImageByteLimit(t *testing.T) {
	big := base64.StdEncoding.EncodeToString(make([]byte, anthropicPrecheckMaxImageBytes+1))
	body := `{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"text","text":"hi"},` + imageBlock(big) + `]}]}`
	msg, ok := anthropicRequestPrecheck([]byte(body), "")
	require.False(t, ok)
	require.Equal(t, "messages.0.content.1.image.source.base64: image exceeds 10 MB maximum: 10485761 bytes > 10485760 bytes", msg)

	exact := base64.StdEncoding.EncodeToString(make([]byte, anthropicPrecheckMaxImageBytes))
	_, ok = anthropicRequestPrecheck([]byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[`+imageBlock(exact)+`]}]}`), "")
	require.True(t, ok)
}

func TestAnthropicPrecheckManyImagesLimit(t *testing.T) {
	wide := pngBase64(t, 3001, 1)
	blocks := make([]string, 0, 21)
	for i := 0; i < 20; i++ {
		blocks = append(blocks, imageBlock(smallPNGBase64))
	}
	// 20 张以内：3001 像素合法
	twenty := append(append([]string{}, blocks[:19]...), imageBlock(wide))
	_, ok := anthropicRequestPrecheck([]byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[`+strings.Join(twenty, ",")+`]}]}`), "")
	require.True(t, ok)

	// 超过 20 张（含 tool_result 内的图片）：上限降为 3000 像素
	body := `{"model":"claude-opus-5-5","messages":[{"role":"user","content":[` + strings.Join(blocks, ",") +
		`]},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"read","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[` + imageBlock(wide) + `]}]}]}`
	msg, ok := anthropicRequestPrecheck([]byte(body), "")
	require.False(t, ok)
	require.Equal(t, "messages.2.content.0.content.0.image.source.base64.data: At least one of the image dimensions exceed max allowed size for many-image requests: 3000 pixels", msg)
}

func TestIsDeterministicAnthropicRejection(t *testing.T) {
	require.True(t, isDeterministicAnthropicRejection(400, "prompt is too long: 1072067 tokens > 1000000 maximum"))
	require.False(t, isDeterministicAnthropicRejection(400, "prompt is too long: 250000 tokens > 200000 maximum"), "换 1M 账号可能成功")
	require.True(t, isDeterministicAnthropicRejection(400, "messages.2.content.1.image.source.base64: image exceeds 10 MB maximum: 12477808 bytes > 10485760 bytes"))
	require.True(t, isDeterministicAnthropicRejection(413, "request_too_large"))
	require.False(t, isDeterministicAnthropicRejection(400, "thinking.adaptive.display: Input should be 'summarized', 'omitted'"), "按账号开关决定")
	require.False(t, isDeterministicAnthropicRejection(500, "prompt is too long: 1072067 tokens > 1000000 maximum"))
	require.True(t, isDeterministicAnthropicRejection(400, "Tool reference 'Monitor' not found in available tools"))
	require.True(t, isDeterministicAnthropicRejection(400, "messages.137: The final block in an assistant message cannot be `thinking`."))
	require.True(t, isDeterministicAnthropicRejection(400, "tools.2.custom.input_schema: input_schema does not support oneOf, allOf, or anyOf at the top level [HTTP 400 upstream_request_error]"))
	require.False(t, isDeterministicAnthropicRejection(400, "Third-party apps now draw from extra usage, not plan limits. Ask your workspace admin to add more and keep going."))
	require.False(t, isDeterministicAnthropicRejection(400, "This request was blocked as it seems to violate Anthropic's Terms of Service restrictions on reverse engineering or duplicating model outputs"))
	require.False(t, isDeterministicAnthropicRejection(400, "The request could not be processed. Please check the request parameters."))
	require.False(t, isDeterministicAnthropicRejection(400, ""))
}

func TestAnthropicRejectionMemoReplaysIdenticalRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	orig := anthropicRejections
	anthropicRejections = &anthropicRejectionMemo{entries: map[anthropicRejectionKey]anthropicRejectionEntry{}, now: func() time.Time { return now }}
	t.Cleanup(func() { anthropicRejections = orig })

	h := &GatewayHandler{cfg: &config.Config{}}
	apiKey := &service.APIKey{UserID: 384, Group: &service.Group{Platform: service.PlatformAnthropic}}
	body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"` + strings.Repeat("x", 100) + `"}]}`)
	newCtx := func(beta string) (*gin.Context, *httptest.ResponseRecorder) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		if beta != "" {
			c.Request.Header.Set("anthropic-beta", beta)
		}
		return c, rec
	}

	// 非 Claude 模型不参与
	c, _ := newCtx("")
	_, ok := h.anthropicRejectionKeyFor(c, apiKey, "deepseek-v4", "", body)
	require.False(t, ok)

	// 第一次：上游拒绝并被记住
	c, _ = newCtx("")
	key, ok := h.anthropicRejectionKeyFor(c, apiKey, "claude-opus-5-5", "", body)
	require.True(t, ok)
	require.False(t, h.replayAnthropicRejection(c, key))
	c.Status(http.StatusBadRequest)
	service.SetOpsUpstreamError(c, http.StatusBadRequest, "prompt is too long: 1072067 tokens > 1000000 maximum", "")
	rememberAnthropicRejection(c, key)

	// 相同请求重试：本地直接返回
	c, rec := newCtx("")
	key2, _ := h.anthropicRejectionKeyFor(c, apiKey, "claude-opus-5-5", "", body)
	require.True(t, h.replayAnthropicRejection(c, key2))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "prompt is too long: 1072067 tokens")

	// 其他用户、不同 anthropic-beta 不受影响
	c, _ = newCtx("")
	other, _ := h.anthropicRejectionKeyFor(c, &service.APIKey{UserID: 1, Group: apiKey.Group}, "claude-opus-5-5", "", body)
	require.False(t, h.replayAnthropicRejection(c, other))
	c, _ = newCtx("context-1m-2025-08-07")
	beta, _ := h.anthropicRejectionKeyFor(c, apiKey, "claude-opus-5-5", "", body)
	require.False(t, h.replayAnthropicRejection(c, beta))

	// 不同客户端版本（User-Agent）不受影响
	c, _ = newCtx("")
	c.Request.Header.Set("User-Agent", "claude-cli/9.9.9")
	ua, _ := h.anthropicRejectionKeyFor(c, apiKey, "claude-opus-5-5", "", body)
	require.False(t, h.replayAnthropicRejection(c, ua))

	// 过期后重新放行
	now = now.Add(anthropicRejectionMemoTTL + time.Second)
	c, _ = newCtx("")
	require.False(t, h.replayAnthropicRejection(c, key2))

	// 非确定性错误不记忆
	c, _ = newCtx("")
	c.Status(http.StatusBadRequest)
	service.SetOpsUpstreamError(c, http.StatusBadRequest, "thinking.adaptive.display: Input should be 'summarized', 'omitted'", "")
	rememberAnthropicRejection(c, key)
	c, _ = newCtx("")
	require.False(t, h.replayAnthropicRejection(c, key))
}

func TestAnthropicPrecheckPDFDocuments(t *testing.T) {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF"))
	doc := func(mediaType, data string) string {
		return `{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"text","text":"read"},{"type":"document","source":{"type":"base64","media_type":"` + mediaType + `","data":"` + data + `"}}]}]}`
	}
	_, ok := anthropicRequestPrecheck([]byte(doc("application/pdf", pdf)), "")
	require.True(t, ok)

	msg, ok := anthropicRequestPrecheck([]byte(doc("application/pdf", base64.StdEncoding.EncodeToString([]byte("<html>not a pdf</html>")))), "")
	require.False(t, ok)
	require.Equal(t, "messages.0.content.1.pdf.source.base64.data: The PDF specified was not valid.", msg)

	msg, ok = anthropicRequestPrecheck([]byte(doc("application/pdf", "data:application/pdf;base64,"+pdf)), "")
	require.False(t, ok)
	require.Contains(t, msg, "The PDF specified was not valid.")

	msg, ok = anthropicRequestPrecheck([]byte(doc("text/plain", pdf)), "")
	require.False(t, ok)
	require.Equal(t, "messages.0.content.1.document.source.base64.media_type: Input should be 'application/pdf'", msg)

	// 纯文本 / URL 文档不检查
	_, ok = anthropicRequestPrecheck([]byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"document","source":{"type":"text","media_type":"text/plain","data":"hello"}}]}]}`), "")
	require.True(t, ok)
}

func TestAnthropicSchemaRejectionMemo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetAnthropicRejectionMemosForTest(t)

	h := &GatewayHandler{cfg: &config.Config{}}
	group := &service.Group{Platform: service.PlatformAnthropic}
	newCtx := func() (*gin.Context, *httptest.ResponseRecorder) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		return c, rec
	}
	schema := `"output_config":{"format":{"type":"json_schema","schema":{"type":"object","properties":{"a":{"type":"string"}},"additionalProperties":false}}}`
	bodyA := []byte(`{"model":"claude-haiku-5-5",` + schema + `,"messages":[{"role":"user","content":"one"}]}`)
	bodyB := []byte(`{"model":"claude-haiku-5-5",` + schema + `,"messages":[{"role":"user","content":"two"}]}`)

	// 无严格工具、无结构化输出：不参与
	c, _ := newCtx()
	_, ok := h.anthropicSchemaKeyFor(c, &service.APIKey{UserID: 1, Group: group}, "claude-haiku-5-5", "", []byte(`{"tools":[{"name":"a","input_schema":{"type":"object"}}],"messages":[]}`))
	require.False(t, ok)

	c, _ = newCtx()
	key, ok := h.anthropicSchemaKeyFor(c, &service.APIKey{UserID: 384, Group: group}, "claude-haiku-5-5", "", bodyA)
	require.True(t, ok)
	require.False(t, h.replayAnthropicSchemaRejection(c, key))
	c.Status(http.StatusBadRequest)
	service.SetOpsUpstreamError(c, http.StatusBadRequest, "The compiled grammar is too large, which would cause performance issues. Simplify your tool schemas or reduce the number of strict tools.", "")
	rememberAnthropicSchemaRejection(c, key)

	// 同一 schema、不同消息、不同用户都直接拦截
	c, rec := newCtx()
	keyB, ok := h.anthropicSchemaKeyFor(c, &service.APIKey{UserID: 7, Group: group}, "claude-haiku-5-5", "", bodyB)
	require.True(t, ok)
	require.True(t, h.replayAnthropicSchemaRejection(c, keyB))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "compiled grammar is too large")

	// 严格工具同样计入
	strict := []byte(`{"tools":[{"name":"a","strict":true,"input_schema":{"type":"object"}}],"messages":[]}`)
	c, _ = newCtx()
	strictKey, ok := h.anthropicSchemaKeyFor(c, &service.APIKey{UserID: 1, Group: group}, "claude-haiku-5-5", "", strict)
	require.True(t, ok)
	require.NotEqual(t, key, strictKey)

	require.True(t, isAnthropicSchemaRejection(400, "Schema is too complex."))
	require.True(t, isAnthropicSchemaRejection(400, "Schemas contains too many optional parameters (31), which would make grammar compilation inefficient."))
	require.False(t, isAnthropicSchemaRejection(400, "prompt is too long: 1072067 tokens > 1000000 maximum"))
}

func TestAnthropicPrecheckThinkingSamplingAndTools(t *testing.T) {
	cases := []struct{ body, want string }{
		{`{"model":"claude-opus-5-5","thinking":{"type":"adaptive"},"temperature":0.7,"messages":[]}`, "`temperature` may only be set to 1 when thinking is enabled or in adaptive mode."},
		{`{"model":"claude-opus-4-6","thinking":{"type":"enabled","budget_tokens":2000},"top_k":5,"messages":[]}`, "`top_k` must be unset when thinking is enabled or in adaptive mode."},
		{`{"model":"claude-opus-4-6","thinking":{"type":"enabled","budget_tokens":2000},"top_p":0.5,"messages":[]}`, "`top_p` must be greater than or equal to 0.95"},
		{`{"model":"claude-opus-5-5","tools":[{"name":"a","defer_loading":true,"input_schema":{"type":"object"}}],"messages":[]}`, "At least one tool must have defer_loading=false. All tools cannot be deferred."},
		{`{"model":"claude-opus-5-5","tools":[{"name":"a","strict":true,"input_schema":{"type":"object","properties":{}}}],"messages":[]}`, "tools.0.custom: For 'object' type, 'additionalProperties' must be explicitly set to false"},
		{`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/bmp","data":"` + smallPNGBase64 + `"}}]}]}`, "messages.0.content.0.image.source.base64.media_type: Input should be 'image/jpeg', 'image/png', 'image/gif' or 'image/webp'"},
	}
	for _, tc := range cases {
		msg, ok := anthropicRequestPrecheck([]byte(tc.body), "")
		require.False(t, ok, tc.body)
		require.Contains(t, msg, tc.want, tc.body)
	}
	allowed := []string{
		`{"model":"claude-opus-4-8","thinking":{"type":"enabled","budget_tokens":2000},"temperature":1,"top_p":0.95,"messages":[]}`,
		`{"model":"claude-opus-4-6","temperature":0.2,"top_k":5,"messages":[]}`,
		`{"model":"claude-opus-5-5","tools":[{"name":"a","defer_loading":true,"input_schema":{"type":"object"}},{"name":"b","input_schema":{"type":"object"}}],"messages":[]}`,
		`{"model":"claude-opus-5-5","tools":[{"name":"a","strict":true,"input_schema":{"type":"object","properties":{},"additionalProperties":false}}],"messages":[]}`,
		`{"model":"claude-opus-5-5","tools":[{"name":"a","input_schema":{"type":"object","properties":{}}}],"messages":[]}`,
	}
	for _, body := range allowed {
		_, ok := anthropicRequestPrecheck([]byte(body), "")
		require.True(t, ok, body)
	}
}

// resetAnthropicRejectionMemosForTest 为单个测试换上空的拒绝记忆，结束后恢复。
func resetAnthropicRejectionMemosForTest(t *testing.T) {
	t.Helper()
	origReq, origSchema, origLearned := anthropicRejections, anthropicSchemaRejections, anthropicLearned
	anthropicRejections = newAnthropicRejectionMemo(anthropicRejectionMemoTTL)
	anthropicSchemaRejections = newAnthropicRejectionMemo(anthropicSchemaRejectionTTL)
	anthropicLearned = newAnthropicLearnedStore()
	t.Cleanup(func() {
		anthropicRejections, anthropicSchemaRejections, anthropicLearned = origReq, origSchema, origLearned
	})
}
