package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
)

// 账号「连续无可用账号 / 额度受限自动暂停 + 主动探测恢复」功能。
//
// 管理员在账号 credentials 中按需开启（默认关闭）：
//
//	auto_pause_probe_enabled           bool  是否开启
//	auto_pause_probe_threshold         int   连续命中次数阈值（默认 3）
//	auto_pause_probe_interval_seconds  int   主动探测间隔（秒，默认 60，最小 10）
//	auto_pause_probe_model             string 探测使用的模型（可选，空则用账号测试默认模型）
//
// 仅主动探测结果参与判断。连续探测到无可用账号或明确的额度不足时暂停调度，
// 暂停后继续探测，成功后解除本功能设置的暂停。

const (
	autoPauseProbeKeywordPrefix       = "auto_pause_probe"
	autoPauseProbeDefaultThreshold    = 3
	autoPauseProbeDefaultInterval     = 60 * time.Second
	autoPauseProbeMinInterval         = 10 * time.Second
	autoPauseProbeMaxInterval         = 24 * time.Hour
	autoPauseProbeHoldDuration        = 24 * time.Hour
	autoPauseProbeTick                = 5 * time.Second
	autoPauseProbeRefresh             = 30 * time.Second
	autoPauseProbeTimeout             = 3 * time.Minute
	autoPauseProbeMaxConcurrentProbes = 4

	AutoPauseKindNoAvailable = "no_available_accounts"
	AutoPauseKindQuota       = "quota_limited"
)

// IsAutoPauseProbeEnabled 账号是否开启自动暂停探测。
func (a *Account) IsAutoPauseProbeEnabled() bool {
	if a == nil || a.Credentials == nil {
		return false
	}
	enabled, ok := a.Credentials["auto_pause_probe_enabled"].(bool)
	return ok && enabled
}

