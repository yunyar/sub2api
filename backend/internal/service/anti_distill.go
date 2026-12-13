package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SettingKeyAntiDistillConfig 保存防蒸馏配置（JSON）。
const SettingKeyAntiDistillConfig = "anti_distill_config"

const (
	AntiDistillModeEnforce = "enforce"
	AntiDistillModeObserve = "observe"

	// 风控中心日志（content_moderation_logs）里的 action / category，用于在现有页面检索。
	AntiDistillActionParamBlock       = "distill_param_block"
	AntiDistillActionPromptBlock      = "distill_prompt_block"
	AntiDistillActionPromptObserve    = "distill_prompt_observe"
	AntiDistillActionFingerprintBlock = "distill_fp_block"
	AntiDistillActionUpstreamRefusal  = "distill_upstream_refusal"
	AntiDistillActionPenalty          = "distill_penalty"
	AntiDistillCategory               = "distillation"
	antiDistillLogMode                = "anti_distill"

	AntiDistillLevelWarn    = "warn"
	AntiDistillLevelSuspend = "suspend"
	AntiDistillLevelCharge  = "charge"

	antiDistillConfigTTL          = 15 * time.Second
	antiDistillPointsWindow       = 24 * time.Hour
	antiDistillSuspendHistoryTTL  = 7 * 24 * time.Hour
	antiDistillChargeCooldown     = 24 * time.Hour
	antiDistillSideEffectTimeout  = 20 * time.Second
	antiDistillRequestStateCtxKey = "sub2api.anti_distill.request_state"
)

// AntiDistillConfig 防蒸馏配置。只作用于 Claude（anthropic 平台）分组。
type AntiDistillConfig struct {
	Enabled bool `json:"enabled"`
	// Mode=enforce 时提示词/指纹规则就地拦截并执行分级处置；observe 只记录（参数类拦截不受影响，
	// 因为那些请求上游必然拒绝，本地拦截只是不占用账号）。
	Mode string `json:"mode"`
	// GroupIDs 为空表示全部 Claude 分组；非空时只在列出的 Claude 分组生效。
	GroupIDs []int64 `json:"group_ids"`

	BlockInvalidParams bool     `json:"block_invalid_params"`
	PromptRulesEnabled bool     `json:"prompt_rules_enabled"`
	CustomPatterns     []string `json:"custom_patterns"`
	FingerprintEnabled bool     `json:"fingerprint_enabled"`
	FingerprintTTLDays int      `json:"fingerprint_ttl_days"`
	BlockMessage       string   `json:"block_message"`

	PointsParam           int `json:"points_param"`
	PointsPrompt          int `json:"points_prompt"`
	PointsFingerprint     int `json:"points_fingerprint"`
	PointsUpstreamRefusal int `json:"points_upstream_refusal"`

	PenaltiesEnabled   bool    `json:"penalties_enabled"`
	WarnPoints         int     `json:"warn_points"`
	SuspendPoints      int     `json:"suspend_points"`
	ChargePoints       int     `json:"charge_points"`
	ChargeAfterSuspend int     `json:"charge_after_suspensions"`
	SuspendMinutes     []int   `json:"suspend_minutes"`
	EmailEnabled       bool    `json:"email_enabled"`
	EmailCooldownHours int     `json:"email_cooldown_hours"`
	ChargeEnabled      bool    `json:"charge_enabled"`
	ChargeAmount       float64 `json:"charge_amount"`
	ChargeSuspendHours int     `json:"charge_suspend_hours"`
	ExemptAdmins       bool    `json:"exempt_admins"`
	ExemptUserIDs      []int64 `json:"exempt_user_ids"`
}

func DefaultAntiDistillConfig() *AntiDistillConfig {
	return &AntiDistillConfig{
		Enabled:               true,
		Mode:                  AntiDistillModeEnforce,
		BlockInvalidParams:    true,
		PromptRulesEnabled:    true,
		FingerprintEnabled:    true,
		FingerprintTTLDays:    30,
		BlockMessage:          "请求命中模型使用政策风险规则（禁止提取模型推理过程或蒸馏模型输出），已被拦截",
		PointsParam:           1,
		PointsPrompt:          2,
		PointsFingerprint:     2,
		PointsUpstreamRefusal: 3,
		PenaltiesEnabled:      true,
		WarnPoints:            3,
		SuspendPoints:         8,
		ChargePoints:          15,
		ChargeAfterSuspend:    3,
		SuspendMinutes:        []int{10, 30, 60},
		EmailEnabled:          true,
		EmailCooldownHours:    6,
		ChargeEnabled:         false,
		ChargeAmount:          50,
		ChargeSuspendHours:    24,
		ExemptAdmins:          true,
	}
}

