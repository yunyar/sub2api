package service

import (
	"context"
	"encoding/json"
	"log/slog"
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
//	auto_pause_probe_interval_seconds  int   暂停后主动探测间隔（秒，默认 60，最小 10）
//	auto_pause_probe_model             string 探测使用的模型（可选，空则用账号测试默认模型）
//
// 命中条件（不受池模式 / 自定义错误码影响）：上游返回「无可用账号」（No available accounts / 无可用渠道）
// 或「额度 / 余额 / 配额限制」（402、429、insufficient_quota、withholding failed 等）。
// 连续命中达到阈值后账号进入临时不可调度，并按间隔主动发起账号测试；测试通过即解除暂停。
// 账号成功完成一次请求会清零计数。

const (
	autoPauseProbeKeywordPrefix       = "auto_pause_probe"
	autoPauseProbeDefaultThreshold    = 3
	autoPauseProbeDefaultInterval     = 60 * time.Second
	autoPauseProbeMinInterval         = 10 * time.Second
	autoPauseProbeMaxInterval         = 24 * time.Hour
	autoPauseProbeHoldDuration        = 24 * time.Hour
	autoPauseProbeFailureWindow       = 30 * time.Minute
	autoPauseProbeTick                = 5 * time.Second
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
	if statusCode == 402 || statusCode == 429 || bodyIndicatesQuotaExhausted(lower) {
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
	RunTestBackground(ctx context.Context, accountID int64, modelID string) (*ScheduledTestResult, error)
}

type autoPauseFailureCounter struct {
	count  int
	lastAt time.Time
}

type autoPauseState struct {
	kind        string
	pausedAt    time.Time
	nextProbeAt time.Time
	probing     bool
	attempts    int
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
	failures map[int64]*autoPauseFailureCounter
	paused   map[int64]*autoPauseState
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
		failures:    make(map[int64]*autoPauseFailureCounter),
		paused:      make(map[int64]*autoPauseState),
		slots:       make(chan struct{}, autoPauseProbeMaxConcurrentProbes),
		now:         time.Now,
		stopCh:      make(chan struct{}),
	}
}

// RecordFailure 记录一次上游失败；达到阈值时暂停账号调度并开始主动探测。
func (s *AccountAutoPauseProbeService) RecordFailure(ctx context.Context, account *Account, statusCode int, body []byte) {
	if s == nil || account == nil || !account.IsAutoPauseProbeEnabled() {
		return
	}
	kind := ClassifyAutoPauseError(statusCode, body)
	if kind == "" {
		return
	}
	now := s.now()
	threshold := account.GetAutoPauseProbeThreshold()
	interval := account.GetAutoPauseProbeInterval()

	s.mu.Lock()
	if _, already := s.paused[account.ID]; already {
		s.mu.Unlock()
		return
	}
	c := s.failures[account.ID]
	if c == nil || now.Sub(c.lastAt) > autoPauseProbeFailureWindow {
		c = &autoPauseFailureCounter{}
		s.failures[account.ID] = c
	}
	c.count++
	c.lastAt = now
	count := c.count
	if count < threshold {
		s.mu.Unlock()
		return
	}
	delete(s.failures, account.ID)
	s.paused[account.ID] = &autoPauseState{kind: kind, pausedAt: now, nextProbeAt: now.Add(interval)}
	s.mu.Unlock()

	pauseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.persistPause(pauseCtx, account, kind, statusCode, body, count, threshold, now); err != nil {
		slog.Warn("auto_pause_probe_pause_failed", "account_id", account.ID, "error", err)
		s.mu.Lock()
		delete(s.paused, account.ID)
		s.mu.Unlock()
		return
	}
	slog.Warn("auto_pause_probe_paused", "account_id", account.ID, "account_name", account.Name, "kind", kind,
		"status_code", statusCode, "consecutive_failures", count, "probe_interval", interval.String())
}

// RecordSuccess 账号成功完成请求时清零计数。
func (s *AccountAutoPauseProbeService) RecordSuccess(accountID int64) {
	if s == nil || accountID <= 0 {
		return
	}
	s.mu.Lock()
	if len(s.failures) > 0 {
		delete(s.failures, accountID)
	}
	s.mu.Unlock()
}

// Statuses 返回当前处于自动暂停中的账号。
func (s *AccountAutoPauseProbeService) Statuses() []AutoPauseProbeStatus {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AutoPauseProbeStatus, 0, len(s.paused))
	for id, st := range s.paused {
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

func (s *AccountAutoPauseProbeService) persistPause(ctx context.Context, account *Account, kind string, statusCode int, body []byte, count, threshold int, now time.Time) error {
	until := now.Add(autoPauseProbeHoldDuration)
	reason := autoPauseReason(kind, statusCode, body, count, threshold, now, until, "")
	return s.rateLimit.setAccountTempUnschedulable(ctx, account, until, reason, "auto_pause_probe")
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
			s.restore()
			ticker := time.NewTicker(autoPauseProbeTick)
			defer ticker.Stop()
			for {
				select {
				case <-s.stopCh:
					return
				case <-ticker.C:
					s.dispatchDueProbes()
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

func (s *AccountAutoPauseProbeService) restore() {
	if s.accountRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	accounts, err := s.accountRepo.ListActive(ctx)
	if err != nil {
		slog.Warn("auto_pause_probe_restore_failed", "error", err)
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range accounts {
		acc := &accounts[i]
		kind, ok := isAutoPausedByProbe(acc, now)
		if !ok {
			continue
		}
		s.paused[acc.ID] = &autoPauseState{kind: kind, pausedAt: now, nextProbeAt: now.Add(autoPauseProbeMinInterval)}
	}
	if len(s.paused) > 0 {
		slog.Info("auto_pause_probe_restored", "paused_accounts", len(s.paused))
	}
}

func (s *AccountAutoPauseProbeService) dispatchDueProbes() {
	now := s.now()
	var due []int64
	s.mu.Lock()
	for id, st := range s.paused {
		if !st.probing && !now.Before(st.nextProbeAt) {
			st.probing = true
			due = append(due, id)
		}
	}
	s.mu.Unlock()
	for _, id := range due {
		select {
		case s.slots <- struct{}{}:
		case <-s.stopCh:
			return
		}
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
	delete(s.paused, accountID)
	s.mu.Unlock()
}

func (s *AccountAutoPauseProbeService) probe(accountID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), autoPauseProbeTimeout)
	defer cancel()

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil {
		s.drop(accountID)
		return
	}
	now := s.now()
	if _, paused := isAutoPausedByProbe(account, now); !paused {
		// 管理员手动解除 / 被其他规则覆盖 / 已过期：停止跟踪。
		s.drop(accountID)
		return
	}
	if !account.IsAutoPauseProbeEnabled() || !account.IsActive() {
		// 功能被关闭（或账号停用）后不应留下无人探测的长暂停。
		if err := s.rateLimit.ClearTempUnschedulable(ctx, accountID); err != nil {
			slog.Warn("auto_pause_probe_clear_on_disable_failed", "account_id", accountID, "error", err)
		}
		s.drop(accountID)
		return
	}

	result, testErr := s.tester.RunTestBackground(ctx, accountID, account.GetAutoPauseProbeModel())
	success := testErr == nil && result != nil && result.Status == "success"
	if success {
		if err := s.rateLimit.ClearTempUnschedulable(ctx, accountID); err != nil {
			slog.Warn("auto_pause_probe_resume_failed", "account_id", accountID, "error", err)
			s.reschedule(accountID, account.GetAutoPauseProbeInterval(), false)
			return
		}
		s.drop(accountID)
		s.RecordSuccess(accountID)
		slog.Info("auto_pause_probe_resumed", "account_id", accountID, "account_name", account.Name, "latency_ms", result.LatencyMs)
		return
	}

	errMsg := ""
	if testErr != nil {
		errMsg = testErr.Error()
	} else if result != nil {
		errMsg = result.ErrorMessage
	}
	slog.Info("auto_pause_probe_still_failing", "account_id", accountID, "error", errMsg)
	// 续期暂停，保证持续失败时不会因暂停到期而被调度回去。
	kind, _ := isAutoPausedByProbe(account, now)
	until := now.Add(autoPauseProbeHoldDuration)
	reason := autoPauseReason(kind, 0, nil, 0, account.GetAutoPauseProbeThreshold(), now, until, errMsg)
	if err := s.rateLimit.setAccountTempUnschedulable(ctx, account, until, reason, "auto_pause_probe"); err != nil {
		slog.Warn("auto_pause_probe_extend_failed", "account_id", accountID, "error", err)
	}
	s.reschedule(accountID, account.GetAutoPauseProbeInterval(), true)
}

func (s *AccountAutoPauseProbeService) reschedule(accountID int64, interval time.Duration, attempted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.paused[accountID]
	if st == nil {
		return
	}
	st.probing = false
	st.nextProbeAt = s.now().Add(interval)
	if attempted {
		st.attempts++
	}
}
