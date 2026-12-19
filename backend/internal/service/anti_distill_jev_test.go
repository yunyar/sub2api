package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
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

func TestAntiDistillJevCannotLowerTemplateBatch(t *testing.T) {
	f, _ := jevTestFixture(t, 0.0, nil)
	for i := 0; i < 25; i++ {
		f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("l-%d", i)))
	}
	// 命中模板复用属于批量特征，Jev 只看单条无法判断批量，只能加分不能减分：仍按 60 分记观察。
	logs := riskLogs(f)
	require.Len(t, logs, 6)
	require.Contains(t, logs[0].Error, "score=60")
	require.Contains(t, logs[0].Error, "jev_batch_floor")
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

func jevActionLogs(f *antiDistillFixture, action string) []ContentModerationLog {
	var out []ContentModerationLog
	for _, l := range f.logs.logs {
		if l.Action == action {
			out = append(out, l)
		}
	}
	return out
}

// 拦截模式：灰区请求先按本地分放行，后台 Jev 复核；调整后达到拦截线只记录并计分，不追溯拦截。
func TestAntiDistillJevFollowUpInEnforceMode(t *testing.T) {
	f, calls := jevTestFixture(t, 1.0, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.RiskObserveScore = 40
	cfg.RiskBlockScore = 70
	cfg.JevEnabled = true
	cfg.JevMinScore = 20
	cfg.JevMaxScore = 85
	cfg.JevAdjust = 20
	cfg.JevPerTemplateLimit = 1000
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)

	// 单条 25 分 → Jev +20 = 45：达到观察线，留观察记录，请求放行
	d := f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(1), "e-1"))
	require.Nil(t, d)
	require.Equal(t, 1, *calls)
	obs := jevActionLogs(f, AntiDistillActionRiskObserve)
	require.Len(t, obs, 1)
	require.Contains(t, obs[0].Error, "score=45")
	require.Contains(t, obs[0].Error, "jev=1.00 jev_adj=+20")

	// 模板复用后本地 60 分（未到拦截线 70）放行；Jev +20 = 80 达到拦截线 → 记为 Jev 判定并计分
	for i := 2; i <= 21; i++ {
		d = f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("e-%d", i)))
		require.Nil(t, d, "已放行的请求不追溯拦截")
	}
	flags := jevActionLogs(f, AntiDistillActionRiskJevFlag)
	require.NotEmpty(t, flags)
	require.Contains(t, flags[0].Error, "score=80")
	require.True(t, flags[0].Flagged)
	require.Positive(t, flags[0].ViolationCount)
	require.Empty(t, jevActionLogs(f, AntiDistillActionRiskBlock))
}

// 拦截模式下 Jev 不可用时按本地分处理：不计分，只按观察线留记录。
func TestAntiDistillJevFollowUpUnavailableKeepsLocalScore(t *testing.T) {
	f, calls := jevTestFixture(t, 0, errors.New("boom"))
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.RiskObserveScore = 40
	cfg.RiskBlockScore = 70
	cfg.JevEnabled = true
	cfg.JevMinScore = 20
	cfg.JevPerTemplateLimit = 1000
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	for i := 1; i <= 21; i++ {
		require.Nil(t, f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("u-%d", i))))
	}
	require.Positive(t, *calls)
	obs := jevActionLogs(f, AntiDistillActionRiskObserve)
	require.NotEmpty(t, obs)
	require.Contains(t, obs[len(obs)-1].Error, "score=60")
	require.NotContains(t, obs[len(obs)-1].Error, "jev=")
	require.Empty(t, jevActionLogs(f, AntiDistillActionRiskJevFlag))
}

