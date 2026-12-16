//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newAffiliateExclusionTestService(excluded string) (*AffiliateService, *paymentFulfillmentAffiliateRepoStub) {
	inviterID := int64(9101)
	repo := &paymentFulfillmentAffiliateRepoStub{
		inviteeSummary: &AffiliateSummary{UserID: 9102, AffCode: "INVITEE", InviterID: &inviterID, CreatedAt: time.Now().Add(-time.Hour)},
		inviterSummary: &AffiliateSummary{UserID: inviterID, AffCode: "INVITER", CreatedAt: time.Now().Add(-2 * time.Hour)},
	}
	values := map[string]string{
		SettingKeyAffiliateEnabled:           "true",
		SettingKeyAffiliateRebateRate:        "10",
		SettingKeyAffiliateRebateFreezeHours: "0",
	}
	if excluded != "" {
		values[SettingRechargeBonusExcludedUserIDs] = excluded
	}
	settings := NewSettingService(&paymentFulfillmentSettingRepoStub{values: values}, nil)
	return NewAffiliateService(repo, settings, nil, nil), repo
}

func TestAccrueInviteRebateSkipsExcludedInvitee(t *testing.T) {
	svc, repo := newAffiliateExclusionTestService("[9102]")
	rebate, err := svc.AccrueInviteRebate(context.Background(), 9102, 100)
	require.NoError(t, err)
	require.Zero(t, rebate)
	require.Empty(t, repo.accrueCalls)
}

func TestAccrueInviteRebateSkipsExcludedInviter(t *testing.T) {
	svc, repo := newAffiliateExclusionTestService("[9101]")
	rebate, err := svc.AccrueInviteRebate(context.Background(), 9102, 100)
	require.NoError(t, err)
	require.Zero(t, rebate)
	require.Empty(t, repo.accrueCalls)
}

func TestAccrueInviteRebateStillPaysWhenNotExcluded(t *testing.T) {
	svc, repo := newAffiliateExclusionTestService("[1]")
	rebate, err := svc.AccrueInviteRebate(context.Background(), 9102, 100)
	require.NoError(t, err)
	require.InDelta(t, 10.0, rebate, 1e-9)
	require.Len(t, repo.accrueCalls, 1)
}
