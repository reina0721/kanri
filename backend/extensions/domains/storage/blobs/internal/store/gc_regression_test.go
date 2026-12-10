package store

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

func TestGCSweepDoesNotDeleteBlobResurrectedDuringGraceAndHidesDeletingBlobs(t *testing.T) {
	ds := newMemDS()
	obj := newMemObjectStore()
	router := &switchableBlobRouter{active: obj}
	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := New(staticHandle{st: ds}, router, signer, nil, 1<<20)

	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).UnixMilli()
	info, err := st.PutBytes(context.Background(), []byte("important-payload"), "text/plain", "acct-1", t0)
	if err != nil {
		t.Fatal(err)
	}

	// Pass 1 marks unreferenced blob gc_pending after grace window.
	t1 := t0 + int64((25 * time.Hour).Milliseconds())
	res1, err := st.RunGCSweep(context.Background(), nil, 24*time.Hour, t1)
	if err != nil || res1.MarkedPending != 1 {
		t.Fatalf("pass 1 expected MarkedPending=1, got %+v err=%v", res1, err)
	}

	// Resurrect the blob via deduplicated PutBytes before pass 2 claims it!
	t2 := t1 + int64((25 * time.Hour).Milliseconds())
	if _, err := st.PutBytes(context.Background(), []byte("important-payload"), "text/plain", "acct-2", t2); err != nil {
		t.Fatalf("resurrect PutBytes: %v", err)
	}

	// Pass 2 runs with a stale empty referencedHashes snapshot taken BEFORE resurrection:
	// because PutBytes cleared gc_pending -> ready, atomic claim must skip it and preserve object bytes!
	res2, err := st.RunGCSweep(context.Background(), nil, 24*time.Hour, t2+1000)
	if err != nil || res2.Deleted != 0 {
		t.Fatalf("P0-6 regression: resurrected blob must NOT be deleted, got %+v err=%v", res2, err)
	}
	if _, err := obj.HeadObject(context.Background(), info.ObjectKey); err != nil {
		t.Fatalf("P0-6 regression: physical object bytes were deleted: %v", err)
	}

	// Verify blobs in gc_deleting status are invisible to GetBlob/StatBlobs (cannot be resurrected mid-delete).
	if _, err := ds.Collection(BlobsCollection).UpdateMany(
		context.Background(),
		datastore.Eq("sha256", info.SHA256),
		datastore.NewUpdate().Set("status", "gc_deleting"),
	); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.GetBlob(context.Background(), info.SHA256); err != nil || found {
		t.Fatalf("expected gc_deleting blob hidden from GetBlob, found=%v err=%v", found, err)
	}
	if stats, err := st.StatBlobs(context.Background(), []string{info.SHA256}); err != nil || len(stats) != 0 {
		t.Fatalf("expected gc_deleting blob hidden from StatBlobs, stats=%+v err=%v", stats, err)
	}
}
