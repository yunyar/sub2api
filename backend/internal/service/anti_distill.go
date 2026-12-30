package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math/rand/v2"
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
	AntiDistillActionParamObserve     = "distill_param_observe"
	AntiDistillActionFingerprintBlock = "distill_fp_block"
	AntiDistillActionUpstreamRefusal  = "distill_upstream_refusal"
	AntiDistillActionPenalty          = "distill_penalty"
	AntiDistillCategory               = "distillation"
	antiDistillLogMode                = "anti_distill"

	AntiDistillLevelWarn    = "warn"
	AntiDistillLevelSuspend = "suspend"
	AntiDistillLevelCharge  = "charge"
	// AntiDistillLevelDeviceSuspend 只暂停单个终端（device_id），不影响同一用户下的其他终端。
	AntiDistillLevelDeviceSuspend = "device_suspend"

	antiDistillConfigTTL          = 15 * time.Second
	antiDistillHistoryEmail       = "email"
	antiDistillHistoryCharge      = "charge"
	antiDistillHistoryWarn        = "warn"
	antiDistillSideEffectTimeout  = 20 * time.Second
	antiDistillRequestStateCtxKey = "sub2api.anti_distill.request_state"
)

// AntiDistillConfig 防蒸馏配置。只作用于 Claude（anthropic 平台）分组。
// 处置分三档，管理员可分别开关并调整阈值：邮件提醒 → 暂停服务 → 扣除违约金。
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

	// 逐条请求风险打分：达到 RiskObserveScore 记观察记录；RiskBlockScore>0 且 enforce 时达到即拦截。
	RiskEnabled       bool                   `json:"risk_enabled"`
	RiskObserveScore  int                    `json:"risk_observe_score"`
	RiskBlockScore    int                    `json:"risk_block_score"`
	RiskWindowMinutes int                    `json:"risk_window_minutes"`
	RiskTemplateMin   int                    `json:"risk_template_min"`
	RiskDuplicateMin  int                    `json:"risk_duplicate_min"`
	RiskWeights       AntiDistillRiskWeights `json:"risk_weights"`
	PointsRisk        int                    `json:"points_risk"`

	// TypeSafe Jev 复核（默认关闭）：本地分数在 [JevMinScore, JevMaxScore] 的请求异步复核，
	// 概率映射为 ±JevAdjust 分；受全局日限额与单模板日限额约束。
	JevEnabled          bool `json:"jev_enabled"`
	JevMinScore         int  `json:"jev_min_score"`
	JevMaxScore         int  `json:"jev_max_score"`
	JevAdjust           int  `json:"jev_adjust"`
	JevDailyLimit       int  `json:"jev_daily_limit"`
	JevPerTemplateLimit int  `json:"jev_per_template_limit"`
	// JevSamplePercent 是复核区间内的请求交给 Jev 的抽查比例（0-100，默认 100 即全部复核）。
	// 想覆盖更多流量时可同时放宽复核区间（例如最低分设为 0），再用比例控制调用量。
	// 扣分前复核（JevPenaltyReview）不受此比例影响，始终 100%。
	JevSamplePercent int `json:"jev_sample_percent"`
	// JevPenaltyReview 开启后，命中提示词规则、指纹重放、风险分拦截或上游拒答、准备计违规积分的请求
	// 全部（不受日限额与模板抽查限制）先交给 Jev 复核：概率低于 JevPenaltyMinProb% 时只记录不计分。
	// 拦截本身不受影响；Jev 不可用时按原规则计分。
	JevPenaltyReview  bool `json:"jev_penalty_review"`
	JevPenaltyMinProb int  `json:"jev_penalty_min_prob"`

	// 积分：每类命中加多少分，以及累计窗口（小时）。
	PointsParam           int `json:"points_param"`
	PointsPrompt          int `json:"points_prompt"`
	PointsFingerprint     int `json:"points_fingerprint"`
	PointsUpstreamRefusal int `json:"points_upstream_refusal"`
	// SafeguardLearningEnabled 开启后，上游 Safeguard（cyber/bio 等）拦截的提问也学习指纹与近似签名、计积分并冷却终端。
	SafeguardLearningEnabled bool `json:"safeguard_learning_enabled"`
	// PointsSafeguard 上游 Safeguard 拦截一次计的积分。
	PointsSafeguard int `json:"points_safeguard"`
	// FrontierLearningEnabled 开启后，官方“可能加速前沿 AI 开发”拒答的提问学习指纹与近似签名，重发直接拦截。
	FrontierLearningEnabled bool `json:"frontier_learning_enabled"`
	// FrontierPenaltyEnabled 控制这类拒答（以及命中其指纹的重发）是否计积分；关闭时只拦截、只记录。
	// 默认关闭：这类请求多数没有可信终端标识，积分会记到整个用户（中转下游）账号上，由管理员决定是否打开。
	FrontierPenaltyEnabled bool `json:"frontier_penalty_enabled"`
	// PointsFrontier 前沿 AI 开发拒答一次计的积分。
	PointsFrontier    int `json:"points_frontier"`
	PointsWindowHours int `json:"points_window_hours"`

	// BreakerEnabled 同源熔断：同一套模板在 BreakerHours 内被官方判定蒸馏 / 前沿 AI 开发达到 BreakerThreshold 次（不同提问），
	// 整套模板停用 BreakerHours 小时。
	BreakerEnabled   bool `json:"breaker_enabled"`
	BreakerThreshold int  `json:"breaker_threshold"`
	BreakerHours     int  `json:"breaker_hours"`

	PenaltiesEnabled bool `json:"penalties_enabled"`

	// 邮件：积分达到 WarnPoints 即发提醒（设为 1 表示首次命中就发）；EmailMaxPerHour 限制每个用户每小时最多收到几封。
	EmailEnabled    bool `json:"email_enabled"`
	WarnPoints      int  `json:"warn_points"`
	EmailMaxPerHour int  `json:"email_max_per_hour"`
	EmailOnSuspend  bool `json:"email_on_suspend"`
	EmailOnCharge   bool `json:"email_on_charge"`

	// 暂停：积分达到 SuspendPoints 触发；时长按 SuspendHistoryDays 内第 N 次暂停取 SuspendMinutes[N-1]，超出取最后一档。
	SuspendEnabled          bool  `json:"suspend_enabled"`
	SuspendPoints           int   `json:"suspend_points"`
	SuspendMinutes          []int `json:"suspend_minutes"`
	SuspendHistoryDays      int   `json:"suspend_history_days"`
	SuspendStack            bool  `json:"suspend_stack"`              // 暂停期间再次触发时在剩余时长上叠加
	ResetPointsAfterSuspend bool  `json:"reset_points_after_suspend"` // 暂停后清零积分（重新累计）

	// 扣款：积分达到 ChargePoints，或 SuspendHistoryDays 内暂停次数达到 ChargeAfterSuspend（0 表示不按次数触发）。
	// ChargeMode=fixed 每次扣 ChargeAmount；ladder 按 ChargeHistoryDays 内第 N 次扣款取 ChargeLadder[N-1]。
	// 未开启扣款时达到扣款条件按暂停阶梯最后一档处理。
	ChargeEnabled          bool      `json:"charge_enabled"`
	ChargePoints           int       `json:"charge_points"`
	ChargeAfterSuspend     int       `json:"charge_after_suspensions"`
	ChargeMode             string    `json:"charge_mode"`
	ChargeAmount           float64   `json:"charge_amount"`
	ChargeLadder           []float64 `json:"charge_ladder"`
	ChargeHistoryDays      int       `json:"charge_history_days"`
	ChargeCooldownHours    int       `json:"charge_cooldown_hours"`
	ChargeSuspendHours     int       `json:"charge_suspend_hours"` // 0 表示扣款后不额外暂停
	ResetPointsAfterCharge bool      `json:"reset_points_after_charge"`

	// DevicePenaltyEnabled 开启后，带可信 Claude Code 终端标识（device_id 且 billing 头指纹正确）的请求
	// 积分按终端累计，达到 SuspendPoints 只暂停该终端，不暂停、不扣款、不邮件通知整个用户（下游中转）。
	// 没有终端标识或冒充 Claude Code 的请求仍按用户处置。
	DevicePenaltyEnabled bool `json:"device_penalty_enabled"`
	// 终端冷却（需开启按终端处置）：同一可信终端在 DeviceCooldownWindowMinutes 内有 DeviceCooldownStrikes 个
	// 不同提示词被拦截，暂停该终端 DeviceCooldownMinutes 分钟；0 表示关闭。上游拒答一次即冷却（DeviceCooldownOnRefusal）。
	DeviceCooldownStrikes       int  `json:"device_cooldown_strikes"`
	DeviceCooldownWindowMinutes int  `json:"device_cooldown_window_minutes"`
	DeviceCooldownMinutes       int  `json:"device_cooldown_minutes"`
	DeviceCooldownOnRefusal     bool `json:"device_cooldown_on_refusal"`

	// RefusalSimilarityEnabled 开启后，上游拒答过的提示词按近似匹配拦截重发（改几个字也能认出），不只是精确指纹。
	RefusalSimilarityEnabled bool `json:"refusal_similarity_enabled"`
	// JevFlagPenalty：只凭 Jev 判定达到拦截线（distill_risk_jev_flag）时是否计违规积分。默认否：只记录。
	JevFlagPenalty bool `json:"jev_flag_penalty"`
	// RiskModelFanoutMin：同一模板 / 同一题型在窗口内分发到多少个不同模型时计“同题多模型”特征；0 表示关闭。
	RiskModelFanoutMin int `json:"risk_model_fanout_min"`

	ExemptAdmins  bool    `json:"exempt_admins"`
	ExemptUserIDs []int64 `json:"exempt_user_ids"`
}

