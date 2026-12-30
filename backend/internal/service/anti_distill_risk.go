package service

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// 逐条请求风险打分：不看用户，只看这一条请求像不像批量蒸馏。
// 静态特征在本地解析（<1ms）；模板复用 / 重复提问依赖 Redis 计数（按 API Key 隔离）。
const (
	AntiDistillRuleRequestRisk   = "request_risk"
	AntiDistillActionRiskObserve = "distill_risk_observe"
	AntiDistillActionRiskBlock   = "distill_risk_block"
	// AntiDistillActionRiskJevFlag 是拦截模式下请求已按本地分放行、后台 Jev 复核后达到拦截线：
	// 只记录并计违规积分，不追溯拦截。
	AntiDistillActionRiskJevFlag = "distill_risk_jev_flag"
	// AntiDistillActionJevReview 是 Jev 复核过、但调整后未达观察线的请求：只留复核记录，不计分。
	AntiDistillActionJevReview     = "distill_jev_review"
	antiDistillRiskSystemMinRunes  = 40
	antiDistillRiskPromptMinRunes  = 200
	antiDistillRiskPrefixRunes     = 100
	antiDistillRiskLongOutputToken = 16000
	antiDistillRiskPartMinRunes    = 400
	antiDistillRiskPartRunes       = 200
)

// AntiDistillRiskWeights 每个特征的分值（负数为减分），管理员可调。
type AntiDistillRiskWeights struct {
	TemplateReuse int `json:"template_reuse"`
	Duplicate     int `json:"duplicate"`
	SingleTurn    int `json:"single_turn"`
	NoTools       int `json:"no_tools"`
	ExamStyle     int `json:"exam_style"`
	LongOutput    int `json:"long_output"`
	CacheControl  int `json:"cache_control"`
	MultiTurn     int `json:"multi_turn"`
	AgentClient   int `json:"agent_client"`
	// ForgedIdentity：Claude Code billing 头指纹与首条消息对不上（复制静态 billing 头冒充 CC）。
	ForgedIdentity int `json:"forged_identity"`
	// VersionMismatch：UA 中的 claude-cli 版本与 billing 头版本不一致。
	VersionMismatch int `json:"version_mismatch"`
	// ThinkHarvest：单轮、无工具，却明确索取思考文本（summarized 思考、大思考预算、高 effort 或 n>1）。
	ThinkHarvest int `json:"think_harvest"`
	// ContestHarvest：单轮、无工具的竞赛题 / 题库式提问（AtCoder、LeetCode、GSM8K、奥数等）。
	ContestHarvest int `json:"contest_harvest"`
	// ModelFanout：同一模板 / 题型在窗口内被分发到多个不同模型（评测或采样）。
	ModelFanout int `json:"model_fanout"`
}

func DefaultAntiDistillRiskWeights() AntiDistillRiskWeights {
	return AntiDistillRiskWeights{
		TemplateReuse: 35, Duplicate: 25, SingleTurn: 15, NoTools: 10, ExamStyle: 15, LongOutput: 10,
		CacheControl: -15, MultiTurn: -20, AgentClient: -30,
		ForgedIdentity: 25, VersionMismatch: 15,
		ThinkHarvest: 15, ContestHarvest: 20, ModelFanout: 20,
	}
}

func (w *AntiDistillRiskWeights) clamp() {
	for _, v := range []*int{&w.TemplateReuse, &w.Duplicate, &w.SingleTurn, &w.NoTools, &w.ExamStyle, &w.LongOutput, &w.CacheControl, &w.MultiTurn, &w.AgentClient, &w.ForgedIdentity, &w.VersionMismatch, &w.ThinkHarvest, &w.ContestHarvest, &w.ModelFanout} {
		clampAntiDistillInt(v, -100, 100)
	}
}