func accountCredentialInt(a *Account, key string) (int, bool) {
	if a == nil || a.Credentials == nil {
		return 0, false
	}
	switch v := a.Credentials[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n), true
		}
	case string:
		var n int
		if err := json.Unmarshal([]byte(strings.TrimSpace(v)), &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// GetAutoPauseProbeThreshold 连续命中阈值，非法值回落默认 3。
func (a *Account) GetAutoPauseProbeThreshold() int {
	if n, ok := accountCredentialInt(a, "auto_pause_probe_threshold"); ok && n >= 1 && n <= 1000 {
		return n
	}
	return autoPauseProbeDefaultThreshold
}

// GetAutoPauseProbeInterval 主动探测间隔。
func (a *Account) GetAutoPauseProbeInterval() time.Duration {
	if n, ok := accountCredentialInt(a, "auto_pause_probe_interval_seconds"); ok && n > 0 {
		d := time.Duration(n) * time.Second
		if d < autoPauseProbeMinInterval {
			return autoPauseProbeMinInterval
		}
		if d > autoPauseProbeMaxInterval {
			return autoPauseProbeMaxInterval
		}
		return d
	}
	return autoPauseProbeDefaultInterval
}

// GetAutoPauseProbeModel 探测模型（可空）。
func (a *Account) GetAutoPauseProbeModel() string {
	if a == nil || a.Credentials == nil {
		return ""
	}
	v, _ := a.Credentials["auto_pause_probe_model"].(string)
	return strings.TrimSpace(v)
}

// ClassifyAutoPauseError 判断上游错误是否属于「无可用账号」或「额度限制」。
func ClassifyAutoPauseError(statusCode int, body []byte) string {
	lower := strings.ToLower(string(body))
	if len(lower) > 8192 {
		lower = lower[:8192]
	}
	for _, kw := range []string{"no available account", "no available channel", "no available upstream", "无可用账号", "无可用渠道", "没有可用"} {
		if strings.Contains(lower, kw) {
			return AutoPauseKindNoAvailable
		}
	}
	if statusCode == 402 || strings.HasPrefix(lower, "api returned 402:") ||
		strings.HasPrefix(lower, "upstream returned 402:") ||
		strings.HasPrefix(lower, "http 402:") || bodyIndicatesQuotaExhausted(lower) {
		return AutoPauseKindQuota
	}
	return ""
}

var quotaExhaustedKeywords = []string{
	"insufficient balance", "insufficient_quota", "withholding failed", "insufficient credit",
	"credit balance", "quota exceeded", "exceeded your current quota", "billing limit",
	"余额不足", "额度不足", "额度已用尽", "配额不足", "预扣费失败",
}

func bodyIndicatesQuotaExhausted(lower string) bool {
	for _, kw := range quotaExhaustedKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// IsUpstreamBalanceExhausted 判断上游错误是否明确表示余额 / 配额耗尽（而非普通频率限制）。
// 这类错误在同一账号上立即重试不会成功。
func IsUpstreamBalanceExhausted(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	if len(lower) > 8192 {
		lower = lower[:8192]
	}
	return bodyIndicatesQuotaExhausted(lower)
}

// accountProbeTester 便于测试替换 AccountTestService。
type accountProbeTester interface {
	RunAutoPauseProbe(ctx context.Context, accountID int64, modelID string) (*ScheduledTestResult, error)
}

type autoPauseState struct {
	kind        string
	pausedAt    time.Time
	nextProbeAt time.Time
	probing     bool
	attempts    int
	failures    int
	interval    time.Duration
	model       string
	threshold   int
}

// AutoPauseProbeStatus 供管理端展示。
type AutoPauseProbeStatus struct {
	AccountID     int64     `json:"account_id"`
	Kind          string    `json:"kind"`
	PausedAt      time.Time `json:"paused_at"`
	NextProbeAt   time.Time `json:"next_probe_at"`
	ProbeAttempts int       `json:"probe_attempts"`
}

// AccountAutoPauseProbeService 维护连续失败计数、暂停状态与主动探测。
type AccountAutoPauseProbeService struct {
	rateLimit   *RateLimitService
	accountRepo AccountRepository
	tester      accountProbeTester

	mu       sync.Mutex
	accounts map[int64]*autoPauseState
	slots    chan struct{}
	now      func() time.Time

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	wg        sync.WaitGroup
}

func NewAccountAutoPauseProbeService(rateLimit *RateLimitService, accountRepo AccountRepository, tester accountProbeTester) *AccountAutoPauseProbeService {
	return &AccountAutoPauseProbeService{
		rateLimit:   rateLimit,
		accountRepo: accountRepo,
		tester:      tester,
		accounts:    make(map[int64]*autoPauseState),
		slots:       make(chan struct{}, autoPauseProbeMaxConcurrentProbes),
		now:         time.Now,
		stopCh:      make(chan struct{}),
	}
}

// Statuses 返回当前处于自动暂停中的账号。
func (s *AccountAutoPauseProbeService) Statuses() []AutoPauseProbeStatus {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AutoPauseProbeStatus{}
	for id, st := range s.accounts {
		if st.pausedAt.IsZero() {
			continue
		}
		out = append(out, AutoPauseProbeStatus{AccountID: id, Kind: st.kind, PausedAt: st.pausedAt, NextProbeAt: st.nextProbeAt, ProbeAttempts: st.attempts})
	}
	return out
}

func autoPauseReason(kind string, statusCode int, body []byte, count, threshold int, now, until time.Time, lastProbeError string) string {
	msg := truncateTempUnschedMessage(body, tempUnschedMessageMaxBytes)
	if lastProbeError != "" {
		msg = "probe failed: " + lastProbeError
		if len(msg) > tempUnschedMessageMaxBytes {
			msg = msg[:tempUnschedMessageMaxBytes]
		}
	}
	state := TempUnschedState{
		UntilUnix:        until.Unix(),
		TriggeredAtUnix:  now.Unix(),
		StatusCode:       statusCode,
		MatchedKeyword:   autoPauseProbeKeywordPrefix + ":" + kind,
		RuleIndex:        -1,
		ErrorMessage:     msg,
		TriggerCount:     int64(count),
		TriggerThreshold: threshold,
		Scope:            TempUnschedScopeAccount,
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return autoPauseProbeKeywordPrefix + ":" + kind
	}
	return string(raw)
}

// isAutoPausedByProbe 判断账号当前的临时不可调度是否由本功能设置。
func isAutoPausedByProbe(account *Account, now time.Time) (string, bool) {
	if account == nil || account.TempUnschedulableUntil == nil || !now.Before(*account.TempUnschedulableUntil) {
		return "", false
	}
	var state TempUnschedState
	if err := json.Unmarshal([]byte(account.TempUnschedulableReason), &state); err != nil {
		return "", false
	}
	if !strings.HasPrefix(state.MatchedKeyword, autoPauseProbeKeywordPrefix+":") {
		return "", false
	}
	return strings.TrimPrefix(state.MatchedKeyword, autoPauseProbeKeywordPrefix+":"), true
}

// Start 恢复重启前的暂停状态并启动探测循环。
func (s *AccountAutoPauseProbeService) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.refreshAccounts()
			ticker := time.NewTicker(autoPauseProbeTick)
			defer ticker.Stop()
			refresh := time.NewTicker(autoPauseProbeRefresh)
			defer refresh.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				case <-ticker.C:
					s.dispatchDueProbes()
				case <-refresh.C:
					s.refreshAccounts()
				}
			}
		}()
	})
}