const (
	AntiDistillChargeModeFixed  = "fixed"
	AntiDistillChargeModeLadder = "ladder"
)

func DefaultAntiDistillConfig() *AntiDistillConfig {
	return &AntiDistillConfig{
		Enabled:                     true,
		Mode:                        AntiDistillModeEnforce,
		BlockInvalidParams:          true,
		PromptRulesEnabled:          true,
		FingerprintEnabled:          true,
		FingerprintTTLDays:          30,
		BlockMessage:                "请求命中模型使用政策风险规则（禁止提取模型推理过程或蒸馏模型输出），已被拦截",
		RiskEnabled:                 true,
		RiskObserveScore:            60,
		RiskWindowMinutes:           60,
		RiskTemplateMin:             20,
		RiskDuplicateMin:            3,
		RiskWeights:                 DefaultAntiDistillRiskWeights(),
		PointsRisk:                  2,
		JevMinScore:                 45,
		JevMaxScore:                 85,
		JevAdjust:                   20,
		JevDailyLimit:               2000,
		JevPerTemplateLimit:         3,
		JevPenaltyReview:            true,
		JevPenaltyMinProb:           50,
		JevSamplePercent:            100,
		DevicePenaltyEnabled:        true,
		DeviceCooldownStrikes:       2,
		DeviceCooldownWindowMinutes: 60,
		DeviceCooldownMinutes:       30,
		DeviceCooldownOnRefusal:     true,
		RefusalSimilarityEnabled:    true,
		RiskModelFanoutMin:          4,
		PointsParam:                 1,
		PointsPrompt:                2,
		PointsFingerprint:           2,
		PointsUpstreamRefusal:       3,
		SafeguardLearningEnabled:    true,
		PointsSafeguard:             2,
		FrontierLearningEnabled:     true,
		PointsFrontier:              3,
		BreakerEnabled:              true,
		BreakerThreshold:            2,
		BreakerHours:                24,
		PointsWindowHours:           24,
		PenaltiesEnabled:            true,
		EmailEnabled:                true,
		WarnPoints:                  3,
		EmailMaxPerHour:             1,
		EmailOnSuspend:              true,
		EmailOnCharge:               true,
		SuspendEnabled:              true,
		SuspendPoints:               8,
		SuspendMinutes:              []int{10, 30, 60},
		SuspendHistoryDays:          7,
		ChargeEnabled:               false,
		ChargePoints:                15,
		ChargeAfterSuspend:          3,
		ChargeMode:                  AntiDistillChargeModeFixed,
		ChargeAmount:                50,
		ChargeLadder:                []float64{50, 100, 200},
		ChargeHistoryDays:           30,
		ChargeCooldownHours:         24,
		ChargeSuspendHours:          24,
		ResetPointsAfterCharge:      true,
		ExemptAdmins:                true,
	}
}

func clampAntiDistillInt(v *int, lo, hi int) {
	if *v < lo {
		*v = lo
	}
	if *v > hi {
		*v = hi
	}
}

func clampAntiDistillAmount(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100000 {
		return 100000
	}
	return v
}

