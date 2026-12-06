package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestHandleFailoverError_QuotaExhaustedSkipsSameAccountRetry(t *testing.T) {
	fs := NewFailoverState(10, false)
	mock := &mockTempUnscheduler{}
	err := &service.UpstreamFailoverError{
		StatusCode:             http.StatusTooManyRequests,
		ResponseBody:           []byte(`{"error":{"message":"Insufficient balance, withholding failed","type":"insufficient_quota"}}`),
		RetryableOnSameAccount: true,
	}
	action := fs.HandleFailoverError(context.Background(), mock, 170, service.PlatformAnthropic, 3, err)
	require.Equal(t, FailoverContinue, action)
	require.Equal(t, 0, fs.SameAccountRetryCount[170], "余额不足不应在同一账号重试")
	require.Equal(t, 1, fs.SwitchCount)
	_, excluded := fs.FailedAccountIDs[170]
	require.True(t, excluded)
}

func TestHandleFailoverError_TimeBudgetExhausted(t *testing.T) {
	SetFailoverMaxElapsed(30 * time.Second)
	t.Cleanup(func() { SetFailoverMaxElapsed(0) })
	fs := NewFailoverState(10, false)
	fs.StartedAt = time.Now().Add(-31 * time.Second)
	err := &service.UpstreamFailoverError{StatusCode: http.StatusBadGateway}
	action := fs.HandleFailoverError(context.Background(), &mockTempUnscheduler{}, 1, service.PlatformAnthropic, 3, err)
	require.Equal(t, FailoverExhausted, action)

	fs.LastFailoverErr = &service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}
	require.Equal(t, FailoverExhausted, fs.HandleSelectionExhausted(context.Background()))
}

func TestHandleFailoverError_TimeBudgetDisabled(t *testing.T) {
	SetFailoverMaxElapsed(0)
	fs := NewFailoverState(10, false)
	fs.StartedAt = time.Now().Add(-10 * time.Minute)
	err := &service.UpstreamFailoverError{StatusCode: http.StatusBadGateway}
	action := fs.HandleFailoverError(context.Background(), &mockTempUnscheduler{}, 1, service.PlatformAnthropic, 3, err)
	require.Equal(t, FailoverContinue, action)
}
