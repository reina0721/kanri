package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

const (
	HandlerIDFinalizeDeactivation = "accounts.finalize-deactivation"
	ScheduleIDDeactivationSweep   = "accounts.deactivation-sweep"
	SweepInterval                 = 15 * time.Minute
)

// CleanupHooks collects passive accounts.cleanup@1 contributions before sealing.
type CleanupHooks struct {
	mu     sync.Mutex
	sealed bool
	byID   map[string]content.CleanupHook
}

func NewCleanupHooks() *CleanupHooks {
	return &CleanupHooks{}
}

func (*CleanupHooks) CleanupHookID(h content.CleanupHook) string {
	return h.ID
}

func (c *CleanupHooks) AddCleanupHook(h content.CleanupHook) error {
	if c == nil {
		return errors.New("nil accounts cleanup hooks registry")
	}
	id := strings.TrimSpace(h.ID)
	if id == "" || h.AnonymizeAccount == nil {
		return errors.New("invalid accounts cleanup hook")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return errors.New("accounts cleanup hooks registry is already sealed")
	}
	if c.byID == nil {
		c.byID = make(map[string]content.CleanupHook)
	}
	if _, dup := c.byID[id]; dup {
		return errors.New("duplicate accounts cleanup hook id")
	}
	h.ID = id
	c.byID[id] = h
	return nil
}

// Seal freezes the registry and returns all cleanup hooks sorted deterministically by ID.
func (c *CleanupHooks) Seal() []content.CleanupHook {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sealed = true
	out := make([]content.CleanupHook, 0, len(c.byID))
	for _, id := range slices.Sorted(maps.Keys(c.byID)) {
		out = append(out, c.byID[id])
	}
	return out
}

type jobPayload struct {
	AccountID string `json:"accountId,omitempty"`
	Sweep     bool   `json:"sweep,omitempty"`
}

// Finalizer executes cooling-off account anonymization and invokes all registered cleanup hooks.
type Finalizer struct {
	Store api.LifecycleManagerStore
	Hooks []content.CleanupHook
	Audit audit.Recorder
	Clock clock.Source
}

// FinalizeAccount atomically transitions one due deactivating account to anonymized,
// executes every registered accounts.cleanup@1 hook, and writes an immutable audit event.
func (f *Finalizer) FinalizeAccount(ctx context.Context, accountID string) (bool, error) {
	if f.Store == nil || strings.TrimSpace(accountID) == "" {
		return false, nil
	}
	now := clock.Now(f.Clock).UnixMilli()
	finalized, err := f.Store.FinalizeDeactivation(ctx, accountID, now)
	if err != nil {
		return false, err
	}
	if !finalized {
		return false, nil
	}
	var hookErrs []error
	for _, h := range f.Hooks {
		if h.AnonymizeAccount == nil {
			continue
		}
		if err := h.AnonymizeAccount(ctx, accountID); err != nil {
			hookErrs = append(hookErrs, err)
		}
	}
	joined := errors.Join(hookErrs...)
	outcome := audit.Succeeded
	if joined != nil {
		outcome = audit.Failed
	}
	audit.Emit(ctx, f.Audit, audit.Event{
		Action:  audit.Define("accounts.deactivation.finalize"),
		Object:  audit.Ref("account", accountID),
		Outcome: outcome,
	})
	return true, joined
}

// SweepDue finds all deactivating accounts whose scheduledDeletionAt has elapsed and finalizes each one.
func (f *Finalizer) SweepDue(ctx context.Context) (int, error) {
	if f.Store == nil {
		return 0, nil
	}
	now := clock.Now(f.Clock).UnixMilli()
	due, err := f.Store.ListDueDeactivations(ctx, now, 100)
	if err != nil {
		return 0, err
	}
	processed := 0
	var errs []error
	for _, accountID := range due {
		done, finErr := f.FinalizeAccount(ctx, accountID)
		if done {
			processed++
		}
		if finErr != nil {
			errs = append(errs, finErr)
		}
	}
	return processed, errors.Join(errs...)
}

// HandlerSpec returns the jobs.handlers@1 specification for delayed and sweep deactivation finalization.
func (f *Finalizer) HandlerSpec() jobs.HandlerSpec {
	return jobs.HandlerSpec{
		ID:    HandlerIDFinalizeDeactivation,
		Queue: jobs.QueueGeneral,
		Kind:  HandlerIDFinalizeDeactivation,
		Lease: 5 * time.Minute,
		Handle: func(ctx context.Context, job jobs.JobContext) error {
			var p jobPayload
			if len(job.Payload) > 0 {
				if err := json.Unmarshal(job.Payload, &p); err != nil {
					return err
				}
			}
			if strings.TrimSpace(p.AccountID) != "" {
				_, err := f.FinalizeAccount(ctx, strings.TrimSpace(p.AccountID))
				return err
			}
			_, err := f.SweepDue(ctx)
			return err
		},
	}
}

// ScheduleSpec returns the 15-minute recurring fallback sweep schedule for overdue deactivations.
func ScheduleSpec() jobs.ScheduleSpec {
	return jobs.ScheduleSpec{
		ID:       ScheduleIDDeactivationSweep,
		Queue:    jobs.QueueGeneral,
		Kind:     HandlerIDFinalizeDeactivation,
		Interval: SweepInterval,
		Payload:  []byte(`{"sweep":true}`),
	}
}