func (cfg *AntiDistillConfig) normalize() {
	def := DefaultAntiDistillConfig()
	if cfg.Mode != AntiDistillModeObserve {
		cfg.Mode = AntiDistillModeEnforce
	}
	cfg.GroupIDs = normalizeInt64IDs(cfg.GroupIDs)
	clampAntiDistillInt(&cfg.RiskObserveScore, 1, 100)
	clampAntiDistillInt(&cfg.RiskBlockScore, 0, 100)
	clampAntiDistillInt(&cfg.RiskWindowMinutes, 5, 1440)
	clampAntiDistillInt(&cfg.RiskTemplateMin, 2, 100000)
	clampAntiDistillInt(&cfg.RiskDuplicateMin, 2, 10000)
	clampAntiDistillInt(&cfg.PointsRisk, 0, 100)
	cfg.RiskWeights.clamp()
	clampAntiDistillInt(&cfg.JevMinScore, 0, 100)
	clampAntiDistillInt(&cfg.JevMaxScore, cfg.JevMinScore, 100)
	clampAntiDistillInt(&cfg.JevAdjust, 0, 50)
	clampAntiDistillInt(&cfg.JevDailyLimit, 1, 1000000)
	clampAntiDistillInt(&cfg.JevPerTemplateLimit, 1, 1000)
	clampAntiDistillInt(&cfg.JevPenaltyMinProb, 0, 100)
	clampAntiDistillInt(&cfg.JevSamplePercent, 0, 100)
	clampAntiDistillInt(&cfg.DeviceCooldownStrikes, 0, 100)
	clampAntiDistillInt(&cfg.DeviceCooldownWindowMinutes, 5, 1440)
	clampAntiDistillInt(&cfg.DeviceCooldownMinutes, 1, 1440)
	clampAntiDistillInt(&cfg.RiskModelFanoutMin, 0, 100)
	cfg.ExemptUserIDs = normalizeInt64IDs(cfg.ExemptUserIDs)
	if cfg.FingerprintTTLDays <= 0 {
		cfg.FingerprintTTLDays = def.FingerprintTTLDays
	}
	clampAntiDistillInt(&cfg.FingerprintTTLDays, 1, 365)
	cfg.BlockMessage = strings.TrimSpace(cfg.BlockMessage)
	if cfg.BlockMessage == "" {
		cfg.BlockMessage = def.BlockMessage
	}
	clampAntiDistillInt(&cfg.PointsParam, 0, 100)
	clampAntiDistillInt(&cfg.PointsPrompt, 0, 100)
	clampAntiDistillInt(&cfg.PointsFingerprint, 0, 100)
	clampAntiDistillInt(&cfg.PointsUpstreamRefusal, 0, 100)
	clampAntiDistillInt(&cfg.PointsSafeguard, 0, 100)
	clampAntiDistillInt(&cfg.PointsFrontier, 0, 100)
	clampAntiDistillInt(&cfg.BreakerThreshold, 1, 100)
	clampAntiDistillInt(&cfg.BreakerHours, 1, 720)
	if cfg.PointsWindowHours <= 0 {
		cfg.PointsWindowHours = def.PointsWindowHours
	}
	clampAntiDistillInt(&cfg.PointsWindowHours, 1, 30*24)

	if cfg.WarnPoints <= 0 {
		cfg.WarnPoints = def.WarnPoints
	}
	clampAntiDistillInt(&cfg.WarnPoints, 1, 10000)
	if cfg.EmailMaxPerHour <= 0 {
		cfg.EmailMaxPerHour = def.EmailMaxPerHour
	}
	clampAntiDistillInt(&cfg.EmailMaxPerHour, 1, 60)

	if cfg.SuspendPoints <= 0 {
		cfg.SuspendPoints = def.SuspendPoints
	}
	clampAntiDistillInt(&cfg.SuspendPoints, 1, 10000)
	minutes := make([]int, 0, len(cfg.SuspendMinutes))
	for _, m := range cfg.SuspendMinutes {
		if m > 0 {
			clampAntiDistillInt(&m, 1, 30*24*60)
			minutes = append(minutes, m)
		}
		if len(minutes) == 20 {
			break
		}
	}
	if len(minutes) == 0 {
		minutes = def.SuspendMinutes
	}
	cfg.SuspendMinutes = minutes
	if cfg.SuspendHistoryDays <= 0 {
		cfg.SuspendHistoryDays = def.SuspendHistoryDays
	}
	clampAntiDistillInt(&cfg.SuspendHistoryDays, 1, 90)

	if cfg.ChargePoints <= 0 {
		cfg.ChargePoints = def.ChargePoints
	}
	clampAntiDistillInt(&cfg.ChargePoints, 1, 10000)
	clampAntiDistillInt(&cfg.ChargeAfterSuspend, 0, 100)
	if cfg.ChargeMode != AntiDistillChargeModeLadder {
		cfg.ChargeMode = AntiDistillChargeModeFixed
	}
	cfg.ChargeAmount = clampAntiDistillAmount(cfg.ChargeAmount)
	ladder := make([]float64, 0, len(cfg.ChargeLadder))
	for _, v := range cfg.ChargeLadder {
		if v > 0 {
			ladder = append(ladder, clampAntiDistillAmount(v))
		}
		if len(ladder) == 20 {
			break
		}
	}
	if len(ladder) == 0 {
		ladder = def.ChargeLadder
	}
	cfg.ChargeLadder = ladder
	if cfg.ChargeHistoryDays <= 0 {
		cfg.ChargeHistoryDays = def.ChargeHistoryDays
	}
	clampAntiDistillInt(&cfg.ChargeHistoryDays, 1, 365)
	if cfg.ChargeCooldownHours <= 0 {
		cfg.ChargeCooldownHours = def.ChargeCooldownHours
	}
	clampAntiDistillInt(&cfg.ChargeCooldownHours, 1, 30*24)
	clampAntiDistillInt(&cfg.ChargeSuspendHours, 0, 30*24)
}

func (cfg *AntiDistillConfig) pointsWindow() time.Duration {
	return time.Duration(cfg.PointsWindowHours) * time.Hour
}

func (cfg *AntiDistillConfig) suspendHistoryWindow() time.Duration {
	return time.Duration(cfg.SuspendHistoryDays) * 24 * time.Hour
}

func (cfg *AntiDistillConfig) chargeHistoryWindow() time.Duration {
	return time.Duration(cfg.ChargeHistoryDays) * 24 * time.Hour
}

