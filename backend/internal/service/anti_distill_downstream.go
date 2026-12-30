package service

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// AntiDistillRiskRequest 是给下游（中转）看的逐条风险请求。request_id 即响应头 X-Client-Request-ID，
// 下游可据此对回自己的终端客户。
type AntiDistillRiskRequest struct {
	RequestID  string    `json:"request_id"`
	CreatedAt  time.Time `json:"created_at"`
	Model      string    `json:"model"`
	APIKeyName string    `json:"api_key_name"`
	GroupName  string    `json:"group_name"`
	Endpoint   string    `json:"endpoint"`
	Action     string    `json:"action"`
	Kind       string    `json:"kind"` // blocked | observed | upstream_refused
	Rule       string    `json:"rule"`
	Score      int       `json:"score"`
	Features   []string  `json:"features"`
	Reason     string    `json:"reason"`
	Excerpt    string    `json:"excerpt"`
	// DeviceID 是 Claude 客户端的终端标识（同一台电脑不变），可用于定位具体终端。
	DeviceID string `json:"device_id,omitempty"`
}

type AntiDistillRiskRequestQuery struct {
	UserID   int64
	From     *time.Time
	To       *time.Time
	Search   string // 请求号或摘要关键词
	Page     int
	PageSize int
}

var (
	antiDistillScoreRe    = regexp.MustCompile(`score=(\d+)`)
	antiDistillFeaturesRe = regexp.MustCompile(`features=([a-z_,]*)`)

	antiDistillRuleReasons = map[string]string{
		AntiDistillRuleThinkingDisplay:   "thinking.display 参数索取完整推理",
		AntiDistillRuleReasoningReplay:   "回灌 reasoning_content 字段",
		AntiDistillRulePromptCoT:         "提示词索取原始思维链",
		AntiDistillRulePromptDistill:     "提示词含蒸馏/训练数据意图",
		AntiDistillRulePromptCustom:      "命中自定义规则",
		AntiDistillRuleFingerprint:       "重放上游已判定违规的提示词",
		AntiDistillRuleUpstreamRefusal:   "Anthropic 判定为逆向工程/复制模型输出",
		AntiDistillRuleUpstreamSafeguard: "上游 Safeguard（cyber/bio 等）拦截",
		AntiDistillRuleUpstreamFrontier:  "官方判定可能加速前沿 AI 开发",
		AntiDistillRuleTemplateBreaker:   "同一模板多次被判定违规，已整体停用",
		AntiDistillRuleTerminal:          "终端已被列入黑名单",
	}
	antiDistillFeatureReasons = map[string]string{
		"template_reuse": "同一模板批量提问",
		"duplicate":      "同一问题重复请求",
		"single_turn":    "单轮请求",
		"no_tools":       "未携带工具",
		"exam_style":     "出题/数据集式提问",
		"long_output":    "单轮索取超长输出",
		"cache_control":  "使用提示缓存",
		"multi_turn":     "多轮对话",
		"agent_client":   "Agent 客户端",
	}
)

func toAntiDistillRiskRequest(l ContentModerationLog) AntiDistillRiskRequest {
	r := AntiDistillRiskRequest{
		RequestID: l.RequestID, CreatedAt: l.CreatedAt, Model: l.Model, APIKeyName: l.APIKeyName, GroupName: l.GroupName,
		Endpoint: l.Endpoint, Action: l.Action, Rule: l.MatchedKeyword, Excerpt: l.InputExcerpt, Features: []string{},
	}
	if l.EngineMeta != nil {
		r.DeviceID = l.EngineMeta.DeviceID
	}
	switch {
	case l.Action == AntiDistillActionUpstreamRefusal:
		r.Kind, r.Score = "upstream_refused", 100
	case strings.HasSuffix(l.Action, "_block"):
		r.Kind, r.Score = "blocked", 100
	default:
		r.Kind, r.Score = "observed", 50
	}
	if l.Action == AntiDistillActionParamObserve {
		r.Score = 10
	}
	if r.Rule == AntiDistillRuleRequestRisk {
		if m := antiDistillScoreRe.FindStringSubmatch(l.Error); m != nil {
			r.Score, _ = strconv.Atoi(m[1])
		}
		if m := antiDistillFeaturesRe.FindStringSubmatch(l.Error); m != nil && m[1] != "" {
			r.Features = strings.Split(m[1], ",")
		}
		parts := make([]string, 0, len(r.Features))
		for _, f := range r.Features {
			if text, ok := antiDistillFeatureReasons[f]; ok {
				parts = append(parts, text)
			}
		}
		r.Reason = "风险分 " + strconv.Itoa(r.Score) + "：" + strings.Join(parts, "、")
		return r
	}
	r.Reason = antiDistillRuleReasons[r.Rule]
	if r.Reason == "" {
		r.Reason = r.Rule
	}
	return r
}

// ListRiskRequests 列出某个用户（下游）名下被标记的请求，不含处置记录。
func (s *AntiDistillService) ListRiskRequests(ctx context.Context, q AntiDistillRiskRequestQuery) ([]AntiDistillRiskRequest, *pagination.PaginationResult, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 500 {
		q.PageSize = 50
	}
	uid := q.UserID
	logs, page, err := s.logRepo.ListLogs(ctx, ContentModerationLogFilter{
		Pagination: pagination.PaginationParams{Page: q.Page, PageSize: q.PageSize},
		Result:     "distill_requests", UserID: &uid, Search: q.Search, From: q.From, To: q.To,
	})
	if err != nil {
		return nil, nil, err
	}
	out := make([]AntiDistillRiskRequest, 0, len(logs))
	for _, l := range logs {
		out = append(out, toAntiDistillRiskRequest(l))
	}
	return out, page, nil
}
