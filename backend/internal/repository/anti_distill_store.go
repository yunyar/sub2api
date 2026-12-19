package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	antiDistillPointsKeyPrefix      = "anti_distill:pts:"       // ZSET member=<request_id>:<action>|<points>, score=unix 秒
	antiDistillSuspendKeyPrefix     = "anti_distill:susp:"      // STRING until(unix 秒)，TTL = 剩余时长
	antiDistillSuspendHistoryPrefix = "anti_distill:susp_hist:" // ZSET 暂停历史
	antiDistillSuspendedIndexKey    = "anti_distill:suspended"  // ZSET member=user_id, score=until
	antiDistillCooldownPrefix       = "anti_distill:cd:"
	antiDistillFingerprintPrefix    = "anti_distill:fp:"
	antiDistillHistoryPrefix        = "anti_distill:hist:" // ZSET <kind>:<user_id>，邮件/扣款等事件历史
)

type antiDistillStore struct {
	rdb *redis.Client
}

func NewAntiDistillStore(rdb *redis.Client) service.AntiDistillStore {
	return &antiDistillStore{rdb: rdb}
}

func (s *antiDistillStore) ready() error {
	if s == nil || s.rdb == nil {
		return errors.New("redis unavailable")
	}
	return nil
}

// AddPoints 写入一次违规积分并返回窗口内总分；points=0 时只读取总分。
func (s *antiDistillStore) AddPoints(ctx context.Context, userID int64, member string, points int, at time.Time, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	key := antiDistillPointsKeyPrefix + strconv.FormatInt(userID, 10)
	pipe := s.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(at.Add(-window).Unix(), 10))
	if points > 0 {
		pipe.ZAdd(ctx, key, redis.Z{Score: float64(at.Unix()), Member: fmt.Sprintf("%s|%d", member, points)})
		pipe.Expire(ctx, key, window+time.Hour)
	}
	all := pipe.ZRange(ctx, key, 0, -1)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	total := 0
	for _, m := range all.Val() {
		total += antiDistillMemberPoints(m)
	}
	return total, nil
}

func antiDistillMemberPoints(member string) int {
	i := strings.LastIndex(member, "|")
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(member[i+1:])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// RecentMembers 返回窗口内最近的事件（新到旧），已去掉积分后缀。
func (s *antiDistillStore) RecentMembers(ctx context.Context, userID int64, since time.Time, limit int) ([]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	key := antiDistillPointsKeyPrefix + strconv.FormatInt(userID, 10)
	vals, err := s.rdb.ZRangeArgs(ctx, redis.ZRangeArgs{
		// ZRANGE ... BYSCORE REV 要求 start 为上界、stop 为下界（新到旧）
		Key: key, Start: "+inf", Stop: strconv.FormatInt(since.Unix(), 10),
		ByScore: true, Rev: true, Count: int64(limit),
	}).Result()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if i := strings.LastIndex(v, "|"); i >= 0 {
			v = v[:i]
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *antiDistillStore) ResetPoints(ctx context.Context, userID int64) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.rdb.Del(ctx, antiDistillPointsKeyPrefix+strconv.FormatInt(userID, 10)).Err()
}

func (s *antiDistillStore) GetSuspension(ctx context.Context, userID int64) (time.Time, bool, error) {
	if err := s.ready(); err != nil {
		return time.Time{}, false, err
	}
	val, err := s.rdb.Get(ctx, antiDistillSuspendKeyPrefix+strconv.FormatInt(userID, 10)).Result()
	if errors.Is(err, redis.Nil) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	unix, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return time.Time{}, false, nil
	}
	return time.Unix(unix, 0), true, nil
}

// Suspend 设置暂停截止时间并记入暂停历史，返回历史窗口内的暂停次数（含本次）。
func (s *antiDistillStore) Suspend(ctx context.Context, userID int64, until time.Time, historyWindow time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	now := time.Now()
	ttl := time.Until(until)
	if ttl <= 0 {
		return 0, nil
	}
	uid := strconv.FormatInt(userID, 10)
	histKey := antiDistillSuspendHistoryPrefix + uid
	pipe := s.rdb.TxPipeline()
	pipe.Set(ctx, antiDistillSuspendKeyPrefix+uid, strconv.FormatInt(until.Unix(), 10), ttl)
	pipe.ZAdd(ctx, antiDistillSuspendedIndexKey, redis.Z{Score: float64(until.Unix()), Member: uid})
	pipe.ZRemRangeByScore(ctx, histKey, "-inf", strconv.FormatInt(now.Add(-historyWindow).Unix(), 10))
	pipe.ZAdd(ctx, histKey, redis.Z{Score: float64(now.Unix()), Member: strconv.FormatInt(now.UnixNano(), 10)})
	pipe.Expire(ctx, histKey, historyWindow+time.Hour)
	count := pipe.ZCard(ctx, histKey)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return int(count.Val()), nil
}

