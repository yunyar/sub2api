package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNonstandardThinkingDisplayViolation(t *testing.T) {
	msg, blocked := nonstandardThinkingDisplayViolation([]byte(`{"thinking":{"type":"adaptive","display":"updates"}}`))
	require.True(t, blocked)
	require.Equal(t, "thinking.adaptive.display: Input should be 'summarized' or 'omitted'", msg)

	for _, body := range []string{
		`{"thinking":{"type":"adaptive","display":"summarized"}}`,
		`{"thinking":{"type":"adaptive","display":"omitted"}}`,
		`{"thinking":{"type":"adaptive"}}`,
		`{}`,
	} {
		_, blocked := nonstandardThinkingDisplayViolation([]byte(body))
		require.False(t, blocked, body)
	}
}

func TestAnthropicNonstandardThinkingDisplayAllowedDefaultsToAllow(t *testing.T) {
	require.True(t, (&Account{}).AnthropicNonstandardThinkingDisplayAllowed())
	require.True(t, (&Account{Extra: map[string]any{"block_nonstandard_thinking_display": false}}).AnthropicNonstandardThinkingDisplayAllowed())
	require.False(t, (&Account{Extra: map[string]any{"block_nonstandard_thinking_display": true}}).AnthropicNonstandardThinkingDisplayAllowed())
}