// Stop 停止探测循环。
func (s *AccountAutoPauseProbeService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		done := make(chan struct{})
		go func() { s.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
}

func (s *AccountAutoPauseProbeService) refreshAccounts() {
	if s.accountRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		slog.Warn("auto_pause_probe_account_refresh_failed", "error", err)
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[int64]struct{})
	for i := range accounts {
		acc := &accounts[i]
		kind, paused := isAutoPausedByProbe(acc, now)
		if !paused && (!acc.IsAutoPauseProbeEnabled() || !acc.Schedulable) {
			continue
		}
		seen[acc.ID] = struct{}{}
		interval := acc.GetAutoPauseProbeInterval()
		if st := s.accounts[acc.ID]; st == nil {
			st := &autoPauseState{nextProbeAt: now.Add(interval), interval: interval, threshold: acc.GetAutoPauseProbeThreshold(), model: acc.GetAutoPauseProbeModel()}
			if paused {
				st.kind, st.pausedAt = kind, now
				st.nextProbeAt = now
			}
			s.accounts[acc.ID] = st
		} else if !st.probing {
			if st.interval != interval {
				st.interval, st.nextProbeAt = interval, now.Add(interval)
			}
			if !paused && !st.pausedAt.IsZero() {
				st.kind, st.pausedAt, st.attempts, st.failures = "", time.Time{}, 0, 0
				st.nextProbeAt = now.Add(interval)
			}
		}
	}
	for id, st := range s.accounts {
		if _, ok := seen[id]; !ok && !st.probing {
			delete(s.accounts, id)
		}
	}
}

func (s *AccountAutoPauseProbeService) dispatchDueProbes() {
	now := s.now()
	var due []int64
	s.mu.Lock()
	for id, st := range s.accounts {
		if !st.probing && !now.Before(st.nextProbeAt) {
			due = append(due, id)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		return s.accounts[due[i]].nextProbeAt.Before(s.accounts[due[j]].nextProbeAt)
	})
	s.mu.Unlock()
	for _, id := range due {
		select {
		case s.slots <- struct{}{}:
		case <-s.stopCh:
			return
		default:
			return
		}
		s.mu.Lock()
		s.accounts[id].probing = true
		s.mu.Unlock()
		s.wg.Add(1)
		go func(accountID int64) {
			defer s.wg.Done()
			defer func() { <-s.slots }()
			s.probe(accountID)
		}(id)
	}
}

func (s *AccountAutoPauseProbeService) drop(accountID int64) {
	s.mu.Lock()
	delete(s.accounts, accountID)
	s.mu.Unlock()
}

