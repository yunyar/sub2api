package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tidwall/gjson"
)

// 同源熔断：批量蒸馏通常是「同一套模板 + 不断更换的内容」，按提问指纹只能拦住重发。
// 同一套模板在窗口内被官方判定为蒸馏 / 前沿 AI 开发达到阈值（不同提问）后，整套模板停用一段时间。
//
// 只作用于没有可信终端标识、不带工具、轮次很少的请求：编程客户端的系统提示词由大量用户共用，
// 按模板停用会误伤，它们由终端冷却处理。cyber / bio 等 Safeguard 与蒸馏无关，不计入。
const (
	// AntiDistillRuleTemplateBreaker 同一模板多次被官方拒答后整套停用。
	AntiDistillRuleTemplateBreaker = "template_breaker"

	antiDistillBreakerOpenPrefix     = "tpl:"
	antiDistillBreakerReleasedPrefix = "tplok:"
	antiDistillBreakerReleaseTTL     = 30 * 24 * time.Hour
	antiDistillBreakerMaxTurns       = 3
	// 模板前缀长度按宽度计（中文等非 ASCII 字符算 2），兼顾中英文。
	antiDistillBreakerPromptWidth    = 80
	antiDistillBreakerSystemMinWidth = 160
	antiDistillBreakerSystemMaxWidth = 400
)

var (
	antiDistillSystemReminder = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	antiDistillBillingLine    = regexp.MustCompile(`(?m)^x-anthropic-billing-header:.*$`)
	// 官方客户端的公用身份句，不能作为模板特征。
	antiDistillSharedIdentity = regexp.MustCompile(`(?i)you are (claude code, anthropic's official cli for claude(, running within the claude agent sdk)?|a claude agent, built on anthropic's claude agent sdk)\.`)
)

// normalizeAntiDistillTemplate 只保留字母并把连续数字归一，返回前 maxWidth 宽度的内容与实际宽度，
// 使改编号、标点、空白、大小写后仍是同一模板。
func normalizeAntiDistillTemplate(text string, maxWidth int) (string, int) {
	var b strings.Builder
	width, inDigits := 0, false
	for _, r := range text {
		if width >= maxWidth {
			break
		}
		if unicode.IsDigit(r) {
			if !inDigits {
				_ = b.WriteByte('#')
				width++
			}
			inDigits = true
			continue
		}
		inDigits = false
		if !unicode.IsLetter(r) {
			continue
		}
		_, _ = b.WriteRune(unicode.ToLower(r))
		width++
		if r > unicode.MaxASCII {
			width++
		}
	}
	return b.String(), width
}

// antiDistillBreakerKeys 返回请求所属模板的标识（首条用户消息开头、系统提示词）；不适用时为空。
func antiDistillBreakerKeys(input AntiDistillCheckInput, system string) []string {
	if input.UserID <= 0 || input.deviceTrusted || len(input.Body) == 0 {
		return nil
	}
	root := gjson.ParseBytes(input.Body)
	if len(root.Get("tools").Array()) > 0 || len(root.Get("functions").Array()) > 0 {
		return nil
	}
	turns, first, seen := 0, "", false
	root.Get("messages").ForEach(func(_, msg gjson.Result) bool {
		role := msg.Get("role").String()
		if role == "system" || role == "developer" {
			return true
		}
		turns++
		if role == "user" && !seen {
			seen = true
			first = antiDistillJoinText(msg.Get("content"))
		}
		return turns <= antiDistillBreakerMaxTurns
	})
	if turns == 0 || turns > antiDistillBreakerMaxTurns || isAntiDistillCCSideRequest(input.Body, input.UserAgent) {
		return nil
	}
	var keys []string
	add := func(kind, text string, minWidth, maxWidth int) {
		norm, width := normalizeAntiDistillTemplate(text, maxWidth)
		if width < minWidth {
			return
		}
		sum := sha256.Sum256([]byte("template|" + strconv.FormatInt(input.UserID, 10) + "|" + kind + "|" + norm))
		keys = append(keys, hex.EncodeToString(sum[:]))
	}
	add("user", antiDistillSystemReminder.ReplaceAllString(first, ""), antiDistillBreakerPromptWidth, antiDistillBreakerPromptWidth)
	system = antiDistillSharedIdentity.ReplaceAllString(antiDistillBillingLine.ReplaceAllString(system, ""), "")
	add("system", system, antiDistillBreakerSystemMinWidth, antiDistillBreakerSystemMaxWidth)
	return keys
}

// openBreakerKey 返回已熔断的模板标识，没有时为空。
func (s *AntiDistillService) openBreakerKey(ctx context.Context, keys []string) string {
	if s.store == nil {
		return ""
	}
	for _, key := range keys {
		if hit, err := s.store.HasFingerprint(ctx, antiDistillBreakerOpenPrefix+key); err == nil && hit {
			return key
		}
	}
	return ""
}

// noteBreakerRefusal 记录模板被官方拒答一次；同一提问只计一次，达到阈值后停用整套模板。
func (s *AntiDistillService) noteBreakerRefusal(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, keys []string) {
	if !cfg.BreakerEnabled || s.store == nil {
		return
	}
	window := time.Duration(cfg.BreakerHours) * time.Hour
	ask := input.askFingerprint
	if ask == "" {
		ask = input.RequestID
	}
	for _, key := range keys {
		if released, err := s.store.HasFingerprint(ctx, antiDistillBreakerReleasedPrefix+key); err != nil || released {
			continue
		}
		if first, err := s.store.TryCooldown(ctx, antiDistillBreakerOpenPrefix+key+":"+ask, window); err != nil || !first {
			continue
		}
		n, err := s.store.AddHistory(ctx, antiDistillBreakerOpenPrefix+key, input.UserID, s.now(), window)
		if err != nil {
			slog.Warn("anti_distill.breaker_count_failed", "error", err)
			continue
		}
		if n < cfg.BreakerThreshold {
			continue
		}
		if err := s.store.AddFingerprint(ctx, antiDistillBreakerOpenPrefix+key, window); err != nil {
			slog.Warn("anti_distill.breaker_open_failed", "error", err)
			continue
		}
		slog.Warn("anti_distill.breaker_open", "user_id", input.UserID, "api_key_id", input.APIKeyID, "template", key, "refusals", n, "hours", cfg.BreakerHours)
	}
}

// releaseBreaker 解除模板熔断；管理员手动解除视为误判，30 天内不再熔断该模板。
func (s *AntiDistillService) releaseBreaker(ctx context.Context, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	open, err := s.store.DeleteFingerprint(ctx, antiDistillBreakerOpenPrefix+key)
	if err != nil || !open {
		return false, err
	}
	return true, s.store.AddFingerprint(ctx, antiDistillBreakerReleasedPrefix+key, antiDistillBreakerReleaseTTL)
}
