package store_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
)

func TestPlacementFallbackReadOpenAndStatBlobs(t *testing.T) {
	ctx := context.Background()
	ds := memstore.New("test")
	for _, sc := range store.Schemas() {
		if err := ds.EnsureSchema(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	hot := newMemTestObjStore()
	cold := newMemTestObjStore()
	router := &multiPoolTestRouter{
		primaryID: "pool-hot",
		stores: map[string]objectstore.Store{
			"pool-hot":  hot,
			"pool-cold": cold,
		},
	}
	signer, err := blobs.NewTokenSigner("0123456789abcdef0123456789abcdef", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(staticDSHandle{ds: ds}, router, signer, nil, 10<<20)

	now := time.Now().UTC().UnixMilli()
	payload := []byte("rebalanced-tier-blob-content")
	info, err := st.PutBytes(ctx, payload, "text/plain", "alice", now)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}

	// Simulate blob_tier_rebalance: move bytes to pool-cold, update placements, delete from pool-hot.
	if _, err := cold.PutObject(ctx, objectstore.PutInput{
		Key:         info.ObjectKey,
		Body:        bytes.NewReader(payload),
		Size:        int64(len(payload)),
		ContentType: "text/plain",
	}); err != nil {
		t.Fatalf("cold.PutObject: %v", err)
	}
	if err := st.RecordPlacement(ctx, info.SHA256, "pool-cold", info.SizeBytes, now+1); err != nil {
		t.Fatalf("RecordPlacement: %v", err)
	}
	if err := st.DeletePlacement(ctx, info.SHA256, "pool-hot"); err != nil {
		t.Fatalf("DeletePlacement: %v", err)
	}
	if err := hot.DeleteObject(ctx, info.ObjectKey); err != nil {
		t.Fatalf("hot.DeleteObject: %v", err)
	}

	// ReadBounded must fall back to pool-cold via blob_placements.
	got, _, err := st.ReadBounded(ctx, info.SHA256, 1<<20)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("ReadBounded = (%q, %v), want %q", got, err, payload)
	}

	// OpenBlob must fall back to pool-cold.
	rc, _, err := st.OpenBlob(ctx, info.SHA256)
	if err != nil {
		t.Fatalf("OpenBlob: %v", err)
	}
	streamed, err := io.ReadAll(rc)
	_ = rc.Close() // Test reader cleanup.
	if err != nil || !bytes.Equal(streamed, payload) {
		t.Fatalf("OpenBlob read = (%q, %v)", streamed, err)
	}

	// StatBlobs must verify physical presence on pool-cold via blob_placements.
	stat, err := st.StatBlobs(ctx, []string{info.SHA256})
	if err != nil {
		t.Fatalf("StatBlobs: %v", err)
	}
	if _, ok := stat[info.SHA256]; !ok {
		t.Fatalf("StatBlobs missed blob present on pool-cold: %+v", stat)
	}
}
