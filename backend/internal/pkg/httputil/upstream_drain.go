package httputil

import (
	"context"
	"errors"
	"sync"
	"time"
)

const DefaultUpstreamDrainTimeout = 180 * time.Second

type upstreamDrainKey struct{}
type upstreamDrainPolicy struct {
	client  context.Context
	timeout time.Duration
}

var ErrUpstreamFirstOutputTimeout = errors.New("upstream first output deadline exceeded")

type firstOutputKey struct{}
type firstOutputBudget struct {
	ctx   context.Context
	timer *time.Timer
}

// WithUpstreamFirstOutputDeadline attaches a shared budget to upstream attempts
// without applying it to the downstream request or the rest of a healthy stream.
func WithUpstreamFirstOutputDeadline(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	budgetCtx, cancel := context.WithCancelCause(context.Background())
	budget := &firstOutputBudget{ctx: budgetCtx}
	expire := func() { cancel(ErrUpstreamFirstOutputTimeout) }
	if delay := time.Until(deadline); delay > 0 {
		budget.timer = time.AfterFunc(delay, expire)
	} else {
		expire()
	}
	return context.WithValue(ctx, firstOutputKey{}, budget), func() {
		if budget.timer != nil {
			budget.timer.Stop()
		}
		cancel(context.Canceled)
	}
}

func MarkUpstreamFirstOutput(ctx context.Context) {
	if budget, ok := ctx.Value(firstOutputKey{}).(*firstOutputBudget); ok && budget.timer != nil {
		budget.timer.Stop()
	}
}

func UpstreamFirstOutputTimedOut(ctx context.Context) bool {
	budget, ok := ctx.Value(firstOutputKey{}).(*firstOutputBudget)
	return ok && errors.Is(context.Cause(budget.ctx), ErrUpstreamFirstOutputTimeout)
}

// DetachUpstreamContext keeps billing reads alive after the client leaves. It
// records the original cancellation signal without starting a timer or changing
// existing construction-time release semantics. The transport owns the actual
// attempt lifetime and installs the bounded drain when sending the request.
func DetachUpstreamContext(ctx context.Context, timeout ...time.Duration) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	policy := upstreamDrainPolicy{client: ctx}
	if previous, ok := ctx.Value(upstreamDrainKey{}).(upstreamDrainPolicy); ok {
		policy = previous
	}
	if len(timeout) > 0 && timeout[0] > 0 {
		policy.timeout = timeout[0]
	}
	return context.WithValue(context.WithoutCancel(ctx), upstreamDrainKey{}, policy)
}

// NewUpstreamAttemptContext starts a total drain budget when the original client
// context is cancelled. Incoming bytes do not extend this budget. Until then the
// request may stream for arbitrarily long, and late usage remains readable
// throughout the drain window. release must run on error or response-body close.
func NewUpstreamAttemptContext(parent context.Context, defaultTimeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancelWithCause := context.WithCancelCause(parent)
	cancel := func() { cancelWithCause(context.Canceled) }
	if budget, ok := parent.Value(firstOutputKey{}).(*firstOutputBudget); ok {
		onBudgetDone := func() { cancelWithCause(context.Cause(budget.ctx)) }
		stop := context.AfterFunc(budget.ctx, onBudgetDone)
		if budget.ctx.Err() != nil {
			onBudgetDone()
		}
		cancel = func() {
			stop()
			cancelWithCause(context.Canceled)
		}
	}
	policy, ok := parent.Value(upstreamDrainKey{}).(upstreamDrainPolicy)
	if !ok || policy.client.Done() == nil {
		return ctx, cancel
	}
	timeout := policy.timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout <= 0 {
		timeout = DefaultUpstreamDrainTimeout
	}
	var mu sync.Mutex
	var timer *time.Timer
	closed := false
	startDrain := func() {
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			timer = time.AfterFunc(timeout, cancel)
		}
	}
	stop := context.AfterFunc(policy.client, startDrain)
	return ctx, func() {
		stop()
		mu.Lock()
		closed = true
		if timer != nil {
			timer.Stop()
		}
		mu.Unlock()
		cancel()
	}
}
