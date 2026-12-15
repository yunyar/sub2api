package service

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

// claudeModelMaxOutputTokens 是上游 400 原文里给出的各模型输出 token 上限
// （"max_tokens: N > 128000, which is the maximum allowed number of output tokens for <model>"）。
var claudeModelMaxOutputTokens = map[string]int64{
	"claude-opus-4-6":   128000,
	"claude-opus-4-7":   128000,
	"claude-opus-4-8":   128000,
	"claude-opus-5":     128000,
	"claude-opus-5-5":   128000,
	"claude-sonnet-5":   128000,
	"claude-sonnet-5-5": 128000,
	"claude-haiku-5-5":  128000,
}

// claudeTemperatureLockedModels 上 temperature 只能为 1（或不传），其他取值上游返回
// "`temperature` is deprecated for this model."。
var claudeTemperatureLockedModels = map[string]struct{}{
	"claude-opus-4-7": {}, "claude-opus-4-8": {}, "claude-opus-5": {}, "claude-opus-5-5": {}, "claude-sonnet-5": {},
}

// claudeExclusiveSamplingModels 上 temperature 与 top_p 不能同时出现。
var claudeExclusiveSamplingModels = map[string]struct{}{
	"claude-opus-4-6": {}, "claude-sonnet-4-6": {}, "claude-sonnet-5-5": {}, "claude-haiku-5-5": {},
}

// claudeBaseModelID 去掉渠道前缀、日期与区域后缀，返回规则表中的模型族；不认识时返回空串。
func claudeBaseModelID(model string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	if slash := strings.LastIndexByte(id, '/'); slash >= 0 {
		id = id[slash+1:]
	}
	for _, prefix := range []string{"us.", "eu.", "apac.", "jp.", "au.", "us-gov.", "global.", "anthropic."} {
		id = strings.TrimPrefix(id, prefix)
	}
	best := ""
	for known := range claudeModelMaxOutputTokens {
		if claudeModelIDMatches(id, known) && len(known) > len(best) {
			best = known
		}
	}
	if best == "" && claudeModelIDMatches(id, "claude-sonnet-4-6") {
		best = "claude-sonnet-4-6"
	}
	return best
}

// claudeModelIDMatches 要求 id 等于 known，或 known 后紧跟日期/版本分隔符（如 -20260101、@、:）。
// claude-opus-5 不会误匹配 claude-opus-5-5：后者由更长的 known 胜出。
func claudeModelIDMatches(id, known string) bool {
	if id == known {
		return true
	}
	if !strings.HasPrefix(id, known) {
		return false
	}
	rest := id[len(known):]
	switch rest[0] {
	case '@', ':', '.', '[':
		return true
	case '-':
		// 只接受日期/版本后缀（纯数字或 v 开头），避免 claude-opus-5 吞掉 claude-opus-5-5。
		tail := rest[1:]
		return tail != "" && (tail[0] == 'v' || len(tail) >= 6 && strings.Trim(tail[:6], "0123456789") == "")
	}
	return false
}

// claudeModelParamViolation 按最终上游模型检查上游一定会以 400 拒绝的参数组合。
func claudeModelParamViolation(body []byte, model string) (string, bool) {
	base := claudeBaseModelID(model)
	if base == "" || len(body) == 0 {
		return "", false
	}
	root := gjson.ParseBytes(body)
	if limit, ok := claudeModelMaxOutputTokens[base]; ok {
		if mt := root.Get("max_tokens"); mt.Type == gjson.Number && mt.Int() > limit {
			return fmt.Sprintf("max_tokens: %d > %d, which is the maximum allowed number of output tokens for %s", mt.Int(), limit, base), true
		}
	}
	temp := root.Get("temperature")
	hasTemp := temp.Exists() && temp.Type != gjson.Null
	if _, ok := claudeTemperatureLockedModels[base]; ok && temp.Type == gjson.Number && temp.Float() != 1 {
		return "`temperature` is deprecated for this model.", true
	}
	if _, ok := claudeExclusiveSamplingModels[base]; ok && hasTemp {
		if topP := root.Get("top_p"); topP.Exists() && topP.Type != gjson.Null {
			return "`temperature` and `top_p` cannot both be specified for this model. Please use only one.", true
		}
	}
	return "", false
}