// 风险分达到拦截线的请求同步拦截，不走灰区复核；扣分前 Jev 复核（100%，不受限额）。
func TestAntiDistillJevPenaltyReviewOnRiskBlock(t *testing.T) {
	f, calls := jevTestFixture(t, 1.0, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.RiskObserveScore = 20
	cfg.RiskBlockScore = 20
	cfg.JevEnabled = true
	cfg.JevMinScore = 0
	cfg.JevDailyLimit = 1
	cfg.JevPerTemplateLimit = 1
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	for i := 1; i <= 3; i++ {
		d := f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(i), fmt.Sprintf("b-%d", i)))
		require.NotNil(t, d)
		require.True(t, d.Blocked)
	}
	require.Equal(t, 3, *calls, "规则命中的请求全部复核，不受日限额与模板抽查限制")
	blocks := jevActionLogs(f, AntiDistillActionRiskBlock)
	require.Len(t, blocks, 3)
	require.True(t, strings.HasPrefix(blocks[0].Error, "jev=1.00 jev_penalty=apply "))
	require.True(t, blocks[0].Flagged)
	require.Positive(t, blocks[2].ViolationCount)
}

// 提示词规则命中：照常拦截，但 Jev 判定不像蒸馏时不计违规积分。
func TestAntiDistillJevPenaltyReviewSkipsPoints(t *testing.T) {
	f, calls := jevTestFixture(t, 0.1, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.JevEnabled = true
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	d := f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, "p-1"))
	require.NotNil(t, d)
	require.True(t, d.Blocked, "拦截不受复核影响")
	require.Equal(t, 1, *calls)
	logs := jevActionLogs(f, AntiDistillActionPromptBlock)
	require.Len(t, logs, 1)
	require.True(t, strings.HasPrefix(logs[0].Error, "jev=0.10 jev_penalty=skip rule="), logs[0].Error)
	require.False(t, logs[0].Flagged)
	require.Zero(t, logs[0].ViolationCount)
	pts, err := f.store.AddPoints(context.Background(), 374, "", 0, f.svc.now(), cfg.pointsWindow())
	require.NoError(t, err)
	require.Zero(t, pts)
}

// 关闭扣分复核、Jev 不可用或出错时按原规则计分。
func TestAntiDistillJevPenaltyReviewFallbacks(t *testing.T) {
	cases := []struct {
		name    string
		review  bool
		err     error
		calls   int
		prefix  string
		flagged bool
	}{
		{name: "disabled", review: false, calls: 0, prefix: "rule=", flagged: true},
		{name: "unavailable", review: true, err: errAntiDistillJevUnavailable, calls: 1, prefix: "rule=", flagged: true},
		{name: "error", review: true, err: errors.New("boom"), calls: 1, prefix: "jev_penalty=error rule=", flagged: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, calls := jevTestFixture(t, 0.1, tc.err)
			cfg := DefaultAntiDistillConfig()
			cfg.Mode = AntiDistillModeEnforce
			cfg.JevEnabled = true
			cfg.JevPenaltyReview = tc.review
			_, err := f.svc.UpdateConfig(context.Background(), *cfg)
			require.NoError(t, err)
			require.NotNil(t, f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, "f-1")))
			require.Equal(t, tc.calls, *calls)
			logs := jevActionLogs(f, AntiDistillActionPromptBlock)
			require.Len(t, logs, 1)
			require.True(t, strings.HasPrefix(logs[0].Error, tc.prefix), logs[0].Error)
			require.Equal(t, tc.flagged, logs[0].Flagged)
		})
	}
}

// 灰区复核后未达观察线的请求也留一条复核记录（不计分），便于在“复核”筛选里倒查。
func TestAntiDistillJevReviewRecordedBelowObserve(t *testing.T) {
	f, calls := jevTestFixture(t, 0.0, nil)
	f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(1), "r-1"))
	require.Equal(t, 1, *calls)
	logs := jevActionLogs(f, AntiDistillActionJevReview)
	require.Len(t, logs, 1)
	require.Contains(t, logs[0].Error, "jev=0.00 jev_adj=-20")
	require.False(t, logs[0].Flagged)
	require.Equal(t, int64(1), f.svc.jevReviewed.Load())
}

