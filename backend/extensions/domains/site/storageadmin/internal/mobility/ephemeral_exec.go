package mobility

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// execEphemeralSwitch performs a zero-restart Cache or Pub/Sub baton pass (Idle -> Active -> Draining)
// by saving a rollback binding snapshot and invoking TopologyManager.ApplyBindings, which activates
// Registry's dual-read Cache drain window or dual-publish SHA-256 deduplicating PubSub bridge.
func (e *Engine) execEphemeralSwitch(ctx context.Context, rec *JobRecord, kind storage.StoreKind) error {
	if e.coord == nil || e.manager == nil {
		return errors.New("mobility coordinator unavailable")
	}
	if sig, sigErr := e.checkControlSignal(ctx, rec.JobID); sigErr != nil {
		return sigErr
	} else if sig == StatusPaused || sig == StatusCancelled {
		return nil
	}
	doc := e.coord.TopologyDocumentCopy()
	srcID := strings.TrimSpace(rec.SourceStoreID)
	if len(rec.Options.Owners) == 0 && rec.Options.BindRole == "" {
		switch kind {
		case storage.KindCache:
			if doc.Roles.Cache != srcID {
				return fmt.Errorf("%w: source store %q is not currently bound to cache role (%q)", ErrInvalidJob, srcID, doc.Roles.Cache)
			}
		case storage.KindPubSub:
			if doc.Roles.PubSub != srcID {
				return fmt.Errorf("%w: source store %q is not currently bound to pubsub role (%q)", ErrInvalidJob, srcID, doc.Roles.PubSub)
			}
		}
	}
	if rec.RollbackRoles == nil {
		origRoles := doc.Roles
		origBindings := doc.Clone().Bindings
		rec.RollbackRoles = &origRoles
		rec.RollbackBindings = origBindings
	}

	if err := e.performBindingCutover(ctx, rec); err != nil {
		return err
	}
	rec.Progress.TotalItems = 1
	rec.Progress.ProcessedItems = 1
	rec.Progress.VerifiedItems = 1
	rec.Progress.CurrentPhase = "draining_grace_active"
	return nil
}
