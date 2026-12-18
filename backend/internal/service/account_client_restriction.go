package service

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
)

// 账号级客户端要求：有些上游号池只接受特定客户端（如仅 Claude Code CLI、最低版本、仅 Windows），
// 不符合的请求会被上游拒绝。开启后，选号阶段直接跳过不符合要求的账号，交给同组其他账号处理，
// 避免先打到上游再报错换号带来的额外往返。上游规则变化导致漏判时，由
// upstreamClientRestrictionFailover 识别上游的拒绝报错并换号兜底。
// 这些键在选号阶段读取，必须同时加入调度缓存投影（repository.filterSchedulerExtra）。
const (
	AccountExtraClientRestrictionEnabled            = "client_restriction_enabled"
	AccountExtraClientRestrictionClaudeCodeOnly     = "client_restriction_claude_code_only"
	AccountExtraClientRestrictionMinVersion         = "client_restriction_min_version"
	AccountExtraClientRestrictionOS                 = "client_restriction_os"
	AccountExtraClientRestrictionBlockedEntrypoints = "client_restriction_blocked_entrypoints"

	// UpstreamClientRestrictionReason 标记上游因客户端身份（非 Claude Code、版本、系统、入口）拒绝请求。
	UpstreamClientRestrictionReason GatewayFailureReason = "upstream_client_restriction"
)

// ClaudeClientProfile 是从请求头解析出的客户端信息。
type ClaudeClientProfile struct {
	// OS 取自 X-Stainless-Os，归一化为 windows / linux / macos 等小写值；未知为空。
	OS string
	// Entrypoint 取自 Claude Code UA 括号里的第二段，如 cli、sdk-cli、sdk-ts、claude-desktop-3p。
	Entrypoint string
}

var claudeCodeUAEntrypointPattern = regexp.MustCompile(`(?i)^claude-cli/\S+\s*\(([^)]*)\)`)

// ParseClaudeClientProfile 从请求头解析客户端系统与入口。
func ParseClaudeClientProfile(h http.Header) ClaudeClientProfile {
	if h == nil {
		return ClaudeClientProfile{}
	}
	return ClaudeClientProfile{
		OS:         NormalizeClientOS(h.Get("X-Stainless-Os")),
		Entrypoint: ExtractClaudeCodeEntrypoint(h.Get("User-Agent")),
	}
}

// ExtractClaudeCodeEntrypoint 从 "claude-cli/2.1.352 (external, cli)" 中取出 "cli"。
func ExtractClaudeCodeEntrypoint(ua string) string {
	m := claudeCodeUAEntrypointPattern.FindStringSubmatch(strings.TrimSpace(ua))
	if len(m) < 2 {
		return ""
	}
	parts := strings.Split(m[1], ",")
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parts[1]))
}

// NormalizeClientOS 把各种写法统一成小写短名。
func NormalizeClientOS(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case v == "":
		return ""
	case strings.HasPrefix(v, "win"):
		return "windows"
	case v == "macos" || v == "mac" || v == "darwin" || strings.HasPrefix(v, "mac os"):
		return "macos"
	case strings.HasPrefix(v, "linux"):
		return "linux"
	default:
		return v
	}
}

func WithClaudeClientProfile(ctx context.Context, p ClaudeClientProfile) context.Context {
	return context.WithValue(ctx, ctxkey.ClaudeClientProfile, p)
}

func ClaudeClientProfileFromContext(ctx context.Context) ClaudeClientProfile {
	if ctx == nil {
		return ClaudeClientProfile{}
	}
	p, _ := ctx.Value(ctxkey.ClaudeClientProfile).(ClaudeClientProfile)
	return p
}

// HasClientRestriction 表示账号开启了客户端要求。
func (a *Account) HasClientRestriction() bool {
	return a != nil && a.Extra != nil && a.getExtraBool(AccountExtraClientRestrictionEnabled)
}