// chargeAmountFor 返回第 n 次（从 1 开始）扣款的金额。
func (cfg *AntiDistillConfig) chargeAmountFor(n int) float64 {
	if cfg.ChargeMode != AntiDistillChargeModeLadder || len(cfg.ChargeLadder) == 0 {
		return cfg.ChargeAmount
	}
	if n < 1 {
		n = 1
	}
	if n > len(cfg.ChargeLadder) {
		n = len(cfg.ChargeLadder)
	}
	return cfg.ChargeLadder[n-1]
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
	// AddHistory 记录一次事件（邮件、扣款等）并返回窗口内次数（含本次）；HistoryCount 只读计数。
	AddHistory(ctx context.Context, kind string, userID int64, at time.Time, window time.Duration) (int, error)
	HistoryCount(ctx context.Context, kind string, userID int64, at time.Time, window time.Duration) (int, error)
	AddFingerprint(ctx context.Context, fingerprint string, ttl time.Duration) error
	HasFingerprint(ctx context.Context, fingerprint string) (bool, error)
	DeleteFingerprint(ctx context.Context, fingerprint string) (bool, error)
	// RiskCounters 在窗口内统计：同一模板下出现过多少个不同问题、同一问题出现了几次（按 scope 隔离）。
	RiskCounters(ctx context.Context, scope, templateHash, contentHash string, window time.Duration) (distinct int64, duplicate int64, err error)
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
	UserAgent  string
	Body       []byte
	// DeviceID 是 Claude 客户端 metadata.user_id 中的终端标识（无则为空），Check 内部填充。
	DeviceID string
	// deviceTrusted 表示 DeviceID 来自 billing 头指纹正确的 Claude Code 请求，可按终端处置。
	deviceTrusted bool
	// askFingerprint 是本次提问（最后一条 user 文本）的指纹：同一提问重发只计一次违规。
	askFingerprint string
	// jevDoc 是交给 Jev 的整段对话文档（Check 内构造，异步复核时请求体已被清空）。
	jevDoc string

	riskScore int // 风险打分记录专用：写入 highest_score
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
	// excerptFull 是截断到相似度计算上限的提问全文，上游拒答时用于记录近似匹配签名。
	excerptFull string
	// system 是截断后的 system 文本，上游拒答时用于扣分前 Jev 复核。
	system string
	// breakerKeys 是请求所属模板的标识，上游拒答时用于同源熔断计数。
	breakerKeys []string
}

type antiDistillRuntime struct {
	cfg       *AntiDistillConfig
	custom    []antiDistillPattern
	exempt    map[int64]struct{}
	terminals map[string][]AntiDistillTerminalBlock
	loadedAt  time.Time
}

