package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// AntiDistillDeviceStore 按终端（用户 + device_id）保存积分与暂停状态；Redis 实现，可选能力。
type AntiDistillDeviceStore interface {
	AddDevicePoints(ctx context.Context, userID int64, deviceID, member string, points int, at time.Time, window time.Duration) (int, error)
	SuspendDevice(ctx context.Context, userID int64, deviceID string, until time.Time) error
	GetDeviceSuspension(ctx context.Context, userID int64, deviceID string) (time.Time, bool, error)
}

func (s *AntiDistillService) deviceStore() AntiDistillDeviceStore {
	if s == nil || s.store == nil {
		return nil
	}
	ds, _ := s.store.(AntiDistillDeviceStore)
	return ds
}

// devicePenaltyApplies 判断本次积分是否按终端处置。
func (s *AntiDistillService) devicePenaltyApplies(cfg *AntiDistillConfig, input AntiDistillCheckInput) bool {
	return cfg.DevicePenaltyEnabled && input.DeviceID != "" && input.deviceTrusted && input.UserID > 0 && s.deviceStore() != nil
}

// checkDeviceSuspension 拒绝暂停中的终端（不计分、不落日志，避免刷屏）。
func (s *AntiDistillService) checkDeviceSuspension(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput) *AntiDistillDecision {
	if !s.devicePenaltyApplies(cfg, input) {
		return nil
	}
	until, ok, err := s.deviceStore().GetDeviceSuspension(ctx, input.UserID, input.DeviceID)
	if err != nil || !ok {
		return nil
	}
	remaining := until.Sub(s.now())
	if remaining <= 0 {
		return nil
	}
	s.countBlocked()
	minutes := int((remaining + time.Minute - 1) / time.Minute)
	return &AntiDistillDecision{
		Blocked: true, StatusCode: http.StatusTooManyRequests, ErrorType: "rate_limit_error",
		Message: fmt.Sprintf("当前终端因多次命中模型使用政策风险规则已被临时暂停，请约 %d 分钟后重试（截止 %s）", minutes, until.Format("2006-01-02 15:04 MST")),
		Rule:    "device_suspended", RetryAfter: remaining, Suspended: true,
	}
}

// recordDevice 把积分记到终端上，达到暂停线时只暂停该终端。
func (s *AntiDistillService) recordDevice(ctx context.Context, cfg *AntiDistillConfig, input AntiDistillCheckInput, action, rule string, points int, detail, excerpt string) {
	ds := s.deviceStore()
	member := input.RequestID
	if member == "" {
		member = uuid.NewString()
	}
	total, err := ds.AddDevicePoints(ctx, input.UserID, input.DeviceID, member+":"+action, points, s.now(), cfg.pointsWindow())
	if err != nil {
		slog.Warn("anti_distill.add_device_points_failed", "user_id", input.UserID, "device", input.DeviceID, "error", err)
		total = 0
	}
	log := s.newLog(input, action, rule, true, detail+" scope=device", excerpt)
	log.ViolationCount = total
	if s.logRepo != nil {
		if err := s.logRepo.CreateLog(ctx, log); err != nil {
			slog.Warn("anti_distill.create_log_failed", "request_id", input.RequestID, "action", action, "error", err)
		}
	}
	slog.Info("anti_distill.hit", "request_id", input.RequestID, "user_id", input.UserID, "device", input.DeviceID,
		"action", action, "rule", rule, "points", points, "device_total", total)
	if err != nil || !cfg.PenaltiesEnabled || !cfg.SuspendEnabled || total < cfg.SuspendPoints || len(cfg.SuspendMinutes) == 0 {
		return
	}
	if s.isExempt(ctx, input.UserID) {
		return
	}
	if until, ok, err := ds.GetDeviceSuspension(ctx, input.UserID, input.DeviceID); err == nil && ok && until.After(s.now()) {
		return
	}
	minutes := cfg.SuspendMinutes[0]
	if total >= cfg.ChargePoints {
		minutes = cfg.SuspendMinutes[len(cfg.SuspendMinutes)-1]
	}
	until := s.now().Add(time.Duration(minutes) * time.Minute)
	if err := ds.SuspendDevice(ctx, input.UserID, input.DeviceID, until); err != nil {
		slog.Warn("anti_distill.suspend_device_failed", "user_id", input.UserID, "device", input.DeviceID, "error", err)
		return
	}
	s.recordPenalty(ctx, input, AntiDistillLevelDeviceSuspend, fmt.Sprintf("level=device_suspend device=%s minutes=%d until=%s points=%d",
		input.DeviceID, minutes, until.Format(time.RFC3339), total), false, total)
}
