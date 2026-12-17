package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/tidwall/gjson"
)

// SettingKeyAntiDistillTerminalBlocklist 保存终端黑名单（按 Claude 客户端 device_id）。
const SettingKeyAntiDistillTerminalBlocklist = "anti_distill_terminal_blocklist"

const (
	AntiDistillActionTerminalBlock = "distill_terminal_block"
	AntiDistillRuleTerminal        = "terminal_blocklist"

	antiDistillTerminalMaxEntries  = 5000
	antiDistillTerminalNoteRunes   = 200
	antiDistillTerminalLogInterval = time.Minute
)

// antiDistillDeviceIDPattern 限定 device_id 的字符集与长度：Claude Code 生成 64 位十六进制，
// 其他客户端可能使用 UUID 等形式。
var antiDistillDeviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{8,128}$`)

// AntiDistillTerminalBlock 是一条终端黑名单。UserID 为 0 表示全站生效，
// 否则只拦截该用户（下游中转）名下的这台终端。
type AntiDistillTerminalBlock struct {
	DeviceID  string    `json:"device_id"`
	UserID    int64     `json:"user_id"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// NormalizeAntiDistillDeviceID 统一大小写并校验格式，不合法时返回空串。
func NormalizeAntiDistillDeviceID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !antiDistillDeviceIDPattern.MatchString(id) {
		return ""
	}
	return id
}

// ExtractAntiDistillDeviceID 从 Anthropic Messages 请求体的 metadata.user_id 中取出终端 device_id。
// Claude Code / Agent SDK 会在每个请求里带上这个值，同一台电脑上保持不变。
func ExtractAntiDistillDeviceID(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	raw := gjson.GetBytes(body, "metadata.user_id")
	if raw.Type != gjson.String {
		return ""
	}
	parsed := ParseMetadataUserID(raw.String())
	if parsed == nil {
		return ""
	}
	return NormalizeAntiDistillDeviceID(parsed.DeviceID)
}

func parseAntiDistillTerminalBlocklist(raw string) ([]AntiDistillTerminalBlock, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var entries []AntiDistillTerminalBlock
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, fmt.Errorf("parse terminal blocklist: %w", err)
	}
	out := entries[:0]
	for _, e := range entries {
		if e.DeviceID = NormalizeAntiDistillDeviceID(e.DeviceID); e.DeviceID != "" && e.UserID >= 0 {
			out = append(out, e)
		}
	}
	return out, nil
}

func indexAntiDistillTerminals(entries []AntiDistillTerminalBlock) map[string][]AntiDistillTerminalBlock {
	if len(entries) == 0 {
		return nil
	}
	index := make(map[string][]AntiDistillTerminalBlock, len(entries))
	for _, e := range entries {
		index[e.DeviceID] = append(index[e.DeviceID], e)
	}
	return index
}

// matchTerminal 返回命中的黑名单条目：全站条目或该用户名下的条目。
func (rt *antiDistillRuntime) matchTerminal(deviceID string, userID int64) (AntiDistillTerminalBlock, bool) {
	if rt == nil || deviceID == "" {
		return AntiDistillTerminalBlock{}, false
	}
	for _, e := range rt.terminals[deviceID] {
		if e.UserID == 0 || e.UserID == userID {
			return e, true
		}
	}
	return AntiDistillTerminalBlock{}, false
}

// checkTerminalBlock 在防蒸馏其余规则之前执行，不受防蒸馏开关与分组范围影响。
// 命中时按终端每分钟最多记一条日志，避免被拦终端反复重试刷屏。
func (s *AntiDistillService) checkTerminalBlock(rt *antiDistillRuntime, input AntiDistillCheckInput) *AntiDistillDecision {
	entry, ok := rt.matchTerminal(input.DeviceID, input.UserID)
	if !ok {
		return nil
	}
	s.countBlocked()
	if s.shouldLogTerminalBlock(input.DeviceID, input.UserID) {
		scope := "all"
		if entry.UserID > 0 {
			scope = fmt.Sprintf("user:%d", entry.UserID)
		}
		_, lastUser := ExtractAntiDistillPromptText(input.Protocol, input.Body)
		s.recordAsync(rt.cfg, input, AntiDistillActionTerminalBlock, AntiDistillRuleTerminal, 0,
			"device="+input.DeviceID+" scope="+scope, trimAntiDistillRunes(lastUser, antiDistillMaxExcerptRunes))
	}
	short := input.DeviceID
	if len(short) > 12 {
		short = short[:12]
	}
	return &AntiDistillDecision{
		Blocked: true, StatusCode: http.StatusForbidden, ErrorType: "permission_error",
		Message: fmt.Sprintf("该终端已被禁止访问，请联系服务提供方（device: %s）", short),
		Rule:    AntiDistillRuleTerminal,
	}
}

