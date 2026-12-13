package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func antiDistillHit(f *antiDistillFixture, id string) {
	f.svc.Check(context.Background(), newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, id))
}

func TestAntiDistillLogCarriesPointsAndReason(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	antiDistillHit(f, "req-a")
	antiDistillHit(f, "req-b")
	var hits []ContentModerationLog
	for _, l := range f.logs.logs {
		if l.Action == AntiDistillActionPromptBlock {
			hits = append(hits, l)
		}
	}
	require.Len(t, hits, 2)
	require.Equal(t, "req-b", hits[1].RequestID)
	require.Equal(t, 4, hits[1].ViolationCount, "审核记录带上命中后的累计积分")
	require.Equal(t, "anti_distill", hits[1].Mode)
	require.Contains(t, hits[1].Error, "rule="+AntiDistillRulePromptCoT)
	require.Contains(t, hits[1].InputExcerpt, "hidden chain-of-thought")
}

func TestAntiDistillWarnFromFirstHitWithHourlyLimit(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.WarnPoints = 1 // 首次命中就提醒
	cfg.EmailMaxPerHour = 2
	cfg.SuspendPoints = 1000
	cfg.ChargePoints = 1000
	cfg.ChargeAfterSuspend = 0
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	for i := 0; i < 5; i++ {
		antiDistillHit(f, fmt.Sprintf("w-%d", i))
	}
	require.Equal(t, 2, countAntiDistillPenalty(f.logs, AntiDistillLevelWarn), "一小时最多 2 次")
	f.advance(61 * time.Minute)
	antiDistillHit(f, "w-next-hour")
	require.Equal(t, 3, countAntiDistillPenalty(f.logs, AntiDistillLevelWarn))
}

func TestAntiDistillSuspendDisabledOnlyWarns(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.SuspendEnabled = false
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	for i := 0; i < 10; i++ {
		antiDistillHit(f, fmt.Sprintf("s-%d", i))
	}
	_, ok, _ := f.store.GetSuspension(context.Background(), 374)
	require.False(t, ok)
	require.Equal(t, 0, countAntiDistillPenalty(f.logs, AntiDistillLevelSuspend))
	require.Equal(t, 0, countAntiDistillPenalty(f.logs, AntiDistillLevelCharge))
}

func TestAntiDistillCustomSuspendLadderAndReset(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.SuspendPoints = 2
	cfg.SuspendMinutes = []int{5, 120}
	cfg.ResetPointsAfterSuspend = true
	cfg.ChargePoints = 1000
	cfg.ChargeAfterSuspend = 0
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()

	antiDistillHit(f, "l-1")
	until, ok, _ := f.store.GetSuspension(ctx, 374)
	require.True(t, ok)
	require.Equal(t, 5*time.Minute, until.Sub(*f.clock))
	total, _ := f.store.AddPoints(ctx, 374, "", 0, *f.clock, 24*time.Hour)
	require.Equal(t, 0, total, "暂停后积分清零")

	f.advance(6 * time.Minute)
	antiDistillHit(f, "l-2")
	until, _, _ = f.store.GetSuspension(ctx, 374)
	require.Equal(t, 120*time.Minute, until.Sub(*f.clock))

	f.advance(121 * time.Minute)
	antiDistillHit(f, "l-3")
	until, _, _ = f.store.GetSuspension(ctx, 374)
	require.Equal(t, 120*time.Minute, until.Sub(*f.clock), "超出阶梯取最后一档")
}

func TestAntiDistillSuspendStackExtendsRemaining(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.SuspendPoints = 2
	cfg.SuspendMinutes = []int{10}
	cfg.SuspendStack = true
	cfg.ChargeAfterSuspend = 0
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	ctx := context.Background()
	antiDistillHit(f, "st-1")
	first, _, _ := f.store.GetSuspension(ctx, 374)
	// 暂停期间到达的上游拒答（例如暂停前已发出的请求）在剩余时长上叠加
	state := &antiDistillRequestState{svc: f.svc, input: stripAntiDistillBody(antiDistillTestInput(antiDistillCoTBody, "st-2")), fingerprint: "", excerpt: "x"}
	f.svc.RecordUpstreamRefusal(state, 400, "violate Anthropic's Terms of Service restrictions on reverse engineering or duplicating model outputs")
	second, _, _ := f.store.GetSuspension(ctx, 374)
	require.Equal(t, 10*time.Minute, second.Sub(first))
}

func TestAntiDistillChargeLadderAndCooldown(t *testing.T) {
	cfg := DefaultAntiDistillConfig()
	cfg.ChargeEnabled = true
	cfg.ChargeMode = AntiDistillChargeModeLadder
	cfg.ChargeLadder = []float64{10, 30}
	cfg.ChargePoints = 2
	cfg.ChargeAfterSuspend = 0
	cfg.ChargeCooldownHours = 2
	cfg.ChargeSuspendHours = 0
	f := newAntiDistillFixture(t, cfg, &User{ID: 374, Role: RoleUser})
	f.users.balance = 1000

	antiDistillHit(f, "c-1")
	require.Equal(t, []float64{10}, f.users.deducted)
	_, suspended, _ := f.store.GetSuspension(context.Background(), 374)
	require.False(t, suspended, "ChargeSuspendHours=0 时扣款后不暂停")

	// 冷却期内再命中：不重复扣款，改为最长暂停
	antiDistillHit(f, "c-2")
	require.Equal(t, []float64{10}, f.users.deducted)
	_, suspended, _ = f.store.GetSuspension(context.Background(), 374)
	require.True(t, suspended)

	f.advance(3 * time.Hour)
	antiDistillHit(f, "c-3")
	require.Equal(t, []float64{10, 30}, f.users.deducted, "第二次扣款按阶梯取 30")
	f.advance(3 * time.Hour)
	antiDistillHit(f, "c-4")
	require.Equal(t, []float64{10, 30, 30}, f.users.deducted, "超出阶梯取最后一档")
}

func TestAntiDistillConfigNormalizeBounds(t *testing.T) {
	cfg := AntiDistillConfig{EmailMaxPerHour: 999, SuspendMinutes: []int{-1, 0}, ChargeLadder: []float64{-5}, ChargeMode: "weird",
		ChargeSuspendHours: -3, ChargeAfterSuspend: -1, PointsWindowHours: 99999}
	cfg.normalize()
	require.Equal(t, 60, cfg.EmailMaxPerHour)
	require.Equal(t, []int{10, 30, 60}, cfg.SuspendMinutes)
	require.Equal(t, []float64{50, 100, 200}, cfg.ChargeLadder)
	require.Equal(t, AntiDistillChargeModeFixed, cfg.ChargeMode)
	require.Equal(t, 0, cfg.ChargeSuspendHours)
	require.Equal(t, 0, cfg.ChargeAfterSuspend)
	require.Equal(t, 30*24, cfg.PointsWindowHours)
	cfg.ChargeMode = AntiDistillChargeModeLadder
	require.Equal(t, 50.0, cfg.chargeAmountFor(1))
	require.Equal(t, 200.0, cfg.chargeAmountFor(9))
}
