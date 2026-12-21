package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	chainHeadsCollection       = "audit-chain-heads"
	chainCheckpointsCollection = "audit-chain-checkpoints"
	defaultCheckpointInterval  = int64(1000)
)

type chainHeadDoc struct {
	Stream    string    `json:"_id"`
	Seq       int64     `json:"seq"`
	Hash      string    `json:"hash"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type chainCheckpointDoc struct {
	ID        string    `json:"_id"` // "<stream>:<seq>"
	Stream    string    `json:"stream"`
	Seq       int64     `json:"seq"`
	Hash      string    `json:"hash"`
	FactID    string    `json:"factId"`
	CreatedAt time.Time `json:"createdAt"`
}

func (p *primary) loadHead(ctx context.Context, ds datastore.Store, stream string) (int64, string, error) {
	var head chainHeadDoc
	found, err := ds.Collection(chainHeadsCollection).FindOne(ctx, datastore.Eq("_id", stream), &head, datastore.WithOnePrimaryRead())
	if err != nil {
		return 0, "", err
	}
	if !found {
		return 0, audit.GenesisHash, nil
	}
	if head.Hash == "" {
		head.Hash = audit.GenesisHash
	}
	return head.Seq, head.Hash, nil
}

func (p *primary) saveHead(ctx context.Context, ds datastore.Store, stream string, seq int64, hash string, now time.Time) error {
	doc := chainHeadDoc{
		Stream:    stream,
		Seq:       seq,
		Hash:      hash,
		UpdatedAt: now.UTC().Truncate(time.Millisecond),
	}
	_, err := ds.Collection(chainHeadsCollection).Replace(ctx, datastore.Eq("_id", stream), doc, datastore.WithUpsert(true))
	return err
}

func (p *primary) saveCheckpoint(ctx context.Context, ds datastore.Store, stream string, seq int64, hash, factID string, now time.Time) error {
	if seq <= 0 || hash == "" {
		return nil
	}
	id := fmt.Sprintf("%s:%d", stream, seq)
	doc := chainCheckpointDoc{
		ID:        id,
		Stream:    stream,
		Seq:       seq,
		Hash:      hash,
		FactID:    factID,
		CreatedAt: now.UTC().Truncate(time.Millisecond),
	}
	_, err := ds.Collection(chainCheckpointsCollection).Replace(ctx, datastore.Eq("_id", id), doc, datastore.WithUpsert(true))
	return err
}

func sealDocument(doc *document, stream string, seq int64, prevHash string) {
	doc.ChainStream = stream
	doc.ChainSeq = seq
	doc.PrevHash = prevHash
	fact := doc.toFact()
	if fact.HasEnrichedMeta() {
		doc.HashVersion = audit.EnrichedHashVersion
	} else {
		doc.HashVersion = audit.CurrentHashVersion
	}
	fact.HashVersion = doc.HashVersion
	doc.EntryHash = audit.ComputeEntryHash(fact)
}

// SealPending seals committed audit facts that were staged inside a caller transaction (chainSeq == 0).
func (p *primary) sealPending(ctx context.Context, maxBatch int) (int64, error) {
	if p == nil || p.handle == nil {
		return 0, errReaderUnavailable
	}
	if !p.hasUnsealed.Load() && !p.legacySweepPending.Load() {
		return 0, nil
	}
	if maxBatch <= 0 || maxBatch > 500 {
		maxBatch = 128
	}
	ds, err := p.handle.Store()
	if err != nil {
		return 0, err
	}
	p.chainMu.Lock()
	defer p.chainMu.Unlock()

	includeLegacy := p.legacySweepPending.Load()
	// Clear before querying so concurrent tx-staged inserts re-arm the flag for the next pass.
	p.hasUnsealed.Store(false)

	unsealedFilter := datastore.Eq("chainSeq", int64(0))
	if includeLegacy {
		unsealedFilter = datastore.Or(datastore.Exists("chainSeq", false), datastore.Eq("chainSeq", int64(0)))
	}
	col := ds.Collection(factsCollection)
	unsealed, err := datastore.FindAll[document](ctx, col,
		unsealedFilter,
		datastore.WithSort(datastore.Asc("occurredAt"), datastore.Asc("_id")),
		datastore.WithLimit(int64(maxBatch)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		p.hasUnsealed.Store(true)
		return 0, err
	}
	if len(unsealed) == 0 {
		if includeLegacy {
			p.legacySweepPending.Store(false)
		}
		return 0, nil
	}
	if len(unsealed) == maxBatch {
		p.hasUnsealed.Store(true)
	} else if includeLegacy {
		p.legacySweepPending.Store(false)
	}

	var sealedCount int64
	now := clock.Now(p.clock)
	err = ds.WithinTx(ctx, func(txCtx context.Context) error {
		seq, prevHash, err := p.loadHead(txCtx, ds, audit.DefaultChainStream)
		if err != nil {
			return err
		}
		for i := range unsealed {
			doc := unsealed[i]
			seq++
			sealDocument(&doc, audit.DefaultChainStream, seq, prevHash)
			cond := datastore.Eq("chainSeq", int64(0))
			if includeLegacy {
				cond = datastore.Or(datastore.Exists("chainSeq", false), datastore.Eq("chainSeq", int64(0)))
			}
			matched, uErr := col.UpdateOne(txCtx,
				datastore.And(datastore.Eq("_id", doc.ID), cond),
				datastore.NewUpdate().
					Set("chainStream", doc.ChainStream).
					Set("chainSeq", doc.ChainSeq).
					Set("prevHash", doc.PrevHash).
					Set("entryHash", doc.EntryHash).
					Set("hashVersion", doc.HashVersion),
			)
			if uErr != nil {
				return uErr
			}
			if matched == 0 {
				seq--
				continue
			}
			prevHash = doc.EntryHash
			sealedCount++
			if seq == 1 || seq%defaultCheckpointInterval == 0 {
				if cpErr := p.saveCheckpoint(txCtx, ds, audit.DefaultChainStream, seq, prevHash, doc.ID, now); cpErr != nil {
					return cpErr
				}
			}
		}
		if sealedCount > 0 {
			if err := p.saveHead(txCtx, ds, audit.DefaultChainStream, seq, prevHash, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		p.hasUnsealed.Store(true)
	}
	return sealedCount, err
}

func (p *primary) writeCheckpoint(ctx context.Context, stream string) (int64, string, error) {
	if p == nil || p.handle == nil {
		return 0, "", errReaderUnavailable
	}
	if strings.TrimSpace(stream) == "" {
		stream = audit.DefaultChainStream
	}
	ds, err := p.handle.Store()
	if err != nil {
		return 0, "", err
	}
	p.chainMu.Lock()
	defer p.chainMu.Unlock()

	seq, hash, err := p.loadHead(ctx, ds, stream)
	if err != nil || seq == 0 {
		return seq, hash, err
	}
	var lastDoc document
	_, _ = ds.Collection(factsCollection).FindOne(ctx,
		datastore.And(datastore.Eq("chainStream", stream), datastore.Eq("chainSeq", seq)),
		&lastDoc,
		datastore.WithOnePrimaryRead(),
	) // Best-effort factId lookup for checkpoint metadata.
	if err := p.saveCheckpoint(ctx, ds, stream, seq, hash, lastDoc.ID, clock.Now(p.clock)); err != nil {
		return 0, "", err
	}
	return seq, hash, nil
}

func (p *primary) verifyChain(ctx context.Context, opts audit.VerifyOptions) (audit.VerifyResult, error) {
	if p == nil || p.handle == nil {
		return audit.VerifyResult{}, errReaderUnavailable
	}
	ds, err := p.handle.Store()
	if err != nil {
		return audit.VerifyResult{}, err
	}
	stream := strings.TrimSpace(opts.Stream)
	if stream == "" {
		stream = audit.DefaultChainStream
	}
	maxItems := opts.MaxItems
	if maxItems <= 0 || maxItems > 50000 {
		maxItems = 10000
	}

	conds := []datastore.Filter{
		datastore.Eq("chainStream", stream),
		datastore.Gt("chainSeq", int64(0)),
	}
	if opts.FromSeq > 0 {
		conds = append(conds, datastore.Gte("chainSeq", opts.FromSeq))
	}
	if opts.ToSeq > 0 {
		conds = append(conds, datastore.Lte("chainSeq", opts.ToSeq))
	}
	if opts.From != nil {
		conds = append(conds, datastore.Gte("occurredAt", opts.From.UTC()))
	}
	if opts.To != nil {
		conds = append(conds, datastore.Lte("occurredAt", opts.To.UTC()))
	}

	col := ds.Collection(factsCollection)
	docs, err := datastore.FindAll[document](ctx, col, datastore.And(conds...),
		datastore.WithSort(datastore.Asc("chainSeq")),
		datastore.WithLimit(int64(maxItems)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return audit.VerifyResult{}, err
	}

	res := audit.VerifyResult{
		Stream:    stream,
		Valid:     true,
		Anomalies: []audit.ChainAnomaly{},
	}
	if len(docs) == 0 {
		return res, nil
	}

	first := docs[0]
	res.FirstSeq = first.ChainSeq

	var expectedPrevHash string
	if first.ChainSeq == 1 {
		expectedPrevHash = audit.GenesisHash
	} else {
		// Anchor against seq-1 fact if still retained, else nearest persisted checkpoint at seq-1.
		var pred document
		foundPred, err := col.FindOne(ctx,
			datastore.And(datastore.Eq("chainStream", stream), datastore.Eq("chainSeq", first.ChainSeq-1)),
			&pred,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return audit.VerifyResult{}, err
		}
		if foundPred {
			expectedPrevHash = pred.EntryHash
			res.AnchorSeq = pred.ChainSeq
			res.AnchorHash = pred.EntryHash
		} else {
			var cp chainCheckpointDoc
			cpID := fmt.Sprintf("%s:%d", stream, first.ChainSeq-1)
			foundCP, cpErr := ds.Collection(chainCheckpointsCollection).FindOne(ctx, datastore.Eq("_id", cpID), &cp, datastore.WithOnePrimaryRead())
			if cpErr != nil {
				return audit.VerifyResult{}, cpErr
			}
			if foundCP {
				expectedPrevHash = cp.Hash
				res.AnchorSeq = cp.Seq
				res.AnchorHash = cp.Hash
			} else {
				// TTL expired predecessor without an exact seq-1 checkpoint; check latest prior checkpoint if any.
				cps, _ := datastore.FindAll[chainCheckpointDoc](ctx, ds.Collection(chainCheckpointsCollection),
					datastore.And(datastore.Eq("stream", stream), datastore.Lt("seq", first.ChainSeq)),
					datastore.WithSort(datastore.Desc("seq")),
					datastore.WithLimit(1),
				)
				if len(cps) > 0 {
					res.AnchorSeq = cps[0].Seq
					res.AnchorHash = cps[0].Hash
				}
				expectedPrevHash = first.PrevHash
			}
		}
	}

	var prevSeq int64
	for i, d := range docs {
		res.CheckedCount++
		if i > 0 && d.ChainSeq != prevSeq+1 {
			res.Valid = false
			res.Anomalies = append(res.Anomalies, audit.ChainAnomaly{
				Seq:      d.ChainSeq,
				FactID:   d.ID,
				Kind:     "sequence_gap",
				Expected: fmt.Sprintf("%d", prevSeq+1),
				Actual:   fmt.Sprintf("%d", d.ChainSeq),
				Message:  fmt.Sprintf("Missing audit sequence(s) between %d and %d", prevSeq, d.ChainSeq),
			})
		}
		if expectedPrevHash != "" && d.PrevHash != expectedPrevHash {
			res.Valid = false
			res.Anomalies = append(res.Anomalies, audit.ChainAnomaly{
				Seq:      d.ChainSeq,
				FactID:   d.ID,
				Kind:     "prev_hash_mismatch",
				Expected: expectedPrevHash,
				Actual:   d.PrevHash,
				Message:  fmt.Sprintf("Entry %d prevHash does not match predecessor entryHash", d.ChainSeq),
			})
		}
		computed := audit.ComputeEntryHash(d.toFact())
		if d.EntryHash != computed {
			res.Valid = false
			res.Anomalies = append(res.Anomalies, audit.ChainAnomaly{
				Seq:      d.ChainSeq,
				FactID:   d.ID,
				Kind:     "hash_mismatch",
				Expected: computed,
				Actual:   d.EntryHash,
				Message:  fmt.Sprintf("Entry %d content digest mismatch (possible tampering)", d.ChainSeq),
			})
		}
		prevSeq = d.ChainSeq
		expectedPrevHash = d.EntryHash
		res.LastSeq = d.ChainSeq
		res.LastHash = d.EntryHash
	}
	return res, nil
}

func (p *primary) tailAfterSeq(ctx context.Context, stream string, afterSeq int64, limit int) ([]audit.Fact, error) {
	if p == nil || p.handle == nil {
		return nil, errReaderUnavailable
	}
	ds, err := p.handle.Store()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(stream) == "" {
		stream = audit.DefaultChainStream
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	docs, err := datastore.FindAll[document](ctx, ds.Collection(factsCollection),
		datastore.And(
			datastore.Eq("chainStream", stream),
			datastore.Gt("chainSeq", afterSeq),
		),
		datastore.WithSort(datastore.Asc("chainSeq")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]audit.Fact, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.toFact())
	}
	return out, nil
}

type chainSource interface {
	verifyChain(context.Context, audit.VerifyOptions) (audit.VerifyResult, error)
	sealPending(context.Context, int) (int64, error)
	writeCheckpoint(context.Context, string) (int64, string, error)
	tailAfterSeq(context.Context, string, int64, int) ([]audit.Fact, error)
}

func (s *Store) chainSrc() (chainSource, error) {
	if s == nil || !s.Enabled() {
		return nil, audit.ErrDisabled
	}
	s.mu.RLock()
	p := s.primary
	s.mu.RUnlock()
	src, ok := p.(chainSource)
	if !ok || src == nil {
		return nil, errReaderUnavailable
	}
	return src, nil
}

func (s *Store) VerifyChain(ctx context.Context, opts audit.VerifyOptions) (audit.VerifyResult, error) {
	src, err := s.chainSrc()
	if err != nil {
		return audit.VerifyResult{}, err
	}
	// Seal any recently committed tx-staged facts before verification so the view is current.
	// Best-effort pre-verify seal; verification proceeds even if seal encounters transient lock contention.
	_, _ = src.sealPending(ctx, 256)
	return src.verifyChain(ctx, opts)
}

func (s *Store) SealPending(ctx context.Context, maxBatch int) (int64, error) {
	src, err := s.chainSrc()
	if err != nil {
		return 0, err
	}
	return src.sealPending(ctx, maxBatch)
}

func (s *Store) WriteCheckpoint(ctx context.Context, stream string) (int64, string, error) {
	src, err := s.chainSrc()
	if err != nil {
		return 0, "", err
	}
	return src.writeCheckpoint(ctx, stream)
}

func (s *Store) TailAfterSeq(ctx context.Context, stream string, afterSeq int64, limit int) ([]audit.Fact, error) {
	src, err := s.chainSrc()
	if err != nil {
		return nil, err
	}
	return src.tailAfterSeq(ctx, stream, afterSeq, limit)
}

var (
	_ audit.ChainVerifier = (*Store)(nil)
	_ audit.ChainTailer   = (*Store)(nil)
)

// isDupOrConflict helper used during sealed insert fallback.
func isDupErr(err error) bool {
	return errors.Is(err, datastore.ErrDuplicateKey)
}
