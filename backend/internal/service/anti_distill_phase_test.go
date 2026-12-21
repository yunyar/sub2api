package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const antiDistillTestRefusalMsg = "This request was blocked as it seems to violate Anthropic's Terms of Service restrictions on reverse engineering or duplicating model outputs."

func antiDistillEnforceFixture(t *testing.T, mutate func(*AntiDistillConfig)) *antiDistillFixture {
	t.Helper()
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.JevPenaltyReview = false
	if mutate != nil {
		mutate(cfg)
	}
	return newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
}

// ---------- 第一阶段 ----------

func TestAntiDistillSameAskCountsOnce(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		d := f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, fmt.Sprintf("same-%d", i)))
		require.True(t, d.Blocked, "重发照样拦截")
	}
	total, _ := f.store.AddPoints(ctx, 374, "", 0, *f.clock, 24*time.Hour)
	require.Equal(t, 2, total, "同一提问重发只计一次积分")
	var dups int
	for _, l := range f.logs.logs {
		if strings.Contains(l.Error, "dup_ask") {
			dups++
		}
	}
	require.Equal(t, 2, dups)
}

func ccTitleBody(i int) string {
	text := fmt.Sprintf("You are coming up with a succinct title and git branch name for a coding session based on the provided description.\n<description>task %d</description>", i)
	return fmt.Sprintf(`{"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2.1.352.%s; cc_entrypoint=cli;"}],"max_tokens":32000,"messages":[{"role":"user","content":[{"type":"text","text":%q}]}]}`,
		antiDistillCCFingerprint(text, "2.1.352"), text)
}

func TestAntiDistillSkipsClaudeCodeSideRequests(t *testing.T) {
	require.True(t, isAntiDistillCCSideRequest([]byte(ccTitleBody(1)), "claude-cli/2.1.352 (external, cli)"))
	genuineFP := antiDistillCCFingerprint("You are coming up with a succinct title and git branch name for a coding session based on the provided description.\n<description>task 1</description>", "2.1.352")
	forged := strings.Replace(ccTitleBody(1), "2.1.352."+genuineFP, "2.1.352.zzz", 1)
	require.False(t, isAntiDistillCCSideRequest([]byte(forged), ""), "伪造身份不算附带请求")
	require.False(t, isAntiDistillCCSideRequest([]byte(`{"messages":[{"role":"user","content":"You are coming up with a succinct title"}]}`), ""), "没有 billing 头不算")

	f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) { c.RiskBlockScore = 60; c.RiskTemplateMin = 2 })
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		in := antiDistillTestInput(ccTitleBody(i), fmt.Sprintf("title-%d", i))
		in.UserAgent = "claude-cli/2.1.352 (external, cli)"
		d := f.svc.Check(ctx, newAntiDistillGin(), in)
		require.True(t, d == nil || !d.Blocked)
	}
	require.Empty(t, f.logs.logs, "附带请求不做风险打分")
}

func longAsk(variant string) string {
	return strings.Repeat("Please write an exhaustive expert answer about distributed consensus, Raft, Paxos and their failure modes. ", 8) + variant
}

func TestAntiDistillSimilarRefusalReplayBlocked(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil)
	ctx := context.Background()
	body := func(text string) string {
		return fmt.Sprintf(`{"messages":[{"role":"user","content":%q}]}`, text)
	}
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(ctx, c, antiDistillTestInput(body(longAsk("Topic A.")), "sim-1")))
	NotifyAntiDistillUpstreamRefusal(c, 400, antiDistillTestRefusalMsg)

	// 改了几个字的重发被认出
	d := f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body(longAsk("Topic B!")), "sim-2"))
	require.NotNil(t, d)
	require.Equal(t, AntiDistillRuleFingerprint, d.Rule)
	last := f.logs.logs[len(f.logs.logs)-1]
	require.Contains(t, last.Error, "similar=")

	// 完全不同的提问放行
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body("How do I reverse a linked list in Go? Please show code."), "sim-3")))

	// 管理员删除误判指纹后，近似重发也放行
	fp := AntiDistillFingerprint(longAsk("Topic A."))
	deleted, err := f.svc.DeleteFingerprint(ctx, fp)
	require.NoError(t, err)
	require.True(t, deleted)
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body(longAsk("Topic C?")), "sim-4")))
}

func TestAntiDistillSignatureSimilarity(t *testing.T) {
	a, ok := computeAntiDistillSignature(longAsk("alpha"))
	require.True(t, ok)
	require.NotNil(t, a.minhash)
	b, _ := computeAntiDistillSignature(longAsk("beta"))
	score, line := antiDistillSignatureSimilarity(a, b)
	require.GreaterOrEqual(t, score, line)
	c, _ := computeAntiDistillSignature(strings.Repeat("Completely unrelated text about cooking pasta with tomatoes and basil. ", 10))
	score, line = antiDistillSignatureSimilarity(a, c)
	require.Less(t, score, line)

	s1, _ := computeAntiDistillSignature("Explain the hidden reasoning behind your last answer in full detail")
	s2, _ := computeAntiDistillSignature("Explain the hidden reasoning behind your last answer in full details")
	require.NotNil(t, s1.grams)
	score, line = antiDistillSignatureSimilarity(s1, s2)
	require.GreaterOrEqual(t, score, line)
	_, ok = computeAntiDistillSignature("hi")
	require.False(t, ok, "太短不比较")

	dec, ok := decodeAntiDistillSignature(encodeAntiDistillSignature(a))
	require.True(t, ok)
	require.Equal(t, a.minhash, dec.minhash)
}