// antiDistillRiskFeatures 是从请求体解析出的静态特征。
type antiDistillRiskFeatures struct {
	SingleTurn, NoTools, ExamStyle, LongOutput, CacheControl, MultiTurn, AgentClient bool
	ForgedIdentity, VersionMismatch                                                  bool
	ThinkHarvest, ContestHarvest                                                     bool
	// ModelFanout 由 finishRisk 按跨请求计数填写。
	ModelFanout bool
	// ShapeHash 是题型哈希（模板哈希，或数字归一化后的短提问），用于同题多模型计数。
	ShapeHash string
	// Batch 由 finishRisk 填写：命中模板复用、重复提问或伪造身份时为 true，Jev 只能加分不能减分。
	Batch                     bool
	TemplateHash, ContentHash string
	// TemplateParts 是长系统提示词开头、结尾两段的哈希：只改其中一处时另一段仍能认出同一模板。
	TemplateParts []string
}

var (
	antiDistillExamPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(for each of the following|answer (all )?(of )?the following (\d+ )?questions|generate \d+ (questions|examples|samples|q&a|qa pairs)|create a dataset)\b`),
		regexp.MustCompile(`(以下|下列)(每一?个|每道|全部|所有)?(问题|题目)|生成\s*\d+\s*(道|个|条|组)(题|问题|样本|问答|数据)|逐题(作答|解答)|构造(训练)?数据集`),
		regexp.MustCompile(`(?is)json.{0,200}"(reasoning|rationale|chain_of_thought|thought_process)"\s*:`),
	}
	antiDistillNumberedLine   = regexp.MustCompile(`(?m)^\s*(\d{1,3}|[一二三四五六七八九十]+)\s*[.)、:：]\s*\S`)
	antiDistillContestPattern = regexp.MustCompile(`(?i)(\b(atcoder|codeforces|leetcode|aime|usamo|putnam|olympiad|gsm8k|competitive programming|math competition|programming contest|heuristic contest)\b|\bimo\s*\d{4}|four hash signs|竞赛题|编程竞赛|奥数|奥赛|真题)`)
	antiDistillDigits         = regexp.MustCompile(`\d+`)
)

const (
	antiDistillRiskThinkBudget   = 8000
	antiDistillRiskShapeMinRunes = 20
)

// AntiDistillRiskFanoutStore 统计模板 / 题型被发往的不同模型数（可选能力）。
type AntiDistillRiskFanoutStore interface {
	RiskModelFanout(ctx context.Context, scope, key, model string, window time.Duration) (int64, error)
}

func extractAntiDistillRiskFeatures(protocol string, body []byte, system, lastUser, userAgent string) antiDistillRiskFeatures {
	var f antiDistillRiskFeatures
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return f
	}
	root := gjson.ParseBytes(body)
	turns := 0
	root.Get("messages").ForEach(func(_, msg gjson.Result) bool {
		switch msg.Get("role").String() {
		case "system", "developer":
		default:
			turns++
		}
		return true
	})
	f.SingleTurn = turns == 1
	f.MultiTurn = turns >= 4
	f.NoTools = !root.Get("tools").Exists() && !root.Get("functions").Exists()
	f.CacheControl = bytes.Contains(body, []byte(`"cache_control"`))
	maxTokens := root.Get("max_tokens").Int()
	if v := root.Get("max_completion_tokens").Int(); v > maxTokens {
		maxTokens = v
	}
	budget := root.Get("thinking.budget_tokens").Int()
	f.LongOutput = f.SingleTurn && (maxTokens >= antiDistillRiskLongOutputToken || budget >= antiDistillRiskLongOutputToken)
	ua := strings.ToLower(userAgent)
	meta := root.Get("metadata.user_id").String()
	f.AgentClient = strings.Contains(ua, "claude-cli") || strings.Contains(ua, "claude-code") ||
		strings.Contains(meta, "_session_") || strings.Contains(meta, `"session_id"`)
	if id := checkAntiDistillCCIdentity(body, userAgent); id.Checked {
		f.ForgedIdentity, f.VersionMismatch = id.Forged, id.VersionMismatch
		if id.Forged {
			// 冒充 Claude Code 的请求不享受客户端减分。
			f.AgentClient = false
		}
	}
	for _, re := range antiDistillExamPatterns {
		if re.MatchString(lastUser) || re.MatchString(system) {
			f.ExamStyle = true
			break
		}
	}
	if !f.ExamStyle && len(antiDistillNumberedLine.FindAllStringIndex(lastUser, 6)) >= 5 {
		f.ExamStyle = true
	}
	if f.SingleTurn && f.NoTools {
		f.ThinkHarvest = antiDistillWantsThinkingText(root)
		f.ContestHarvest = antiDistillContestPattern.MatchString(lastUser) || antiDistillContestPattern.MatchString(system)
	}
	switch {
	case utf8.RuneCountInString(strings.TrimSpace(system)) >= antiDistillRiskSystemMinRunes:
		f.TemplateHash = AntiDistillFingerprint("s:" + antiDistillDigits.ReplaceAllString(system, "#"))
		if f.SingleTurn && f.NoTools {
			f.TemplateParts = antiDistillTemplateParts(system)
		}
	case utf8.RuneCountInString(lastUser) >= antiDistillRiskPromptMinRunes:
		f.TemplateHash = AntiDistillFingerprint("p:" + antiDistillDigits.ReplaceAllString(trimAntiDistillRunes(lastUser, antiDistillRiskPrefixRunes), "#"))
	}
	if strings.TrimSpace(lastUser) != "" {
		f.ContentHash = AntiDistillFingerprint(lastUser)
	}
	f.ShapeHash = f.TemplateHash
	if f.ShapeHash == "" && utf8.RuneCountInString(strings.TrimSpace(lastUser)) >= antiDistillRiskShapeMinRunes {
		f.ShapeHash = AntiDistillFingerprint("shape:" + antiDistillDigits.ReplaceAllString(trimAntiDistillRunes(strings.TrimSpace(lastUser), antiDistillRiskPrefixRunes*2), "#"))
	}
	return f
}

// antiDistillTemplateParts 返回长系统提示词开头与结尾两段的哈希；太短时为空。
func antiDistillTemplateParts(system string) []string {
	r := []rune(strings.TrimSpace(antiDistillDigits.ReplaceAllString(system, "#")))
	if len(r) < antiDistillRiskPartMinRunes {
		return nil
	}
	return []string{
		AntiDistillFingerprint("head:" + string(r[:antiDistillRiskPartRunes])),
		AntiDistillFingerprint("tail:" + string(r[len(r)-antiDistillRiskPartRunes:])),
	}
}

// antiDistillWantsThinkingText 判断请求是否明确索取思考文本（借鉴 vm2api inboundWantsThinkingText）。
func antiDistillWantsThinkingText(root gjson.Result) bool {
	if strings.EqualFold(root.Get("thinking.display").String(), "summarized") {
		return true
	}
	if strings.EqualFold(root.Get("thinking.type").String(), "enabled") && root.Get("thinking.budget_tokens").Int() >= antiDistillRiskThinkBudget {
		return true
	}
	for _, path := range []string{"output_config.effort", "reasoning_effort", "reasoning.effort"} {
		switch strings.ToLower(root.Get(path).String()) {
		case "high", "xhigh", "max":
			return true
		}
	}
	return root.Get("n").Int() > 1 || root.Get("num_generations").Int() > 1
}

// scoreAntiDistillRisk 返回 0-100 分与命中的特征名（按名称排序，便于展示与测试）。
func scoreAntiDistillRisk(f antiDistillRiskFeatures, templateReuse, duplicate bool, w AntiDistillRiskWeights) (int, []string) {
	score := 0
	var hits []string
	add := func(on bool, name string, weight int) {
		if on && weight != 0 {
			score += weight
			hits = append(hits, name)
		}
	}
	add(templateReuse, "template_reuse", w.TemplateReuse)
	add(duplicate, "duplicate", w.Duplicate)
	add(f.SingleTurn, "single_turn", w.SingleTurn)
	add(f.NoTools, "no_tools", w.NoTools)
	add(f.ExamStyle, "exam_style", w.ExamStyle)
	add(f.LongOutput, "long_output", w.LongOutput)
	add(f.CacheControl, "cache_control", w.CacheControl)
	add(f.MultiTurn, "multi_turn", w.MultiTurn)
	add(f.AgentClient, "agent_client", w.AgentClient)
	add(f.ForgedIdentity, "forged_identity", w.ForgedIdentity)
	add(f.VersionMismatch, "version_mismatch", w.VersionMismatch)
	add(f.ThinkHarvest, "think_harvest", w.ThinkHarvest)
	add(f.ContestHarvest, "contest_harvest", w.ContestHarvest)
	add(f.ModelFanout, "model_fanout", w.ModelFanout)
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	sort.Strings(hits)
	return score, hits
}

// assessRisk 计算单条请求的风险分；block=true 表示达到拦截阈值（仅 enforce 模式）。
func (s *AntiDistillService) assessRisk(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, system, lastUser string) *AntiDistillDecision {
	f := extractAntiDistillRiskFeatures(input.Protocol, input.Body, system, lastUser, input.UserAgent)
	return s.finishRisk(ctx, cfg, input, f, system, lastUser, false)
}

// finishRisk 计数、打分并记录；async=true 时（只观察模式）才会调用 Jev 复核，避免拖慢请求。
func (s *AntiDistillService) finishRisk(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, f antiDistillRiskFeatures, system, lastUser string, async bool) *AntiDistillDecision {
	var distinct, dup int64
	if s.store != nil && (f.TemplateHash != "" || f.ContentHash != "") {
		scope := antiDistillRiskScope(input, f)
		var err error
		distinct, dup, err = s.store.RiskCounters(ctx, scope, f.TemplateHash, f.ContentHash, cfg.riskWindow())
		if err != nil {
			slog.Warn("anti_distill.risk_counters_failed", "error", err)
		}
	}
	if fs, ok := s.store.(AntiDistillRiskFanoutStore); ok && !input.deviceTrusted && f.ContentHash != "" && distinct < int64(cfg.RiskTemplateMin) {
		// 系统提示词改几个字就会换一个模板哈希；再按开头、结尾两段分别统计不同提问数（复用同一去重计数能力）。
		for _, part := range f.TemplateParts {
			n, err := fs.RiskModelFanout(ctx, antiDistillRiskScope(input, f), "part:"+part, f.ContentHash, cfg.riskWindow())
			if err != nil {
				slog.Warn("anti_distill.risk_template_part_failed", "error", err)
				continue
			}
			if n > distinct {
				distinct = n
			}
		}
	}
	templateReuse := f.TemplateHash != "" && distinct >= int64(cfg.RiskTemplateMin)
	if templateReuse && !input.deviceTrusted && cfg.RiskWeights.CacheControl < 0 {
		// 批量模板加一个 cache_control 字段就能降分放行；没有可信终端标识时不再减分。
		f.CacheControl = false
	}
	duplicate := f.ContentHash != "" && dup >= int64(cfg.RiskDuplicateMin)
	if fs, ok := s.store.(AntiDistillRiskFanoutStore); ok && cfg.RiskModelFanoutMin > 0 && f.ShapeHash != "" && input.Model != "" {
		// 同题多模型按 API Key 统计：评测 / 采样脚本常常换终端但同一题轮流发给多个模型。
		n, err := fs.RiskModelFanout(ctx, strconv.FormatInt(input.APIKeyID, 10), f.ShapeHash, input.Model, cfg.riskWindow())
		if err != nil {
			slog.Warn("anti_distill.risk_fanout_failed", "error", err)
		}
		f.ModelFanout = n >= int64(cfg.RiskModelFanoutMin)
	}
	score, hits := scoreAntiDistillRisk(f, templateReuse, duplicate, cfg.RiskWeights)
	f.Batch = templateReuse || duplicate || f.ForgedIdentity || f.ModelFanout
	jevNote := ""
	if async {
		score, jevNote = s.jevReview(ctx, cfg, input, f, system, lastUser, score)
	} else if cfg.Mode == AntiDistillModeEnforce && cfg.RiskBlockScore > 0 && score < cfg.RiskBlockScore && s.jevEligible(cfg, score, lastUser) {
		// 拦截模式同步打分：灰区且未达拦截线的请求先放行，后台补做 Jev 复核，结果只影响记录与积分。
		in := stripAntiDistillBody(input)
		s.goAsync(func(ctx context.Context) {
			s.jevFollowUp(ctx, cfg, in, f, system, lastUser, score, hits, distinct, dup)
		})
		return nil
	}
	if score < cfg.RiskObserveScore {
		if jevNote != "" {
			in := stripAntiDistillBody(input)
			in.riskScore = score
			s.recordAsync(cfg, in, AntiDistillActionJevReview, AntiDistillRuleRequestRisk, 0, antiDistillRiskDetail(score, hits, distinct, dup)+jevNote, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
		}
		return nil
	}
	detail := antiDistillRiskDetail(score, hits, distinct, dup) + jevNote
	excerpt := trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes)
	input.Body = nil
	input.riskScore = score
	if cfg.Mode == AntiDistillModeEnforce && cfg.RiskBlockScore > 0 && score >= cfg.RiskBlockScore {
		s.recordPenaltyAsync(cfg, input, AntiDistillActionRiskBlock, AntiDistillRuleRequestRisk, cfg.PointsRisk, detail, excerpt, system, lastUser)
		s.countBlocked()
		return &AntiDistillDecision{Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error", Message: cfg.BlockMessage, Rule: AntiDistillRuleRequestRisk}
	}
	s.recordAsync(cfg, input, AntiDistillActionRiskObserve, AntiDistillRuleRequestRisk, 0, detail, excerpt)
	return nil
}

// jevFollowUp 在拦截模式下对已放行的灰区请求做 Jev 复核：调整后达到拦截线记为 Jev 判定并计分，
// 达到观察线只留观察记录；复核不可用或额度用尽时按本地分处理。
func (s *AntiDistillService) jevFollowUp(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, f antiDistillRiskFeatures, system, lastUser string, score int, hits []string, distinct, dup int64) {
	adjusted, note := s.jevReview(ctx, cfg, input, f, system, lastUser, score)
	if adjusted < cfg.RiskObserveScore {
		if note != "" {
			input.riskScore = adjusted
			s.record(ctx, cfg, input, AntiDistillActionJevReview, AntiDistillRuleRequestRisk, 0, antiDistillRiskDetail(adjusted, hits, distinct, dup)+note, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
		}
		return
	}
	detail := antiDistillRiskDetail(adjusted, hits, distinct, dup) + note
	excerpt := trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes)
	input.riskScore = adjusted
	if note != "" && adjusted >= cfg.RiskBlockScore {
		// 只凭 Jev 判定（本地分未达拦截线）默认只记录不计分：Jev 是概率判断，误判时不应累积处罚。
		points := 0
		if cfg.JevFlagPenalty {
			points = cfg.PointsRisk
		}
		s.record(ctx, cfg, input, AntiDistillActionRiskJevFlag, AntiDistillRuleRequestRisk, points, detail, excerpt)
		return
	}
	s.record(ctx, cfg, input, AntiDistillActionRiskObserve, AntiDistillRuleRequestRisk, 0, detail, excerpt)
}

// antiDistillRiskScope 决定模板复用 / 重复提问的计数范围。
// 下游中转一个 API Key 背后是许多终端用户：真实 Claude Code 终端（带 device_id 且 billing 头可信）按终端单独计数，
// 互不牵连；没有终端标识或冒充 Claude Code 的请求仍按 API Key 计数，避免靠轮换 device_id 绕过。
func antiDistillRiskScope(input AntiDistillCheckInput, f antiDistillRiskFeatures) string {
	scope := strconv.FormatInt(input.APIKeyID, 10)
	if input.DeviceID != "" && !f.ForgedIdentity {
		scope += ":d:" + input.DeviceID
	}
	return scope
}

func antiDistillRiskDetail(score int, hits []string, distinct, dup int64) string {
	return fmt.Sprintf("score=%d features=%s tpl_distinct=%d dup=%d", score, strings.Join(hits, ","), distinct, dup)
}

func (cfg *AntiDistillConfig) riskWindow() time.Duration {
	return time.Duration(cfg.RiskWindowMinutes) * time.Minute
}
