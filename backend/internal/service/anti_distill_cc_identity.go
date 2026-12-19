package service

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/tidwall/gjson"
)

// Claude Code 在 system 首段写入 billing 头：
//
//	x-anthropic-billing-header: cc_version=2.1.352.ec3; cc_entrypoint=cli; ...
//
// 版本号最后 3 位是对首条 user 消息的指纹：取首条 user 消息中第一个不以 <system-reminder> 开头的文本块，
// 按 UTF-16 下标取第 4、7、20 个字符（不足补 "0"），与固定盐值、版本号拼接后做 SHA-256 取前 3 位十六进制。
// 上游也能算出同一指纹，对不上说明是复制了静态 billing 头冒充 Claude Code，最容易被上游标记。
const antiDistillCCFingerprintSalt = "59cf53e54c78"

var (
	antiDistillCCVersionPattern = regexp.MustCompile(`cc_version=(\d+\.\d+\.\d+)\.([0-9a-f]{3})\b`)
	antiDistillCLIUAPattern     = regexp.MustCompile(`(?i)claude-cli/(\d+\.\d+\.\d+)`)
	antiDistillCCFingerprintIdx = [3]int{4, 7, 20}
	// 已知的 Claude Code 旁路请求（WebFetch 摘要、定时任务等）不按首条消息计算指纹，跳过校验避免误判。
	antiDistillCCSideQueryPrefixes = []string{"Web page content:", "[SCHEDULED TASK"}
)

// antiDistillCCIdentity 是 billing 头校验结果；Checked=false 表示请求未携带 billing 头或无法判断。
type antiDistillCCIdentity struct {
	Checked         bool
	Forged          bool // 指纹与首条 user 消息对不上
	VersionMismatch bool // UA 中的 claude-cli 版本与 billing 头版本不一致
}

func antiDistillCCFingerprint(text, version string) string {
	units := utf16.Encode([]rune(text))
	buf := []byte(antiDistillCCFingerprintSalt)
	for _, i := range antiDistillCCFingerprintIdx {
		if i < len(units) {
			buf = append(buf, string(utf16.Decode(units[i:i+1]))...)
		} else {
			buf = append(buf, '0')
		}
	}
	buf = append(buf, version...)
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])[:3]
}

// antiDistillCCBillingVersion 从 system 中找 billing 头，返回版本号与 3 位指纹。
func antiDistillCCBillingVersion(root gjson.Result) (string, string, bool) {
	sys := root.Get("system")
	var found []string
	check := func(text string) bool {
		if !strings.Contains(text, "x-anthropic-billing-header") {
			return false
		}
		if m := antiDistillCCVersionPattern.FindStringSubmatch(text); m != nil {
			found = m
			return true
		}
		return false
	}
	if sys.IsArray() {
		sys.ForEach(func(_, blk gjson.Result) bool {
			return !check(blk.Get("text").String())
		})
	} else {
		check(sys.String())
	}
	if found == nil {
		return "", "", false
	}
	return found[1], found[2], true
}

// antiDistillFirstUserTexts 返回首条 user 消息的全部文本块。
func antiDistillFirstUserTexts(root gjson.Result) ([]string, bool) {
	var texts []string
	ok := false
	root.Get("messages").ForEach(func(_, msg gjson.Result) bool {
		if msg.Get("role").String() != "user" {
			return true
		}
		ok = true
		c := msg.Get("content")
		if c.Type == gjson.String {
			texts = append(texts, c.String())
			return false
		}
		c.ForEach(func(_, blk gjson.Result) bool {
			if blk.Get("type").String() == "text" {
				texts = append(texts, blk.Get("text").String())
			}
			return true
		})
		return false
	})
	return texts, ok
}

// checkAntiDistillCCIdentity 校验 Claude Code billing 头的真实性。
// 只在严格成立时判定伪造：按规则选出的文本块、所有文本块和空串都算不出该指纹。
func checkAntiDistillCCIdentity(body []byte, userAgent string) antiDistillCCIdentity {
	var out antiDistillCCIdentity
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return out
	}
	root := gjson.ParseBytes(body)
	version, hash, ok := antiDistillCCBillingVersion(root)
	if !ok {
		return out
	}
	texts, ok := antiDistillFirstUserTexts(root)
	if !ok {
		return out
	}
	for _, t := range texts {
		for _, p := range antiDistillCCSideQueryPrefixes {
			if strings.HasPrefix(t, p) {
				return out
			}
		}
	}
	out.Checked = true
	if m := antiDistillCLIUAPattern.FindStringSubmatch(userAgent); m != nil && m[1] != version {
		out.VersionMismatch = true
	}
	candidates := append([]string{""}, texts...)
	for _, t := range candidates {
		if antiDistillCCFingerprint(t, version) == hash {
			return out
		}
	}
	out.Forged = true
	return out
}
