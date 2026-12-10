package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID         = "system.auditstore"
	factsCollection = "audit-facts"
)

var errConflict = errors.New("audit fact identifier conflict")

type document struct {
	ID          string    `json:"_id"`
	Correlation string    `json:"correlationId"`
	Action      string    `json:"action"`
	Actor       string    `json:"actor,omitempty"`
	Object      string    `json:"object,omitempty"`
	Outcome     string    `json:"outcome"`
	Occurred    time.Time `json:"occurredAt"`
	Confirmed   time.Time `json:"confirmedAt"`
	Expires     time.Time `json:"expiresAt"`
}

func entry(f audit.Fact, days int, confirmed time.Time) document {
	at := f.OccurredAt.UTC().Truncate(time.Millisecond)
	now := confirmed.UTC().Truncate(time.Millisecond)
	return document{f.ID, f.CorrelationID, f.Action, f.Actor, f.Object, f.Outcome, at, now, now.AddDate(0, 0, days)}
}

func (d document) same(other document) bool {
	return d.ID == other.ID && d.Correlation == other.Correlation && d.Action == other.Action && d.Actor == other.Actor && d.Object == other.Object && d.Outcome == other.Outcome
}

// Schemas declares the audit-facts collection, TTL expiry index, and compliance read indexes.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: factsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:        "audit_confirmed_expiry",
					Keys:        []datastore.IndexKey{{Field: "expiresAt"}},
					TTL:         true,
					ExpireAfter: 0,
				},
				{
					Name: "audit_facts_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "occurredAt", Desc: true}},
				},
				{
					Name: "audit_facts_action_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "action"}, {Field: "occurredAt", Desc: true}},
				},
				{
					Name: "audit_facts_actor_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "actor"}, {Field: "occurredAt", Desc: true}},
				},
				{
					Name: "audit_facts_object_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "object"}, {Field: "occurredAt", Desc: true}},
				},
			},
		},
	}
}

// Descriptor registers system.auditstore on the dedicated audit storage role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "system",
		DefaultRole: storage.RoleAudit,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{factsCollection},
		Order:       8,
	}.WithSchemas(Schemas(), nil)
}

type primary struct {
	handle datastore.Handle
	days   int
	clock  clock.Source
}

func setupDatastore(ctx context.Context, handle datastore.Handle, cfg Settings, source clock.Source) (*primary, error) {
	if handle == nil {
		return nil, errors.New("audit datastore handle unavailable")
	}
	ds, err := handle.Store()
	if err != nil {
		return nil, err
	}
	if err := datastore.EnsureSchemas(ctx, ds, Schemas()); err != nil {
		return nil, errors.New("audit retention or read indexes unavailable")
	}
	return &primary{handle: handle, days: cfg.Days, clock: source}, nil
}

func (p *primary) existing(ctx context.Context, col datastore.Collection, doc document) error {
	var found document
	ok, err := col.FindOne(ctx, datastore.Eq("_id", doc.ID), &found, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !ok {
		return datastore.ErrNotFound
	}
	if !doc.same(found) {
		return errConflict
	}
	return nil
}

func (p *primary) put(ctx context.Context, f audit.Fact) error {
	if p == nil || p.handle == nil {
		return datastore.ErrUnavailable
	}
	ds, err := p.handle.Store()
	if err != nil {
		return err
	}
	col := ds.Collection(factsCollection)
	doc := entry(f, p.days, clock.Now(p.clock))
	if ds.InTx(ctx) {
		if err := p.existing(ctx, col, doc); !errors.Is(err, datastore.ErrNotFound) {
			return err
		}
	}
	err = col.Insert(ctx, doc)
	if !ds.InTx(ctx) && errors.Is(err, datastore.ErrDuplicateKey) {
		return p.existing(ctx, col, doc)
	}
	return err
}

func (p *primary) inTx(ctx context.Context) bool {
	if p == nil || p.handle == nil {
		return false
	}
	ds, err := p.handle.Store()
	if err != nil {
		return false
	}
	return ds.InTx(ctx)
}

func (p *primary) isRemote() bool {
	if p == nil || p.handle == nil {
		return false
	}
	ds, err := p.handle.Store()
	if err != nil {
		return false
	}
	switch ds.Driver() {
	case "postgres", "mongodb":
		return true
	default:
		return false
	}
}

func (p *primary) putBatch(ctx context.Context, facts []audit.Fact) error {
	if len(facts) == 0 {
		return nil
	}
	if p == nil || p.handle == nil {
		return datastore.ErrUnavailable
	}
	ds, err := p.handle.Store()
	if err != nil {
		return err
	}
	confirmed := clock.Now(p.clock)
	docs := make([]any, len(facts))
	for i, f := range facts {
		docs[i] = entry(f, p.days, confirmed)
	}
	return datastore.InsertBatch(ctx, ds, factsCollection, docs)
}