// 密钥取自内容审计里的 TypeSafe 配置，不需要在账号管理里另建 TypeSafe 账号。
func TestAntiDistillJevUsesContentModerationTypeSafeKey(t *testing.T) {
	var gotAuth atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		require.Equal(t, typesafe.SystemOnePath, r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "jev-latest", body["model"])
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"jev-latest","answers":{"distill":{"type":"noul","noul":0.9}}}`))
	}))
	defer server.Close()

	settings := &contentModerationTestSettingRepo{values: map[string]string{
		SettingKeyContentModerationConfig: `{"engine":"openai","api_keys":["openai-key"],"typesafe":{"base_url":"` + server.URL + `","model":"jev-latest","api_keys":["ts-key"]}}`,
	}}
	cms := &ContentModerationService{settingRepo: settings, httpClient: server.Client()}
	svc := NewAntiDistillService(settings, nil, nil, nil, nil, nil, nil, nil, nil, cms)
	p, err := svc.defaultJevEvaluate(context.Background(), "[user]\nhello")
	require.NoError(t, err)
	require.InDelta(t, 0.9, p, 1e-9)
	require.Equal(t, "Bearer ts-key", gotAuth.Load())
	require.Equal(t, 1, cms.TypeSafeJevKeyCount(context.Background()))

	settings.values[SettingKeyContentModerationConfig] = `{"engine":"openai","api_keys":["openai-key"]}`
	require.Zero(t, cms.TypeSafeJevKeyCount(context.Background()))
	_, err = svc.defaultJevEvaluate(context.Background(), "[user]\nhello")
	require.ErrorIs(t, err, errAntiDistillJevUnavailable)
}

func TestBuildAntiDistillJevStateTruncates(t *testing.T) {
	state := buildAntiDistillJevState(strings.Repeat("s", 5000), strings.Repeat("u", 9000))
	require.Contains(t, state, "[system]")
	require.Less(t, len([]rune(state)), antiDistillJevSystemRunes+antiDistillJevUserRunes+50)
}

// 管理员设置的抽查比例只影响灰区复核：按比例抽取，不抽中的请求不调用 Jev、不占限额。
func TestAntiDistillJevSamplePercent(t *testing.T) {
	cases := []struct {
		name    string
		percent int
		rolls   []float64
		calls   int
	}{
		{name: "100% reviews all", percent: 100, rolls: []float64{0.99, 0.99, 0.99, 0.99}, calls: 4},
		{name: "0% reviews none", percent: 0, rolls: []float64{0, 0, 0, 0}, calls: 0},
		{name: "25% samples by roll", percent: 25, rolls: []float64{0.10, 0.30, 0.24, 0.90}, calls: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, calls := jevTestFixture(t, 1.0, nil)
			cfg, err := f.svc.GetConfig(context.Background())
			require.NoError(t, err)
			cfg.JevSamplePercent = tc.percent
			_, err = f.svc.UpdateConfig(context.Background(), *cfg)
			require.NoError(t, err)
			i := 0
			f.svc.randFloat = func() float64 {
				v := tc.rolls[i%len(tc.rolls)]
				i++
				return v
			}
			for n := range tc.rolls {
				f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(batchDistillBody(n), fmt.Sprintf("s-%d", n)))
			}
			require.Equal(t, tc.calls, *calls)
			used, err := f.store.HistoryCount(context.Background(), antiDistillHistoryJev, 0, f.svc.now(), 24*time.Hour)
			require.NoError(t, err)
			require.Equal(t, tc.calls, used, "未抽中的请求不占日限额")
		})
	}
}

// 抽查比例不影响扣分前复核：命中规则准备计分的请求仍然 100% 复核。
func TestAntiDistillJevSamplePercentDoesNotAffectPenaltyReview(t *testing.T) {
	f, calls := jevTestFixture(t, 0.9, nil)
	cfg := DefaultAntiDistillConfig()
	cfg.Mode = AntiDistillModeEnforce
	cfg.JevEnabled = true
	cfg.JevSamplePercent = 0
	_, err := f.svc.UpdateConfig(context.Background(), *cfg)
	require.NoError(t, err)
	require.NotNil(t, f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, "ps-1")))
	require.Equal(t, 1, *calls)
}

func TestAntiDistillJevSamplePercentDefaultsTo100ForOldConfig(t *testing.T) {
	cfg, err := parseAntiDistillConfig(`{"enabled":true,"jev_enabled":true}`)
	require.NoError(t, err)
	require.Equal(t, 100, cfg.JevSamplePercent)
	cfg, err = parseAntiDistillConfig(`{"jev_sample_percent":150}`)
	require.NoError(t, err)
	require.Equal(t, 100, cfg.JevSamplePercent)
}
