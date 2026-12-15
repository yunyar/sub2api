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
	require.False(t, isDeterministicAnthropicRejection(400, "thinking.adaptive.display: Input should be 'summarized', 'omitted'"))
	require.False(t, isDeterministicAnthropicRejection(500, "prompt is too long: 1072067 tokens > 1000000 maximum"))
}

func TestAnthropicRejectionMemoReplaysIdenticalRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	orig := anthropicRejections
	anthropicRejections = &anthropicRejectionMemo{entries: map[anthropicRejectionKey]anthropicRejectionEntry{}, now: func() time.Time { return now }}
	t.Cleanup(func() { anthropicRejections = orig })

	h := &GatewayHandler{cfg: &config.Config{}}
	apiKey := &service.APIKey{UserID: 384, Group: &service.Group{Platform: service.PlatformAnthropic}}
	body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"` + strings.Repeat("x", anthropicRejectionMemoMinBody) + `"}]}`)
	newCtx := func(beta string) (*gin.Context, *httptest.ResponseRecorder) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		if beta != "" {
			c.Request.Header.Set("anthropic-beta", beta)
		}
		return c, rec
	}

	// 小请求、非 Claude 模型不参与
	c, _ := newCtx("")
	_, ok := h.anthropicRejectionKeyFor(c, apiKey, "claude-opus-5-5", "", []byte(`{"model":"claude-opus-5-5"}`))
	require.False(t, ok)
	_, ok = h.anthropicRejectionKeyFor(c, apiKey, "deepseek-v4", "", body)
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
