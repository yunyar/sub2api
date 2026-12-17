package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// antiDistillStatsMemStore 在内存 store 基础上实现按日累计。
type antiDistillStatsMemStore struct {
	*antiDistillMemStore
	mu    sync.Mutex
	daily map[string]map[string]int64
	fail  bool
}

func (m *antiDistillStatsMemStore) AddDailyStats(_ context.Context, day string, deltas map[string]int64, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return context.DeadlineExceeded
	}
	if m.daily[day] == nil {
		m.daily[day] = map[string]int64{}
	}
	for k, v := range deltas {
		m.daily[day][k] += v
	}
	return nil
}

func (m *antiDistillStatsMemStore) GetDailyStats(_ context.Context, days []string) (map[string]map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]map[string]int64{}
	for _, d := range days {
		row := map[string]int64{}
		for k, v := range m.daily[d] {
			row[k] = v
		}
		out[d] = row
	}
	return out, nil
}

func TestAntiDistillDailyStatsPersistAcrossRestartAndDays(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	stats := &antiDistillStatsMemStore{antiDistillMemStore: f.store, daily: map[string]map[string]int64{}}
	f.svc.store = stats
	ctx := context.Background()

	// 昨天：2 次检查、1 次拦截
	*f.clock = f.clock.AddDate(0, 0, -1)
	f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(`{"messages":[{"role":"user","content":"hello"}]}`, "y-1"))
	require.NotNil(t, f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(antiDistillCoTBody, "y-2")))
	f.svc.flushStats(ctx)

	// 今天：重启（新服务实例，进程内计数清零）后再检查 1 次
	*f.clock = f.clock.AddDate(0, 0, 1)
	restarted := NewAntiDistillService(f.svc.settingRepo, stats, f.logs, f.users, f.redeem, f.auth, nil, nil, nil, nil)
	restarted.now = f.svc.now
	restarted.goAsync = f.svc.goAsync
	restarted.Check(ctx, newAntiDistillGin(), antiDistillTestInput(`{"messages":[{"role":"user","content":"hi"}]}`, "t-1"))

	st, err := restarted.Status(ctx)
	require.NoError(t, err)
	require.Len(t, st.Daily, 7)
	require.Equal(t, "2026-12-13", st.Daily[0].Date)
	require.Equal(t, int64(1), st.Daily[0].Checked)
	require.Equal(t, "2026-12-12", st.Daily[1].Date)
	require.Equal(t, int64(2), st.Daily[1].Checked)
	require.Equal(t, int64(1), st.Daily[1].Blocked)
	require.Equal(t, "2026-12-07", st.Daily[6].Date)
}

func TestAntiDistillDailyStatsRetryAfterFlushFailure(t *testing.T) {
	f := newAntiDistillFixture(t, nil, &User{ID: 374, Role: RoleUser})
	stats := &antiDistillStatsMemStore{antiDistillMemStore: f.store, daily: map[string]map[string]int64{}, fail: true}
	f.svc.store = stats
	ctx := context.Background()
	f.svc.Check(ctx, newAntiDistillGin(), antiDistillTestInput(`{"messages":[{"role":"user","content":"hello"}]}`, "x-1"))
	f.svc.flushStats(ctx)
	require.Equal(t, int64(1), f.svc.stats.checked.Load(), "写入失败时增量保留")
	stats.fail = false
	f.svc.flushStats(ctx)
	require.Equal(t, int64(1), stats.daily["2026-12-13"][AntiDistillStatChecked])
	require.Zero(t, f.svc.stats.checked.Load())
}
