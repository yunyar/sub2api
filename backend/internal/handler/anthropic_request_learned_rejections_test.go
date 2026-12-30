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

func TestAnthropicPrecheckRejectsNewStaticShapes(t *testing.T) {
	jpegBase64 := "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDL/wAALCAABAAEBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAACf/EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AKp//2Q=="
	cases := []struct {
		name, body, beta, want string
	}{
		{"orphan tool_result", `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"a"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"},{"type":"tool_result","tool_use_id":"toolu_x","content":"ok"}]}]}`, "",
			"messages.2.content.1: unexpected `tool_use_id` found in `tool_result` blocks: toolu_x. Each `tool_result` block must have a corresponding `tool_use` block in the previous message."},
		{"tool_result after text-only assistant", `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_9","content":"ok"}]}]}`, "",
			"messages.2.content.0: unexpected `tool_use_id`"},
		{"mcp block without beta", `{"model":"claude-opus-5-5","messages":[{"role":"assistant","content":[{"type":"mcp_tool_use","id":"m","name":"x","server_name":"s","input":{}}]}]}`, "context-1m-2025-08-07",
			"messages.0.content.0: Input tag 'mcp_tool_use' found using 'type'"},
		{"image media type mismatch", `{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + jpegBase64 + `"}}]}]}`, "",
			"messages.0.content.0.image.source.base64: The image was specified using the image/png media type, but the image appears to be a image/jpeg image"},
		{"tool search reference", `{"model":"claude-opus-5-5","tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[{"role":"assistant","content":[{"type":"tool_search_tool_result","tool_use_id":"s","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"Monitor"}]}}]}]}`, "",
			"Tool reference 'Monitor' not found in available tools"},
		{"http image url", `{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"image","source":{"type":"url","url":"http://x/a.png"}}]}]}`, "", "Only HTTPS URLs are supported."},
		{"tool_choice auto name", `{"model":"claude-opus-5-5","tool_choice":{"type":"auto","name":"Bash"},"messages":[]}`, "", "tool_choice.auto.name: Extra inputs are not permitted"},
		{"empty tool_use name", `{"model":"claude-opus-5-5","messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"","input":{}}]}]}`, "", "messages.0.content.0.tool_use.name: String should have at least 1 character"},
		{"missing role", `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"a"},{"content":"b"}]}`, "", "messages.1.role: Field required"},
		{"invalid role", `{"model":"claude-opus-5-5","messages":[{"role":"invalid_role_for_test","content":"a"}]}`, "", `messages: Unexpected role "invalid_role_for_test". Allowed roles are "user", "assistant" or "system"`},
		{"empty stop sequence", `{"model":"claude-opus-5-5","stop_sequences":["END",""],"messages":[]}`, "", "stop_sequences: each stop sequence must be non-empty"},
		{"top_p out of range", `{"model":"claude-opus-5-5","top_p":1.5,"messages":[]}`, "", "top_p: range: 0..1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, ok := anthropicRequestPrecheck([]byte(tc.body), tc.beta)
			require.False(t, ok)
			require.Contains(t, msg, tc.want)
		})
	}

	allowed := []struct{ body, beta string }{
		// 工具结果与上一条 assistant 的 tool_use 一一对应
		{`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"a"},{"role":"assistant","content":[{"type":"text","text":"x"},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"},{"type":"text","text":"go"}]}]}`, ""},
		// 连续 user 消息由上游合并，不按相邻消息判断
		{`{"model":"claude-opus-5-5","messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}]},{"role":"user","content":"a"},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}]}`, ""},
		{`{"model":"claude-opus-5-5","messages":[{"role":"assistant","content":[{"type":"mcp_tool_use","id":"m","name":"x","server_name":"s","input":{}}]}]}`, "mcp-client-2025-11-20"},
		{`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + jpegBase64 + `"}}]}]}`, ""},
		{`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"image","source":{"type":"url","url":"https://x/a.png"}}]}]}`, ""},
		{`{"model":"claude-opus-5-5","tool_choice":{"type":"tool","name":"Bash"},"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[]}`, ""},
		{`{"model":"claude-opus-5-5","tools":[{"name":"Monitor","defer_loading":true,"input_schema":{"type":"object"}},{"name":"Bash","input_schema":{"type":"object"}}],"messages":[{"role":"assistant","content":[{"type":"tool_search_tool_result","tool_use_id":"s","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"Monitor"}]}}]}]}`, ""},
	}
	for _, tc := range allowed {
		msg, ok := anthropicRequestPrecheck([]byte(tc.body), tc.beta)
		require.True(t, ok, "%s => %s", tc.body, msg)
	}
}

