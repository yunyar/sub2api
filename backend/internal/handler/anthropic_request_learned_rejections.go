package handler

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// 请求体记忆（anthropicRejections）只能拦截一模一样的重试。下面三类上游 400 会随对话
// 变化而换一个请求体再次出现，所以从上游原文中「学习」出规律，之后在本地直接拒绝：
//
//  1. prompt is too long：同一对话持续增长，每轮请求体都不同。按对话记住「token / 文本字节」
//     比例，后续请求估算 token 仍超过上限时直接返回同样格式的错误，让客户端（Claude Code）
//     立即触发压缩，而不是每轮都打到上游。压缩后体积变小即放行。
//  2. 模型级参数限制（top_p / top_k 已弃用、temperature 与 top_p 不能同时设置、不支持
//     assistant 预填充）：只取决于模型，按「请求模型 + 映射模型」记住。
//  3. 未识别的内容块类型（Input tag 'x' found using 'type'）：只取决于类型和 anthropic-beta，
//     按「类型 + beta 集合」记住。
const (
	anthropicLearnedPromptTTL   = 30 * time.Minute
	anthropicLearnedModelTTL    = 6 * time.Hour
	anthropicLearnedTagTTL      = 6 * time.Hour
	anthropicLearnedMaxEntries  = 50000
	anthropicPromptEstimateSlop = 1.02
	anthropicPromptKeySlop      = 1.15
)

type anthropicLearnedEntry struct {
	value   any
	expires time.Time
}

type anthropicLearnedStore struct {
	mu      sync.Mutex
	entries map[string]anthropicLearnedEntry
	now     func() time.Time
}

func newAnthropicLearnedStore() *anthropicLearnedStore {
	return &anthropicLearnedStore{entries: map[string]anthropicLearnedEntry{}, now: time.Now}
}

func (s *anthropicLearnedStore) get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if !ok {
		return nil, false
	}
	if s.now().After(e.expires) {
		delete(s.entries, key)
		return nil, false
	}
	return e.value, true
}

func (s *anthropicLearnedStore) set(key string, value any, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.entries) >= anthropicLearnedMaxEntries {
		for k, e := range s.entries {
			if now.After(e.expires) {
				delete(s.entries, k)
			}
		}
		for k := range s.entries {
			if len(s.entries) < anthropicLearnedMaxEntries {
				break
			}
			delete(s.entries, k)
		}
	}
	s.entries[key] = anthropicLearnedEntry{value: value, expires: now.Add(ttl)}
}

var anthropicLearned = newAnthropicLearnedStore()

// ---- 1. prompt is too long ----

type anthropicPromptLearning struct {
	tokensPerByte float64
	limit         int
	bytes         int
}

var anthropicPromptTooLong = regexp.MustCompile(`(?i)prompt is too long: (\d+) tokens > (\d+) maximum`)

