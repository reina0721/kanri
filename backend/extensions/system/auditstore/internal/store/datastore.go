package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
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
	ID            string    `json:"_id"`
	Correlation   string    `json:"correlationId"`
	Action        string    `json:"action"`
	Actor         string    `json:"actor,omitempty"`
	Object        string    `json:"object,omitempty"`
	Outcome       string    `json:"outcome"`
	Occurred      time.Time `json:"occurredAt"`
	Confirmed     time.Time `json:"confirmedAt"`
	Expires       time.Time `json:"expiresAt"`
	ChainStream   string    `json:"chainStream,omitempty"`
	ChainSeq      int64     `json:"chainSeq"`
	PrevHash      string    `json:"prevHash,omitempty"`
	EntryHash     string    `json:"entryHash,omitempty"`
	HashVersion   int       `json:"hashVersion,omitempty"`
	Category      string    `json:"category,omitempty"`
	ActorDisplay  string    `json:"actorDisplay,omitempty"`
	ObjectDisplay string    `json:"objectDisplay,omitempty"`
	ClientIP      string    `json:"clientIp,omitempty"`
	UserAgent     string    `json:"userAgent,omitempty"`
	SessionID     string    `json:"sessionId,omitempty"`
	Summary       string    `json:"summary,omitempty"`
	Details       string    `json:"details,omitempty"`
}

func entry(f audit.Fact, days int, confirmed time.Time) document {
	at := f.OccurredAt.UTC().Truncate(time.Millisecond)
	now := confirmed.UTC().Truncate(time.Millisecond)
	return document{
		ID:            f.ID,
		Correlation:   f.CorrelationID,
		Action:        f.Action,
		Actor:         f.Actor,
		Object:        f.Object,
		Outcome:       f.Outcome,
		Occurred:      at,
		Confirmed:     now,
		Expires:       now.AddDate(0, 0, days),
		Category:      f.Category,
		ActorDisplay:  f.ActorDisplay,
		ObjectDisplay: f.ObjectDisplay,
		ClientIP:      f.ClientIP,
		UserAgent:     f.UserAgent,
		SessionID:     f.SessionID,
		Summary:       f.Summary,
		Details:       f.Details,
	}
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
				{
					Name:          "audit_facts_stream_seq_unique",
					Keys:          []datastore.IndexKey{{Field: "chainStream"}, {Field: "chainSeq", KeyType: datastore.ValueNumber}},
					Unique:        true,
					PartialFilter: datastore.Gt("chainSeq", int64(0)),
				},
				{
					Name: "audit_facts_unsealed",
					Keys: []datastore.IndexKey{{Field: "chainSeq", KeyType: datastore.ValueNumber}, {Field: "occurredAt"}},
				},
				{
					Name: "audit_facts_category_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "category"}, {Field: "occurredAt", Desc: true}},
				},
				{
					Name: "audit_facts_correlation_occurred_desc",
					Keys: []datastore.IndexKey{{Field: "correlationId"}, {Field: "occurredAt", Desc: true}},
				},
			},
		},
		{
			Collection: chainHeadsCollection,
		},
		{
			Collection: chainCheckpointsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "audit_checkpoints_stream_seq_unique",
					Keys:   []datastore.IndexKey{{Field: "stream"}, {Field: "seq"}},
					Unique: true,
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
		Collections: []string{factsCollection, chainHeadsCollection, chainCheckpointsCollection},
		Order:       8,
	}.WithSchemas(Schemas(), nil)
}

type primary struct {
	handle             datastore.Handle
	days               int
	clock              clock.Source
	chainMu            sync.Mutex
	hasUnsealed        atomic.Bool
	legacySweepPending atomic.Bool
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
	p := &primary{handle: handle, days: cfg.Days, clock: source}
	// Run one startup seal pass to cover legacy/crash-recovered unsealed rows.
	p.hasUnsealed.Store(true)
	p.legacySweepPending.Store(true)
	return p, nil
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
	now := clock.Now(p.clock)
	doc := entry(f, p.days, now)
	if ds.InTx(ctx) {
		// Caller transaction path: insert unsealed (chainSeq=0) to avoid serializing business TXs
		// on audit-chain-heads; background sealer chains committed rows asynchronously.
		if err := p.existing(ctx, col, doc); !errors.Is(err, datastore.ErrNotFound) {
			return err
		}
		if err := col.Insert(ctx, doc); err != nil {
			return err
		}
		p.hasUnsealed.Store(true)
		return nil
	}

	// Detached write path: atomically seal into the primary hash chain.
	p.chainMu.Lock()
	defer p.chainMu.Unlock()

	err = ds.WithinTx(ctx, func(txCtx context.Context) error {
		seq, prevHash, hErr := p.loadHead(txCtx, ds, audit.DefaultChainStream)
		if hErr != nil {
			return hErr
		}
		seq++
		sealDocument(&doc, audit.DefaultChainStream, seq, prevHash)
		if iErr := col.Insert(txCtx, doc); iErr != nil {
			return iErr
		}
		if err := p.saveHead(txCtx, ds, audit.DefaultChainStream, seq, doc.EntryHash, now); err != nil {
			return err
		}
		if seq == 1 || seq%defaultCheckpointInterval == 0 {
			if cpErr := p.saveCheckpoint(txCtx, ds, audit.DefaultChainStream, seq, doc.EntryHash, doc.ID, now); cpErr != nil {
				return cpErr
			}
		}
		return nil
	})
	if isDupErr(err) {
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
	p.chainMu.Lock()
	defer p.chainMu.Unlock()

	confirmed := clock.Now(p.clock)
	return ds.WithinTx(ctx, func(txCtx context.Context) error {
		seq, prevHash, hErr := p.loadHead(txCtx, ds, audit.DefaultChainStream)
		if hErr != nil {
			return hErr
		}
		docs := make([]any, len(facts))
		var checkpoints []document
		for i, f := range facts {
			doc := entry(f, p.days, confirmed)
			seq++
			sealDocument(&doc, audit.DefaultChainStream, seq, prevHash)
			prevHash = doc.EntryHash
			docs[i] = doc
			if seq == 1 || seq%defaultCheckpointInterval == 0 {
				checkpoints = append(checkpoints, doc)
			}
		}
		if err := datastore.InsertBatch(txCtx, ds, factsCollection, docs); err != nil {
			return err
		}
		if err := p.saveHead(txCtx, ds, audit.DefaultChainStream, seq, prevHash, confirmed); err != nil {
			return err
		}
		for _, cp := range checkpoints {
			if err := p.saveCheckpoint(txCtx, ds, audit.DefaultChainStream, cp.ChainSeq, cp.EntryHash, cp.ID, confirmed); err != nil {
				return err
			}
		}
		return nil
	})
}
