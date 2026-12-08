package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const clientDisconnectBillingSettingKey = "client_disconnect_billing_policy"

type ClientDisconnectBillingPolicy struct {
	UseLegacyRules        bool `json:"use_legacy_rules"`
	WaiveBeforeContent    bool `json:"waive_before_content"`
	WaiveUnverifiedOutput bool `json:"waive_unverified_output"`
	WaiveVerifiedOutput   bool `json:"waive_verified_output"`
}

type cachedClientDisconnectBillingPolicy struct {
	policy     *ClientDisconnectBillingPolicy
	validUntil time.Time
}

func defaultClientDisconnectBillingPolicy(cfg *config.Config) ClientDisconnectBillingPolicy {
	return ClientDisconnectBillingPolicy{
		WaiveBeforeContent:    cfg == nil || !cfg.Gateway.BillIncompleteStreamWithoutContent,
		WaiveUnverifiedOutput: true,
	}
}

func (s *SettingService) getClientDisconnectBillingPolicy(ctx context.Context) (*ClientDisconnectBillingPolicy, error) {
	raw, err := s.settingRepo.GetValue(ctx, clientDisconnectBillingSettingKey)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Merge with defaults so a setting written by an older version stays safe.
	policy := defaultClientDisconnectBillingPolicy(s.cfg)
	if err := json.Unmarshal([]byte(raw), &policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func (s *SettingService) GetClientDisconnectBillingPolicy(ctx context.Context) (ClientDisconnectBillingPolicy, error) {
	policy, err := s.getClientDisconnectBillingPolicy(ctx)
	if policy == nil {
		return defaultClientDisconnectBillingPolicy(s.cfg), err
	}
	return *policy, err
}

func (s *SettingService) SetClientDisconnectBillingPolicy(ctx context.Context, policy ClientDisconnectBillingPolicy) error {
	data, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	s.clientDisconnectPolicyMu.Lock()
	defer s.clientDisconnectPolicyMu.Unlock()
	if err := s.settingRepo.Set(ctx, clientDisconnectBillingSettingKey, string(data)); err != nil {
		return err
	}
	s.clientDisconnectPolicyCache.Store(&cachedClientDisconnectBillingPolicy{&policy, time.Now().Add(30 * time.Second)})
	return nil
}

// Only disconnects need the runtime policy. A missing record retains the legacy
// configuration, and a read failure keeps the last known decision.
func (s *SettingService) clientDisconnectBillingPolicy(ctx context.Context) *ClientDisconnectBillingPolicy {
	if s == nil || s.settingRepo == nil {
		return nil
	}
	if cached := s.clientDisconnectPolicyCache.Load(); cached != nil && time.Now().Before(cached.validUntil) {
		return cached.policy
	}
	s.clientDisconnectPolicyMu.Lock()
	defer s.clientDisconnectPolicyMu.Unlock()
	prior := s.clientDisconnectPolicyCache.Load()
	if prior != nil && time.Now().Before(prior.validUntil) {
		return prior.policy
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	policy, err := s.getClientDisconnectBillingPolicy(dbCtx)
	ttl := 30 * time.Second
	if err != nil {
		slog.Warn("read client disconnect billing policy", "error", err)
		ttl = 5 * time.Second
		// On cold start, inability to read an administrator's choice must
		// not silently re-enable charges from the legacy YAML override.
		policy = &ClientDisconnectBillingPolicy{UseLegacyRules: true, WaiveBeforeContent: true, WaiveUnverifiedOutput: true, WaiveVerifiedOutput: true}
		if prior != nil && prior.policy != nil {
			policy = prior.policy
		}
	}
	s.clientDisconnectPolicyCache.Store(&cachedClientDisconnectBillingPolicy{policy, time.Now().Add(ttl)})
	return policy
}

func (s *SettingService) UseTimedDisconnectBilling(ctx context.Context) bool {
	policy := s.clientDisconnectBillingPolicy(ctx)
	return policy == nil || !policy.UseLegacyRules
}

func (s *GatewayService) waiveDisconnectBeforeContent(ctx context.Context) bool {
	if policy := s.settingService.clientDisconnectBillingPolicy(ctx); policy != nil {
		return policy.WaiveBeforeContent
	}
	return defaultClientDisconnectBillingPolicy(s.cfg).WaiveBeforeContent
}