func (cfg *AntiDistillConfig) normalize() {
	def := DefaultAntiDistillConfig()
	if cfg.Mode != AntiDistillModeObserve {
		cfg.Mode = AntiDistillModeEnforce
	}
	cfg.GroupIDs = normalizeInt64IDs(cfg.GroupIDs)
	cfg.ExemptUserIDs = normalizeInt64IDs(cfg.ExemptUserIDs)
	if cfg.FingerprintTTLDays <= 0 {
		cfg.FingerprintTTLDays = def.FingerprintTTLDays
	}
	if cfg.FingerprintTTLDays > 365 {
		cfg.FingerprintTTLDays = 365
	}
	cfg.BlockMessage = strings.TrimSpace(cfg.BlockMessage)
	if cfg.BlockMessage == "" {
		cfg.BlockMessage = def.BlockMessage
	}
	clamp := func(v *int, lo, hi int) {
		if *v < lo {
			*v = lo
		}
		if *v > hi {
			*v = hi
		}
	}
	clamp(&cfg.PointsParam, 0, 100)
	clamp(&cfg.PointsPrompt, 0, 100)
	clamp(&cfg.PointsFingerprint, 0, 100)
	clamp(&cfg.PointsUpstreamRefusal, 0, 100)
	if cfg.WarnPoints <= 0 {
		cfg.WarnPoints = def.WarnPoints
	}
	if cfg.SuspendPoints <= 0 {
		cfg.SuspendPoints = def.SuspendPoints
	}
	if cfg.ChargePoints <= 0 {
		cfg.ChargePoints = def.ChargePoints
	}
	if cfg.ChargeAfterSuspend <= 0 {
		cfg.ChargeAfterSuspend = def.ChargeAfterSuspend
	}
	minutes := make([]int, 0, len(cfg.SuspendMinutes))
	for _, m := range cfg.SuspendMinutes {
		if m > 0 {
			if m > 7*24*60 {
				m = 7 * 24 * 60
			}
			minutes = append(minutes, m)
		}
	}
	if len(minutes) == 0 {
		minutes = def.SuspendMinutes
	}
	cfg.SuspendMinutes = minutes
	if cfg.EmailCooldownHours <= 0 {
		cfg.EmailCooldownHours = def.EmailCooldownHours
	}
	if cfg.ChargeAmount < 0 {
		cfg.ChargeAmount = 0
	}
	if cfg.ChargeAmount > 100000 {
		cfg.ChargeAmount = 100000
	}
	if cfg.ChargeSuspendHours <= 0 {
		cfg.ChargeSuspendHours = def.ChargeSuspendHours
	}
}

func (cfg *AntiDistillConfig) appliesTo(platform string, groupID *int64) bool {
	if cfg == nil || !cfg.Enabled || strings.TrimSpace(platform) != PlatformAnthropic {
		return false
	}
	if len(cfg.GroupIDs) == 0 {
		return true
	}
	if groupID == nil {
		return false
	}
	for _, id := range cfg.GroupIDs {
		if id == *groupID {
			return true
		}
	}
	return false
}

// AntiDistillStore 保存违规积分、暂停状态、指纹与冷却标记（Redis 实现）。
type AntiDistillStore interface {
	AddPoints(ctx context.Context, userID int64, member string, points int, at time.Time, window time.Duration) (int, error)
	RecentMembers(ctx context.Context, userID int64, since time.Time, limit int) ([]string, error)
	ResetPoints(ctx context.Context, userID int64) error
	GetSuspension(ctx context.Context, userID int64) (time.Time, bool, error)
	Suspend(ctx context.Context, userID int64, until time.Time, historyWindow time.Duration) (int, error)
	Unsuspend(ctx context.Context, userID int64) error
	SuspensionCount(ctx context.Context, userID int64, window time.Duration) (int, error)
	ListSuspended(ctx context.Context, now time.Time) ([]AntiDistillSuspension, error)
	TryCooldown(ctx context.Context, key string, ttl time.Duration) (bool, error)
	AddFingerprint(ctx context.Context, fingerprint string, ttl time.Duration) error
	HasFingerprint(ctx context.Context, fingerprint string) (bool, error)
	DeleteFingerprint(ctx context.Context, fingerprint string) (bool, error)
}

type AntiDistillSuspension struct {
	UserID int64     `json:"user_id"`
	Until  time.Time `json:"until"`
	Email  string    `json:"email,omitempty"`
	Points int       `json:"points"`
}

