package service

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// 防蒸馏每日统计：已检查、已拦截、Jev 已复核按自然日（服务器时区）累计到 Redis，
// 重启不清零，管理页可倒查最近 7 天。请求路径上只做内存计数，定期批量写入 Redis。
const (
	AntiDistillStatChecked     = "checked"
	AntiDistillStatBlocked     = "blocked"
	AntiDistillStatJevReviewed = "jev_reviewed"

	antiDistillStatsDays          = 7
	antiDistillStatsTTL           = (antiDistillStatsDays + 1) * 24 * time.Hour
	antiDistillStatsFlushInterval = 10 * time.Second
)

// AntiDistillStatsStore 是可选能力：Redis 实现支持按日累计，测试桩可不实现。
type AntiDistillStatsStore interface {
	AddDailyStats(ctx context.Context, day string, deltas map[string]int64, ttl time.Duration) error
	GetDailyStats(ctx context.Context, days []string) (map[string]map[string]int64, error)
}

// AntiDistillDailyStat 是某一天的累计计数。
type AntiDistillDailyStat struct {
	Date        string `json:"date"`
	Checked     int64  `json:"checked"`
	Blocked     int64  `json:"blocked"`
	JevReviewed int64  `json:"jev_reviewed"`
}

type antiDistillStatsBuffer struct {
	checked     atomic.Int64
	blocked     atomic.Int64
	jevReviewed atomic.Int64
	// lastFlush 是上次写入 Redis 的 unix 纳秒，用于节流。
	lastFlush atomic.Int64
	flushMu   sync.Mutex
}

func antiDistillStatDay(t time.Time) string {
	return t.Format("2006-01-02")
}

func (s *AntiDistillService) countChecked() {
	s.checked.Add(1)
	s.stats.checked.Add(1)
	s.maybeFlushStats()
}

func (s *AntiDistillService) countBlocked() {
	s.blocked.Add(1)
	s.stats.blocked.Add(1)
	s.maybeFlushStats()
}

func (s *AntiDistillService) countJevReviewed() {
	s.jevReviewed.Add(1)
	s.stats.jevReviewed.Add(1)
	s.maybeFlushStats()
}

func (s *AntiDistillService) statsStore() AntiDistillStatsStore {
	if s.store == nil {
		return nil
	}
	st, _ := s.store.(AntiDistillStatsStore)
	return st
}

// maybeFlushStats 距上次写入超过间隔时异步写入一次，避免每个请求都访问 Redis。
func (s *AntiDistillService) maybeFlushStats() {
	if s.statsStore() == nil {
		return
	}
	now := s.now().UnixNano()
	last := s.stats.lastFlush.Load()
	if now-last < int64(antiDistillStatsFlushInterval) || !s.stats.lastFlush.CompareAndSwap(last, now) {
		return
	}
	s.goAsync(s.flushStats)
}

// flushStats 把内存中的增量写入当天的 Redis 计数；写入失败时把增量放回，下次重试。
func (s *AntiDistillService) flushStats(ctx context.Context) {
	st := s.statsStore()
	if st == nil {
		return
	}
	s.stats.flushMu.Lock()
	defer s.stats.flushMu.Unlock()
	deltas := map[string]int64{
		AntiDistillStatChecked:     s.stats.checked.Swap(0),
		AntiDistillStatBlocked:     s.stats.blocked.Swap(0),
		AntiDistillStatJevReviewed: s.stats.jevReviewed.Swap(0),
	}
	if deltas[AntiDistillStatChecked] == 0 && deltas[AntiDistillStatBlocked] == 0 && deltas[AntiDistillStatJevReviewed] == 0 {
		return
	}
	if err := st.AddDailyStats(ctx, antiDistillStatDay(s.now()), deltas, antiDistillStatsTTL); err != nil {
		slog.Warn("anti_distill.flush_stats_failed", "error", err)
		s.stats.checked.Add(deltas[AntiDistillStatChecked])
		s.stats.blocked.Add(deltas[AntiDistillStatBlocked])
		s.stats.jevReviewed.Add(deltas[AntiDistillStatJevReviewed])
	}
}

// dailyStats 返回最近 7 天（今天在前）的累计计数；Redis 不可用时只有今天的进程内计数。
func (s *AntiDistillService) dailyStats(ctx context.Context) []AntiDistillDailyStat {
	now := s.now()
	days := make([]string, antiDistillStatsDays)
	for i := range days {
		days[i] = antiDistillStatDay(now.AddDate(0, 0, -i))
	}
	out := make([]AntiDistillDailyStat, len(days))
	for i, day := range days {
		out[i].Date = day
	}
	st := s.statsStore()
	if st == nil {
		out[0].Checked, out[0].Blocked, out[0].JevReviewed = s.checked.Load(), s.blocked.Load(), s.jevReviewed.Load()
		return out
	}
	s.flushStats(ctx)
	rows, err := st.GetDailyStats(ctx, days)
	if err != nil {
		slog.Warn("anti_distill.get_stats_failed", "error", err)
		return out
	}
	for i, day := range days {
		row := rows[day]
		out[i].Checked, out[i].Blocked, out[i].JevReviewed = row[AntiDistillStatChecked], row[AntiDistillStatBlocked], row[AntiDistillStatJevReviewed]
	}
	// 未写入 Redis 的增量（刚写入失败时）计入今天
	out[0].Checked += s.stats.checked.Load()
	out[0].Blocked += s.stats.blocked.Load()
	out[0].JevReviewed += s.stats.jevReviewed.Load()
	return out
}
