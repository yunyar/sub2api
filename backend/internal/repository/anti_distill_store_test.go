package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newAntiDistillTestStore(t *testing.T) (*antiDistillStore, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store, ok := NewAntiDistillStore(client).(*antiDistillStore)
	require.True(t, ok)
	return store, server
}

func TestAntiDistillStorePointsSlidingWindow(t *testing.T) {
	store, _ := newAntiDistillTestStore(t)
	ctx := context.Background()
	now := time.Now()

	total, err := store.AddPoints(ctx, 7, "req-1:distill_prompt_block", 2, now.Add(-25*time.Hour), 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	total, err = store.AddPoints(ctx, 7, "req-2:distill_prompt_block", 2, now, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 2, total, "窗口外的旧积分会被清掉")
	total, err = store.AddPoints(ctx, 7, "req-3:distill_upstream_refusal", 3, now, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 5, total)
	// 同一请求同一动作重复写入不重复计分
	total, err = store.AddPoints(ctx, 7, "req-3:distill_upstream_refusal", 3, now, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 5, total)
	// points=0 只读
	total, err = store.AddPoints(ctx, 7, "", 0, now, 24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 5, total)

	members, err := store.RecentMembers(ctx, 7, now.Add(-24*time.Hour), 10)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"req-2:distill_prompt_block", "req-3:distill_upstream_refusal"}, members)

	require.NoError(t, store.ResetPoints(ctx, 7))
	total, _ = store.AddPoints(ctx, 7, "", 0, now, 24*time.Hour)
	require.Zero(t, total)
}

func TestAntiDistillStoreSuspension(t *testing.T) {
	store, server := newAntiDistillTestStore(t)
	ctx := context.Background()

	_, ok, err := store.GetSuspension(ctx, 7)
	require.NoError(t, err)
	require.False(t, ok)

	until := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	count, err := store.Suspend(ctx, 7, until, 7*24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	got, ok, err := store.GetSuspension(ctx, 7)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, until.Unix(), got.Unix())

	list, err := store.ListSuspended(ctx, time.Now())
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, int64(7), list[0].UserID)

	// 暂停键随 TTL 自动过期
	server.FastForward(11 * time.Minute)
	_, ok, _ = store.GetSuspension(ctx, 7)
	require.False(t, ok)

	count, err = store.Suspend(ctx, 7, time.Now().Add(30*time.Minute), 7*24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	n, err := store.SuspensionCount(ctx, 7, 7*24*time.Hour)
	require.NoError(t, err)
	require.Equal(t, 2, n)

	require.NoError(t, store.Unsuspend(ctx, 7))
	_, ok, _ = store.GetSuspension(ctx, 7)
	require.False(t, ok)
	n, _ = store.SuspensionCount(ctx, 7, 7*24*time.Hour)
	require.Zero(t, n)
	list, _ = store.ListSuspended(ctx, time.Now())
	require.Empty(t, list)
}

func TestAntiDistillStoreCooldownAndFingerprints(t *testing.T) {
	store, server := newAntiDistillTestStore(t)
	ctx := context.Background()

	ok, err := store.TryCooldown(ctx, "warn:7", time.Hour)
	require.NoError(t, err)
	require.True(t, ok)
	ok, _ = store.TryCooldown(ctx, "warn:7", time.Hour)
	require.False(t, ok)
	server.FastForward(61 * time.Minute)
	ok, _ = store.TryCooldown(ctx, "warn:7", time.Hour)
	require.True(t, ok)

	fp := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	hit, err := store.HasFingerprint(ctx, fp)
	require.NoError(t, err)
	require.False(t, hit)
	require.NoError(t, store.AddFingerprint(ctx, fp, 24*time.Hour))
	hit, _ = store.HasFingerprint(ctx, fp)
	require.True(t, hit)
	deleted, err := store.DeleteFingerprint(ctx, fp)
	require.NoError(t, err)
	require.True(t, deleted)
	hit, _ = store.HasFingerprint(ctx, fp)
	require.False(t, hit)
	hit, _ = store.HasFingerprint(ctx, "")
	require.False(t, hit)
}

func TestAntiDistillStoreHistoryWindow(t *testing.T) {
	store, _ := newAntiDistillTestStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	n, err := store.AddHistory(ctx, "email", 7, base, time.Hour)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	n, _ = store.AddHistory(ctx, "email", 7, base.Add(10*time.Minute), time.Hour)
	require.Equal(t, 2, n)
	n, _ = store.HistoryCount(ctx, "email", 7, base.Add(30*time.Minute), time.Hour)
	require.Equal(t, 2, n)
	n, _ = store.HistoryCount(ctx, "email", 7, base.Add(65*time.Minute), time.Hour)
	require.Equal(t, 1, n, "超出窗口的旧记录不计")
	n, _ = store.HistoryCount(ctx, "charge", 7, base, time.Hour)
	require.Equal(t, 0, n, "不同类型互不影响")
	n, _ = store.AddHistory(ctx, "email", 7, base.Add(2*time.Hour), time.Hour)
	require.Equal(t, 1, n)
}

func TestAntiDistillStoreDailyStats(t *testing.T) {
	store, server := newAntiDistillTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.AddDailyStats(ctx, "2026-12-17", map[string]int64{"checked": 3, "blocked": 1, "jev_reviewed": 0}, 8*24*time.Hour))
	require.NoError(t, store.AddDailyStats(ctx, "2026-12-17", map[string]int64{"checked": 2}, 8*24*time.Hour))
	got, err := store.GetDailyStats(ctx, []string{"2026-12-17", "2026-12-16"})
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"checked": 5, "blocked": 1}, got["2026-12-17"])
	require.Empty(t, got["2026-12-16"])
	require.Greater(t, server.TTL(antiDistillDailyStatsPrefix+"2026-12-17"), 7*24*time.Hour)
}