func (s *antiDistillStore) Unsuspend(ctx context.Context, userID int64) error {
	if err := s.ready(); err != nil {
		return err
	}
	uid := strconv.FormatInt(userID, 10)
	pipe := s.rdb.TxPipeline()
	pipe.Del(ctx, antiDistillSuspendKeyPrefix+uid)
	pipe.Del(ctx, antiDistillSuspendHistoryPrefix+uid)
	pipe.ZRem(ctx, antiDistillSuspendedIndexKey, uid)
	_, err := pipe.Exec(ctx)
	return err
}

func (s *antiDistillStore) SuspensionCount(ctx context.Context, userID int64, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	key := antiDistillSuspendHistoryPrefix + strconv.FormatInt(userID, 10)
	n, err := s.rdb.ZCount(ctx, key, strconv.FormatInt(time.Now().Add(-window).Unix(), 10), "+inf").Result()
	return int(n), err
}

func (s *antiDistillStore) ListSuspended(ctx context.Context, now time.Time) ([]service.AntiDistillSuspension, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.rdb.ZRemRangeByScore(ctx, antiDistillSuspendedIndexKey, "-inf", strconv.FormatInt(now.Unix(), 10)).Err(); err != nil {
		return nil, err
	}
	vals, err := s.rdb.ZRangeWithScores(ctx, antiDistillSuspendedIndexKey, 0, 499).Result()
	if err != nil {
		return nil, err
	}
	out := make([]service.AntiDistillSuspension, 0, len(vals))
	for _, v := range vals {
		member, _ := v.Member.(string)
		uid, err := strconv.ParseInt(member, 10, 64)
		if err != nil {
			continue
		}
		// 管理员手动解除后索引可能残留，以实际暂停键为准
		if until, ok, err := s.GetSuspension(ctx, uid); err != nil || !ok || !until.After(now) {
			continue
		}
		out = append(out, service.AntiDistillSuspension{UserID: uid, Until: time.Unix(int64(v.Score), 0)})
	}
	return out, nil
}

// TryCooldown 在冷却期内只允许一次（SET NX）。
func (s *antiDistillStore) TryCooldown(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	return s.rdb.SetNX(ctx, antiDistillCooldownPrefix+key, "1", ttl).Result()
}

func (s *antiDistillStore) AddFingerprint(ctx context.Context, fingerprint string, ttl time.Duration) error {
	if err := s.ready(); err != nil {
		return err
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return nil
	}
	return s.rdb.Set(ctx, antiDistillFingerprintPrefix+fingerprint, "1", ttl).Err()
}

func (s *antiDistillStore) HasFingerprint(ctx context.Context, fingerprint string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return false, nil
	}
	n, err := s.rdb.Exists(ctx, antiDistillFingerprintPrefix+fingerprint).Result()
	return n > 0, err
}

func (s *antiDistillStore) DeleteFingerprint(ctx context.Context, fingerprint string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	n, err := s.rdb.Del(ctx, antiDistillFingerprintPrefix+strings.TrimSpace(fingerprint)).Result()
	return n > 0, err
}

func antiDistillHistoryKey(kind string, userID int64) string {
	return antiDistillHistoryPrefix + kind + ":" + strconv.FormatInt(userID, 10)
}

// AddHistory 记录一次事件并返回窗口内次数（含本次）。
func (s *antiDistillStore) AddHistory(ctx context.Context, kind string, userID int64, at time.Time, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	key := antiDistillHistoryKey(kind, userID)
	pipe := s.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "-inf", "("+strconv.FormatInt(at.Add(-window).UnixMilli(), 10))
	pipe.ZAdd(ctx, key, redis.Z{Score: float64(at.UnixMilli()), Member: strconv.FormatInt(at.UnixNano(), 10) + ":" + uuid.NewString()[:8]})
	pipe.Expire(ctx, key, window+time.Hour)
	count := pipe.ZCount(ctx, key, strconv.FormatInt(at.Add(-window).UnixMilli(), 10), "+inf")
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return int(count.Val()), nil
}

func (s *antiDistillStore) HistoryCount(ctx context.Context, kind string, userID int64, at time.Time, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	n, err := s.rdb.ZCount(ctx, antiDistillHistoryKey(kind, userID), strconv.FormatInt(at.Add(-window).UnixMilli(), 10), "+inf").Result()
	return int(n), err
}