type AntiDistillService struct {
	antiDistillTerminalState

	settingRepo          SettingRepository
	store                AntiDistillStore
	logRepo              ContentModerationRepository
	userRepo             UserRepository
	redeemRepo           RedeemCodeRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCache         *BillingCacheService
	emailService         *EmailService

	runtime     atomic.Pointer[antiDistillRuntime]
	refreshMu   sync.Mutex
	now         func() time.Time
	accountRepo AccountRepository
	// contentModeration 提供内容审计里配置的 TypeSafe 密钥，供 Jev 复核使用。
	contentModeration *ContentModerationService
	// jevEvaluate 调用 TypeSafe Jev 返回 0-1 概率，测试中替换。
	jevEvaluate func(ctx context.Context, state string) (float64, error)
	// randFloat 返回 [0,1) 随机数，用于 Jev 抽查比例；测试中替换。
	randFloat func() float64

	// goAsync 执行副作用（落日志、积分、邮件、暂停、扣款），测试中替换为同步执行。
	goAsync func(func(context.Context))

	checked     atomic.Int64
	blocked     atomic.Int64
	jevReviewed atomic.Int64
	// refusalSigs 缓存上游拒答提问签名（近似重发识别）。
	refusalSigs atomic.Pointer[antiDistillRefusalSigCache]
	// jevCache 缓存 Jev 判决（同一文档不重复调用）。
	jevCache antiDistillJevCache
	// stats 缓存尚未写入 Redis 的每日计数增量。
	stats antiDistillStatsBuffer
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
	accountRepo AccountRepository,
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
		accountRepo:          accountRepo,
		contentModeration:    contentModeration,
		now:                  time.Now,
		randFloat:            rand.Float64,
	}
	svc.jevEvaluate = svc.defaultJevEvaluate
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
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyAntiDistillConfig, SettingKeyCyberPolicyUserAllowlist, SettingKeyAntiDistillTerminalBlocklist})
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
	terminals, err := parseAntiDistillTerminalBlocklist(values[SettingKeyAntiDistillTerminalBlocklist])
	if err != nil {
		slog.Warn("anti_distill.terminal_blocklist_invalid", "error", err)
		terminals = nil
	}
	rt := &antiDistillRuntime{cfg: cfg, custom: custom, exempt: exempt, terminals: indexAntiDistillTerminals(terminals), loadedAt: s.now()}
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
	if err != nil || rt == nil {
		return nil
	}
	if input.DeviceID == "" && input.Protocol == ContentModerationProtocolAnthropicMessages {
		input.DeviceID = ExtractAntiDistillDeviceID(input.Body)
	}
	// ⓪ 终端黑名单：管理员手动封禁的终端，不受防蒸馏开关与分组范围影响。
	if decision := s.checkTerminalBlock(rt, input); decision != nil {
		return decision
	}
	if !rt.cfg.appliesTo(input.Platform, input.GroupID) {
		return nil
	}
	cfg := rt.cfg
	s.countChecked()
	if input.DeviceID != "" {
		input.deviceTrusted = !checkAntiDistillCCIdentity(input.Body, input.UserAgent).Forged
	}

	// ①a 暂停中的终端直接拒绝：只影响这一台终端，同一用户下的其他终端照常使用。
	if decision := s.checkDeviceSuspension(ctx, cfg, input); decision != nil {
		return decision
	}

	// ① 暂停中的用户直接拒绝（不计分、不落日志，避免刷屏）
	if input.UserID > 0 && s.store != nil {
		if until, ok, err := s.store.GetSuspension(ctx, input.UserID); err == nil && ok {
			remaining := until.Sub(s.now())
			if remaining > 0 {
				s.countBlocked()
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
	input.askFingerprint = fingerprint
	if cfg.JevEnabled {
		input.jevDoc = buildAntiDistillJevDocument(input.Protocol, input.Body, system, lastUser)
	}
	var breakerKeys []string
	if cfg.BreakerEnabled {
		breakerKeys = antiDistillBreakerKeys(input, system)
	}
	if c != nil {
		c.Set(antiDistillRequestStateCtxKey, &antiDistillRequestState{
			breakerKeys: breakerKeys,
			svc:         s, input: stripAntiDistillBody(input), fingerprint: fingerprint, excerpt: trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes),
			excerptFull: trimAntiDistillRunes(lastUser, antiDistillSimilarMaxRunes),
			system:      trimAntiDistillRunes(system, antiDistillJevSystemRunes),
		})
	}

	// ② 参数规则：上游必然拒绝，本地拦截只是不占用账号，observe 模式下也执行
	if cfg.BlockInvalidParams {
		if finding := DetectAntiDistillParams(input.Protocol, input.Body); finding != nil && finding.Observe {
			s.recordAsync(cfg, input, AntiDistillActionParamObserve, finding.Rule, 0, finding.Detail, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
		} else if finding != nil {
			points := 0
			if finding.Points {
				points = cfg.PointsParam
			}
			s.recordAsync(cfg, input, AntiDistillActionParamBlock, finding.Rule, points, finding.Detail, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
			s.countBlocked()
			return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusBadRequest, ErrorType: "invalid_request_error", Message: finding.ClientMessage, Rule: finding.Rule}
		}
	}

	enforce := cfg.Mode == AntiDistillModeEnforce

	// ③ 上游已判定违规的提示词指纹重放
	if cfg.FingerprintEnabled && fingerprint != "" && s.store != nil {
		if hit, err := s.store.HasFingerprint(ctx, fingerprint); err == nil && hit {
			if enforce {
				s.recordPenaltyAsync(cfg, input, AntiDistillActionFingerprintBlock, AntiDistillRuleFingerprint, s.replayPoints(ctx, cfg, fingerprint), "fingerprint="+fingerprint, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes), system, lastUser)
				s.countBlocked()
				return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: AntiDistillRuleFingerprint, Fingerprint: fingerprint}
			}
			s.recordAsync(cfg, input, AntiDistillActionPromptObserve, AntiDistillRuleFingerprint, 0, "fingerprint="+fingerprint, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
		} else if cfg.RefusalSimilarityEnabled {
			// ③b 近似重发：上游拒答过的提示词改几个字再发，按 MinHash / 二元组相似度认出。
			if score, source, ok := s.matchSimilarRefusal(ctx, lastUser); ok {
				detail := fmt.Sprintf("fingerprint=%s similar=%.2f", fingerprint, score)
				if enforce {
					s.recordPenaltyAsync(cfg, input, AntiDistillActionFingerprintBlock, AntiDistillRuleFingerprint, s.replayPoints(ctx, cfg, source), detail, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes), system, lastUser)
					s.countBlocked()
					return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: AntiDistillRuleFingerprint, Fingerprint: fingerprint}
				}
				s.recordAsync(cfg, input, AntiDistillActionPromptObserve, AntiDistillRuleFingerprint, 0, detail, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
			}
		}
	}

	// ③c 同源熔断：同一套模板已多次被官方拒答，换内容也不再放行。
	if key := s.openBreakerKey(ctx, breakerKeys); key != "" {
		excerpt := trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes)
		if enforce {
			s.recordAsync(cfg, input, AntiDistillActionFingerprintBlock, AntiDistillRuleTemplateBreaker, 0, "fingerprint="+key, excerpt)
			s.countBlocked()
			return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: AntiDistillRuleTemplateBreaker, Fingerprint: key}
		}
		s.recordAsync(cfg, input, AntiDistillActionPromptObserve, AntiDistillRuleTemplateBreaker, 0, "fingerprint="+key, excerpt)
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
				s.recordPenaltyAsync(cfg, input, AntiDistillActionPromptBlock, finding.Rule, cfg.PointsPrompt, detail, excerpt, system, lastUser)
				s.countBlocked()
				return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: finding.Rule}
			}
			s.recordAsync(cfg, input, AntiDistillActionPromptObserve, finding.Rule, 0, detail, excerpt)
		}
	}

	// ⑤ 逐条风险打分：只观察时异步计算（不增加延迟）；配置了拦截阈值时同步计算。
	// Claude Code 自己发出的附带请求（会话标题、auto 模式安全分类器、上下文压缩、WebFetch 摘要）只查上面的硬规则。
	if cfg.RiskEnabled && !isAntiDistillCCSideRequest(input.Body, input.UserAgent) {
		if enforce && cfg.RiskBlockScore > 0 {
			return s.assessRisk(ctx, cfg, input, system, lastUser)
		}
		features := extractAntiDistillRiskFeatures(input.Protocol, input.Body, system, lastUser, input.UserAgent)
		in := stripAntiDistillBody(input)
		s.goAsync(func(ctx context.Context) {
			s.finishRisk(ctx, cfg, in, features, system, lastUser, true)
		})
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
	archiveRefusedRequest(c, statusCode, AntiDistillRuleUpstreamRefusal, upstreamMessage)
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

// NotifyAntiDistillUpstreamSafeguard 在上游 Safeguard（cyber/bio/内容过滤）拦截时调用：
// 与逆向拒答一样学习该提问的指纹与近似签名、计积分并冷却终端，避免同一提问反复打到上游。
func NotifyAntiDistillUpstreamSafeguard(c *gin.Context, statusCode int, category, upstreamMessage string) {
	if c == nil {
		return
	}
	archiveRefusedRequest(c, statusCode, category, upstreamMessage)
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
	rt := state.svc.runtime.Load()
	if rt == nil {
		return
	}
	rule, points, learn := AntiDistillRuleUpstreamSafeguard, rt.cfg.PointsSafeguard, true
	if IsAnthropicFrontierRefusal(category, upstreamMessage) {
		// 前沿 AI 开发拒答：拦截（学习指纹）与扣分各有独立开关，不受 Safeguard 开关影响。
		rule, points, learn = AntiDistillRuleUpstreamFrontier, rt.cfg.frontierPoints(), rt.cfg.FrontierLearningEnabled
		if !learn && points <= 0 {
			return
		}
	} else if !rt.cfg.SafeguardLearningEnabled {
		return
	}
	c.Set(antiDistillRequestStateCtxKey+".refusal_recorded", true)
	if statusCode <= 0 {
		statusCode = http.StatusBadRequest
	}
	msg := strings.TrimSpace(upstreamMessage)
	if category = strings.TrimSpace(category); category != "" {
		msg = "[" + category + "] " + msg
	}
	state.svc.recordRefusal(state, rule, points, learn, statusCode, msg)
}

// NotifyAntiDistillClaudeRefusal 识别 HTTP 200 响应（JSON 或 SSE 帧）里的 stop_reason=refusal 并交给防蒸馏学习。
// 透传通道使用：只影响防蒸馏的拦截与积分，不写 cyber 标记，避免触发内容审核的违规计数与封号。
func NotifyAntiDistillClaudeRefusal(c *gin.Context, payload []byte) {
	hit, category, message := DetectClaudeRefusalPayload(payload)
	if !hit {
		return
	}
	if detail := category + " " + message; IsAnthropicDistillationRefusal(detail) {
		NotifyAntiDistillUpstreamRefusal(c, http.StatusOK, detail)
		return
	}
	NotifyAntiDistillUpstreamSafeguard(c, http.StatusOK, category, message)
}

func (cfg *AntiDistillConfig) frontierPoints() int {
	if !cfg.FrontierPenaltyEnabled {
		return 0
	}
	return cfg.PointsFrontier
}

// antiDistillFrontierMark 是指纹库里标记“该指纹来自前沿 AI 开发拒答”的键前缀。
const antiDistillFrontierMark = "frontier:"

// replayPoints 返回命中已学习指纹时的积分：来自前沿 AI 开发拒答且该类扣分已关闭时不计分。
func (s *AntiDistillService) replayPoints(ctx context.Context, cfg *AntiDistillConfig, fingerprint string) int {
	if cfg.FrontierPenaltyEnabled || fingerprint == "" {
		return cfg.PointsFingerprint
	}
	if frontier, err := s.store.HasFingerprint(ctx, antiDistillFrontierMark+fingerprint); err != nil || frontier {
		return 0
	}
	return cfg.PointsFingerprint
}

func (s *AntiDistillService) RecordUpstreamRefusal(state *antiDistillRequestState, statusCode int, upstreamMessage string) {
	if s == nil || state == nil {
		return
	}
	rt := s.runtime.Load()
	if rt == nil {
		return
	}
	s.recordRefusal(state, AntiDistillRuleUpstreamRefusal, rt.cfg.PointsUpstreamRefusal, true, statusCode, upstreamMessage)
}

// recordRefusal 学习上游已拒绝的提问（指纹 + 近似签名，learn=false 时跳过），并按 rule 记录与计分。
func (s *AntiDistillService) recordRefusal(state *antiDistillRequestState, rule string, points int, learn bool, statusCode int, upstreamMessage string) {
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
		if learn && cfg.FingerprintEnabled && fingerprint != "" && s.store != nil {
			if rule == AntiDistillRuleUpstreamFrontier {
				if err := s.store.AddFingerprint(ctx, antiDistillFrontierMark+fingerprint, ttl); err != nil {
					slog.Warn("anti_distill.add_frontier_mark_failed", "error", err)
				}
			}
			if err := s.store.AddFingerprint(ctx, fingerprint, ttl); err != nil {
				slog.Warn("anti_distill.add_fingerprint_failed", "error", err)
			}
			if cfg.RefusalSimilarityEnabled {
				s.rememberRefusalSignature(ctx, fingerprint, state.excerptFull, ttl)
			}
		}
		if learn && rule != AntiDistillRuleUpstreamSafeguard {
			s.noteBreakerRefusal(ctx, cfg, input, state.breakerKeys)
		}
		pts, note := s.jevPenaltyReview(ctx, cfg, input, points, state.system, state.excerpt)
		s.record(ctx, cfg, input, AntiDistillActionUpstreamRefusal, rule, pts, prependAntiDistillNote(note, detail), state.excerpt)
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
	total := 0
	counted := points > 0 && input.UserID > 0 && s.store != nil && cfg.Mode == AntiDistillModeEnforce
	if counted {
		var note string
		points, note = s.dedupeStrike(ctx, cfg, input, points)
		detail += note
		counted = points > 0
	}
	s.noteDeviceStrike(ctx, cfg, input, action)
	if counted && s.devicePenaltyApplies(cfg, input) {
		s.recordDevice(ctx, cfg, input, action, rule, points, detail, excerpt)
		return
	}
	if counted {
		member := input.RequestID
		if member == "" {
			member = uuid.NewString()
		}
		var err error
		total, err = s.store.AddPoints(ctx, input.UserID, member+":"+action, points, s.now(), cfg.pointsWindow())
		if err != nil {
			slog.Warn("anti_distill.add_points_failed", "user_id", input.UserID, "error", err)
			counted, total = false, 0
		}
	}
	log := s.newLog(input, action, rule, points > 0, detail, excerpt)
	// violation_count 记录本次命中后窗口内的累计积分，审核记录里可直接看到处罚进度。
	log.ViolationCount = total
	if s.logRepo != nil {
		if err := s.logRepo.CreateLog(ctx, log); err != nil {
			slog.Warn("anti_distill.create_log_failed", "request_id", input.RequestID, "action", action, "error", err)
		}
	}
	slog.Info("anti_distill.hit", "request_id", input.RequestID, "user_id", input.UserID, "api_key_id", input.APIKeyID,
		"group_id", contentModerationLogGroupID(input.GroupID), "action", action, "rule", rule, "points", points, "total", total)
	if counted {
		s.escalate(ctx, cfg, input, total)
	}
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
	if input.riskScore > 0 {
		score = float64(input.riskScore) / 100
	}
	return &ContentModerationLog{
		RequestID: input.RequestID, UserID: userID, UserEmail: input.UserEmail, APIKeyID: apiKeyID, APIKeyName: input.APIKeyName,
		GroupID: cloneInt64Ptr(input.GroupID), GroupName: input.GroupName, Endpoint: input.Endpoint, Provider: input.Platform,
		Model: input.Model, Mode: antiDistillLogMode, Action: action, Flagged: flagged, HighestCategory: AntiDistillCategory,
		HighestScore: score, MatchedKeyword: trimAntiDistillRunes(rule, 120), CategoryScores: map[string]float64{AntiDistillCategory: score},
		ThresholdSnapshot: map[string]float64{}, InputExcerpt: redactContentModerationSecrets(excerpt),
		Error: trimAntiDistillRunes(redactAntiDistillDetail(detail), 2000), CreatedAt: s.now(),
		EngineMeta: antiDistillEngineMeta(input.DeviceID),
	}
}

// antiDistillEngineMeta 在防蒸馏记录上保存终端 device_id，便于按终端追查与封禁。
func antiDistillEngineMeta(deviceID string) *ContentModerationEngineMeta {
	if deviceID == "" {
		return nil
	}
	return &ContentModerationEngineMeta{Engine: antiDistillLogMode, DeviceID: deviceID}
}

// escalate 按窗口积分与暂停次数决定处置等级：扣款 > 暂停 > 邮件提醒，各档可单独关闭。
func (s *AntiDistillService) escalate(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total int) {
	if !cfg.PenaltiesEnabled || s.store == nil {
		return
	}
	if s.isExempt(ctx, input.UserID) {
		slog.Info("anti_distill.penalty_skipped_exempt", "user_id", input.UserID, "points", total)
		return
	}
	suspensions, err := s.store.SuspensionCount(ctx, input.UserID, cfg.suspendHistoryWindow())
	if err != nil {
		slog.Warn("anti_distill.suspension_count_failed", "user_id", input.UserID, "error", err)
	}
	chargeDue := total >= cfg.ChargePoints || (cfg.ChargeAfterSuspend > 0 && suspensions >= cfg.ChargeAfterSuspend)
	if chargeDue {
		if cfg.ChargeEnabled && s.applyCharge(ctx, cfg, input, total) {
			return
		}
		// 未开启扣款（或扣款冷却中）时按暂停阶梯最后一档处理
		if cfg.SuspendEnabled {
			s.applySuspend(ctx, cfg, input, total, suspensions, true)
			return
		}
	}
	if cfg.SuspendEnabled && total >= cfg.SuspendPoints {
		s.applySuspend(ctx, cfg, input, total, suspensions, false)
		return
	}
	if total >= cfg.WarnPoints {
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
	// 提醒按“每小时最多 EmailMaxPerHour 次”节流：超出上限的命中不重复落处置记录、不重复发信。
	warned, err := s.store.HistoryCount(ctx, antiDistillHistoryWarn, input.UserID, s.now(), time.Hour)
	if err != nil || warned >= cfg.EmailMaxPerHour {
		return
	}
	if _, err := s.store.AddHistory(ctx, antiDistillHistoryWarn, input.UserID, s.now(), time.Hour); err != nil {
		slog.Warn("anti_distill.warn_history_failed", "user_id", input.UserID, "error", err)
	}
	sent := s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelWarn, total, time.Time{}, 0)
	s.recordPenalty(ctx, input, AntiDistillLevelWarn, fmt.Sprintf("level=warn points=%d window_hours=%d", total, cfg.PointsWindowHours), sent, total)
}

func (s *AntiDistillService) applySuspend(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total, suspensions int, longest bool) {
	idx := suspensions
	if longest || idx >= len(cfg.SuspendMinutes) {
		idx = len(cfg.SuspendMinutes) - 1
	}
	minutes := cfg.SuspendMinutes[idx]
	now := s.now()
	start := now
	stacked := false
	if current, ok, err := s.store.GetSuspension(ctx, input.UserID); err == nil && ok && current.After(now) {
		if !cfg.SuspendStack {
			return // 暂停中不叠加
		}
		start, stacked = current, true
	}
	until := start.Add(time.Duration(minutes) * time.Minute)
	count, err := s.store.Suspend(ctx, input.UserID, until, cfg.suspendHistoryWindow())
	if err != nil {
		slog.Warn("anti_distill.suspend_failed", "user_id", input.UserID, "error", err)
		return
	}
	if cfg.ResetPointsAfterSuspend {
		if err := s.store.ResetPoints(ctx, input.UserID); err != nil {
			slog.Warn("anti_distill.reset_points_failed", "user_id", input.UserID, "error", err)
		}
	}
	sent := s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelSuspend, total, until, 0)
	s.recordPenalty(ctx, input, AntiDistillLevelSuspend, fmt.Sprintf("level=suspend minutes=%d until=%s points=%d suspensions=%d/%dd stacked=%t",
		minutes, until.Format(time.RFC3339), total, count, cfg.SuspendHistoryDays, stacked), sent, total)
}