// 兼容 metadata.user_id 的两种格式：旧版 "user_x_account_y_session_<uuid>"，
// 新版 JSON 字符串 {"device_id":..,"session_id":"<uuid>"}。
var anthropicClaudeSessionID = regexp.MustCompile(`(?i)session(?:_id)?"?\s*[:_]\s*"?([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// anthropicConversationKey 识别同一对话：优先用 Claude Code 的会话 ID（请求头或
// metadata.user_id），没有时退回首条消息的哈希。不能计入 system：客户端每轮都可能改写
// 其中的计费头、时间等动态内容，会让同一对话每次都被当成新对话。
func anthropicConversationKey(c *gin.Context, apiKey *service.APIKey, body []byte) string {
	session := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Claude-Code-Session-Id")))
	if session == "" {
		if m := anthropicClaudeSessionID.FindStringSubmatch(gjson.GetBytes(body, "metadata.user_id").String()); m != nil {
			session = strings.ToLower(m[1])
		}
	}
	if session != "" {
		return fmt.Sprintf("prompt|%d|%d|s|%s", apiKey.UserID, apiKey.ID, session)
	}
	sum := sha256.Sum256([]byte(gjson.GetBytes(body, "messages.0").Raw))
	return fmt.Sprintf("prompt|%d|%d|m|%x", apiKey.UserID, apiKey.ID, sum)
}

// anthropicKeyPromptKey 是按 API Key 学习的兜底比例：换会话或对话键变化时，
// 估算值明显超过上限（anthropicPromptKeySlop）才拒绝。
func anthropicKeyPromptKey(apiKey *service.APIKey) string {
	return fmt.Sprintf("prompt-key|%d|%d", apiKey.UserID, apiKey.ID)
}

// anthropicTextBytes 返回请求体去掉 base64 图片/文档数据后的字节数，近似与文本 token 成正比。
func anthropicTextBytes(body []byte) int {
	total := len(body)
	var walk func(block gjson.Result, depth int)
	walk = func(block gjson.Result, depth int) {
		if !block.IsObject() || depth > 4 {
			return
		}
		if source := block.Get("source"); source.IsObject() && source.Get("type").String() == "base64" {
			total -= len(source.Get("data").Raw)
		}
		if inner := block.Get("content"); inner.IsArray() {
			for _, child := range inner.Array() {
				walk(child, depth+1)
			}
		}
	}
	for _, msg := range gjson.GetBytes(body, "messages").Array() {
		for _, block := range msg.Get("content").Array() {
			walk(block, 0)
		}
	}
	if total < 1 {
		return 1
	}
	return total
}

// ---- 2. 模型级参数限制 ----

type anthropicModelRule struct {
	fragment string
	applies  func(root gjson.Result) bool
}

func anthropicParamSet(root gjson.Result, field string) bool {
	v := root.Get(field)
	return v.Exists() && v.Type != gjson.Null
}

var anthropicModelRules = []anthropicModelRule{
	{"`temperature` and `top_p` cannot both be specified", func(r gjson.Result) bool {
		return anthropicParamSet(r, "temperature") && anthropicParamSet(r, "top_p")
	}},
	{"`top_p` is deprecated for this model", func(r gjson.Result) bool { return anthropicParamSet(r, "top_p") }},
	{"`top_k` is deprecated for this model", func(r gjson.Result) bool { return anthropicParamSet(r, "top_k") }},
	{"does not support assistant message prefill", func(r gjson.Result) bool {
		list := r.Get("messages").Array()
		return len(list) > 0 && list[len(list)-1].Get("role").String() == "assistant"
	}},
}

func anthropicModelRuleKey(reqModel, mappedModel, fragment string) string {
	return "model|" + strings.ToLower(strings.TrimSpace(reqModel)) + "|" + strings.ToLower(strings.TrimSpace(mappedModel)) + "|" + fragment
}

// ---- 3. 未识别的内容块类型 ----

var anthropicUnknownContentTag = regexp.MustCompile(`^messages\.\d+\.content\.\d+(?:\.content\.\d+)*: (Input tag '([^']+)' found using 'type' does not match any of the expected tags.*)$`)