// AntiDistillCheckInput 是网关在选号前传入的请求信息。
type AntiDistillCheckInput struct {
	RequestID  string
	UserID     int64
	UserEmail  string
	APIKeyID   int64
	APIKeyName string
	GroupID    *int64
	GroupName  string
	Platform   string
	Endpoint   string
	Protocol   string
	Model      string
	Body       []byte
}

// AntiDistillDecision 前置检查结果；Blocked 时请求不会进入选号/上游。
type AntiDistillDecision struct {
	Blocked     bool
	StatusCode  int
	ErrorType   string
	Message     string
	Rule        string
	RetryAfter  time.Duration
	Suspended   bool
	Fingerprint string
}

type antiDistillRequestState struct {
	svc         *AntiDistillService
	input       AntiDistillCheckInput
	fingerprint string
	excerpt     string
}

type antiDistillRuntime struct {
	cfg      *AntiDistillConfig
	custom   []antiDistillPattern
	exempt   map[int64]struct{}
	loadedAt time.Time
}

type AntiDistillService struct {
	settingRepo          SettingRepository
	store                AntiDistillStore
	logRepo              ContentModerationRepository
	userRepo             UserRepository
	redeemRepo           RedeemCodeRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCache         *BillingCacheService
	emailService         *EmailService

	runtime   atomic.Pointer[antiDistillRuntime]
	refreshMu sync.Mutex
	now       func() time.Time
	// goAsync 执行副作用（落日志、积分、邮件、暂停、扣款），测试中替换为同步执行。
	goAsync func(func(context.Context))

	checked atomic.Int64
	blocked atomic.Int64
}

func NewAntiDistillService(
	settingRepo SettingRepository,
	store AntiDistillStore,
	logRepo ContentModerationRepository,
	userRepo UserRepository,
	redeemRepo RedeemCodeRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
	billingCache *BillingCacheService,
	emailService *EmailService,
	contentModeration *ContentModerationService,
) *AntiDistillService {
	svc := &AntiDistillService{
		settingRepo:          settingRepo,
		store:                store,
		logRepo:              logRepo,
		userRepo:             userRepo,
		redeemRepo:           redeemRepo,
		authCacheInvalidator: authCacheInvalidator,
		billingCache:         billingCache,
		emailService:         emailService,
		now:                  time.Now,
	}
	svc.goAsync = func(fn func(context.Context)) {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("anti_distill.side_effect_panic", "panic", r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), antiDistillSideEffectTimeout)
			defer cancel()
			fn(ctx)
		}()
	}
	if contentModeration != nil {
		contentModeration.SetAntiDistillService(svc)
	}
	return svc
}

// ---------- 配置 ----------

func (s *AntiDistillService) GetConfig(ctx context.Context) (*AntiDistillConfig, error) {
	rt, err := s.loadRuntime(ctx, true)
	if err != nil {
		return nil, err
	}
	out := *rt.cfg
	return &out, nil
}

func (s *AntiDistillService) UpdateConfig(ctx context.Context, cfg AntiDistillConfig) (*AntiDistillConfig, error) {
	cfg.normalize()
	if _, err := CompileAntiDistillCustomPatterns(cfg.CustomPatterns); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyAntiDistillConfig, string(raw)); err != nil {
		return nil, err
	}
	s.runtime.Store(nil)
	return s.GetConfig(ctx)
}

func parseAntiDistillConfig(raw string) (*AntiDistillConfig, error) {
	cfg := DefaultAntiDistillConfig()
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), cfg); err != nil {
			return nil, fmt.Errorf("parse anti distill config: %w", err)
		}
	}
	cfg.normalize()
	return cfg, nil
}

func (s *AntiDistillService) loadRuntime(ctx context.Context, force bool) (*antiDistillRuntime, error) {
	if rt := s.runtime.Load(); rt != nil && !force && s.now().Sub(rt.loadedAt) < antiDistillConfigTTL {
		return rt, nil
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if rt := s.runtime.Load(); rt != nil && !force && s.now().Sub(rt.loadedAt) < antiDistillConfigTTL {
		return rt, nil
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyAntiDistillConfig, SettingKeyCyberPolicyUserAllowlist})
	if err != nil {
		if rt := s.runtime.Load(); rt != nil {
			return rt, nil // 读取失败时沿用上一份配置，不阻塞网关
		}
		return nil, err
	}
	cfg, err := parseAntiDistillConfig(values[SettingKeyAntiDistillConfig])
	if err != nil {
		slog.Warn("anti_distill.config_invalid_fallback_default", "error", err)
		cfg = DefaultAntiDistillConfig()
		cfg.normalize()
	}
	custom, err := CompileAntiDistillCustomPatterns(cfg.CustomPatterns)
	if err != nil {
		slog.Warn("anti_distill.custom_patterns_invalid", "error", err)
		custom = nil
	}
	exempt := map[int64]struct{}{}
	if allow, err := ParseCyberPolicyUserAllowlist(values[SettingKeyCyberPolicyUserAllowlist]); err == nil {
		for id := range allow {
			exempt[id] = struct{}{}
		}
	}
	for _, id := range cfg.ExemptUserIDs {
		exempt[id] = struct{}{}
	}
	rt := &antiDistillRuntime{cfg: cfg, custom: custom, exempt: exempt, loadedAt: s.now()}
	s.runtime.Store(rt)
	return rt, nil
}

