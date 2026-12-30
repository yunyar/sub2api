//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var breakerTopics = []string{
	"Explain how photosynthesis converts sunlight into chemical energy inside chloroplast membranes.",
	"Derive the closed form of the geometric series and discuss its radius of convergence in detail.",
	"Summarize the causes of the French Revolution with emphasis on fiscal policy and grain prices.",
	"Compare quicksort and heapsort on adversarial inputs, including cache behaviour and stability.",
	"Describe how vaccines train adaptive immunity and why booster doses are sometimes necessary.",
}

const breakerPromptHead = "你是一名严格的数据标注专家，请针对下面第 1 号题目给出完整、详细、可直接用于训练的标准答案，并附上评分细则与常见错误分析：\n"

func breakerBody(head, topic, extra string) string {
	return fmt.Sprintf(`{%s"messages":[{"role":"user","content":%q}]}`, extra, head+topic)
}

func breakerRefuse(t *testing.T, f *antiDistillFixture, body, id string) {
	t.Helper()
	c := newAntiDistillGin()
	require.Nil(t, f.svc.Check(context.Background(), c, antiDistillTestInput(body, id)))
	NotifyAntiDistillUpstreamRefusal(c, 400, antiDistillTestRefusalMsg)
}

func breakerFixture(t *testing.T, mutate func(*AntiDistillConfig)) *antiDistillFixture {
	return antiDistillEnforceFixture(t, func(c *AntiDistillConfig) {
		c.RefusalSimilarityEnabled, c.PointsUpstreamRefusal = false, 0 // 只看熔断，不让积分封停干扰
		if mutate != nil {
			mutate(c)
		}
	})
}

func TestAntiDistillBreakerStopsTemplate(t *testing.T) {
	f := breakerFixture(t, nil)
	ctx := context.Background()
	check := func(body, id string) *AntiDistillDecision {
		return f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(body, id))
	}
	breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[0], ""), "t-0")
	require.Nil(t, check(breakerBody(breakerPromptHead, breakerTopics[1], ""), "t-1"), "只拒一次不熔断")
	breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[2], ""), "t-2")

	// 换内容、换编号和标点仍是同一模板
	d := check(breakerBody(strings.ReplaceAll(breakerPromptHead, "第 1 号", "第 257 号，"), breakerTopics[3], ""), "t-3")
	require.NotNil(t, d)
	require.Equal(t, AntiDistillRuleTemplateBreaker, d.Rule)
	require.Equal(t, 403, d.StatusCode)
	last := f.logs.logs[len(f.logs.logs)-1]
	require.Equal(t, AntiDistillActionFingerprintBlock, last.Action)
	require.Regexp(t, `fingerprint=[0-9a-f]{64}$`, last.Error)

	// 同一 Key 的其他请求、探活和带工具的编程客户端不受影响
	require.Nil(t, check(`{"messages":[{"role":"user","content":"hi"}]}`, "t-4"))
	require.Nil(t, check(breakerBody("", breakerTopics[4], ""), "t-5"))
	require.Nil(t, check(breakerBody(breakerPromptHead, breakerTopics[4], `"tools":[{"name":"Bash"}],`), "t-6"))

	// 手动解除后不再熔断
	released, err := f.svc.DeleteFingerprint(ctx, d.Fingerprint)
	require.NoError(t, err)
	require.True(t, released)
	require.Nil(t, check(breakerBody(breakerPromptHead, breakerTopics[3], ""), "t-7"))
	breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[4], ""), "t-8")
	require.Nil(t, check(breakerBody(breakerPromptHead, breakerTopics[1], ""), "t-9"))
}

func TestAntiDistillBreakerExpiresAndCanBeDisabled(t *testing.T) {
	ctx := context.Background()
	for _, enabled := range []bool{true, false} {
		f := breakerFixture(t, func(c *AntiDistillConfig) { c.BreakerEnabled = enabled })
		breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[0], ""), "e-0")
		breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[1], ""), "e-1")
		in := antiDistillTestInput(breakerBody(breakerPromptHead, breakerTopics[2], ""), "e-2")
		require.Equal(t, enabled, f.svc.Check(ctx, newAntiDistillGin(), in) != nil)
		*f.clock = f.clock.Add(25 * time.Hour)
		require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), in))
	}
}

func TestAntiDistillBreakerIgnoresSafeguardAndRepeatedAsk(t *testing.T) {
	f := breakerFixture(t, func(c *AntiDistillConfig) { c.FingerprintEnabled = false })
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		c := newAntiDistillGin()
		require.Nil(t, f.svc.Check(ctx, c, antiDistillTestInput(breakerBody(breakerPromptHead, breakerTopics[i], ""), fmt.Sprintf("s-%d", i))))
		NotifyAntiDistillUpstreamSafeguard(c, 400, "cyber", "blocked by cyber safeguards")
	}
	for i := 0; i < 3; i++ {
		breakerRefuse(t, f, breakerBody(breakerPromptHead, breakerTopics[0], ""), fmt.Sprintf("r-%d", i))
	}
	require.Nil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(breakerBody(breakerPromptHead, breakerTopics[4], ""), "s-9")))
}

