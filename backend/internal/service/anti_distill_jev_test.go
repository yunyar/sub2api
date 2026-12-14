package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// 单轮 15 + 无工具 10 = 25；模板复用再 +35 = 60
func jevTestFixture(t *testing.T, prob float64, err error) (*antiDistillFixture, *int) {
	t.Helper()
	cfg := DefaultAntiDistillConfig()
	cfg.JevEnabled = true
	cfg.JevMinScore = 20
	cfg.JevMaxScore = 85
	cfg.JevAdjust = 20
	cfg.JevPerTemplateLimit = 1000
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	calls := 0
	f.svc.jevEvaluate = func(_ context.Context, state string) (float64, error) {
		calls++
		require.Contains(t, state, "[user]")
		return prob, err
	}
	return f, &calls
}

func riskLogs(f *antiDistillFixture) []ContentModerationLog {
	var out []ContentModerationLog
	for _, l := range f.logs.logs {
		if l.Action == AntiDistillActionRiskObserve {
			out = append(out, l)
		}
	}
	return out
}

func TestAntiDistillJevRaisesGrayZoneScore(t *testing.T) {
	f, calls := jevTestFixture(t, 1.0, nil)
	// 单条 25 分（低于观察阈值 60），Jev 判定为 1.0 → +20 = 45，仍低于 60 不记录
	f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(1), "j-1"))
	require.Equal(t, 1, *calls)
	require.Empty(t, riskLogs(f))

	// 模板复用后 60 分 + Jev 20 = 80，记录带 jev 说明
	for i := 2; i <= 21; i++ {
		f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("j-%d", i)))
	}
	logs := riskLogs(f)
	require.NotEmpty(t, logs)
	require.Contains(t, logs[0].Error, "score=80")
	require.Contains(t, logs[0].Error, "jev=1.00 jev_adj=+20")
}

func TestAntiDistillJevLowersScoreBelowThreshold(t *testing.T) {
	f, _ := jevTestFixture(t, 0.0, nil)
	for i := 0; i < 25; i++ {
		f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("l-%d", i)))
	}
	require.Empty(t, riskLogs(f), "Jev 判定正常时 60-20=40，不记录")
}

func TestAntiDistillJevFailureKeepsLocalScore(t *testing.T) {
	f, _ := jevTestFixture(t, 0, errors.New("boom"))
	for i := 0; i < 21; i++ {
		f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("e-%d", i)))
	}
	logs := riskLogs(f)
	require.NotEmpty(t, logs)
	require.Contains(t, logs[0].Error, "score=60")
	require.NotContains(t, logs[0].Error, "jev=")
}

func TestAntiDistillJevRespectsLimitsAndDisabled(t *testing.T) {
	f, calls := jevTestFixture(t, 0.5, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.JevEnabled = true
	cfg.JevMinScore = 20
	cfg.JevPerTemplateLimit = 2
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	for i := 0; i < 10; i++ {
		f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("q-%d", i)))
	}
	require.Equal(t, 2, *calls, "同一模板每天只抽查 2 条")

	cfg.JevEnabled = false
	_, err = f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(`{"messages":[{"role":"user","content":"other"}]}`, "off"))
	require.Equal(t, 2, *calls)
}

func TestAntiDistillJevNotCalledWhenBlockingSync(t *testing.T) {
	f, calls := jevTestFixture(t, 1.0, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.JevEnabled = true
	cfg.JevMinScore = 0
	cfg.RiskBlockScore = 90
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(1), "s-1"))
	require.Zero(t, *calls, "同步拦截路径不调用 Jev，避免增加延迟")
}

func TestBuildAntiDistillJevStateTruncates(t *testing.T) {
	state := buildAntiDistillJevState(strings.Repeat("s", 5000), strings.Repeat("u", 9000))
	require.Contains(t, state, "[system]")
	require.Less(t, len([]rune(state)), antiDistillJevSystemRunes+antiDistillJevUserRunes+50)
}