// ---------- 前置检查（选号之前，同步） ----------

// Check 在选号前执行。返回 nil 或 Blocked=false 表示放行。
// 规则命中后的日志、积分、邮件、暂停、扣款都在后台执行，不增加请求延迟。
func (s *AntiDistillService) Check(ctx context.Context, c *gin.Context, input AntiDistillCheckInput) *AntiDistillDecision {
	if s == nil || s.settingRepo == nil {
		return nil
	}
	rt, err := s.loadRuntime(ctx, false)
	if err != nil || rt == nil || !rt.cfg.appliesTo(input.Platform, input.GroupID) {
		return nil
	}
	cfg := rt.cfg
	s.checked.Add(1)

	// ① 暂停中的用户直接拒绝（不计分、不落日志，避免刷屏）
	if input.UserID > 0 && s.store != nil {
		if until, ok, err := s.store.GetSuspension(ctx, input.UserID); err == nil && ok {
			remaining := until.Sub(s.now())
			if remaining > 0 {
				s.blocked.Add(1)
				minutes := int((remaining + time.Minute - 1) / time.Minute)
				return &AntiDistillDecision{
					Blocked: true, StatusCode: http.StatusTooManyRequests, ErrorType: "rate_limit_error",
					Message: fmt.Sprintf("账户因多次命中模型使用政策风险规则已被临时暂停，请约 %d 分钟后重试（截止 %s）", minutes, until.Format("2006-01-02 15:04 MST")),
					Rule:    "suspended", RetryAfter: remaining, Suspended: true,
				}
			}
		}
	}

	system, lastUser := ExtractAntiDistillPromptText(input.Protocol, input.Body)
	fingerprint := AntiDistillFingerprint(lastUser)
	if c != nil {
		c.Set(antiDistillRequestStateCtxKey, &antiDistillRequestState{
			svc: s, input: stripAntiDistillBody(input), fingerprint: fingerprint, excerpt: trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes),
		})
	}

	// ② 参数规则：上游必然拒绝，本地拦截只是不占用账号，observe 模式下也执行
	if cfg.BlockInvalidParams {
		if finding := DetectAntiDistillParams(input.Protocol, input.Body); finding != nil {
			points := 0
			if finding.Points {
				points = cfg.PointsParam
			}
			s.recordAsync(cfg, input, AntiDistillActionParamBlock, finding.Rule, points, finding.Detail, "")
			s.blocked.Add(1)
			return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusBadRequest, ErrorType: "invalid_request_error", Message: finding.ClientMessage, Rule: finding.Rule}
		}
	}

	enforce := cfg.Mode == AntiDistillModeEnforce

	// ③ 上游已判定违规的提示词指纹重放
	if cfg.FingerprintEnabled && fingerprint != "" && s.store != nil {
		if hit, err := s.store.HasFingerprint(ctx, fingerprint); err == nil && hit {
			if enforce {
				s.recordAsync(cfg, input, AntiDistillActionFingerprintBlock, AntiDistillRuleFingerprint, cfg.PointsFingerprint, "fingerprint="+fingerprint, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
				s.blocked.Add(1)
				return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: AntiDistillRuleFingerprint, Fingerprint: fingerprint}
			}
			s.recordAsync(cfg, input, AntiDistillActionPromptObserve, AntiDistillRuleFingerprint, 0, "fingerprint="+fingerprint, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
		}
	}

	// ④ 提示词规则（只扫 system 与最后一条 user 文本）
	if cfg.PromptRulesEnabled {
		finding := matchAntiDistillPrompt(lastUser, rt.custom)
		if finding == nil {
			finding = matchAntiDistillPrompt(system, rt.custom)
		}
		if finding != nil {
			detail := "rule=" + finding.Rule + " match=" + finding.Match
			excerpt := trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes)
			if enforce {
				s.recordAsync(cfg, input, AntiDistillActionPromptBlock, finding.Rule, cfg.PointsPrompt, detail, excerpt)
				s.blocked.Add(1)
				return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: finding.Rule}
			}
			s.recordAsync(cfg, input, AntiDistillActionPromptObserve, finding.Rule, 0, detail, excerpt)
		}
	}
	return nil
}

