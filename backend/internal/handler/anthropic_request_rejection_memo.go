package handler

import (
	"crypto/sha256"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// 被上游以 400 拒绝的请求会被客户端原样重试多次。这里按「用户 + User-Agent + anthropic-beta
// + 请求体哈希」记住所有上游 400，在有效期内直接返回同样的错误，不再发往上游。
// 与账号状态有关的 400（额度、权限、账号被封等）换个账号或稍后可能成功，不记忆。
const (
	anthropicRejectionMemoTTL        = 15 * time.Minute
	anthropicRejectionMemoMaxEntries = 50000
)

// anthropicAccountScopedRejections 是取决于上游账号状态、而非请求内容的 400 片段（小写）。
var anthropicAccountScopedRejections = []string{
	"third-party apps",
	"extra usage",
	"credit balance",
	"billing",
	"quota",
	"rate limit",
	"overloaded",
	"organization",
	"workspace",
	"api key",
	"x-api-key",
	"permission",
	"not have access",
	"access denied",
	"forbidden",
	"disabled",
	"suspended",
	"account",
	"temporarily",
	"try again",
	"retry",
	"please check the request parameters",
	"could not process image",
	"timeout",
	// thinking.display 是否放行由账号开关决定，换账号可能成功。
	".display: input should be",
	// 防蒸馏需要逐次统计上游的违规拒答，不能在本地重放。
	"terms of service",
	"reverse engineering",
}

// prompt is too long 只在上游给出的上限已是最大上下文（1M）时才记忆：
// 上限较小时换到支持 1M 上下文的账号可能成功。
var anthropicPromptTooLongMax = regexp.MustCompile(`(?i)prompt is too long: \d+ tokens > (\d+) maximum`)

const anthropicPromptTooLongMemoMinLimit = 1_000_000

type anthropicRejectionKey struct {
	userID int64
	hash   [sha256.Size]byte
}

type anthropicRejectionEntry struct {
	status  int
	message string
	expires time.Time
}

type anthropicRejectionMemo struct {
	mu      sync.Mutex
	entries map[anthropicRejectionKey]anthropicRejectionEntry
	now     func() time.Time
	ttl     time.Duration
}

func newAnthropicRejectionMemo(ttl time.Duration) *anthropicRejectionMemo {
	return &anthropicRejectionMemo{entries: map[anthropicRejectionKey]anthropicRejectionEntry{}, now: time.Now, ttl: ttl}
}

var anthropicRejections = newAnthropicRejectionMemo(anthropicRejectionMemoTTL)

// 严格工具（strict: true）与结构化输出的 schema 会被上游编译成语法，过大或过复杂时
// 上游返回 "The compiled grammar is too large" / "Schema is too complex"。结果只取决于
// schema 本身，与用户、账号、消息内容无关，因此按 schema 哈希全站记忆，有效期更长。
const anthropicSchemaRejectionTTL = 6 * time.Hour

var anthropicSchemaRejectionFragments = []string{
	"compiled grammar is too large",
	"schema is too complex",
	"which would make grammar compilation inefficient",
}

var anthropicSchemaRejections = newAnthropicRejectionMemo(anthropicSchemaRejectionTTL)

func (m *anthropicRejectionMemo) lookup(key anthropicRejectionKey) (anthropicRejectionEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key]
	if !ok {
		return e, false
	}
	if m.now().After(e.expires) {
		delete(m.entries, key)
		return e, false
	}
	return e, true
}

func (m *anthropicRejectionMemo) store(key anthropicRejectionKey, status int, message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if len(m.entries) >= anthropicRejectionMemoMaxEntries {
		for k, e := range m.entries {
			if now.After(e.expires) {
				delete(m.entries, k)
			}
		}
		if len(m.entries) >= anthropicRejectionMemoMaxEntries {
			for k := range m.entries {
				delete(m.entries, k)
				break
			}
		}
	}
	m.entries[key] = anthropicRejectionEntry{status: status, message: message, expires: now.Add(m.ttl)}
}

func isDeterministicAnthropicRejection(status int, message string) bool {
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		return false
	}
	if strings.TrimSpace(message) == "" {
		return false
	}
	lower := strings.ToLower(message)
	for _, frag := range anthropicAccountScopedRejections {
		if strings.Contains(lower, frag) {
			return false
		}
	}
	if strings.Contains(lower, "prompt is too long") {
		m := anthropicPromptTooLongMax.FindStringSubmatch(message)
		if m == nil {
			return false
		}
		limit, err := strconv.Atoi(m[1])
		return err == nil && limit >= anthropicPromptTooLongMemoMinLimit
	}
	return true
}

