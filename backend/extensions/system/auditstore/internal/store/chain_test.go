package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

func TestHashChainSealVerifyTamperGapAndCheckpoint(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("audit-chain")
	if err := datastore.EnsureSchemas(ctx, ds, Schemas()); err != nil {
		t.Fatalf("EnsureSchemas: %v", err)
	}
	p := &primary{handle: staticHandle{ds: ds}, days: 30}
	cfg := Settings{Database: "audit_chain", Journal: filepath.Join(mongotest.PrivateDir(t), "retry.db"), Capacity: 16, Days: 30}
	s := local(t, cfg, p, nil)

	// 1. Insert 4 detached facts + 1 caller-TX staged fact.
	for i := 1; i <= 4; i++ {
		if err := s.Store(ctx, fact(i)); err != nil {
			t.Fatalf("Store(%d): %v", i, err)
		}
	}
	if err := ds.WithinTx(ctx, func(txCtx context.Context) error {
		return s.Store(txCtx, fact(5))
	}); err != nil {
		t.Fatalf("Store in tx: %v", err)
	}

	// VerifyChain auto-seals staged fact 5 and validates full 1..5 chain!
	res, err := s.VerifyChain(ctx, audit.VerifyOptions{})
	if err != nil {
		t.Fatalf("VerifyChain: %v", err)
	}
	if !res.Valid || res.CheckedCount != 5 || res.FirstSeq != 1 || res.LastSeq != 5 || len(res.Anomalies) != 0 {
		t.Fatalf("unexpected clean VerifyChain = %+v", res)
	}

	// TailAfterSeq returns strictly ordered facts after seq 2.
	tailed, err := s.TailAfterSeq(ctx, audit.DefaultChainStream, 2, 10)
	if err != nil || len(tailed) != 3 || tailed[0].ChainSeq != 3 || tailed[2].ChainSeq != 5 {
		t.Fatalf("TailAfterSeq = %+v, err=%v", tailed, err)
	}

	// Write explicit checkpoint at seq 2 (simulating TTL expiry of seq 1..2 later).
	var doc2 document
	ok, err := ds.Collection(factsCollection).FindOne(ctx, datastore.Eq("chainSeq", int64(2)), &doc2)
	if err != nil || !ok {
		t.Fatalf("find seq 2: ok=%v err=%v", ok, err)
	}
	if err := p.saveCheckpoint(ctx, ds, audit.DefaultChainStream, 2, doc2.EntryHash, doc2.ID, doc2.Confirmed); err != nil {
		t.Fatalf("saveCheckpoint: %v", err)
	}

	// Negative control 1: tamper with seq 3's outcome directly in storage -> hash_mismatch!
	if _, err := ds.Collection(factsCollection).UpdateOne(ctx,
		datastore.Eq("chainSeq", int64(3)),
		datastore.NewUpdate().Set("outcome", "denied"),
	); err != nil {
		t.Fatalf("tamper update: %v", err)
	}
	tamperedRes, err := s.VerifyChain(ctx, audit.VerifyOptions{})
	if err != nil {
		t.Fatalf("VerifyChain after tamper: %v", err)
	}
	if tamperedRes.Valid || len(tamperedRes.Anomalies) == 0 || tamperedRes.Anomalies[0].Kind != "hash_mismatch" || tamperedRes.Anomalies[0].Seq != 3 {
		t.Fatalf("expected hash_mismatch on seq 3, got %+v", tamperedRes)
	}

	// Restore seq 3, then simulate TTL purge of seq 1..2 -> seq 3..5 STILL validates cleanly via checkpoint 2!
	if _, err := ds.Collection(factsCollection).UpdateOne(ctx,
		datastore.Eq("chainSeq", int64(3)),
		datastore.NewUpdate().Set("outcome", "succeeded"),
	); err != nil {
		t.Fatalf("restore seq 3: %v", err)
	}
	if _, err := ds.Collection(factsCollection).DeleteMany(ctx, datastore.Lte("chainSeq", int64(2))); err != nil {
		t.Fatalf("purge 1..2: %v", err)
	}
	cpRes, err := s.VerifyChain(ctx, audit.VerifyOptions{})
	if err != nil || !cpRes.Valid || cpRes.FirstSeq != 3 || cpRes.AnchorSeq != 2 {
		t.Fatalf("expected valid checkpoint-anchored verification from seq 3, got %+v, err=%v", cpRes, err)
	}

	// Negative control 2: delete seq 4 in the middle -> detects sequence_gap AND prev_hash_mismatch on seq 5!
	if _, err := ds.Collection(factsCollection).DeleteOne(ctx, datastore.Eq("chainSeq", int64(4))); err != nil {
		t.Fatalf("delete seq 4: %v", err)
	}
	gapRes, err := s.VerifyChain(ctx, audit.VerifyOptions{})
	if err != nil {
		t.Fatalf("VerifyChain after gap: %v", err)
	}
	if gapRes.Valid || len(gapRes.Anomalies) < 2 {
		t.Fatalf("expected sequence_gap + prev_hash_mismatch anomalies, got %+v", gapRes)
	}
}