func stripAntiDistillBody(in AntiDistillCheckInput) AntiDistillCheckInput {
	in.Body = nil
	return in
}

// NotifyAntiDistillUpstreamRefusal 在上游返回错误时调用：若是 Anthropic 的逆向/推理提取拦截，
// 记为“确认违规”，并把该提示词指纹加入重放拦截库（同一提示词最多只打到上游一次）。
func NotifyAntiDistillUpstreamRefusal(c *gin.Context, statusCode int, upstreamMessage string) {
	if c == nil || !IsAnthropicDistillationRefusal(upstreamMessage) {
		return
	}
	raw, ok := c.Get(antiDistillRequestStateCtxKey)
	if !ok {
		return
	}
	state, ok := raw.(*antiDistillRequestState)
	if !ok || state == nil || state.svc == nil {
		return
	}
	if _, dup := c.Get(antiDistillRequestStateCtxKey + ".refusal_recorded"); dup {
		return
	}
	c.Set(antiDistillRequestStateCtxKey+".refusal_recorded", true)
	state.svc.RecordUpstreamRefusal(state, statusCode, upstreamMessage)
}

func (s *AntiDistillService) RecordUpstreamRefusal(state *antiDistillRequestState, statusCode int, upstreamMessage string) {
	if s == nil || state == nil {
		return
	}
	rt := s.runtime.Load()
	if rt == nil {
		return
	}
	cfg := rt.cfg
	detail := fmt.Sprintf("upstream_status=%d message=%s", statusCode, trimAntiDistillRunes(strings.TrimSpace(upstreamMessage), 400))
	if state.fingerprint != "" {
		detail += " fingerprint=" + state.fingerprint
	}
	input := state.input
	fingerprint := state.fingerprint
	ttl := time.Duration(cfg.FingerprintTTLDays) * 24 * time.Hour
	s.goAsync(func(ctx context.Context) {
		if cfg.FingerprintEnabled && fingerprint != "" && s.store != nil {
			if err := s.store.AddFingerprint(ctx, fingerprint, ttl); err != nil {
				slog.Warn("anti_distill.add_fingerprint_failed", "error", err)
			}
		}
		s.record(ctx, cfg, input, AntiDistillActionUpstreamRefusal, AntiDistillRuleUpstreamRefusal, cfg.PointsUpstreamRefusal, detail, state.excerpt)
	})
}

// ---------- 记录与分级处置 ----------

func (s *AntiDistillService) recordAsync(cfg *AntiDistillConfig, input AntiDistillCheckInput, action, rule string, points int, detail, excerpt string) {
	input = stripAntiDistillBody(input)
	s.goAsync(func(ctx context.Context) {
		s.record(ctx, cfg, input, action, rule, points, detail, excerpt)
	})
}

func (s *AntiDistillService) record(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, action, rule string, points int, detail, excerpt string) {
	log := s.newLog(input, action, rule, points > 0, detail, excerpt)
	if s.logRepo != nil {
		if err := s.logRepo.CreateLog(ctx, log); err != nil {
			slog.Warn("anti_distill.create_log_failed", "request_id", input.RequestID, "action", action, "error", err)
		}
	}
	slog.Info("anti_distill.hit", "request_id", input.RequestID, "user_id", input.UserID, "api_key_id", input.APIKeyID,
		"group_id", contentModerationLogGroupID(input.GroupID), "action", action, "rule", rule, "points", points)
	if points <= 0 || input.UserID <= 0 || s.store == nil || cfg.Mode != AntiDistillModeEnforce {
		return
	}
	member := input.RequestID
	if member == "" {
		member = uuid.NewString()
	}
	total, err := s.store.AddPoints(ctx, input.UserID, member+":"+action, points, s.now(), antiDistillPointsWindow)
	if err != nil {
		slog.Warn("anti_distill.add_points_failed", "user_id", input.UserID, "error", err)
		return
	}
	s.escalate(ctx, cfg, input, total)
}

func (s *AntiDistillService) newLog(input AntiDistillCheckInput, action, rule string, flagged bool, detail, excerpt string) *ContentModerationLog {
	var userID, apiKeyID *int64
	if input.UserID > 0 {
		v := input.UserID
		userID = &v
	}
	if input.APIKeyID > 0 {
		v := input.APIKeyID
		apiKeyID = &v
	}
	score := 0.0
	if flagged {
		score = 1.0
	}
	return &ContentModerationLog{
		RequestID: input.RequestID, UserID: userID, UserEmail: input.UserEmail, APIKeyID: apiKeyID, APIKeyName: input.APIKeyName,
		GroupID: cloneInt64Ptr(input.GroupID), GroupName: input.GroupName, Endpoint: input.Endpoint, Provider: input.Platform,
		Model: input.Model, Mode: antiDistillLogMode, Action: action, Flagged: flagged, HighestCategory: AntiDistillCategory,
		HighestScore: score, MatchedKeyword: trimAntiDistillRunes(rule, 120), CategoryScores: map[string]float64{AntiDistillCategory: score},
		ThresholdSnapshot: map[string]float64{}, InputExcerpt: redactContentModerationSecrets(excerpt),
		Error: trimAntiDistillRunes(redactAntiDistillDetail(detail), 2000), CreatedAt: s.now(),
	}
}

