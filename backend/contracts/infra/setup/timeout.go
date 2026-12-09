package setup

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

// TimeoutPolicy budgets one synchronous setup operation. Stages share the total.
type TimeoutPolicy struct {
	ProbePerStore, Startup, Finalize, MaxTimeout, CleanupGrace time.Duration
}

func defaultTimeoutPolicy() TimeoutPolicy {
	return TimeoutPolicy{
		ProbePerStore: 15 * time.Second,
		Startup:       5 * time.Minute,
		Finalize:      30 * time.Second,
		MaxTimeout:    15 * time.Minute,
		CleanupGrace:  30 * time.Second,
	}
}

const (
	probeBudgetKey    = "KANRI_SETUP_PROBE_BUDGET_PER_STORE"
	startupBudgetKey  = "KANRI_STARTUP_BUDGET"
	finalizeBudgetKey = "KANRI_SETUP_FINALIZE_BUDGET"
	maxBudgetKey      = "KANRI_SETUP_MAX_TIMEOUT"
	cleanupBudgetKey  = "KANRI_SETUP_CLEANUP_GRACE"
)

func TimeoutPolicyKeys() []string {
	return []string{probeBudgetKey, startupBudgetKey, finalizeBudgetKey, maxBudgetKey, cleanupBudgetKey}
}

func ParseTimeoutPolicy(values map[string]string) (TimeoutPolicy, error) {
	p := defaultTimeoutPolicy()
	for _, field := range []struct {
		key  string
		dest *time.Duration
	}{
		{probeBudgetKey, &p.ProbePerStore}, {startupBudgetKey, &p.Startup},
		{finalizeBudgetKey, &p.Finalize}, {maxBudgetKey, &p.MaxTimeout}, {cleanupBudgetKey, &p.CleanupGrace},
	} {
		raw, present := values[field.key]
		if !present {
			continue
		}
		value, err := time.ParseDuration(raw)
		if err != nil || value <= 0 {
			return TimeoutPolicy{}, &config.FieldError{Field: field.key}
		}
		*field.dest = value
	}
	if p.MaxTimeout < time.Second {
		return TimeoutPolicy{}, &config.FieldError{Field: maxBudgetKey}
	}
	return p, nil
}

func (p TimeoutPolicy) Budget(stores int, override *int64) (time.Duration, error) {
	if override != nil {
		if *override < 1 || *override > int64(p.MaxTimeout/time.Second) {
			return 0, errors.New("timeoutSeconds outside the deployment limit")
		}
		return time.Duration(*override) * time.Second, nil
	}
	if stores < 0 {
		return 0, errors.New("negative setup store count")
	}
	if p.Startup >= p.MaxTimeout || p.Finalize >= p.MaxTimeout-p.Startup {
		return p.MaxTimeout, nil
	}
	base := p.Startup + p.Finalize
	if int64(stores) > int64((p.MaxTimeout-base)/p.ProbePerStore) {
		return p.MaxTimeout, nil
	}
	return base + time.Duration(stores)*p.ProbePerStore, nil
}

type PublicTimeoutPolicy struct {
	ProbePerStoreSeconds float64 `json:"probePerStoreSeconds"`
	StartupSeconds       float64 `json:"startupSeconds"`
	FinalizeSeconds      float64 `json:"finalizeSeconds"`
	MaxTimeoutSeconds    float64 `json:"maxTimeoutSeconds"`
	CleanupGraceSeconds  float64 `json:"cleanupGraceSeconds"`
}

func (p TimeoutPolicy) Public() PublicTimeoutPolicy {
	return PublicTimeoutPolicy{
		ProbePerStoreSeconds: p.ProbePerStore.Seconds(),
		StartupSeconds:       p.Startup.Seconds(),
		FinalizeSeconds:      p.Finalize.Seconds(),
		MaxTimeoutSeconds:    p.MaxTimeout.Seconds(),
		CleanupGraceSeconds:  p.CleanupGrace.Seconds(),
	}
}

// SetTimeoutPolicy is called before the coordinator is exposed to requests.
func (c *Coordinator) SetTimeoutPolicy(policy TimeoutPolicy) { c.timeoutPolicy = policy }
func (c *Coordinator) TimeoutPolicy() TimeoutPolicy {
	if c == nil || c.timeoutPolicy == (TimeoutPolicy{}) {
		return defaultTimeoutPolicy()
	}
	return c.timeoutPolicy
}

type ActivationError struct {
	Stage string
	Err   error
}

func (e *ActivationError) Error() string { return e.Stage + ": " + e.Err.Error() }
func (e *ActivationError) Unwrap() error { return e.Err }

var ErrRollback = errors.New("setup rollback incomplete")

type cleanupKey struct{}
type cleanupWindow struct {
	deadline func() time.Time
}

// WithCleanupBudget shares one grace period among host drain and topology rollback.
func WithCleanupBudget(ctx context.Context, grace time.Duration) context.Context {
	limit, limited := ctx.Deadline()
	window := cleanupWindow{deadline: sync.OnceValue(func() time.Time {
		now := time.Now()
		if limited && limit.Before(now) {
			now = limit
		}
		// Reserve the final tenth of grace for sending the outcome if cleanup expires.
		return now.Add(grace - grace/10)
	})}
	return context.WithValue(ctx, cleanupKey{}, window)
}

func CleanupContext(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	if window, ok := ctx.Value(cleanupKey{}).(cleanupWindow); ok {
		return context.WithDeadline(context.WithoutCancel(ctx), window.deadline())
	}
	return context.WithTimeout(context.WithoutCancel(ctx), grace)
}