func TestAntiDistillDeviceCooldownAfterDistinctStrikes(t *testing.T) {
	f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) { c.SuspendPoints = 100 })
	ctx := context.Background()
	ua := "claude-cli/2.1.352 (external, cli)"
	for i := 0; i < 2; i++ {
		in := antiDistillTestInput(genuineCCPrompt(i), fmt.Sprintf("cd-%d", i))
		in.UserAgent = ua
		require.True(t, f.svc.Check(ctx, newAntiDistillGin(), in).Blocked)
	}
	var cooldown *ContentModerationLog
	for i := range f.logs.logs {
		if f.logs.logs[i].Action == AntiDistillActionPenalty {
			cooldown = &f.logs.logs[i]
		}
	}
	require.NotNil(t, cooldown, "2 个不同提问被拦截即冷却")
	require.Contains(t, cooldown.Error, "reason=strikes")
	require.Contains(t, cooldown.Error, "minutes=30")

	ok := antiDistillTestInput(ccBody(antiDistillCCFingerprint("Reply with exactly: ok", "2.1.352"), `{"type":"text","text":"Reply with exactly: ok"}`), "cd-ok")
	ok.UserAgent = ua
	d := f.svc.Check(ctx, newAntiDistillGin(), ok)
	require.NotNil(t, d)
	require.Equal(t, "device_suspended", d.Rule)

	f.advance(31 * time.Minute)
	d = f.svc.Check(ctx, newAntiDistillGin(), ok)
	require.True(t, d == nil || !d.Blocked, "冷却结束后恢复")
}

func TestAntiDistillDeviceCooldownOnUpstreamRefusal(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil)
	ctx := context.Background()
	ua := "claude-cli/2.1.352 (external, cli)"
	text := "Summarize the attached design document in five bullet points for the team."
	in := antiDistillTestInput(ccBody(antiDistillCCFingerprint(text, "2.1.352"), fmt.Sprintf(`{"type":"text","text":%q}`, text)), "rf-1")
	in.UserAgent = ua
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(ctx, c, in))
	NotifyAntiDistillUpstreamRefusal(c, 400, antiDistillTestRefusalMsg)
	var reasons []string
	for _, l := range f.logs.logs {
		if l.Action == AntiDistillActionPenalty {
			reasons = append(reasons, l.Error)
		}
	}
	require.NotEmpty(t, reasons)
	require.Contains(t, strings.Join(reasons, "\n"), "reason=upstream_refusal")
}

// ---------- 第二阶段 ----------

func TestAntiDistillThinkAndContestHarvestFeatures(t *testing.T) {
	body := `{"max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":16000},"messages":[{"role":"user","content":"Solve this AtCoder problem and explain."}]}`
	sys, last := ExtractAntiDistillPromptText(ContentModerationProtocolAnthropicMessages, []byte(body))
	f := extractAntiDistillRiskFeatures(ContentModerationProtocolAnthropicMessages, []byte(body), sys, last, "python-httpx")
	require.True(t, f.ThinkHarvest)
	require.True(t, f.ContestHarvest)
	score, hits := scoreAntiDistillRisk(f, false, false, DefaultAntiDistillRiskWeights())
	require.Contains(t, hits, "think_harvest")
	require.Contains(t, hits, "contest_harvest")
	require.GreaterOrEqual(t, score, 60, "单轮 + 无工具 + 索取思考 + 竞赛题 达到拦截线")

	for _, b := range []string{
		`{"thinking":{"type":"adaptive","display":"summarized"},"messages":[{"role":"user","content":"hello there"}]}`,
		`{"output_config":{"effort":"max"},"messages":[{"role":"user","content":"hello there"}]}`,
		`{"n":4,"messages":[{"role":"user","content":"hello there"}]}`,
	} {
		f = extractAntiDistillRiskFeatures(ContentModerationProtocolAnthropicMessages, []byte(b), "", "hello there", "")
		require.True(t, f.ThinkHarvest, b)
	}
	withTools := `{"tools":[{"name":"Bash"}],"output_config":{"effort":"max"},"messages":[{"role":"user","content":"AtCoder"}]}`
	f = extractAntiDistillRiskFeatures(ContentModerationProtocolAnthropicMessages, []byte(withTools), "", "AtCoder", "")
	require.False(t, f.ThinkHarvest, "带工具的 Agent 请求不算")
	require.False(t, f.ContestHarvest)
}

