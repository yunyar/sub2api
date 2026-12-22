package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// rejectMalformedAnthropicRequest 在占用并发槽位、调度账号之前拒绝注定被 Claude 上游
// 以 400 拒绝的非标请求，返回 true 表示已写回错误响应。
func (h *GatewayHandler) rejectMalformedAnthropicRequest(c *gin.Context, reqLog *zap.Logger, apiKey *service.APIKey, reqModel, mappedModel string, body []byte) bool {
	if h.cfg != nil && h.cfg.Gateway.DisableAnthropicRequestPrecheck {
		return false
	}
	if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformAnthropic || !isClaudePrecheckModel(reqModel, mappedModel) {
		return false
	}
	message, ok := anthropicRequestPrecheck(body, c.GetHeader("anthropic-beta"))
	if ok {
		return false
	}
	if reqLog != nil {
		reqLog.Info("gateway.anthropic_precheck_rejected", zap.String("reason", message), zap.String("user_agent", c.Request.UserAgent()))
	}
	h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", message)
	return true
}

// anthropicPrecheckForeignTopLevelFields 是 OpenAI / vLLM 等其他协议的顶层字段。
// Claude 原生 /v1/messages 对未知顶层字段一律返回
// "<field>: Extra inputs are not permitted"，网关在 Anthropic 链路上也不会改写它们，
// 因此转发到上游只会白白消耗账号请求。仅对 Claude 模型生效：同平台下的
// DeepSeek / GLM 等 Anthropic 兼容模型可能接受这些字段。
var anthropicPrecheckForeignTopLevelFields = []string{
	"chat_template_kwargs",
	"messages_only",
	"response_format",
	"safeguards",
	"reasoning",
	"reasoning_effort",
	"stream_options",
	"max_completion_tokens",
	"store",
	"frequency_penalty",
	"presence_penalty",
	"logit_bias",
	"logprobs",
	"top_logprobs",
}

var anthropicPrecheckAllowedEfforts = map[string]struct{}{
	"low": {}, "medium": {}, "high": {}, "xhigh": {}, "max": {},
}

var anthropicPrecheckToolPropertyKey = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

// isClaudePrecheckModel 只在请求模型与渠道映射后的模型都是 Claude 时返回 true。
func isClaudePrecheckModel(reqModel, mappedModel string) bool {
	isClaude := func(m string) bool {
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(m)), "claude")
	}
	if !isClaude(reqModel) {
		return false
	}
	return strings.TrimSpace(mappedModel) == "" || isClaude(mappedModel)
}

// anthropicRequestPrecheck 在调度账号之前拦截注定被 Claude 上游以 400 拒绝的请求。
// 规则全部来自线上上游 400 的高频错误，只收录与账号无关、网关不会自动修正的确定性错误；
// 返回的消息与上游原文保持一致，下游客户端看到的结果和转发后相同。
func anthropicRequestPrecheck(body []byte, anthropicBeta string) (string, bool) {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return "", true
	}
	root := gjson.ParseBytes(body)

	for _, field := range anthropicPrecheckForeignTopLevelFields {
		if root.Get(field).Exists() {
			return field + ": Extra inputs are not permitted", false
		}
	}

	if temp := root.Get("temperature"); temp.Exists() && temp.Type == gjson.Number {
		if v := temp.Float(); v < 0 || v > 1 {
			return "temperature: range: 0..1", false
		}
	}

	if topP := root.Get("top_p"); topP.Exists() && topP.Type == gjson.Number {
		if v := topP.Float(); v < 0 || v > 1 {
			return "top_p: range: 0..1", false
		}
	}

	if stops := root.Get("stop_sequences"); stops.IsArray() {
		for _, stop := range stops.Array() {
			if stop.Type == gjson.String && stop.String() == "" {
				return "stop_sequences: each stop sequence must be non-empty", false
			}
		}
	}

	if thinking := root.Get("thinking"); thinking.IsObject() {
		if thinking.Get("type").String() == "disabled" && thinking.Get("display").Exists() {
			return "thinking.disabled.display: Extra inputs are not permitted", false
		}
	}

	if msg, ok := precheckThinkingSampling(root); !ok {
		return msg, false
	}

	if mcp := root.Get("mcp_servers"); mcp.IsArray() && len(mcp.Array()) > 0 {
		if !strings.Contains(strings.ToLower(anthropicBeta), "mcp-client-") {
			return "mcp_servers: this parameter requires anthropic-beta: mcp-client-2026-09-15 (or mcp-client-2025-11-20)", false
		}
	}

	if effort := root.Get("output_config.effort"); effort.Exists() {
		if _, ok := anthropicPrecheckAllowedEfforts[effort.String()]; !ok || effort.Type != gjson.String {
			return "output_config.effort: Input should be 'low', 'medium', 'high', 'xhigh' or 'max'", false
		}
	}

	if format := root.Get("output_config.format"); format.IsObject() && format.Get("type").String() == "json_schema" {
		if msg, ok := precheckStructuredOutputSchema(format.Get("schema"), "output_config.format.schema"); !ok {
			return msg, false
		}
	}

	if tools := root.Get("tools"); tools.IsArray() {
		list := tools.Array()
		for i, tool := range list {
			if msg, ok := precheckAnthropicTool(tool, i); !ok {
				return msg, false
			}
		}
		if len(list) > 0 {
			allDeferred := true
			for _, tool := range list {
				if tool.Get("defer_loading").Type != gjson.True {
					allDeferred = false
					break
				}
			}
			if allDeferred {
				return "At least one tool must have defer_loading=false. All tools cannot be deferred.", false
			}
		}
	}

	if msg, ok := precheckAnthropicTopLevelShape(root); !ok {
		return msg, false
	}

	if msg, ok := precheckAnthropicMessages(root, anthropicBeta); !ok {
		return msg, false
	}

	return "", true
}