func (s *AntiDistillService) shouldLogTerminalBlock(deviceID string, userID int64) bool {
	key := fmt.Sprintf("%d:%s", userID, deviceID)
	now := s.now()
	s.terminalLogMu.Lock()
	defer s.terminalLogMu.Unlock()
	if s.terminalLogAt == nil {
		s.terminalLogAt = map[string]time.Time{}
	}
	if last, ok := s.terminalLogAt[key]; ok && now.Sub(last) < antiDistillTerminalLogInterval {
		return false
	}
	if len(s.terminalLogAt) > 10000 {
		for k, t := range s.terminalLogAt {
			if now.Sub(t) >= antiDistillTerminalLogInterval {
				delete(s.terminalLogAt, k)
			}
		}
	}
	s.terminalLogAt[key] = now
	return true
}

// ---------- 管理接口 ----------

// ListTerminalBlocks 按创建时间倒序返回全部终端黑名单。
func (s *AntiDistillService) ListTerminalBlocks(ctx context.Context) ([]AntiDistillTerminalBlock, error) {
	entries, err := s.readTerminalBlocks(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].CreatedAt.After(entries[j].CreatedAt) })
	if entries == nil {
		entries = []AntiDistillTerminalBlock{}
	}
	return entries, nil
}

// AddTerminalBlock 新增或更新一条黑名单（同一 device_id + user_id 视为同一条）。
func (s *AntiDistillService) AddTerminalBlock(ctx context.Context, entry AntiDistillTerminalBlock) (*AntiDistillTerminalBlock, error) {
	entry.DeviceID = NormalizeAntiDistillDeviceID(entry.DeviceID)
	if entry.DeviceID == "" {
		return nil, infraerrors.BadRequest("INVALID_DEVICE_ID", "device_id 格式不正确（8–128 位字母、数字或 _.:-）")
	}
	if entry.UserID < 0 {
		return nil, infraerrors.BadRequest("INVALID_USER_ID", "user_id 不能为负数")
	}
	entry.Note = trimAntiDistillRunes(strings.TrimSpace(entry.Note), antiDistillTerminalNoteRunes)
	s.terminalWriteMu.Lock()
	defer s.terminalWriteMu.Unlock()
	entries, err := s.readTerminalBlocks(ctx)
	if err != nil {
		return nil, err
	}
	entry.CreatedAt = s.now()
	replaced := false
	for i := range entries {
		if entries[i].DeviceID == entry.DeviceID && entries[i].UserID == entry.UserID {
			entry.CreatedAt = entries[i].CreatedAt
			entries[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		if len(entries) >= antiDistillTerminalMaxEntries {
			return nil, infraerrors.BadRequest("TERMINAL_BLOCKLIST_FULL", fmt.Sprintf("终端黑名单最多 %d 条", antiDistillTerminalMaxEntries))
		}
		entries = append(entries, entry)
	}
	if err := s.writeTerminalBlocks(ctx, entries); err != nil {
		return nil, err
	}
	return &entry, nil
}

// RemoveTerminalBlock 删除一条黑名单，返回是否存在。
func (s *AntiDistillService) RemoveTerminalBlock(ctx context.Context, deviceID string, userID int64) (bool, error) {
	deviceID = NormalizeAntiDistillDeviceID(deviceID)
	if deviceID == "" {
		return false, infraerrors.BadRequest("INVALID_DEVICE_ID", "device_id 格式不正确")
	}
	s.terminalWriteMu.Lock()
	defer s.terminalWriteMu.Unlock()
	entries, err := s.readTerminalBlocks(ctx)
	if err != nil {
		return false, err
	}
	out := entries[:0]
	removed := false
	for _, e := range entries {
		if e.DeviceID == deviceID && e.UserID == userID {
			removed = true
			continue
		}
		out = append(out, e)
	}
	if !removed {
		return false, nil
	}
	return true, s.writeTerminalBlocks(ctx, out)
}

func (s *AntiDistillService) readTerminalBlocks(ctx context.Context) ([]AntiDistillTerminalBlock, error) {
	if s == nil || s.settingRepo == nil {
		return nil, fmt.Errorf("anti distill service unavailable")
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyAntiDistillTerminalBlocklist})
	if err != nil {
		return nil, err
	}
	return parseAntiDistillTerminalBlocklist(values[SettingKeyAntiDistillTerminalBlocklist])
}

func (s *AntiDistillService) writeTerminalBlocks(ctx context.Context, entries []AntiDistillTerminalBlock) error {
	if entries == nil {
		entries = []AntiDistillTerminalBlock{}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyAntiDistillTerminalBlocklist, string(raw)); err != nil {
		return err
	}
	s.runtime.Store(nil) // 下一个请求立即读取新名单
	return nil
}

// antiDistillTerminalState 是终端黑名单的写锁与日志节流状态，嵌入 AntiDistillService。
type antiDistillTerminalState struct {
	terminalWriteMu sync.Mutex
	terminalLogMu   sync.Mutex
	terminalLogAt   map[string]time.Time
}
