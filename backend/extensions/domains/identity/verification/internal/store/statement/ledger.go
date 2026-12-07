// Package statement stores the facts a synchronous verification mail sender
// can prove. It has no connection to SMTP or to a challenge collection.
package statement

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

const Collection = store.ColDeliveryStatements

var (
	errUnavailable = errors.New("verification delivery statements unavailable")
	errInvalid     = errors.New("invalid verification delivery statement")
	errConflict    = errors.New("verification delivery statement no longer matches")
)

type statementDoc struct {
	ID               string     `ds:"_id"`
	Kind             string     `ds:"kind"`
	ReservedAt       time.Time  `ds:"reservedAt"`
	Outcome          string     `ds:"outcome"`
	Restoration      string     `ds:"restoration"`
	Revision         int64      `ds:"revision"`
	Open             bool       `ds:"open"`
	RecordedAt       *time.Time `ds:"recordedAt,omitempty"`
	ReviewedRevision int64      `ds:"reviewedRevision,omitempty"`
	ReviewedAt       *time.Time `ds:"reviewedAt,omitempty"`
}

type Ledger struct{ handle datastore.Handle }

func New(handle datastore.Handle) *Ledger { return &Ledger{handle: handle} }

func (l *Ledger) store() (datastore.Store, error) {
	if l == nil || l.handle == nil {
		return nil, errUnavailable
	}
	st, err := l.handle.Store()
	if err != nil || st == nil {
		return nil, errUnavailable
	}
	return st, nil
}

// Reserve participates in the exact transaction and store which wrote the code.
// No caller-supplied purpose, owner or mail data enters the statement.
func (l *Ledger) Reserve(ctx context.Context, challengeStore datastore.Store, id string, bound bool, at time.Time) error {
	st, err := l.store()
	if err != nil {
		return err
	}
	if challengeStore == nil || st.ID() != challengeStore.ID() || !st.InTx(ctx) {
		return errUnavailable
	}
	if !store.ValidHexID(id) {
		return errInvalid
	}
	kind := "general"
	if bound {
		kind = "factor"
	}
	doc := statementDoc{
		ID:          id,
		Kind:        kind,
		ReservedAt:  at.UTC(),
		Outcome:     "reserved",
		Restoration: "pending",
		Revision:    1,
		Open:        true,
	}
	return st.Collection(Collection).Insert(ctx, doc)
}

func (l *Ledger) Accepted(ctx context.Context, id string, outcome string) error {
	if outcome != "accepted" {
		return errInvalid
	}
	return l.record(ctx, id, outcome, "none", false)
}

func (l *Ledger) Rejected(ctx context.Context, id string, outcome string, matched bool, restoreErr error) error {
	switch outcome {
	case "pre_send", "rejected", "unknown":
	default:
		return errInvalid
	}
	restoration := "superseded"
	if restoreErr != nil {
		restoration = "failed"
	} else if matched {
		restoration = "restored"
	}
	return l.record(ctx, id, outcome, restoration, outcome == "unknown" || restoration == "failed")
}

func (l *Ledger) record(ctx context.Context, id string, outcome, restoration string, open bool) error {
	st, err := l.store()
	if err != nil {
		return err
	}
	if !store.ValidHexID(id) {
		return errInvalid
	}
	c := st.Collection(Collection)
	from := []datastore.Filter{datastore.Eq("outcome", "reserved")}
	// A caller which retains the original in-memory CAS can report a later
	// confirmed repair. A repeated result must not reopen an acknowledged row.
	if restoration == "restored" || restoration == "superseded" {
		from = append(from, datastore.And(datastore.Eq("outcome", outcome), datastore.Eq("restoration", "failed")))
	}
	upd := datastore.NewUpdate().
		Set("outcome", outcome).
		Set("restoration", restoration).
		Set("open", open).
		Set("recordedAt", time.Now().UTC()).
		Inc("revision", int64(1))
	matched, err := c.UpdateOne(ctx, datastore.And(datastore.Eq("_id", id), datastore.Or(from...)), upd)
	if err != nil || matched == 1 {
		return err
	}
	n, err := c.Count(ctx, datastore.And(
		datastore.Eq("_id", id),
		datastore.Eq("outcome", outcome),
		datastore.Eq("restoration", restoration),
	))
	if err != nil || n == 1 {
		return err
	}
	return errConflict
}
