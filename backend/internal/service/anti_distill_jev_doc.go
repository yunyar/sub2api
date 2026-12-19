package service

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// 交给 Jev 的整段对话文档（借鉴 vm2api policy document v2）：不只看最后一句话，
// 还带上压缩后的系统提示、工具名、之前的用户请求；去掉 <system-reminder> 等客户端注入内容，总长不超过 16000 字。
const (
	antiDistillJevDocMaxRunes     = 16000
	antiDistillJevDocSystemRunes  = 1500
	antiDistillJevDocCurrentRunes = 6000
	antiDistillJevDocPriorRunes   = 600
	antiDistillJevDocPriorMax     = 6
	antiDistillJevDocToolsMax     = 30

	antiDistillJevCachePassTTL = time.Hour
	antiDistillJevCacheFlagTTL = 10 * time.Minute
	antiDistillJevCacheMax     = 20000
)

var antiDistillReminderPattern = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

func stripAntiDistillReminders(text string) string {
	if strings.Contains(text, "<system-reminder>") {
		text = antiDistillReminderPattern.ReplaceAllString(text, "")
	}
	return strings.TrimSpace(text)
}

func condenseAntiDistillSystem(system string) string {
	lines := strings.Split(system, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "x-anthropic-billing-header:") {
			continue
		}
		kept = append(kept, l)
	}
	return trimAntiDistillRunes(stripAntiDistillReminders(strings.Join(kept, "\n")), antiDistillJevDocSystemRunes)
}

// buildAntiDistillJevDocument 构造 Jev 文档；不支持的协议或无法解析时返回空串（回退到 system + 最后一条）。
func buildAntiDistillJevDocument(protocol string, body []byte, system, lastUser string) string {
	if protocol != ContentModerationProtocolAnthropicMessages && protocol != ContentModerationProtocolOpenAIChat {
		return ""
	}
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return ""
	}
	root := gjson.ParseBytes(body)
	var asks []string
	root.Get("messages").ForEach(func(_, msg gjson.Result) bool {
		if msg.Get("role").String() != "user" {
			return true
		}
		t := stripAntiDistillReminders(antiDistillJoinText(msg.Get("content")))
		if t == "" || (len(asks) > 0 && asks[len(asks)-1] == t) {
			return true
		}
		asks = append(asks, t)
		return true
	})
	current := stripAntiDistillReminders(lastUser)
	if len(asks) > 0 {
		if current == "" || current == asks[len(asks)-1] {
			current = asks[len(asks)-1]
		}
		if asks[len(asks)-1] == current {
			asks = asks[:len(asks)-1]
		}
	}
	if current == "" && len(asks) == 0 {
		return ""
	}
	var tools []string
	root.Get("tools").ForEach(func(_, t gjson.Result) bool {
		name := t.Get("name").String()
		if name == "" {
			name = t.Get("function.name").String()
		}
		if name != "" {
			tools = append(tools, name)
		}
		return len(tools) < antiDistillJevDocToolsMax
	})

	var b strings.Builder
	if sys := condenseAntiDistillSystem(system); sys != "" {
		_, _ = b.WriteString("[system]\n" + sys + "\n\n")
	}
	if len(tools) > 0 {
		_, _ = b.WriteString("[tools] " + strings.Join(tools, ", ") + "\n\n")
	}
	if len(asks) > antiDistillJevDocPriorMax {
		asks = asks[len(asks)-antiDistillJevDocPriorMax:]
	}
	if len(asks) > 0 {
		_, _ = b.WriteString("[earlier user requests]\n")
		for _, a := range asks {
			_, _ = b.WriteString("- " + trimAntiDistillRunes(a, antiDistillJevDocPriorRunes) + "\n")
		}
		_, _ = b.WriteString("\n")
	}
	_, _ = b.WriteString("[current user request]\n" + trimAntiDistillRunes(current, antiDistillJevDocCurrentRunes))
	doc := b.String()
	if utf8.RuneCountInString(doc) > antiDistillJevDocMaxRunes {
		doc = trimAntiDistillRunes(doc, antiDistillJevDocMaxRunes)
	}
	return doc
}

// jevStateFor 返回本次复核交给 Jev 的文本：有整段对话文档时用文档，否则回退到 system + 最后一条。
func jevStateFor(input AntiDistillCheckInput, system, lastUser string) string {
	if input.jevDoc != "" {
		return input.jevDoc
	}
	return buildAntiDistillJevState(system, lastUser)
}

// antiDistillJevCache 缓存 Jev 判决：同一文档在 TTL 内不重复调用，同时到达的相同文档只调用一次。
type antiDistillJevCache struct {
	mu sync.Mutex
	m  map[string]antiDistillJevCacheEntry
	sf singleflight.Group
}

type antiDistillJevCacheEntry struct {
	p   float64
	exp time.Time
}

func antiDistillJevCacheKey(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:16])
}

func (c *antiDistillJevCache) get(state string, now time.Time) (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[antiDistillJevCacheKey(state)]
	if !ok || !e.exp.After(now) {
		return 0, false
	}
	return e.p, true
}

func (c *antiDistillJevCache) put(state string, p float64, now time.Time) {
	ttl := antiDistillJevCachePassTTL
	if p >= 0.5 {
		ttl = antiDistillJevCacheFlagTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]antiDistillJevCacheEntry{}
	}
	if len(c.m) >= antiDistillJevCacheMax {
		for k, e := range c.m {
			if !e.exp.After(now) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= antiDistillJevCacheMax {
			c.m = map[string]antiDistillJevCacheEntry{}
		}
	}
	c.m[antiDistillJevCacheKey(state)] = antiDistillJevCacheEntry{p: p, exp: now.Add(ttl)}
}