// anthropicBetaSet 把 anthropic-beta 规范成排序去重后的集合，避免顺序不同导致学习失效。
func anthropicBetaSet(header string) string {
	parts := strings.Split(strings.ToLower(header), ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func anthropicTagKey(tag, beta string) string {
	return "tag|" + tag + "|" + anthropicBetaSet(beta)
}

// findLearnedContentTag 在 messages 中查找已学习为非法的内容块类型，返回带当前路径的上游原文。
func findLearnedContentTag(root gjson.Result, beta string) (string, bool) {
	var walk func(block gjson.Result, path string, depth int) (string, bool)
	walk = func(block gjson.Result, path string, depth int) (string, bool) {
		if !block.IsObject() || depth > 4 {
			return "", false
		}
		if tag := block.Get("type").String(); tag != "" {
			if v, ok := anthropicLearned.get(anthropicTagKey(tag, beta)); ok {
				if suffix, isString := v.(string); isString {
					return path + ": " + suffix, true
				}
			}
		}
		if inner := block.Get("content"); inner.IsArray() {
			for k, child := range inner.Array() {
				if msg, ok := walk(child, fmt.Sprintf("%s.content.%d", path, k), depth+1); ok {
					return msg, true
				}
			}
		}
		return "", false
	}
	for i, msg := range root.Get("messages").Array() {
		for j, block := range msg.Get("content").Array() {
			if text, ok := walk(block, fmt.Sprintf("messages.%d.content.%d", i, j), 0); ok {
				return text, true
			}
		}
	}
	return "", false
}

// ---- 接入网关 ----

// anthropicLearnedRequest 是一次请求参与学习/拦截所需的上下文。
type anthropicLearnedRequest struct {
	conversation string
	keyPrompt    string
	reqModel     string
	mappedModel  string
	beta         string
	body         []byte
}

// anthropicLearnedRequestFor 只对 Anthropic 平台的 Claude 模型请求生效，与前置检查同一开关。
func (h *GatewayHandler) anthropicLearnedRequestFor(c *gin.Context, apiKey *service.APIKey, reqModel, mappedModel string, body []byte) (*anthropicLearnedRequest, bool) {
	if len(body) == 0 || apiKey == nil || !gjson.ValidBytes(body) {
		return nil, false
	}
	if h.cfg != nil && h.cfg.Gateway.DisableAnthropicRequestPrecheck {
		return nil, false
	}
	if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformAnthropic || !isClaudePrecheckModel(reqModel, mappedModel) {
		return nil, false
	}
	return &anthropicLearnedRequest{
		conversation: anthropicConversationKey(c, apiKey, body),
		keyPrompt:    anthropicKeyPromptKey(apiKey),
		reqModel:     reqModel,
		mappedModel:  mappedModel,
		beta:         c.GetHeader("anthropic-beta"),
		body:         body,
	}, true
}

// learnedRejection 返回按已学习规律本地拒绝的错误原文。
func (r *anthropicLearnedRequest) learnedRejection() (string, bool) {
	if msg, ok := r.promptTooLong(); ok {
		return msg, true
	}
	root := gjson.ParseBytes(r.body)
	for _, rule := range anthropicModelRules {
		if v, ok := anthropicLearned.get(anthropicModelRuleKey(r.reqModel, r.mappedModel, rule.fragment)); ok && rule.applies(root) {
			if message, isString := v.(string); isString {
				return message, true
			}
		}
	}
	return findLearnedContentTag(root, r.beta)
}

func (r *anthropicLearnedRequest) promptTooLong() (string, bool) {
	size := 0
	check := func(key string, slop float64, allowGrowth bool) (string, bool) {
		v, ok := anthropicLearned.get(key)
		if !ok {
			return "", false
		}
		learned, _ := v.(anthropicPromptLearning)
		if learned.limit <= 0 || learned.tokensPerByte <= 0 {
			return "", false
		}
		if size == 0 {
			size = anthropicTextBytes(r.body)
		}
		estimate := int(float64(size) * learned.tokensPerByte)
		// 同一对话：体积不小于上次超限的请求即拒绝；否则估算值需超过上限一定余量。
		// 压缩后体积变小自然放行。
		if (allowGrowth && size >= learned.bytes) || float64(estimate) >= float64(learned.limit)*slop {
			if estimate <= learned.limit {
				estimate = learned.limit + 1
			}
			return fmt.Sprintf("prompt is too long: %d tokens > %d maximum", estimate, learned.limit), true
		}
		return "", false
	}
	if msg, ok := check(r.conversation, anthropicPromptEstimateSlop, true); ok {
		return msg, true
	}
	return check(r.keyPrompt, anthropicPromptKeySlop, false)
}

// learn 在请求结束后调用，从上游最终返回的 400 原文中学习。
func (r *anthropicLearnedRequest) learn(c *gin.Context) {
	status, message, ok := finalUpstreamRejection(c)
	if !ok || status != http.StatusBadRequest {
		return
	}
	if m := anthropicPromptTooLong.FindStringSubmatch(message); m != nil {
		tokens, err1 := strconv.Atoi(m[1])
		limit, err2 := strconv.Atoi(m[2])
		// 上限小于 1M 时换到支持 1M 上下文的账号可能成功，不学习。
		if err1 == nil && err2 == nil && tokens > limit && limit >= anthropicPromptTooLongMemoMinLimit {
			size := anthropicTextBytes(r.body)
			learned := anthropicPromptLearning{
				tokensPerByte: float64(tokens) / float64(size),
				limit:         limit,
				bytes:         size,
			}
			anthropicLearned.set(r.conversation, learned, anthropicLearnedPromptTTL)
			anthropicLearned.set(r.keyPrompt, learned, anthropicLearnedPromptTTL)
		}
		return
	}
	for _, rule := range anthropicModelRules {
		if strings.Contains(message, rule.fragment) {
			anthropicLearned.set(anthropicModelRuleKey(r.reqModel, r.mappedModel, rule.fragment), message, anthropicLearnedModelTTL)
			return
		}
	}
	if m := anthropicUnknownContentTag.FindStringSubmatch(message); m != nil {
		anthropicLearned.set(anthropicTagKey(m[2], r.beta), m[1], anthropicLearnedTagTTL)
	}
}

// rejectLearnedAnthropicRequest 命中已学习规律时直接写回错误，返回 true。
func (h *GatewayHandler) rejectLearnedAnthropicRequest(c *gin.Context, reqLog *zap.Logger, r *anthropicLearnedRequest) bool {
	message, hit := r.learnedRejection()
	if !hit {
		return false
	}
	if reqLog != nil {
		reqLog.Info("gateway.anthropic_learned_rejected", zap.String("reason", message), zap.String("user_agent", c.Request.UserAgent()))
	}
	h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", message)
	return true
}
