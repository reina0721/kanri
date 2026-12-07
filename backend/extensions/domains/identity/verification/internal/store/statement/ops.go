package statement

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

type Item = api.Receipt

func validReceipt(i Item) bool {
	if i.Kind != "general" && i.Kind != "factor" || i.Revision < 1 || i.ReservedAt.IsZero() {
		return false
	}
	switch i.Outcome {
	case "reserved":
		return i.Restoration == "pending"
	case "accepted":
		return i.Restoration == "none"
	case "pre_send", "rejected", "unknown":
		return i.Restoration == "restored" || i.Restoration == "superseded" || i.Restoration == "failed"
	}
	return false
}

// Pending returns up to 32 reviewable receipts and one lookahead. A cursor
// refers to immutable ordering fields even after another operator reviews it.
func (l *Ledger) Pending(ctx context.Context, before time.Time, after string) ([]Item, error) {
	if before.IsZero() {
		return nil, errInvalid
	}
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	c := st.Collection(Collection)
	clauses := []datastore.Filter{
		datastore.Eq("open", true),
		datastore.Lte("reservedAt", before.UTC()),
	}
	if after != "" {
		if !store.ValidHexID(after) {
			return nil, errInvalid
		}
		var cursorDoc statementDoc
		found, err := c.FindOne(ctx, datastore.Eq("_id", after), &cursorDoc, datastore.WithOnePrimaryRead())
		if err != nil {
			return nil, err
		}
		if !found || cursorDoc.ReservedAt.IsZero() || cursorDoc.ReservedAt.After(before) {
			return nil, errInvalid
		}
		reserved := cursorDoc.ReservedAt.UTC()
		clauses = append(clauses, datastore.Or(
			datastore.Gt("reservedAt", reserved),
			datastore.And(datastore.Eq("reservedAt", reserved), datastore.Gt("_id", after)),
		))
	}
	rows, err := datastore.FindAll[statementDoc](
		ctx,
		c,
		datastore.And(clauses...),
		datastore.WithSort(datastore.Asc("reservedAt"), datastore.Asc("_id")),
		datastore.WithLimit(33),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		if !store.ValidHexID(row.ID) {
			return nil, errInvalid
		}
		item := Item{
			ID:          row.ID,
			Kind:        row.Kind,
			Outcome:     row.Outcome,
			Restoration: row.Restoration,
			ReservedAt:  row.ReservedAt.UTC(),
			Revision:    row.Revision,
		}
		if !validReceipt(item) {
			return nil, errInvalid
		}
		items = append(items, item)
	}
	return items, nil
}

// Acknowledge records which revision was reviewed. The original send outcome
// and restoration remain intact. A later proven result supersedes this view.
func (l *Ledger) Acknowledge(ctx context.Context, id string, before time.Time, revision int64) (bool, error) {
	if !store.ValidHexID(id) || before.IsZero() || revision < 1 {
		return false, errInvalid
	}
	st, err := l.store()
	if err != nil {
		return false, err
	}
	match := datastore.And(
		datastore.Eq("_id", id),
		datastore.Eq("open", true),
		datastore.Eq("revision", revision),
		datastore.Lte("reservedAt", before.UTC()),
	)
	upd := datastore.NewUpdate().
		Set("open", false).
		Set("reviewedRevision", revision).
		Set("reviewedAt", time.Now().UTC()).
		Inc("revision", int64(1))
	matched, err := st.Collection(Collection).UpdateOne(ctx, match, upd)
	if err != nil {
		return false, err
	}
	return matched == 1, nil
}