// MatchesClientRestriction 判断当前请求的客户端是否满足账号的客户端要求；未开启时总是满足。
func (a *Account) MatchesClientRestriction(ctx context.Context) bool {
	if !a.HasClientRestriction() {
		return true
	}
	claudeCode := IsClaudeCodeClient(ctx)
	if a.getExtraBool(AccountExtraClientRestrictionClaudeCodeOnly) && !claudeCode {
		return false
	}
	if minVersion := strings.TrimSpace(a.getExtraString(AccountExtraClientRestrictionMinVersion)); minVersion != "" {
		version := GetClaudeCodeVersion(ctx)
		if !claudeCode || version == "" || CompareVersions(version, minVersion) < 0 {
			return false
		}
	}
	profile := ClaudeClientProfileFromContext(ctx)
	if allowed := a.clientRestrictionList(AccountExtraClientRestrictionOS, NormalizeClientOS); len(allowed) > 0 {
		if profile.OS == "" || !containsString(allowed, profile.OS) {
			return false
		}
	}
	if blocked := a.clientRestrictionList(AccountExtraClientRestrictionBlockedEntrypoints, strings.ToLower); len(blocked) > 0 {
		if profile.Entrypoint != "" && containsString(blocked, profile.Entrypoint) {
			return false
		}
	}
	return true
}

// clientRestrictionList 读取字符串数组或逗号分隔字符串，归一化后去空。
func (a *Account) clientRestrictionList(key string, normalize func(string) string) []string {
	if a == nil || a.Extra == nil {
		return nil
	}
	var raw []string
	switch v := a.Extra[key].(type) {
	case []string:
		raw = v
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				raw = append(raw, s)
			}
		}
	case string:
		raw = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' })
	}
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if n := normalize(strings.TrimSpace(s)); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// IsUpstreamClientRestrictionError 识别上游因客户端身份拒绝的报错（sub2api 系上游的标准文案）。
func IsUpstreamClientRestrictionError(statusCode int, body []byte) bool {
	switch statusCode {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusServiceUnavailable:
	default:
		return false
	}
	msg := strings.ToLower(ExtractUpstreamErrorMessage(body))
	if msg == "" {
		return false
	}
	switch {
	case strings.Contains(msg, "only allows claude code clients"):
		return true
	case strings.Contains(msg, "claude code version") && strings.Contains(msg, "below the minimum required version"):
		return true
	case strings.Contains(msg, "client os") && strings.Contains(msg, "not supported"):
		return true
	case strings.Contains(msg, "client user-agent") && strings.Contains(msg, "is not allowed"):
		return true
	}
	return false
}

// upstreamClientRestrictionFailover 在上游因客户端身份拒绝时换号重试：这类拒绝与账号健康无关，
// 不触发临时封禁、错误计数等副作用。返回 nil 时 resp.Body 已被重置为可再次读取。
func (s *GatewayService) upstreamClientRestrictionFailover(c *gin.Context, account *Account, resp *http.Response, upstreamURL string, passthrough bool) *UpstreamFailoverError {
	if resp == nil || resp.Body == nil {
		return nil
	}
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusServiceUnavailable:
	default:
		return nil
	}
	body, readErr := s.readUpstreamErrorBody(resp)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if readErr != nil || !IsUpstreamClientRestrictionError(resp.StatusCode, body) {
		return nil
	}
	msg := sanitizeUpstreamErrorMessage(strings.TrimSpace(ExtractUpstreamErrorMessage(body)))
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: resp.StatusCode,
		UpstreamRequestID:  resp.Header.Get("x-request-id"),
		UpstreamURL:        upstreamURL,
		Passthrough:        passthrough,
		Kind:               "client_restriction_failover",
		Message:            msg,
	})
	slog.Info("gateway_upstream_client_restriction_failover", "account_id", account.ID, "status", resp.StatusCode, "message", msg)
	return &UpstreamFailoverError{
		StatusCode:        resp.StatusCode,
		ResponseBody:      body,
		Stage:             GatewayFailureStageRequestCompatibility,
		Scope:             GatewayFailureScopeRequest,
		Reason:            UpstreamClientRestrictionReason,
		NextAccountAction: NextAccountRetry,
		ClientStatusCode:  resp.StatusCode,
		ClientMessage:     msg,
	}
}