const (
	antiDistillRiskTemplatePrefix = "anti_distill:risk:tpl:" // HyperLogLog：模板下的不同问题
	antiDistillRiskDupPrefix      = "anti_distill:risk:dup:" // 计数：同一问题出现次数
)

// RiskCounters 用一次 pipeline 完成模板去重计数与重复提问计数；窗口从首次出现开始计时。
func (s *antiDistillStore) RiskCounters(ctx context.Context, scope, templateHash, contentHash string, window time.Duration) (int64, int64, error) {
	if err := s.ready(); err != nil {
		return 0, 0, err
	}
	if window <= 0 {
		window = time.Hour
	}
	pipe := s.rdb.Pipeline()
	var distinctCmd, dupCmd *redis.IntCmd
	if templateHash != "" && contentHash != "" {
		key := antiDistillRiskTemplatePrefix + scope + ":" + templateHash
		pipe.PFAdd(ctx, key, contentHash)
		pipe.ExpireNX(ctx, key, window)
		distinctCmd = pipe.PFCount(ctx, key)
	}
	if contentHash != "" {
		key := antiDistillRiskDupPrefix + scope + ":" + contentHash
		dupCmd = pipe.Incr(ctx, key)
		pipe.ExpireNX(ctx, key, window)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, 0, err
	}
	var distinct, dup int64
	if distinctCmd != nil {
		distinct = distinctCmd.Val()
	}
	if dupCmd != nil {
		dup = dupCmd.Val()
	}
	return distinct, dup, nil
}

const antiDistillDailyStatsPrefix = "anti_distill:daily:" // HASH <yyyy-mm-dd>：checked/blocked/jev_reviewed 等每日累计

// AddDailyStats 把一批计数累加到指定日期，并设置过期时间。
func (s *antiDistillStore) AddDailyStats(ctx context.Context, day string, deltas map[string]int64, ttl time.Duration) error {
	if err := s.ready(); err != nil {
		return err
	}
	key := antiDistillDailyStatsPrefix + day
	pipe := s.rdb.TxPipeline()
	n := 0
	for field, delta := range deltas {
		if delta == 0 {
			continue
		}
		pipe.HIncrBy(ctx, key, field, delta)
		n++
	}
	if n == 0 {
		return nil
	}
	pipe.Expire(ctx, key, ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// GetDailyStats 读取多天的累计计数；没有数据的日期返回空 map。
func (s *antiDistillStore) GetDailyStats(ctx context.Context, days []string) (map[string]map[string]int64, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	pipe := s.rdb.Pipeline()
	cmds := make([]*redis.MapStringStringCmd, len(days))
	for i, day := range days {
		cmds[i] = pipe.HGetAll(ctx, antiDistillDailyStatsPrefix+day)
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	out := make(map[string]map[string]int64, len(days))
	for i, day := range days {
		row := map[string]int64{}
		for field, raw := range cmds[i].Val() {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
				row[field] = v
			}
		}
		out[day] = row
	}
	return out, nil
}

const (
	antiDistillDevicePointsPrefix  = "anti_distill:dev_pts:"  // ZSET <user_id>:<device_id>，同用户积分格式
	antiDistillDeviceSuspendPrefix = "anti_distill:dev_susp:" // STRING <user_id>:<device_id> = until(unix 秒)，TTL = 剩余时长
)

func antiDistillDeviceKey(userID int64, deviceID string) string {
	return strconv.FormatInt(userID, 10) + ":" + deviceID
}

// AddDevicePoints 写入一次终端积分并返回窗口内总分；points=0 时只读取总分。
func (s *antiDistillStore) AddDevicePoints(ctx context.Context, userID int64, deviceID, member string, points int, at time.Time, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	key := antiDistillDevicePointsPrefix + antiDistillDeviceKey(userID, deviceID)
	pipe := s.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(at.Add(-window).Unix(), 10))
	if points > 0 {
		pipe.ZAdd(ctx, key, redis.Z{Score: float64(at.Unix()), Member: fmt.Sprintf("%s|%d", member, points)})
		pipe.Expire(ctx, key, window+time.Hour)
	}
	all := pipe.ZRange(ctx, key, 0, -1)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	total := 0
	for _, m := range all.Val() {
		total += antiDistillMemberPoints(m)
	}
	return total, nil
}

// SuspendDevice 暂停单个终端到 until。
func (s *antiDistillStore) SuspendDevice(ctx context.Context, userID int64, deviceID string, until time.Time) error {
	if err := s.ready(); err != nil {
		return err
	}
	ttl := time.Until(until)
	if ttl <= 0 {
		return nil
	}
	return s.rdb.Set(ctx, antiDistillDeviceSuspendPrefix+antiDistillDeviceKey(userID, deviceID), strconv.FormatInt(until.Unix(), 10), ttl).Err()
}

func (s *antiDistillStore) GetDeviceSuspension(ctx context.Context, userID int64, deviceID string) (time.Time, bool, error) {
	if err := s.ready(); err != nil {
		return time.Time{}, false, err
	}
	val, err := s.rdb.Get(ctx, antiDistillDeviceSuspendPrefix+antiDistillDeviceKey(userID, deviceID)).Result()
	if errors.Is(err, redis.Nil) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	unix, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return time.Time{}, false, nil
	}
	return time.Unix(unix, 0), true, nil
}

