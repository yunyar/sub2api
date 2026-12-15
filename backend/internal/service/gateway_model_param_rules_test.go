package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeBaseModelID(t *testing.T) {
	require.Equal(t, "claude-opus-5-5", claudeBaseModelID("claude-opus-5-5"))
	require.Equal(t, "claude-opus-5", claudeBaseModelID("claude-opus-5"))
	require.Equal(t, "claude-opus-5", claudeBaseModelID("claude-opus-5-20261101"))
	require.Equal(t, "claude-opus-4-6", claudeBaseModelID("us.anthropic.claude-opus-4-6-v1:0"))
	require.Equal(t, "claude-sonnet-4-6", claudeBaseModelID("claude-sonnet-4-6"))
	require.Equal(t, "", claudeBaseModelID("claude-sonnet-4-5"))
	require.Equal(t, "", claudeBaseModelID("claude-opus-5-6"))
	require.Equal(t, "", claudeBaseModelID("deepseek-v4"))
}

func TestClaudeModelParamViolation(t *testing.T) {
	cases := []struct {
		model, body, want string
	}{
		{"claude-opus-5-5", `{"max_tokens":200000}`, "max_tokens: 200000 > 128000, which is the maximum allowed number of output tokens for claude-opus-5-5"},
		{"claude-haiku-5-5", `{"max_tokens":128001}`, "max_tokens: 128001 > 128000, which is the maximum allowed number of output tokens for claude-haiku-5-5"},
		{"claude-sonnet-5", `{"max_tokens":1000,"temperature":0.7}`, "`temperature` is deprecated for this model."},
		{"claude-opus-4-7", `{"temperature":0}`, "`temperature` is deprecated for this model."},
		{"claude-opus-4-6", `{"temperature":0.5,"top_p":0.9}`, "`temperature` and `top_p` cannot both be specified for this model. Please use only one."},
		{"claude-sonnet-4-6", `{"temperature":1,"top_p":0.9}`, "`temperature` and `top_p` cannot both be specified for this model. Please use only one."},
	}
	for _, tc := range cases {
		msg, blocked := claudeModelParamViolation([]byte(tc.body), tc.model)
		require.True(t, blocked, tc.model+tc.body)
		require.Equal(t, tc.want, msg)
	}
	allowed := []struct{ model, body string }{
		{"claude-opus-5-5", `{"max_tokens":128000}`},
		{"claude-sonnet-5", `{"temperature":1}`},
		{"claude-opus-4-6", `{"temperature":0.2}`},
		{"claude-opus-4-6", `{"top_p":0.9}`},
		{"claude-sonnet-4-5", `{"max_tokens":200000,"temperature":0.2,"top_p":0.9}`},
		{"deepseek-v4", `{"max_tokens":999999}`},
	}
	for _, tc := range allowed {
		_, blocked := claudeModelParamViolation([]byte(tc.body), tc.model)
		require.False(t, blocked, tc.model+tc.body)
	}
}
