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
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

// RetentionCheckInput is an unnamed struct alias matching retention.guard@1 without cross-leaf imports.
type RetentionCheckInput = struct {
	SpaceID        string
	NodeID         string
	AncestorIDs    []string
	OwnerAccountID string
	NodeCreatedAt  int64
	Operation      string
	NewTrashDays   int
	ActorIsAdmin   bool
}

// RetentionCheckResult is an unnamed struct alias matching retention.guard@1 without cross-leaf imports.
type RetentionCheckResult = struct {
	Allowed       bool
	BlockedBy     string
	HoldID        string
	PolicyID      string
	CaseNumber    string
	RetainUntilAt int64
	Reason        string
}

// RetentionGuard checks ScopeAccount legal holds before account anonymization or physical purge.
type RetentionGuard interface {
	CheckAllowed(ctx context.Context, in RetentionCheckInput) (RetentionCheckResult, error)
}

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

// Finalizer executes cooling-off account anonymization, soft-delete isolation, and hard-delete purge hooks.
type Finalizer struct {
	Store      api.LifecycleManagerStore
	AdminStore api.LifecycleAdminStore
	Retention  RetentionGuard
	RuntimeCfg runtimecfg.Reader
	Hooks      []content.CleanupHook
	Audit      audit.Recorder
	Clock      clock.Source
}

// RunSoftDeleteHooks executes every hook's optional reversible-safe OnSoftDelete isolation callback.
func (f *Finalizer) RunSoftDeleteHooks(ctx context.Context, accountID string) error {
	if strings.TrimSpace(accountID) == "" {
		return nil
	}
	var errs []error
	for _, h := range f.Hooks {
		if h.OnSoftDelete == nil {
			continue
		}
		if err := h.OnSoftDelete(ctx, accountID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// RunHardDeleteHooks executes every hook's PurgeAccount callback (falling back to AnonymizeAccount).
func (f *Finalizer) RunHardDeleteHooks(ctx context.Context, accountID string) error {
	if strings.TrimSpace(accountID) == "" {
		return nil
	}
	var errs []error
	for _, h := range f.Hooks {
		fn := h.PurgeAccount
		if fn == nil {
			fn = h.AnonymizeAccount
		}
		if fn == nil {
			continue
		}
		if err := fn(ctx, accountID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// InspectAccountImpact queries every hook that implements optional InspectImpact and collects domain counts.
func (f *Finalizer) InspectAccountImpact(ctx context.Context, accountID string) ([]content.AccountImpact, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, nil
	}
	out := make([]content.AccountImpact, 0, len(f.Hooks))
	for _, h := range f.Hooks {
		if h.InspectImpact == nil {
			continue
		}
		imp, err := h.InspectImpact(ctx, accountID)
		if err != nil {
			// Best-effort read-only preview: omit failing domain rather than breaking the entire impact panel.
			continue
		}
		if imp.Domain == "" {
			imp.Domain = h.ID
		}
		out = append(out, imp)
	}
	return out, nil
}

func (f *Finalizer) runAnonymizeHooks(ctx context.Context, accountID string) error {
	var errs []error
	for _, h := range f.Hooks {
		if h.AnonymizeAccount == nil {
			continue
		}
		if err := h.AnonymizeAccount(ctx, accountID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (f *Finalizer) checkLegalHold(ctx context.Context, accountID string) (bool, error) {
	if f.Retention == nil {
		return true, nil
	}
	res, err := f.Retention.CheckAllowed(ctx, RetentionCheckInput{
		OwnerAccountID: accountID,
		Operation:      "purge",
		ActorIsAdmin:   false,
	})
	if err != nil {
		return false, err
	}
	return res.Allowed, nil
}

// FinalizeAccount atomically transitions one due deactivating account to anonymized,
// executes every registered accounts.cleanup@1 hook, and writes an immutable audit event.
func (f *Finalizer) FinalizeAccount(ctx context.Context, accountID string) (bool, error) {
	if f.Store == nil || strings.TrimSpace(accountID) == "" {
		return false, nil
	}
	allowed, holdErr := f.checkLegalHold(ctx, accountID)
	if holdErr != nil {
		return false, holdErr
	}
	if !allowed {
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
	joined := f.runAnonymizeHooks(ctx, accountID)
	if joined == nil && f.AdminStore != nil {
		// Best-effort completion marker so sweep retries only accounts whose hooks failed.
		_ = f.AdminStore.MarkCleanupCompleted(ctx, accountID, now)
	}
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

// SweepDue finds all due deactivations, pending failed cleanups, and (when enabled) overdue soft-deletes.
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
	if f.AdminStore != nil {
		if pending, pErr := f.AdminStore.ListPendingAnonymizationCleanup(ctx, 100); pErr == nil {
			for _, accountID := range pending {
				if retryErr := f.runAnonymizeHooks(ctx, accountID); retryErr != nil {
					errs = append(errs, retryErr)
					continue
				}
				_ = f.AdminStore.MarkCleanupCompleted(ctx, accountID, now)
				processed++
			}
		} else {
			errs = append(errs, pErr)
		}

		policy := credentials.LoadLoginSecurityPolicy(ctx, f.RuntimeCfg)
		if policy.SoftDeleteAutoPurgeEnabled && policy.AllowAdminHardDelete {
			duePurges, purgeErr := f.AdminStore.ListDueSoftDeletePurges(ctx, now, 50)
			if purgeErr != nil {
				errs = append(errs, purgeErr)
			} else {
				for _, cred := range duePurges {
					allowed, holdErr := f.checkLegalHold(ctx, cred.UUID)
					if holdErr != nil {
						errs = append(errs, holdErr)
						continue
					}
					if !allowed {
						continue
					}
					if hookErr := f.RunHardDeleteHooks(ctx, cred.UUID); hookErr != nil {
						errs = append(errs, hookErr)
						continue
					}
					var uid int64
					if cred.UID != nil {
						uid = *cred.UID
					}
					if delErr := f.AdminStore.HardDeleteAccount(ctx, cred.UUID, uid); delErr != nil {
						errs = append(errs, delErr)
						continue
					}
					audit.Emit(ctx, f.Audit, audit.Event{
						Action:  audit.Define("accounts.admin_hard_delete"),
						Object:  audit.Ref("account", cred.UUID),
						Outcome: audit.Succeeded,
					})
					processed++
				}
			}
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