// applyCharge 返回是否执行了扣款；冷却中、金额为 0 或无法扣款时返回 false 交给暂停处理。
func (s *AntiDistillService) applyCharge(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, total int) bool {
	if s.userRepo == nil {
		return false
	}
	prior, err := s.store.HistoryCount(ctx, antiDistillHistoryCharge, input.UserID, s.now(), cfg.chargeHistoryWindow())
	if err != nil {
		slog.Warn("anti_distill.charge_count_failed", "user_id", input.UserID, "error", err)
	}
	nth := prior + 1
	amount := cfg.chargeAmountFor(nth)
	if amount <= 0 {
		return false
	}
	ok, err := s.store.TryCooldown(ctx, fmt.Sprintf("charge:%d", input.UserID), time.Duration(cfg.ChargeCooldownHours)*time.Hour)
	if err != nil || !ok {
		return false
	}
	var deducted float64
	repo, ok := s.userRepo.(availableBalanceDeductor)
	if !ok {
		err = errors.New("user repository does not support available balance deduction")
	} else {
		// 只扣到 0 为止，不制造欠费
		deducted, err = repo.DeductAvailableBalance(ctx, input.UserID, amount)
	}
	if err != nil {
		slog.Warn("anti_distill.charge_failed", "user_id", input.UserID, "error", err)
		deducted = 0
	}
	if deducted > 0 {
		s.afterBalanceChange(ctx, input.UserID, deducted, input.RequestID)
		if _, err := s.store.AddHistory(ctx, antiDistillHistoryCharge, input.UserID, s.now(), cfg.chargeHistoryWindow()); err != nil {
			slog.Warn("anti_distill.charge_history_failed", "user_id", input.UserID, "error", err)
		}
	}
	var until time.Time
	if cfg.ChargeSuspendHours > 0 {
		until = s.now().Add(time.Duration(cfg.ChargeSuspendHours) * time.Hour)
		if _, err := s.store.Suspend(ctx, input.UserID, until, cfg.suspendHistoryWindow()); err != nil {
			slog.Warn("anti_distill.charge_suspend_failed", "user_id", input.UserID, "error", err)
		}
	}
	if cfg.ResetPointsAfterCharge {
		if err := s.store.ResetPoints(ctx, input.UserID); err != nil {
			slog.Warn("anti_distill.reset_points_failed", "user_id", input.UserID, "error", err)
		}
	}
	sent := s.sendPenaltyEmail(ctx, cfg, input, AntiDistillLevelCharge, total, until, deducted)
	untilText := "-"
	if !until.IsZero() {
		untilText = until.Format(time.RFC3339)
	}
	s.recordPenalty(ctx, input, AntiDistillLevelCharge, fmt.Sprintf("level=charge mode=%s nth=%d amount=%.2f deducted=%.2f until=%s points=%d",
		cfg.ChargeMode, nth, amount, deducted, untilText, total), sent, total)
	return true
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

func (s *AntiDistillService) recordPenalty(ctx context.Context, input AntiDistillCheckInput, level, detail string, emailSent bool, total int) {
	slog.Warn("anti_distill.penalty", "user_id", input.UserID, "level", level, "detail", detail, "email_sent", emailSent)
	if s.logRepo == nil {
		return
	}
	log := s.newLog(input, AntiDistillActionPenalty, level, false, detail, "")
	log.EmailSent = emailSent
	log.ViolationCount = total
	if err := s.logRepo.CreateLog(ctx, log); err != nil {
		slog.Warn("anti_distill.penalty_log_failed", "user_id", input.UserID, "error", err)
	}
}

// ---------- 邮件 ----------

// sendPenaltyEmail 返回邮件是否实际发出。每个用户每小时最多 EmailMaxPerHour 封（各档合计）。
func (s *AntiDistillService) sendPenaltyEmail(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, level string, total int, until time.Time, deducted float64) bool {
	if !cfg.EmailEnabled || s.emailService == nil || strings.TrimSpace(input.UserEmail) == "" {
		return false
	}
	if (level == AntiDistillLevelSuspend && !cfg.EmailOnSuspend) || (level == AntiDistillLevelCharge && !cfg.EmailOnCharge) {
		return false
	}
	if s.store != nil {
		sentLastHour, err := s.store.HistoryCount(ctx, antiDistillHistoryEmail, input.UserID, s.now(), time.Hour)
		if err != nil || sentLastHour >= cfg.EmailMaxPerHour {
			return false
		}
	}
	site := "Sub2API"
	if s.settingRepo != nil {
		if name, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(name) != "" {
			site = strings.TrimSpace(name)
		}
	}
	requestIDs := s.recentRequestIDs(ctx, cfg, input.UserID, 20)
	subject, body := buildAntiDistillEmail(site, level, input, total, until, deducted, requestIDs, cfg)
	if err := s.emailService.SendEmail(ctx, input.UserEmail, subject, body); err != nil {
		slog.Warn("anti_distill.email_failed", "user_id", input.UserID, "level", level, "error", err)
		return false
	}
	if s.store != nil {
		if _, err := s.store.AddHistory(ctx, antiDistillHistoryEmail, input.UserID, s.now(), time.Hour); err != nil {
			slog.Warn("anti_distill.email_history_failed", "user_id", input.UserID, "error", err)
		}
	}
	return true
}

func (s *AntiDistillService) recentRequestIDs(ctx context.Context, cfg *AntiDistillConfig, userID int64, limit int) []string {
	if s.store == nil || userID <= 0 {
		return nil
	}
	members, err := s.store.RecentMembers(ctx, userID, s.now().Add(-cfg.pointsWindow()), limit)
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
		title = "违约金扣除"
		action = fmt.Sprintf("根据服务协议，已从账户余额扣除违约金 <b>%.2f</b>。", deducted)
		if !until.IsZero() {
			action += fmt.Sprintf("Claude 分组服务暂停至 <b>%s</b>，转人工复核。", esc(until.Format("2006-01-02 15:04 MST")))
		}
	default:
		title = "风险提醒"
		action = "本次仅为提醒，服务未受影响。"
	}
	subject := fmt.Sprintf("[%s] 防蒸馏%s / Anti-distillation notice", sanitizeEmailHeader(site), title)
	var ids strings.Builder
	for _, id := range requestIDs {
		_, _ = ids.WriteString("<li><code>" + esc(id) + "</code></li>")
	}
	if ids.Len() == 0 && input.RequestID != "" {
		_, _ = ids.WriteString("<li><code>" + esc(input.RequestID) + "</code></li>")
	}
	steps := []string{"提醒"}
	if cfg.SuspendEnabled {
		steps = append(steps, fmt.Sprintf("暂停服务（%d 分钟起递增）", cfg.SuspendMinutes[0]))
	}
	if cfg.ChargeEnabled {
		steps = append(steps, "扣除违约金")
	}
	body := fmt.Sprintf(`<div style="font-family:Arial,sans-serif;font-size:14px;line-height:1.6">
<p>您好，</p>
<p>您的账户 <b>%s</b> 在过去 %d 小时内的请求多次命中模型使用政策风险规则（提取模型推理过程 / 蒸馏模型输出 / 被上游判定为逆向复制模型输出），累计风险积分 <b>%d</b>。</p>
<p>%s</p>
<p>涉及的请求号（即响应头 X-Client-Request-ID，可据此对应到您的终端客户）：</p><ul>%s</ul>
<p>完整明细可在用户后台「风险请求」页面查看，或用您的 API Key 调用 <code>GET /v1/sub2api/risk-requests</code> 拉取（支持 <code>format=csv</code>）。</p>
<p>本服务禁止将模型用于蒸馏、提取推理过程或批量生成训练数据。继续命中将依次触发：%s。</p>
<p>如有疑问，请直接回复本邮件申诉。</p>
<p>— %s</p></div>`,
		esc(input.UserEmail), cfg.PointsWindowHours, total, action, ids.String(), esc(strings.Join(steps, " → ")), esc(site))
	return subject, body
}

