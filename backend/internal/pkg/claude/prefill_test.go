package claude

import "testing"

func TestRejectsAssistantPrefill(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  bool
	}{
		{"claude-opus-4-6", true},
		{"claude-opus-4-7", true},
		{"claude-opus-4-8", true},
		{"claude-opus-5", true},
		{"claude-opus-5-5", true},
		{"claude-sonnet-4-6", true},
		{"claude-sonnet-5", true},
		{"claude-sonnet-5-5", true},
		{"claude-haiku-5-5", true},
		{"claude-fable-5-2", true},
		{"claude-mythos-preview", true},
		{"claude-mythos-5-2", true},
		{"anthropic/claude-opus-4.8", true},
		{"global.anthropic.claude-sonnet-4-6-v1:0", true},
		{"claude-opus-4-6-thinking", true},
		{"claude-sonnet-4-6@20260217", true},
		{"claude-opus-4-5-20251101", false},
		{"us.anthropic.claude-opus-4-20250514-v1:0", false},
		{"claude-sonnet-4-5", false},
		{"claude-haiku-4-5", false},
		{"claude-3-7-sonnet-20250219", false},
		{"deepseek-chat", false},
		{"custom-alias", false},
		{"gpt-6", false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			if got := RejectsAssistantPrefill(tc.model); got != tc.want {
				t.Fatalf("RejectsAssistantPrefill(%q) = %v, want %v", tc.model, got, tc.want)
			}
		})
	}
}