func (s *AccountAutoPauseProbeService) probe(accountID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), autoPauseProbeTimeout)
	defer cancel()

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil {
		s.reschedule(accountID, 0, false)
		return
	}
	now := s.now()
	kind, paused := isAutoPausedByProbe(account, now)
	interval, threshold, model := account.GetAutoPauseProbeInterval(), account.GetAutoPauseProbeThreshold(), account.GetAutoPauseProbeModel()
	if !account.IsActive() || (!paused && !account.Schedulable) {
		s.drop(accountID)
		return
	}
	if !account.IsAutoPauseProbeEnabled() {
		if paused {
			if err := s.rateLimit.clearAccountTempUnschedulable(ctx, accountID); err != nil {
				slog.Warn("auto_pause_probe_clear_on_disable_failed", "account_id", accountID, "error", err)
				s.reschedule(accountID, interval, false)
				return
			}
		}
		s.drop(accountID)
		return
	}

	s.mu.Lock()
	st := s.accounts[accountID]
	if st == nil {
		s.mu.Unlock()
		return
	}
	if st.model != model || st.threshold != threshold || (!paused && !st.pausedAt.IsZero()) {
		st.failures = 0
	}
	st.model, st.threshold = model, threshold
	if !paused {
		st.kind, st.pausedAt, st.attempts = "", time.Time{}, 0
	}
	s.mu.Unlock()

	result, testErr := s.tester.RunAutoPauseProbe(ctx, accountID, model)
	stateCtx, stateCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stateCancel()
	latest, err := s.accountRepo.GetByID(stateCtx, accountID)
	if err != nil || latest == nil {
		s.reschedule(accountID, interval, false)
		return
	}
	if !latest.IsActive() || latest.TempUnschedulableReason != account.TempUnschedulableReason ||
		latest.IsAutoPauseProbeEnabled() != account.IsAutoPauseProbeEnabled() ||
		latest.GetAutoPauseProbeModel() != model || latest.GetAutoPauseProbeThreshold() != threshold ||
		latest.Schedulable != account.Schedulable {
		s.reschedule(accountID, interval, false)
		return
	}
	success := testErr == nil && result != nil && result.Status == "success"
	if paused && success {
		if err := s.rateLimit.clearAccountTempUnschedulable(stateCtx, accountID); err != nil {
			slog.Warn("auto_pause_probe_resume_failed", "account_id", accountID, "error", err)
			s.reschedule(accountID, account.GetAutoPauseProbeInterval(), false)
			return
		}
		s.mu.Lock()
		st.kind, st.pausedAt, st.attempts, st.failures = "", time.Time{}, 0, 0
		s.mu.Unlock()
		s.reschedule(accountID, interval, false)
		slog.Info("auto_pause_probe_resumed", "account_id", accountID, "account_name", account.Name, "latency_ms", result.LatencyMs)
		return
	}

	errMsg := ""
	if testErr != nil {
		errMsg = testErr.Error()
	} else if result != nil {
		errMsg = result.ErrorMessage
	}
	if !paused {
		kind = ClassifyAutoPauseError(0, []byte(errMsg))
		if success || kind == "" {
			st.failures = 0
		} else {
			st.failures++
		}
		if st.failures < threshold || (latest.TempUnschedulableUntil != nil && now.Before(*latest.TempUnschedulableUntil)) {
			s.reschedule(accountID, interval, false)
			return
		}
	}
	now = s.now()
	until := now.Add(autoPauseProbeHoldDuration + interval)
	reason := autoPauseReason(kind, 0, nil, st.failures, threshold, now, until, errMsg)
	if err := s.rateLimit.setAccountTempUnschedulable(stateCtx, latest, until, reason, "auto_pause_probe"); err != nil {
		slog.Warn("auto_pause_probe_pause_failed", "account_id", accountID, "error", err)
	} else if !paused {
		s.mu.Lock()
		st.kind, st.pausedAt = kind, now
		s.mu.Unlock()
		slog.Warn("auto_pause_probe_paused", "account_id", accountID, "kind", kind, "consecutive_probe_failures", st.failures)
	}
	s.reschedule(accountID, interval, paused)
}

func (s *AccountAutoPauseProbeService) reschedule(accountID int64, interval time.Duration, attempted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.accounts[accountID]
	if st == nil {
		return
	}
	st.probing = false
	if interval > 0 {
		st.interval = interval
	}
	st.nextProbeAt = s.now().Add(st.interval)
	if attempted {
		st.attempts++
	}
}