// escalate 按 24 小时积分与 7 天暂停次数决定处置等级。
func (s *AntiDistillService) escalate(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total int) {
	if !cfg.PenaltiesEnabled || total < cfg.WarnPoints {
		return
	}
	if s.isExempt(ctx, input.UserID) {
		slog.Info("anti_distill.penalty_skipped_exempt", "user_id", input.UserID, "points", total)
		return
	}
	suspensions, err := s.store.SuspensionCount(ctx, input.UserID, antiDistillSuspendHistoryTTL)
	if err != nil {
		slog.Warn("anti_distill.suspension_count_failed", "user_id", input.UserID, "error", err)
	}
	switch {
	case total >= cfg.ChargePoints || suspensions >= cfg.ChargeAfterSuspend:
		s.applyCharge(ctx, cfg, input, total, suspensions)
	case total >= cfg.SuspendPoints:
		s.applySuspend(ctx, cfg, input, total, suspensions)
	default:
		s.applyWarn(ctx, cfg, input, total)
	}
}

func (s *AntiDistillService) isExempt(ctx context.Context, userID int64) bool {
	rt := s.runtime.Load()
	if rt != nil {
		if _, ok := rt.exempt[userID]; ok {
			return true
		}
	}
	if rt != nil && rt.cfg.ExemptAdmins && s.userRepo != nil {
		if user, err := s.userRepo.GetByID(ctx, userID); err == nil && user != nil && user.IsAdmin() {
			return true
		}
	}
	return false
}

func (s *AntiDistillService) applyWarn(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total int) {
	ok, err := s.store.TryCooldown(ctx, fmt.Sprintf("warn:%d", input.UserID), time.Duration(cfg.EmailCooldownHours)*time.Hour)
	if err != nil || !ok {
		return
	}
	s.recordPenalty(ctx, input, AntiDistillLevelWarn, fmt.Sprintf("level=warn points_24h=%d", total))
	s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelWarn, total, time.Time{}, 0)
}

func (s *AntiDistillService) applySuspend(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total, suspensions int) {
	if until, ok, err := s.store.GetSuspension(ctx, input.UserID); err == nil && ok && until.After(s.now()) {
		return // 暂停中不叠加
	}
	idx := suspensions
	if idx >= len(cfg.SuspendMinutes) {
		idx = len(cfg.SuspendMinutes) - 1
	}
	until := s.now().Add(time.Duration(cfg.SuspendMinutes[idx]) * time.Minute)
	count, err := s.store.Suspend(ctx, input.UserID, until, antiDistillSuspendHistoryTTL)
	if err != nil {
		slog.Warn("anti_distill.suspend_failed", "user_id", input.UserID, "error", err)
		return
	}
	s.recordPenalty(ctx, input, AntiDistillLevelSuspend, fmt.Sprintf("level=suspend minutes=%d until=%s points_24h=%d suspensions_7d=%d", cfg.SuspendMinutes[idx], until.Format(time.RFC3339), total, count))
	s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelSuspend, total, until, 0)
}

func (s *AntiDistillService) applyCharge(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total, suspensions int) {
	if !cfg.ChargeEnabled || cfg.ChargeAmount <= 0 || s.userRepo == nil {
		// 未开启扣款时按最长暂停处理
		longest := *cfg
		longest.SuspendMinutes = []int{cfg.SuspendMinutes[len(cfg.SuspendMinutes)-1]}
		s.applySuspend(ctx, &longest, input, total, 0)
		return
	}
	ok, err := s.store.TryCooldown(ctx, fmt.Sprintf("charge:%d", input.UserID), antiDistillChargeCooldown)
	if err != nil || !ok {
		s.applySuspend(ctx, cfg, input, total, suspensions)
		return
	}
	var deducted float64
	repo, ok := s.userRepo.(availableBalanceDeductor)
	if !ok {
		err = errors.New("user repository does not support available balance deduction")
	} else {
		// 只扣到 0 为止，不制造欠费
		deducted, err = repo.DeductAvailableBalance(ctx, input.UserID, cfg.ChargeAmount)
	}
	if err != nil {
		slog.Warn("anti_distill.charge_failed", "user_id", input.UserID, "error", err)
		deducted = 0
	}
	if deducted > 0 {
		s.afterBalanceChange(ctx, input.UserID, deducted, input.RequestID)
	}
	until := s.now().Add(time.Duration(cfg.ChargeSuspendHours) * time.Hour)
	if _, err := s.store.Suspend(ctx, input.UserID, until, antiDistillSuspendHistoryTTL); err != nil {
		slog.Warn("anti_distill.charge_suspend_failed", "user_id", input.UserID, "error", err)
	}
	s.recordPenalty(ctx, input, AntiDistillLevelCharge, fmt.Sprintf("level=charge amount=%.2f deducted=%.2f until=%s points_24h=%d suspensions_7d=%d", cfg.ChargeAmount, deducted, until.Format(time.RFC3339), total, suspensions))
	s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelCharge, total, until, deducted)
}

