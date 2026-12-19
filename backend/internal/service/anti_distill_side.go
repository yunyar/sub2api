package service

import (
	"strings"

	"github.com/tidwall/gjson"
)

// Claude Code 自己发出的附带请求（借鉴 vm2api request_purpose / session_title）：
// 会话标题、auto 模式安全分类器、上下文压缩、WebFetch 摘要。它们是单轮、无工具、模板固定的请求，
// 按风险打分会被误判为“模板批量”，所以只做硬规则检查。只认带 Claude Code billing 头且指纹可信的请求。
var (
	antiDistillSideSystemMarkers = []string{
		"You write short session titles.",
		"You are naming a coding session so the user can pick it out of a long list of sessions.",
		"You are a security monitor for autonomous AI coding agents",
	}
	antiDistillSideUserPrefixes = []string{
		"You are coming up with a succinct title",
		"Web page content:\n---",
	}
	antiDistillSideUserMarkers = []string{
		"Your task is to create a detailed summary of the conversation so far",
	}
)

func isAntiDistillCCSideRequest(body []byte, userAgent string) bool {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return false
	}
	root := gjson.ParseBytes(body)
	if _, _, ok := antiDistillCCBillingVersion(root); !ok {
		return false
	}
	if checkAntiDistillCCIdentity(body, userAgent).Forged {
		return false
	}
	sysText := antiDistillJoinText(root.Get("system"))
	for _, m := range antiDistillSideSystemMarkers {
		if strings.Contains(sysText, m) {
			return true
		}
	}
	if root.Get(`tools.#(name=="classify_result")`).Exists() {
		return true
	}
	texts, _ := antiDistillFirstUserTexts(root)
	for _, t := range texts {
		for _, p := range antiDistillSideUserPrefixes {
			if strings.HasPrefix(t, p) {
				return true
			}
		}
	}
	last := antiDistillLastUserText(root.Get("messages"))
	for _, m := range antiDistillSideUserMarkers {
		if strings.Contains(last, m) {
			return true
		}
	}
	return false
}