// ---------- 管理接口 ----------

type AntiDistillStatus struct {
	Config  *AntiDistillConfig `json:"config"`
	Checked int64              `json:"checked"`
	Blocked int64              `json:"blocked"`
	// JevReviewed 是本次启动以来 Jev 成功复核的请求数。
	JevReviewed int64 `json:"jev_reviewed"`
	// Daily 是最近 7 天（今天在前）的累计计数，重启不清零。
	Daily      []AntiDistillDailyStat  `json:"daily"`
	Suspended  []AntiDistillSuspension `json:"suspended"`
	StoreReady bool                    `json:"store_ready"`
	// JevKeys 是内容审计里配置的 TypeSafe 密钥数（Jev 复核优先使用）。
	JevKeys int `json:"jev_keys"`
	// JevAccounts 是可调度的 TypeSafe 账号数（兼容旧配置的备用来源）。
	// JevKeys 与 JevAccounts 都为 0 时 Jev 复核不会生效。
	JevAccounts int `json:"jev_accounts"`
	// JevUsed24h 是最近 24 小时已调用 Jev 的次数。
	JevUsed24h int `json:"jev_used_24h"`
}

func (s *AntiDistillService) Status(ctx context.Context) (*AntiDistillStatus, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, err
	}
	out := &AntiDistillStatus{Config: cfg, Checked: s.checked.Load(), Blocked: s.blocked.Load(), JevReviewed: s.jevReviewed.Load(), StoreReady: s.store != nil, Suspended: []AntiDistillSuspension{}}
	out.Daily = s.dailyStats(ctx)
	if s.contentModeration != nil {
		out.JevKeys = s.contentModeration.TypeSafeJevKeyCount(ctx)
	}
	if s.accountRepo != nil {
		if accounts, err := s.accountRepo.ListSchedulableByPlatform(ctx, PlatformTypeSafe); err == nil {
			for i := range accounts {
				if strings.TrimSpace(accounts[i].GetCredential("api_key")) != "" {
					out.JevAccounts++
				}
			}
		}
	}
	if s.store == nil {
		return out, nil
	}
	if n, err := s.store.HistoryCount(ctx, antiDistillHistoryJev, 0, s.now(), 24*time.Hour); err == nil {
		out.JevUsed24h = n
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
		if pts, err := s.store.AddPoints(ctx, list[i].UserID, "", 0, s.now(), cfg.pointsWindow()); err == nil {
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
	fingerprint = strings.TrimSpace(fingerprint)
	if released, err := s.releaseBreaker(ctx, fingerprint); err != nil || released {
		return released, err
	}
	deleted, err := s.store.DeleteFingerprint(ctx, fingerprint)
	if err != nil {
		return deleted, err
	}
	if fingerprint != "" {
		if _, err := s.store.DeleteFingerprint(ctx, antiDistillFrontierMark+fingerprint); err != nil {
			return deleted, err
		}
	}
	// 同时删除该提问的近似匹配签名，否则误判的提问仍会按相似度被拦截。
	if rs := s.refusalStore(); rs != nil && fingerprint != "" {
		removed, rerr := rs.RemoveRefusalSignatures(ctx, fingerprint)
		if rerr != nil {
			return deleted, rerr
		}
		if removed {
			s.refusalSigs.Store(nil)
			deleted = true
		}
	}
	return deleted, nil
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
