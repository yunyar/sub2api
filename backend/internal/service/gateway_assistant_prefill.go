package service

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// normalizeAssistantPrefill adapts a continuation to models that require the
// last turn to be user. Keep assistant history and signed thinking intact,
// and never invent tool results for a pending tool call.
func normalizeAssistantPrefill(body []byte, model string) []byte {
	if !claude.RejectsAssistantPrefill(model) {
		return body
	}
	messages := gjson.GetBytes(body, "messages").Array()
	if len(messages) < 2 || messages[len(messages)-1].Get("role").String() != "assistant" {
		return body
	}
	lastNonEmpty := len(messages) - 1
	hasContent := false
	firstAssistant := len(messages) - 1
	for ; firstAssistant >= 0 && messages[firstAssistant].Get("role").String() == "assistant"; firstAssistant-- {
		content := messages[firstAssistant].Get("content")
		nonEmpty := false
		switch {
		case content.Type == gjson.String:
			nonEmpty = strings.TrimSpace(content.String()) != ""
		case content.IsArray():
			for _, block := range content.Array() {
				switch block.Get("type").String() {
				case "text":
					nonEmpty = nonEmpty || strings.TrimSpace(block.Get("text").String()) != ""
				case "thinking", "redacted_thinking":
					nonEmpty = true
				default:
					return body
				}
			}
		default:
			return body
		}
		if !hasContent && !nonEmpty {
			lastNonEmpty = firstAssistant - 1
		}
		hasContent = hasContent || nonEmpty
	}
	if firstAssistant < 0 || messages[firstAssistant].Get("role").String() != "user" {
		return body
	}
	// Some clients append empty assistant placeholders for a new response.
	normalized := body
	for i := len(messages) - 1; i > lastNonEmpty; i-- {
		next, err := sjson.DeleteBytes(normalized, "messages."+strconv.Itoa(i))
		if err != nil {
			return body
		}
		normalized = next
	}
	if !hasContent {
		return normalized
	}
	next, err := sjson.SetRawBytes(normalized, "messages.-1", []byte(`{"role":"user","content":"Continue your previous response from where it left off, without repeating it."}`))
	if err != nil {
		return body
	}
	return next
}
