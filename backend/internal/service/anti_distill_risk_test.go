package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractAntiDistillRiskFeatures(t *testing.T) {
	system := strings.Repeat("You are an expert tutor. Answer precisely. ", 3)
	body := fmt.Sprintf(`{"system":%q,"max_tokens":32000,"messages":[{"role":"user","content":"Answer the following questions:\n1. a\n2. b\n3. c\n4. d\n5. e"}]}`, system)
	sys, last := ExtractAntiDistillPromptText(ContentModerationProtocolAnthropicMessages, []byte(body))
	f := extractAntiDistillRiskFeatures(ContentModerationProtocolAnthropicMessages, []byte(body), sys, last, "python-httpx/0.27")
	require.True(t, f.SingleTurn)
	require.True(t, f.NoTools)
	require.True(t, f.ExamStyle)
	require.True(t, f.LongOutput)
	require.False(t, f.AgentClient)
	require.NotEmpty(t, f.TemplateHash)
	require.NotEmpty(t, f.ContentHash)

	cc := `{"system":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}],"tools":[{"name":"Bash"}],"metadata":{"user_id":"user_abc_account__session_1"},"messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":"c"},{"role":"assistant","content":"d"}]}`
	f = extractAntiDistillRiskFeatures(ContentModerationProtocolAnthropicMessages, []byte(cc), "x", "c", "claude-cli/2.1")
	require.True(t, f.AgentClient)
	require.True(t, f.CacheControl)
	require.True(t, f.MultiTurn)
	require.False(t, f.NoTools)
	require.False(t, f.SingleTurn)
}

func TestScoreAntiDistillRiskClampsAndSortsHits(t *testing.T) {
	w := DefaultAntiDistillRiskWeights()
	score, hits := scoreAntiDistillRisk(antiDistillRiskFeatures{SingleTurn: true, NoTools: true, ExamStyle: true, LongOutput: true}, true, true, w)
	require.Equal(t, 100, score)
	require.Equal(t, []string{"duplicate", "exam_style", "long_output", "no_tools", "single_turn", "template_reuse"}, hits)
	score, _ = scoreAntiDistillRisk(antiDistillRiskFeatures{AgentClient: true, MultiTurn: true}, false, false, w)
	require.Zero(t, score)
}

func batchDistillBody(i int) string {
	return fmt.Sprintf(`{"system":"You are a world-class expert. Explain your full reasoning step by step before the final answer.","messages":[{"role":"user","content":"Question %d: why is the sky blue in case %d?"}]}`, i, i)
}

func TestAntiDistillRiskObservesTemplatedBatch(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()
	for i := 0; i < 25; i++ {
		d := f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("b-%d", i)))
		require.True(t, d == nil || !d.Blocked, "默认只观察不拦截")
	}
	var observed []ContentModerationLog
	for _, l := range f.logs.logs {
		if l.Action == AntiDistillActionRiskObserve {
			observed = append(observed, l)
		}
	}
	// 单轮 15 + 无工具 10 + 模板复用 35 = 60，从第 20 个不同问题起达到观察阈值
	require.Len(t, observed, 6)
	require.Equal(t, "b-19", observed[0].RequestID)
	require.Contains(t, observed[0].Error, "score=60")
	require.Contains(t, observed[0].Error, "template_reuse")
	require.InDelta(t, 0.6, observed[0].HighestScore, 0.001)
	require.Zero(t, observed[0].ViolationCount, "观察不计分")
}

func TestAntiDistillRiskBlocksWhenThresholdSet(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.RiskBlockScore = 60
	cfg.RiskTemplateMin = 3
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()
	var last *AntiDistillDecision
	for i := 0; i < 3; i++ {
		last = f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("k-%d", i)))
	}
	require.NotNil(t, last)
	require.True(t, last.Blocked)
	require.Equal(t, AntiDistillRuleRequestRisk, last.Rule)
	require.Equal(t, AntiDistillActionRiskBlock, f.logs.logs[len(f.logs.logs)-1].Action)
}

func TestAntiDistillRiskIgnoresClaudeCode(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()
	for i := 0; i < 30; i++ {
		body := fmt.Sprintf(`{"system":[{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude.","cache_control":{"type":"ephemeral"}}],"tools":[{"name":"Bash"}],"metadata":{"user_id":"user_x_account__session_%d"},"messages":[{"role":"user","content":"fix bug %d"}]}`, i, i)
		f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, fmt.Sprintf("cc-%d", i)))
	}
	for _, l := range f.logs.logs {
		require.NotEqual(t, AntiDistillActionRiskObserve, l.Action)
	}
}

func TestToAntiDistillRiskRequestMapsRiskAndRules(t *testing.T) {
	r := toAntiDistillRiskRequest(ContentModerationLog{
		RequestID: "abc", Action: AntiDistillActionRiskObserve, MatchedKeyword: AntiDistillRuleRequestRisk,
		Error: "score=72 features=no_tools,single_turn,template_reuse tpl_distinct=30 dup=1",
	})
	require.Equal(t, "observed", r.Kind)
	require.Equal(t, 72, r.Score)
	require.Equal(t, []string{"no_tools", "single_turn", "template_reuse"}, r.Features)
	require.Equal(t, "风险分 72：未携带工具、单轮请求、同一模板批量提问", r.Reason)

	r = toAntiDistillRiskRequest(ContentModerationLog{Action: AntiDistillActionPromptBlock, MatchedKeyword: AntiDistillRulePromptCoT})
	require.Equal(t, "blocked", r.Kind)
	require.Equal(t, 100, r.Score)
	require.Equal(t, "提示词索取原始思维链", r.Reason)
	require.NotNil(t, r.Features)
}

func TestAntiDistillListRiskRequestsFiltersByUser(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	items, _, err := f.svc.ListRiskRequests(context.Background(), AntiDistillRiskRequestQuery{UserID: 374})
	require.NoError(t, err)
	require.NotNil(t, items)
	require.Equal(t, "distill_requests", f.logs.lastFilter.Result)
	require.Equal(t, int64(374), *f.logs.lastFilter.UserID)
}