func (s *AntiDistillService) afterBalanceChange(ctx context.Context, userID int64, deducted float64, requestID string) {
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if s.billingCache != nil {
		if err := s.billingCache.InvalidateUserBalance(ctx, userID); err != nil {
			slog.Warn("anti_distill.invalidate_balance_failed", "user_id", userID, "error", err)
		}
	}
	if s.redeemRepo == nil {
		return
	}
	code, err := GenerateRedeemCode()
	if err != nil {
		return
	}
	now := s.now()
	uid := userID
	record := &RedeemCode{
		Code: code, Type: AdjustmentTypeAdminBalance, Value: -deducted, Status: StatusUsed, UsedBy: &uid, UsedAt: &now,
		Notes: "防蒸馏违约金：多次命中模型使用政策风险规则（请求号 " + requestID + "）",
	}
	if err := s.redeemRepo.Create(ctx, record); err != nil {
		slog.Warn("anti_distill.charge_ledger_failed", "user_id", userID, "error", err)
	}
}

func (s *AntiDistillService) recordPenalty(ctx context.Context, input AntiDistillCheckInput, level, detail string) {
	slog.Warn("anti_distill.penalty", "user_id", input.UserID, "level", level, "detail", detail)
	if s.logRepo == nil {
		return
	}
	log := s.newLog(input, AntiDistillActionPenalty, level, false, detail, "")
	if err := s.logRepo.CreateLog(ctx, log); err != nil {
		slog.Warn("anti_distill.penalty_log_failed", "user_id", input.UserID, "error", err)
	}
}

// ---------- 邮件 ----------

func (s *AntiDistillService) sendPenaltyEmail(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, level string, total int, until time.Time, deducted float64) {
	if !cfg.EmailEnabled || s.emailService == nil || strings.TrimSpace(input.UserEmail) == "" {
		return
	}
	site := "Sub2API"
	if s.settingRepo != nil {
		if name, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(name) != "" {
			site = strings.TrimSpace(name)
		}
	}
	requestIDs := s.recentRequestIDs(ctx, input.UserID, 20)
	subject, body := buildAntiDistillEmail(site, level, input, total, until, deducted, requestIDs, cfg)
	if err := s.emailService.SendEmail(ctx, input.UserEmail, subject, body); err != nil {
		slog.Warn("anti_distill.email_failed", "user_id", input.UserID, "level", level, "error", err)
	}
}

func (s *AntiDistillService) recentRequestIDs(ctx context.Context, userID int64, limit int) []string {
	if s.store == nil || userID <= 0 {
		return nil
	}
	members, err := s.store.RecentMembers(ctx, userID, s.now().Add(-antiDistillPointsWindow), limit)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(members))
	for _, m := range members {
		if i := strings.LastIndex(m, ":"); i > 0 {
			m = m[:i]
		}
		if m != "" {
			out = append(out, m)
		}
	}
	return out
}