// anthropicRejectionKeyFor 返回请求的记忆键；非 Claude 请求或关闭前置检查时返回 false。
func (h *GatewayHandler) anthropicRejectionKeyFor(c *gin.Context, apiKey *service.APIKey, reqModel, mappedModel string, body []byte) (anthropicRejectionKey, bool) {
	if len(body) == 0 || apiKey == nil {
		return anthropicRejectionKey{}, false
	}
	if h.cfg != nil && h.cfg.Gateway.DisableAnthropicRequestPrecheck {
		return anthropicRejectionKey{}, false
	}
	if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformAnthropic || !isClaudePrecheckModel(reqModel, mappedModel) {
		return anthropicRejectionKey{}, false
	}
	// anthropic-beta 影响上下文长度等限制，User-Agent 影响客户端版本校验，一并计入哈希。
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(c.GetHeader("anthropic-beta")))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write([]byte(c.GetHeader("User-Agent")))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write(body)
	key := anthropicRejectionKey{userID: apiKey.UserID}
	copy(key.hash[:], hasher.Sum(nil))
	return key, true
}

func isAnthropicSchemaRejection(status int, message string) bool {
	if status != http.StatusBadRequest {
		return false
	}
	lower := strings.ToLower(message)
	for _, frag := range anthropicSchemaRejectionFragments {
		if strings.Contains(lower, frag) {
			return true
		}
	}
	return false
}

// anthropicSchemaKeyFor 对严格工具与结构化输出 schema 求哈希；请求里没有需要编译语法的
// schema 时返回 false。
func (h *GatewayHandler) anthropicSchemaKeyFor(c *gin.Context, apiKey *service.APIKey, reqModel, mappedModel string, body []byte) (anthropicRejectionKey, bool) {
	if len(body) == 0 || apiKey == nil {
		return anthropicRejectionKey{}, false
	}
	if h.cfg != nil && h.cfg.Gateway.DisableAnthropicRequestPrecheck {
		return anthropicRejectionKey{}, false
	}
	if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformAnthropic || !isClaudePrecheckModel(reqModel, mappedModel) {
		return anthropicRejectionKey{}, false
	}
	hasher := sha256.New()
	found := false
	for _, tool := range gjson.GetBytes(body, "tools").Array() {
		if tool.Get("strict").Type == gjson.True {
			_, _ = hasher.Write([]byte(tool.Raw))
			_, _ = hasher.Write([]byte{0})
			found = true
		}
	}
	for _, path := range []string{"output_config.format", "output_format"} {
		if format := gjson.GetBytes(body, path); format.Exists() {
			_, _ = hasher.Write([]byte(path))
			_, _ = hasher.Write([]byte(format.Raw))
			found = true
		}
	}
	if !found {
		return anthropicRejectionKey{}, false
	}
	var key anthropicRejectionKey
	copy(key.hash[:], hasher.Sum(nil))
	return key, true
}

// replayAnthropicSchemaRejection 命中 schema 记忆时直接写回上游上次的错误。
func (h *GatewayHandler) replayAnthropicSchemaRejection(c *gin.Context, key anthropicRejectionKey) bool {
	entry, ok := anthropicSchemaRejections.lookup(key)
	if !ok {
		return false
	}
	h.errorResponse(c, entry.status, "invalid_request_error", entry.message)
	return true
}

// rememberAnthropicSchemaRejection 在请求结束后调用：上游因 schema 过大/过复杂拒绝时记住该 schema。
func rememberAnthropicSchemaRejection(c *gin.Context, key anthropicRejectionKey) {
	if status, message, ok := finalUpstreamRejection(c); ok && isAnthropicSchemaRejection(status, message) {
		anthropicSchemaRejections.store(key, status, message)
	}
}

// finalUpstreamRejection 返回本次请求最终写回客户端的上游错误（状态码与上游原文）。
func finalUpstreamRejection(c *gin.Context) (int, string, bool) {
	status := c.Writer.Status()
	if v, ok := c.Get(service.OpsUpstreamStatusCodeKey); ok {
		if code, ok := v.(int); ok && code != status {
			return 0, "", false
		}
	}
	v, ok := c.Get(service.OpsUpstreamErrorMessageKey)
	if !ok {
		return 0, "", false
	}
	message, _ := v.(string)
	return status, message, message != ""
}

// replayAnthropicRejection 命中记忆时直接写回上游上次的错误，返回 true。
func (h *GatewayHandler) replayAnthropicRejection(c *gin.Context, key anthropicRejectionKey) bool {
	entry, ok := anthropicRejections.lookup(key)
	if !ok {
		return false
	}
	h.errorResponse(c, entry.status, "invalid_request_error", entry.message)
	return true
}

// rememberAnthropicRejection 在请求结束后调用：若上游以确定性错误拒绝，记住该请求体。
func rememberAnthropicRejection(c *gin.Context, key anthropicRejectionKey) {
	if status, message, ok := finalUpstreamRejection(c); ok && isDeterministicAnthropicRejection(status, message) {
		anthropicRejections.store(key, status, message)
	}
}