func TestAnthropicLearnedRejections(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetAnthropicRejectionMemosForTest(t)

	h := &GatewayHandler{cfg: &config.Config{}}
	apiKey := &service.APIKey{ID: 9, UserID: 374, Group: &service.Group{Platform: service.PlatformAnthropic}}
	newCtx := func(session string) (*gin.Context, *httptest.ResponseRecorder) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		if session != "" {
			c.Request.Header.Set("X-Claude-Code-Session-Id", session)
		}
		return c, rec
	}
	upstreamRejects := func(c *gin.Context, r *anthropicLearnedRequest, message string) {
		c.Status(http.StatusBadRequest)
		service.SetOpsUpstreamError(c, http.StatusBadRequest, message, "")
		r.learn(c)
	}
	conversation := func(history int) []byte {
		return []byte(`{"model":"claude-opus-5-5","system":"sys","messages":[{"role":"user","content":"first"},{"role":"assistant","content":"` +
			strings.Repeat("x", history) + `"},{"role":"user","content":"next"}]}`)
	}

	t.Run("prompt too long follows the growing conversation", func(t *testing.T) {
		c, _ := newCtx("sess-1")
		first, ok := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(4000))
		require.True(t, ok)
		_, hit := first.learnedRejection()
		require.False(t, hit)
		upstreamRejects(c, first, "prompt is too long: 1004000 tokens > 1000000 maximum")

		// 对话继续增长：本地拒绝，格式与上游一致
		c, rec := newCtx("sess-1")
		grown, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(4100))
		require.True(t, h.rejectLearnedAnthropicRequest(c, nil, grown))
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Regexp(t, `prompt is too long: \d+ tokens (>|\\u003e) 1000000 maximum`, rec.Body.String())

		// 压缩后体积明显变小：放行
		c, _ = newCtx("sess-1")
		compacted, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(1000))
		_, hit = compacted.learnedRejection()
		require.False(t, hit)

		// 其他会话即使体积远大于上限估算，也不按别的对话的比例拦截（中转 Key 后面是不同终端）
		c, _ = newCtx("sess-2")
		other, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(60000))
		_, hit = other.learnedRejection()
		require.False(t, hit)
	})

	t.Run("fallback without session id is stricter", func(t *testing.T) {
		body := func(history int) []byte {
			return []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"same app template"},{"role":"assistant","content":"` +
				strings.Repeat("y", history) + `"},{"role":"user","content":"next"}]}`)
		}
		c, _ := newCtx("")
		r, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", body(4000))
		upstreamRejects(c, r, "prompt is too long: 1004000 tokens > 1000000 maximum")
		// 略大但估算未超上限 10%：放行
		c, _ = newCtx("")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", body(4100))
		_, hit := r.learnedRejection()
		require.False(t, hit)
		// 明显更大：拒绝
		c, _ = newCtx("")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", body(5000))
		_, hit = r.learnedRejection()
		require.True(t, hit)
	})

	t.Run("conversation key ignores dynamic system and reads metadata session", func(t *testing.T) {
		withSystem := func(system, userID string) []byte {
			return []byte(`{"model":"claude-opus-5-5","system":[{"type":"text","text":"` + system + `"}],"metadata":{"user_id":` + userID + `},"messages":[{"role":"user","content":"first"}]}`)
		}
		c, _ := newCtx("")
		jsonID := `"{\"device_id\":\"d\",\"account_uuid\":\"\",\"session_id\":\"0b9c1e5e-1f7a-4c3e-9d2b-6a7f8e9d0c1b\"}"`
		k1 := anthropicConversationKey(c, apiKey, withSystem("cch=aaaa", jsonID))
		k2 := anthropicConversationKey(c, apiKey, withSystem("cch=bbbb", jsonID))
		require.Equal(t, k1, k2)
		require.Contains(t, k1, "|s|0b9c1e5e-1f7a-4c3e-9d2b-6a7f8e9d0c1b")
		legacy := `"user_abc_account__session_0b9c1e5e-1f7a-4c3e-9d2b-6a7f8e9d0c1b"`
		require.Equal(t, k1, anthropicConversationKey(c, apiKey, withSystem("x", legacy)))
		// 无会话 ID：按首条消息识别，system 变化不影响
		require.Equal(t, anthropicConversationKey(c, apiKey, withSystem("a", `""`)), anthropicConversationKey(c, apiKey, withSystem("b", `""`)))
	})

	t.Run("small context limit is not learned", func(t *testing.T) {
		c, _ := newCtx("sess-3")
		r, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(3000))
		upstreamRejects(c, r, "prompt is too long: 210000 tokens > 200000 maximum")
		c, _ = newCtx("sess-3")
		again, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", conversation(3100))
		_, hit := again.learnedRejection()
		require.False(t, hit)
	})

	t.Run("model parameter restriction", func(t *testing.T) {
		withTopP := []byte(`{"model":"claude-opus-4-7","top_p":0.9,"messages":[{"role":"user","content":"a"}]}`)
		c, _ := newCtx("")
		r, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-4-7", "", withTopP)
		upstreamRejects(c, r, "`top_p` is deprecated for this model.")

		c, _ = newCtx("")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-4-7", "", []byte(`{"model":"claude-opus-4-7","top_p":0.5,"messages":[{"role":"user","content":"b"}]}`))
		msg, hit := r.learnedRejection()
		require.True(t, hit)
		require.Equal(t, "`top_p` is deprecated for this model.", msg)

		// 不带 top_p、或其他模型：放行
		c, _ = newCtx("")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-4-7", "", []byte(`{"model":"claude-opus-4-7","messages":[{"role":"user","content":"b"}]}`))
		_, hit = r.learnedRejection()
		require.False(t, hit)
		c, _ = newCtx("")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-sonnet-4-6", "", withTopP)
		_, hit = r.learnedRejection()
		require.False(t, hit)
	})

	t.Run("unknown content tag per beta set", func(t *testing.T) {
		body := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"totally_bogus_block"}]}]}`)
		c, _ := newCtx("")
		c.Request.Header.Set("anthropic-beta", "b2,b1")
		r, _ := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", body)
		upstreamRejects(c, r, "messages.0.content.1: Input tag 'totally_bogus_block' found using 'type' does not match any of the expected tags: 'text'")

		moved := []byte(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"x"},{"role":"assistant","content":"y"},{"role":"user","content":[{"type":"totally_bogus_block"}]}]}`)
		c, _ = newCtx("")
		c.Request.Header.Set("anthropic-beta", "b1, b2")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", moved)
		msg, hit := r.learnedRejection()
		require.True(t, hit)
		require.Equal(t, "messages.2.content.0: Input tag 'totally_bogus_block' found using 'type' does not match any of the expected tags: 'text'", msg)

		// beta 集合不同（可能启用了该类型）：放行
		c, _ = newCtx("")
		c.Request.Header.Set("anthropic-beta", "b1,b2,b3")
		r, _ = h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", moved)
		_, hit = r.learnedRejection()
		require.False(t, hit)
	})

	t.Run("non-claude models are not tracked", func(t *testing.T) {
		c, _ := newCtx("")
		_, ok := h.anthropicLearnedRequestFor(c, apiKey, "deepseek-v4", "", conversation(10))
		require.False(t, ok)
	})
}