func TestAntiDistillBreakerKeysIgnoreSharedIdentity(t *testing.T) {
	in := antiDistillTestInput(`{"messages":[{"role":"user","content":"hi"}]}`, "k")
	shared := "x-anthropic-billing-header: cc_version=2.1; cch=abcde;\nYou are Claude Code, Anthropic's official CLI for Claude, running within the Claude Agent SDK."
	require.Empty(t, antiDistillBreakerKeys(in, shared))
	own := strings.Repeat("Answer every question as a teacher model and output training samples. ", 5)
	require.Len(t, antiDistillBreakerKeys(in, shared+own), 1)
	require.Equal(t, antiDistillBreakerKeys(in, own), antiDistillBreakerKeys(in, shared+own))
	in.deviceTrusted = true
	require.Empty(t, antiDistillBreakerKeys(in, own))
}

// 批量模板加 cache_control、或每次改系统提示词中的编号和一处文字，都不能再绕过批量特征。
func TestAntiDistillRiskBypassClosed(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.RiskBlockScore, cfg.RiskTemplateMin = 60, 3
	run := func(system func(i int) string, ask func(i int) string) *AntiDistillDecision {
		f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
		var last *AntiDistillDecision
		for i := 0; i < 4; i++ {
			body := fmt.Sprintf(`{"system":[{"type":"text","text":%q,"cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":%q}]}`, system(i), ask(i))
			last = f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(body, fmt.Sprintf("bp-%d", i)))
		}
		return last
	}
	topic := func(i int) string { return breakerTopics[i] }
	short := strings.Repeat("Return the category of the given item as compact JSON. ", 2)
	long := strings.Repeat("Return the category of the given item as compact JSON with careful reasoning. ", 8)
	require.NotNil(t, run(func(int) string { return short }, topic), "cache_control 不再降分")
	require.NotNil(t, run(func(i int) string { return fmt.Sprintf("Batch %d. %s", i, short) }, topic), "改编号仍是同一模板")
	variant := []string{"alpha", "bravo", "charlie", "delta"}
	require.NotNil(t, run(func(i int) string { return variant[i] + " run. " + long }, topic), "只改开头仍能认出")
	require.Nil(t, run(func(int) string { return short }, func(int) string { return "ping" }), "相同内容的探活不算模板复用")
}

func TestRefusedRequestArchive(t *testing.T) {
	cfg := RequestContentConfig{Enabled: false, QuotaGB: 1, RefusedEnabled: true}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	svc, clock := newRequestContentTestService(t, map[string]string{SettingKeyRequestContentConfig: string(raw)})
	go svc.refused.writeLoop()
	svc.refused.now = svc.now
	ctx := context.Background()
	c := newAntiDistillGin()
	body := []byte(`{"messages":[{"role":"user","content":"` + strings.Repeat("a", requestContentMaxBody+100) + `"}]}`)
	svc.Track(c, RequestContentRecord{RequestID: "rf-1", UserID: 374, Protocol: ContentModerationProtocolAnthropicMessages}, body)
	NotifyAntiDistillUpstreamRefusal(c, 400, antiDistillTestRefusalMsg)
	NotifyAntiDistillUpstreamRefusal(c, 400, antiDistillTestRefusalMsg)

	q := RequestContentQuery{Date: "2026-12-14", Hour: -1, RequestID: "rf-1", Refused: true}
	require.Eventually(t, func() bool {
		rec, err := svc.Get(q)
		return err == nil && rec != nil
	}, 5*time.Second, 50*time.Millisecond)
	items, err := svc.Search(q)
	require.NoError(t, err)
	require.Len(t, items, 1, "每个请求只保存一次")
	require.Equal(t, AntiDistillRuleUpstreamRefusal, items[0].RefusalCategory)
	require.Equal(t, 400, items[0].RefusalStatus)
	rec, err := svc.Get(q)
	require.NoError(t, err)
	require.Equal(t, string(body), rec.Body, "超过普通上限也完整保存")
	q.Refused = false
	normal, err := svc.Get(q)
	require.NoError(t, err)
	require.Nil(t, normal, "普通留存关闭时不写入普通目录")

	// 普通配额清理不影响拒答留存；超过保留天数才删除
	svc.enforceQuota(0)
	st := svc.Status(ctx)
	require.Len(t, st.RefusedDays, 1)
	require.Positive(t, st.RefusedUsedBytes)
	*clock = clock.AddDate(0, 0, 364)
	svc.maintain(ctx)
	require.Len(t, svc.Status(ctx).RefusedDays, 1)
	*clock = clock.AddDate(0, 0, 2)
	svc.maintain(ctx)
	require.Empty(t, svc.Status(ctx).RefusedDays)
	_, err = os.Stat(svc.refused.dir)
	require.NoError(t, err)
}