func precheckAnthropicTool(tool gjson.Result, index int) (string, bool) {
	if !tool.IsObject() {
		return "", true
	}
	toolType := tool.Get("type").String()
	if toolType == "function" {
		return fmt.Sprintf("tools.%d: Input tag 'function' found using 'type' does not match any of the expected tags", index), false
	}
	// 只检查自定义工具；服务端工具（bash_20250124 等）没有 input_schema。
	if toolType != "" && toolType != "custom" {
		return "", true
	}
	schema := tool.Get("input_schema")
	if !schema.IsObject() {
		return "", true
	}
	for _, key := range []string{"oneOf", "allOf", "anyOf"} {
		if schema.Get(key).Exists() {
			return fmt.Sprintf("tools.%d.custom.input_schema: input_schema does not support oneOf, allOf, or anyOf at the top level", index), false
		}
	}
	if props := schema.Get("properties"); props.IsObject() {
		bad := ""
		props.ForEach(func(key, _ gjson.Result) bool {
			if !anthropicPrecheckToolPropertyKey.MatchString(key.String()) {
				bad = key.String()
				return false
			}
			return true
		})
		if bad != "" {
			return fmt.Sprintf("tools.%d.custom.input_schema.properties: Property keys should match pattern '^[a-zA-Z0-9_.-]{1,64}$'", index), false
		}
	}
	// strict 工具与结构化输出共用语法编译，schema 限制相同。
	if tool.Get("strict").Type == gjson.True {
		if msg, ok := walkStructuredSchema(schema, fmt.Sprintf("tools.%d.custom", index), 0); !ok {
			return msg, false
		}
	}
	return "", true
}

const anthropicThinkingCompatDoc = " Please consult our documentation at https://platform.claude.com/docs/en/build-with-claude/extended-thinking#feature-compatibility"

// precheckThinkingSampling 检查开启思考（enabled / adaptive）时与之不兼容的采样参数。
func precheckThinkingSampling(root gjson.Result) (string, bool) {
	switch root.Get("thinking.type").String() {
	case "enabled", "adaptive":
	default:
		return "", true
	}
	if topK := root.Get("top_k"); topK.Exists() && topK.Type != gjson.Null {
		return "`top_k` must be unset when thinking is enabled or in adaptive mode." + anthropicThinkingCompatDoc, false
	}
	if temp := root.Get("temperature"); temp.Type == gjson.Number && temp.Float() != 1 {
		return "`temperature` may only be set to 1 when thinking is enabled or in adaptive mode." + anthropicThinkingCompatDoc, false
	}
	if topP := root.Get("top_p"); topP.Type == gjson.Number && topP.Float() < 0.95 {
		return "`top_p` must be greater than or equal to 0.95 or unset when thinking is enabled or in adaptive mode." + anthropicThinkingCompatDoc, false
	}
	return "", true
}

// precheckStructuredOutputSchema 检查结构化输出 schema 中上游明确不支持的写法。
// 只遍历 JSON Schema 中承载子 schema 的关键字，避免把 enum/const 的值误当 schema。
func precheckStructuredOutputSchema(schema gjson.Result, path string) (string, bool) {
	return walkStructuredSchema(schema, path, 0)
}

const structuredSchemaMaxDepth = 64

func walkStructuredSchema(node gjson.Result, path string, depth int) (string, bool) {
	if !node.IsObject() || depth > structuredSchemaMaxDepth {
		return "", true
	}
	types := schemaTypes(node.Get("type"))
	if types["object"] {
		if ap := node.Get("additionalProperties"); ap.Type != gjson.False {
			return path + ": For 'object' type, 'additionalProperties' must be explicitly set to false", false
		}
	}
	if types["array"] {
		if node.Get("maxItems").Exists() {
			return path + ": For 'array' type, property 'maxItems' is not supported", false
		}
		if mi := node.Get("minItems"); mi.Exists() && mi.Int() != 0 && mi.Int() != 1 {
			return fmt.Sprintf("%s: For 'array' type, 'minItems' values other than 0 or 1 are not supported", path), false
		}
	}
	if types["integer"] {
		if node.Get("minimum").Exists() || node.Get("maximum").Exists() {
			return path + ": For 'integer' type, properties maximum, minimum are not supported", false
		}
	}

	for _, key := range []string{"properties", "$defs", "definitions", "patternProperties"} {
		if group := node.Get(escapeGJSONKey(key)); group.IsObject() {
			msg, ok := "", true
			group.ForEach(func(_, child gjson.Result) bool {
				msg, ok = walkStructuredSchema(child, path, depth+1)
				return ok
			})
			if !ok {
				return msg, false
			}
		}
	}
	for _, key := range []string{"items", "additionalProperties", "not"} {
		if child := node.Get(key); child.IsObject() {
			if msg, ok := walkStructuredSchema(child, path, depth+1); !ok {
				return msg, false
			}
		}
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf", "prefixItems"} {
		if list := node.Get(key); list.IsArray() {
			for _, child := range list.Array() {
				if msg, ok := walkStructuredSchema(child, path, depth+1); !ok {
					return msg, false
				}
			}
		}
	}
	return "", true
}

func schemaTypes(t gjson.Result) map[string]bool {
	out := map[string]bool{}
	if t.Type == gjson.String {
		out[t.String()] = true
	} else if t.IsArray() {
		for _, v := range t.Array() {
			out[v.String()] = true
		}
	}
	return out
}

func escapeGJSONKey(key string) string {
	return strings.ReplaceAll(key, "$", `\$`)
}