func TestAnthropicBlockedConversation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetAnthropicRejectionMemosForTest(t)
	h := &GatewayHandler{cfg: &config.Config{}}
	apiKey := &service.APIKey{ID: 9, UserID: 374, Group: &service.Group{Platform: service.PlatformAnthropic}}
	request := func(session, body string) (*gin.Context, *httptest.ResponseRecorder, *anthropicLearnedRequest) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		if session != "" {
			c.Request.Header.Set("X-Claude-Code-Session-Id", session)
		}
		r, ok := h.anthropicLearnedRequestFor(c, apiKey, "claude-opus-5-5", "", []byte(body))
		require.True(t, ok)
		return c, rec, r
	}
	const blocked = "This session is blocked by cyber-security policy. Please start a new session."
	const thinkTag = "forbidden thinking tag detected"
	// 上游 403 经换号后以 502 返回客户端
	fail := func(session, body, message string, upstream, client int) {
		c, _, r := request(session, body)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{UpstreamStatusCode: upstream, Message: message}})
		c.Status(client)
		r.learn(c)
	}
	rejected := func(session, body string) (bool, *httptest.ResponseRecorder) {
		c, rec, r := request(session, body)
		return h.rejectLearnedAnthropicRequest(c, nil, r), rec
	}
	turns := func(first, reply, next string) string {
		return `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"` + first + `"},{"role":"assistant","content":"` + reply + `"},{"role":"user","content":"` + next + `"}]}`
	}
	single := func(text string) string {
		return `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"` + text + `"}]}`
	}

	fail("s-1", turns("a", "b", "c"), blocked, http.StatusForbidden, http.StatusBadGateway)
	hit, rec := rejected("s-1", turns("a", "b", "retry"))
	require.True(t, hit)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "blocked by cyber-security policy")
	hit, _ = rejected("s-2", turns("a", "b", "c"))
	require.False(t, hit, "其他会话不受影响")

	// 换账号后成功、或不是 403 的不学习
	fail("s-3", turns("a", "b", "c"), blocked, http.StatusForbidden, http.StatusOK)
	hit, _ = rejected("s-3", turns("a", "b", "c"))
	require.False(t, hit)
	fail("s-4", turns("a", "b", "c"), blocked, http.StatusBadGateway, http.StatusBadGateway)
	hit, _ = rejected("s-4", turns("a", "b", "c"))
	require.False(t, hit)

	// 没有会话 ID：首条回复不同就是不同对话；短的单轮请求不学习
	fail("", turns("hi", "one", "c"), blocked, http.StatusForbidden, http.StatusBadGateway)
	hit, _ = rejected("", turns("hi", "one", "d"))
	require.True(t, hit)
	hit, _ = rejected("", turns("hi", "two", "d"))
	require.False(t, hit)
	fail("", single("hi"), blocked, http.StatusForbidden, http.StatusBadGateway)
	hit, _ = rejected("", single("hi"))
	require.False(t, hit)
	long := strings.Repeat("long question ", 20)
	fail("", single(long), blocked, http.StatusForbidden, http.StatusBadGateway)
	hit, _ = rejected("", single(long))
	require.True(t, hit)

	// 思考标签：仍带标签的拒绝，清理后放行
	for i, tag := range []string{"<thinking>x</thinking>", `\u003cthink\u003e`, "<thinking>"} {
		session := "think-" + strings.Repeat("x", i+1)
		fail(session, turns("a", tag, "c"), thinkTag, http.StatusForbidden, http.StatusTooManyRequests)
		hit, _ = rejected(session, turns("a", tag, "d"))
		require.True(t, hit, tag)
		hit, _ = rejected(session, turns("a", "clean", "d"))
		require.False(t, hit)
	}
}