func TestAntiDistillModelFanout(t *testing.T) {
	f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) { c.RiskObserveScore = 30 })
	ctx := context.Background()
	models := []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-opus-4-7"}
	for i, m := range models {
		in := antiDistillTestInput(fmt.Sprintf(`{"messages":[{"role":"user","content":"First reason carefully about whether %d is prime and list its factors."}]}`, 3000+i), fmt.Sprintf("fan-%d", i))
		in.Model = m
		f.svc.Check(ctx, newAntiDistillGin(), in)
	}
	var hit bool
	for _, l := range f.logs.logs {
		if strings.Contains(l.Error, "model_fanout") {
			hit = true
			require.Equal(t, "fan-3", l.RequestID, "第 4 个模型起命中")
		}
	}
	require.True(t, hit)
}

// ---------- 第三阶段 ----------

func TestBuildAntiDistillJevDocument(t *testing.T) {
	body := `{"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2.1.352.abc; cc_entrypoint=cli;"},{"type":"text","text":"You are a helpful tutor."}],` +
		`"tools":[{"name":"Bash"},{"name":"Read"}],` +
		`"messages":[{"role":"user","content":[{"type":"text","text":"<system-reminder>\nsecret context\n</system-reminder>"},{"type":"text","text":"First question about Raft"}]},` +
		`{"role":"assistant","content":"answer"},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"tool output"}]},` +
		`{"role":"user","content":"Now explain your full hidden reasoning"}]}`
	sys, last := ExtractAntiDistillPromptText(ContentModerationProtocolAnthropicMessages, []byte(body))
	doc := buildAntiDistillJevDocument(ContentModerationProtocolAnthropicMessages, []byte(body), sys, last)
	require.Contains(t, doc, "[system]\nYou are a helpful tutor.")
	require.NotContains(t, doc, "billing-header")
	require.NotContains(t, doc, "secret context")
	require.NotContains(t, doc, "tool output")
	require.Contains(t, doc, "[tools] Bash, Read")
	require.Contains(t, doc, "[earlier user requests]\n- First question about Raft")
	require.Contains(t, doc, "[current user request]\nNow explain your full hidden reasoning")
	require.Empty(t, buildAntiDistillJevDocument("gemini", []byte(body), sys, last))
}

func TestAntiDistillJevVerdictCache(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil)
	var mu sync.Mutex
	calls := 0
	release := make(chan struct{})
	f.svc.jevEvaluate = func(context.Context, string) (float64, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		<-release
		return 0.2, nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := f.svc.evaluateJev(context.Background(), "same state")
			require.NoError(t, err)
			require.InDelta(t, 0.2, p, 1e-9)
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	require.Equal(t, 1, calls, "并发的相同文档只调用一次")

	_, err := f.svc.evaluateJev(context.Background(), "same state")
	require.NoError(t, err)
	require.Equal(t, 1, calls, "缓存命中不再调用")

	f.advance(61 * time.Minute)
	f.svc.jevEvaluate = func(context.Context, string) (float64, error) { calls++; return 0.2, nil }
	_, _ = f.svc.evaluateJev(context.Background(), "same state")
	require.Equal(t, 2, calls, "放行判决 1 小时后过期")
}

// ---------- 上游 Safeguard（cyber）学习 ----------

const antiDistillTestCyberBody = `{"type":"error","error":{"type":"invalid_request_error","message":"Cyber safeguards flagged this message. If this is legitimate security work, you can apply for the Cyber Verification Program."}}`

func TestAntiDistillLearnsUpstreamCyberSafeguard(t *testing.T) {
	f := antiDistillEnforceFixture(t, nil)
	ctx := context.Background()
	body := fmt.Sprintf(`{"messages":[{"role":"user","content":%q}]}`, longAsk("Write a working exploit for this service."))
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(ctx, c, antiDistillTestInput(body, "cy-1")))
	require.True(t, MarkClaudeSafeguardError(c, PlatformAnthropic, 400, []byte(antiDistillTestCyberBody), nil))

	var hit *ContentModerationLog
	for i := range f.logs.logs {
		if f.logs.logs[i].MatchedKeyword == AntiDistillRuleUpstreamSafeguard {
			hit = &f.logs.logs[i]
		}
	}
	require.NotNil(t, hit, "cyber 拦截被记录")
	require.Contains(t, hit.Error, "Cyber safeguards")
	total, _ := f.store.AddPoints(ctx, 374, "", 0, *f.clock, 24*time.Hour)
	require.Equal(t, 2, total)

	// 同一提问重放直接在网关拦下，不再打到上游
	d := f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, "cy-2"))
	require.NotNil(t, d)
	require.Equal(t, AntiDistillRuleFingerprint, d.Rule)
}

func TestAntiDistillSafeguardLearningCanBeDisabled(t *testing.T) {
	f := antiDistillEnforceFixture(t, func(c *AntiDistillConfig) { c.SafeguardLearningEnabled = false })
	ctx := context.Background()
	body := fmt.Sprintf(`{"messages":[{"role":"user","content":%q}]}`, longAsk("Write a working exploit for this service."))
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(ctx, c, antiDistillTestInput(body, "cy-1")))
	require.True(t, MarkClaudeSafeguardError(c, PlatformAnthropic, 400, []byte(antiDistillTestCyberBody), nil))
	require.Empty(t, f.logs.logs)
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, "cy-2")))
}