const (
	antiDistillDeviceStrikePrefix = "anti_distill:dev_strike:"  // ZSET <user_id>:<device_id>，member=提问指纹，score=unix 秒
	antiDistillRefusalSigKey      = "anti_distill:refusal_sigs" // ZSET member=签名，score=过期 unix 秒
	antiDistillRefusalSigLimit    = 5000
	antiDistillRiskModelPrefix    = "anti_distill:risk:model:" // HyperLogLog：模板下出现过的不同模型
)

// AddDeviceStrike 记录终端一次被拦截的提问并返回窗口内不同提问数（同一提问重复只算一次）。
func (s *antiDistillStore) AddDeviceStrike(ctx context.Context, userID int64, deviceID, ask string, at time.Time, window time.Duration) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	key := antiDistillDeviceStrikePrefix + antiDistillDeviceKey(userID, deviceID)
	pipe := s.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(at.Add(-window).Unix(), 10))
	pipe.ZAdd(ctx, key, redis.Z{Score: float64(at.Unix()), Member: ask})
	pipe.Expire(ctx, key, window+time.Minute)
	n := pipe.ZCard(ctx, key)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return int(n.Val()), nil
}

// AddRefusalSignature 保存上游拒答提问签名；只保留最近 antiDistillRefusalSigLimit 条。
func (s *antiDistillStore) AddRefusalSignature(ctx context.Context, signature string, ttl time.Duration) error {
	if err := s.ready(); err != nil {
		return err
	}
	now := time.Now()
	pipe := s.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, antiDistillRefusalSigKey, "-inf", strconv.FormatInt(now.Unix(), 10))
	pipe.ZAdd(ctx, antiDistillRefusalSigKey, redis.Z{Score: float64(now.Add(ttl).Unix()), Member: signature})
	pipe.ZRemRangeByRank(ctx, antiDistillRefusalSigKey, 0, -antiDistillRefusalSigLimit-1)
	_, err := pipe.Exec(ctx)
	return err
}

// ListRefusalSignatures 返回未过期的拒答签名。
func (s *antiDistillStore) ListRefusalSignatures(ctx context.Context) ([]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.rdb.ZRangeArgs(ctx, redis.ZRangeArgs{
		Key: antiDistillRefusalSigKey, ByScore: true,
		Start: strconv.FormatInt(time.Now().Unix(), 10), Stop: "+inf",
	}).Result()
}

// RiskModelFanout 记录模板在窗口内被发往的模型并返回不同模型数。
func (s *antiDistillStore) RiskModelFanout(ctx context.Context, scope, key, model string, window time.Duration) (int64, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	if window <= 0 {
		window = time.Hour
	}
	k := antiDistillRiskModelPrefix + scope + ":" + key
	pipe := s.rdb.Pipeline()
	pipe.PFAdd(ctx, k, model)
	pipe.ExpireNX(ctx, k, window)
	cnt := pipe.PFCount(ctx, k)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return cnt.Val(), nil
}

// RemoveRefusalSignatures 删除某个提问指纹对应的全部签名。
func (s *antiDistillStore) RemoveRefusalSignatures(ctx context.Context, fingerprint string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	members, err := s.rdb.ZRange(ctx, antiDistillRefusalSigKey, 0, -1).Result()
	if err != nil {
		return false, err
	}
	var drop []any
	for _, m := range members {
		if strings.HasPrefix(m, fingerprint+"|") {
			drop = append(drop, m)
		}
	}
	if len(drop) == 0 {
		return false, nil
	}
	return true, s.rdb.ZRem(ctx, antiDistillRefusalSigKey, drop...).Err()
}