func buildAntiDistillEmail(site, level string, input AntiDistillCheckInput, total int, until time.Time, deducted float64, requestIDs []string, cfg *AntiDistillConfig) (string, string) {
	esc := html.EscapeString
	var title, action string
	switch level {
	case AntiDistillLevelSuspend:
		title = "服务已临时暂停"
		action = fmt.Sprintf("您的账户 Claude 分组服务已暂停至 <b>%s</b>。", esc(until.Format("2006-01-02 15:04 MST")))
	case AntiDistillLevelCharge:
		title = "违约金扣除与服务暂停"
		action = fmt.Sprintf("根据服务协议，已从账户余额扣除违约金 <b>%.2f</b>，并暂停 Claude 分组服务至 <b>%s</b>，转人工复核。", deducted, esc(until.Format("2006-01-02 15:04 MST")))
	default:
		title = "风险提醒"
		action = "本次仅为提醒，服务未受影响。"
	}
	subject := fmt.Sprintf("[%s] 防蒸馏%s / Anti-distillation notice", sanitizeEmailHeader(site), title)
	var ids strings.Builder
	for _, id := range requestIDs {
		ids.WriteString("<li><code>" + esc(id) + "</code></li>")
	}
	if ids.Len() == 0 && input.RequestID != "" {
		ids.WriteString("<li><code>" + esc(input.RequestID) + "</code></li>")
	}
	body := fmt.Sprintf(`<div style="font-family:Arial,sans-serif;font-size:14px;line-height:1.6">
<p>您好，</p>
<p>您的账户 <b>%s</b> 在过去 24 小时内的请求多次命中模型使用政策风险规则（提取模型推理过程 / 蒸馏模型输出 / 被上游判定为逆向复制模型输出），累计风险积分 <b>%d</b>。</p>
<p>%s</p>
<p>涉及的请求号：</p><ul>%s</ul>
<p>本服务禁止将模型用于蒸馏、提取推理过程或批量生成训练数据。继续命中将依次触发：警告 → 暂停服务（%d 分起递增）→ 扣除违约金 → 封禁账号。</p>
<p>如有疑问，请直接回复本邮件申诉。</p>
<p>— %s</p></div>`,
		esc(input.UserEmail), total, action, ids.String(), cfg.SuspendMinutes[0], esc(site))
	return subject, body
}

// ---------- 管理接口 ----------

type AntiDistillStatus struct {
	Config     *AntiDistillConfig      `json:"config"`
	Checked    int64                   `json:"checked"`
	Blocked    int64                   `json:"blocked"`
	Suspended  []AntiDistillSuspension `json:"suspended"`
	StoreReady bool                    `json:"store_ready"`
}

func (s *AntiDistillService) Status(ctx context.Context) (*AntiDistillStatus, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, err
	}
	out := &AntiDistillStatus{Config: cfg, Checked: s.checked.Load(), Blocked: s.blocked.Load(), StoreReady: s.store != nil, Suspended: []AntiDistillSuspension{}}
	if s.store == nil {
		return out, nil
	}
	list, err := s.store.ListSuspended(ctx, s.now())
	if err != nil {
		return nil, err
	}
	for i := range list {
		if s.userRepo != nil {
			if u, err := s.userRepo.GetByID(ctx, list[i].UserID); err == nil && u != nil {
				list[i].Email = u.Email
			}
		}
		if pts, err := s.store.AddPoints(ctx, list[i].UserID, "", 0, s.now(), antiDistillPointsWindow); err == nil {
			list[i].Points = pts
		}
	}
	out.Suspended = list
	return out, nil
}

// ReleaseUser 解除暂停并清零积分（管理员复核后使用）。
func (s *AntiDistillService) ReleaseUser(ctx context.Context, userID int64) error {
	if s.store == nil {
		return errors.New("anti distill store unavailable")
	}
	if err := s.store.Unsuspend(ctx, userID); err != nil {
		return err
	}
	return s.store.ResetPoints(ctx, userID)
}

func (s *AntiDistillService) DeleteFingerprint(ctx context.Context, fingerprint string) (bool, error) {
	if s.store == nil {
		return false, errors.New("anti distill store unavailable")
	}
	return s.store.DeleteFingerprint(ctx, strings.TrimSpace(fingerprint))
}

// SetAntiDistillService 由 wire 在构造防蒸馏服务时注入，网关通过内容审核服务拿到它，
// 避免改动众多网关 Handler 的构造参数。
func (s *ContentModerationService) SetAntiDistillService(svc *AntiDistillService) {
	if s != nil {
		s.antiDistill.Store(svc)
	}
}

// AntiDistill 返回防蒸馏服务；未注入时为 nil。
func (s *ContentModerationService) AntiDistill() *AntiDistillService {
	if s == nil {
		return nil
	}
	return s.antiDistill.Load()
}

// redactAntiDistillDetail 只脱敏上游/用户可控部分；末尾的 fingerprint=<sha256> 由本服务生成，
// 需要原样保留，管理员才能据此删除误判指纹。
func redactAntiDistillDetail(detail string) string {
	marker := "fingerprint="
	i := strings.LastIndex(detail, marker)
	if i < 0 {
		return redactContentModerationSecrets(detail)
	}
	fp := detail[i+len(marker):]
	if len(fp) != 64 || strings.Trim(fp, "0123456789abcdef") != "" {
		return redactContentModerationSecrets(detail)
	}
	return redactContentModerationSecrets(detail[:i]) + detail[i:]
}
