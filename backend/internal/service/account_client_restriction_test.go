package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func clientRestrictedAccount() *Account {
	return &Account{ID: 176, Name: "对接组-限CC", Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Extra: map[string]any{
		AccountExtraClientRestrictionEnabled:            true,
		AccountExtraClientRestrictionClaudeCodeOnly:     true,
		AccountExtraClientRestrictionMinVersion:         "2.1.330",
		AccountExtraClientRestrictionOS:                 []any{"Windows"},
		AccountExtraClientRestrictionBlockedEntrypoints: []any{"sdk-ts", "claude-desktop-3p"},
	}}
}

func clientCtx(claudeCode bool, ua, os string) context.Context {
	h := http.Header{}
	h.Set("User-Agent", ua)
	if os != "" {
		h.Set("X-Stainless-Os", os)
	}
	ctx := SetClaudeCodeClient(context.Background(), claudeCode)
	if v := ExtractCLIVersion(ua); claudeCode && v != "" {
		ctx = SetClaudeCodeVersion(ctx, v)
	}
	return WithClaudeClientProfile(ctx, ParseClaudeClientProfile(h))
}

func TestParseClaudeClientProfile(t *testing.T) {
	require.Equal(t, "claude-desktop-3p", ExtractClaudeCodeEntrypoint("claude-cli/2.1.352 (external, claude-desktop-3p, agent-sdk/0.3.352)"))
	require.Equal(t, "cli", ExtractClaudeCodeEntrypoint("claude-cli/2.1.328 (external, cli)"))
	require.Empty(t, ExtractClaudeCodeEntrypoint("Anthropic/Go 1.46.0"))
	require.Empty(t, ExtractClaudeCodeEntrypoint("claude-cli/2.1.328"))
	require.Equal(t, "windows", NormalizeClientOS("Windows"))
	require.Equal(t, "macos", NormalizeClientOS("MacOS"))
	require.Equal(t, "linux", NormalizeClientOS("Linux"))
	require.Empty(t, NormalizeClientOS(" "))
}

func TestAccountMatchesClientRestriction(t *testing.T) {
	acc := clientRestrictedAccount()
	cases := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"windows cli new version", clientCtx(true, "claude-cli/2.1.352 (external, cli)", "Windows"), true},
		{"windows sdk-cli allowed", clientCtx(true, "claude-cli/2.1.333 (external, sdk-cli)", "Windows"), true},
		{"not claude code", clientCtx(false, "Anthropic/Go 1.46.0", "Windows"), false},
		{"browser probe", clientCtx(false, "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", ""), false},
		{"version too low", clientCtx(true, "claude-cli/2.1.328 (external, cli)", "Windows"), false},
		{"linux", clientCtx(true, "claude-cli/2.1.352 (external, cli)", "Linux"), false},
		{"unknown os", clientCtx(true, "claude-cli/2.1.352 (external, cli)", ""), false},
		{"sdk-ts entrypoint", clientCtx(true, "claude-cli/2.1.347 (external, sdk-ts, agent-sdk/0.3.347)", "Windows"), false},
		{"desktop entrypoint", clientCtx(true, "claude-cli/2.1.352 (external, claude-desktop-3p, agent-sdk/0)", "Windows"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, acc.MatchesClientRestriction(tc.ctx))
		})
	}
	// 未开启时总是满足；只设置部分条件时只校验这些条件
	require.True(t, (&Account{Extra: map[string]any{}}).MatchesClientRestriction(clientCtx(false, "curl/8", "")))
	onlyOS := &Account{Extra: map[string]any{AccountExtraClientRestrictionEnabled: true, AccountExtraClientRestrictionOS: "windows, macos"}}
	require.True(t, onlyOS.MatchesClientRestriction(clientCtx(false, "Anthropic/Go 1.46.0", "MacOS")))
	require.False(t, onlyOS.MatchesClientRestriction(clientCtx(false, "Anthropic/Go 1.46.0", "Linux")))
}

func TestGatewaySelectionSkipsClientRestrictedAccount(t *testing.T) {
	svc := &GatewayService{}
	acc := clientRestrictedAccount()
	acc.Status = StatusActive
	acc.Schedulable = true
	require.True(t, svc.isAccountSchedulableForModelSelection(clientCtx(true, "claude-cli/2.1.352 (external, cli)", "Windows"), acc, "claude-opus-5-5"))
	require.False(t, svc.isAccountSchedulableForModelSelection(clientCtx(true, "claude-cli/2.1.352 (external, cli)", "Linux"), acc, "claude-opus-5-5"))
}

func TestIsUpstreamClientRestrictionError(t *testing.T) {
	body := func(msg string) []byte {
		return []byte(`{"type":"error","error":{"type":"permission_error","message":"` + strings.ReplaceAll(msg, `"`, `\"`) + `"}}`)
	}
	require.True(t, IsUpstreamClientRestrictionError(503, body("No available accounts: this group only allows Claude Code clients")))
	require.True(t, IsUpstreamClientRestrictionError(400, body("Your Claude Code version (2.1.318) is below the minimum required version (2.1.330). Please update: npm update -g @anthropic-ai/claude-code")))
	require.True(t, IsUpstreamClientRestrictionError(403, body(`Client OS "Linux" is currently not supported on this Claude OAuth pool (supported OS: Windows). Please use a Windows client.`)))
	require.True(t, IsUpstreamClientRestrictionError(403, body("Client User-Agent (sdk-ts) is not allowed on this Claude OAuth pool. Please use an official interactive Claude Code CLI client.")))
	require.False(t, IsUpstreamClientRestrictionError(503, body("No available accounts: no available accounts")))
	require.False(t, IsUpstreamClientRestrictionError(400, body("`temperature` and `top_p` cannot both be specified for this model.")))
	require.False(t, IsUpstreamClientRestrictionError(429, body("this group only allows Claude Code clients")))
}

func TestUpstreamClientRestrictionFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	svc := &GatewayService{}
	acc := clientRestrictedAccount()

	resp := &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"invalid_request_error","message":"Your Claude Code version (2.1.289) is below the minimum required version (2.1.330)."}}`))}
	failoverErr := svc.upstreamClientRestrictionFailover(c, acc, resp, "https://upstream.example/v1/messages", false)
	require.NotNil(t, failoverErr)
	require.True(t, failoverErr.ShouldRetryNextAccount())
	require.False(t, failoverErr.ShouldReportAccountScheduleFailure(), "客户端身份拒绝不计入账号健康")
	require.False(t, failoverErr.RetryableOnSameAccount)
	require.Equal(t, UpstreamClientRestrictionReason, failoverErr.Reason)

	// 其他 400 不换号，且响应体可被后续逻辑再次读取
	other := `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 256000 > 128000"}}`
	resp = &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(other))}
	require.Nil(t, svc.upstreamClientRestrictionFailover(c, acc, resp, "", false))
	again, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, other, string(again))

	// 非 400/403/503 不读取响应体
	okResp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("data"))}
	require.Nil(t, svc.upstreamClientRestrictionFailover(c, acc, okResp, "", false))
	data, _ := io.ReadAll(okResp.Body)
	require.Equal(t, "data", string(data))
}
