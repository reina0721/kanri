package store

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type captureRealtime struct {
	mu     sync.Mutex
	events []struct {
		room    string
		event   string
		payload map[string]any
	}
}

func (c *captureRealtime) PublishRoom(_ context.Context, roomKey, event string, payload []byte) error {
	var parsed map[string]any
	_ = json.Unmarshal(payload, &parsed)
	c.mu.Lock()
	c.events = append(c.events, struct {
		room    string
		event   string
		payload map[string]any
	}{room: roomKey, event: event, payload: parsed})
	c.mu.Unlock()
	return nil
}

func (c *captureRealtime) PublishUser(_ context.Context, _, _ string, _ []byte) error { return nil }

func (c *captureRealtime) lastPayload() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.events) == 0 {
		return nil
	}
	return c.events[len(c.events)-1].payload
}

func TestSpacesOCCVersionConflictIdempotencyHashShortCircuitAndRealtime(t *testing.T) {
	ctx := context.Background()
	ms := memstore.New("data")
	router := memstore.NewRouter(ms, nil)
	blobs := newMemBlobs()
	acl := newStubACL()
	rt := &captureRealtime{}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	st := New(router, blobs, nil, acl, nil, rt, &fakeClock{now: now})

	alice := api.Actor{AccountID: "acc_alice", SuperAdmin: true}
	bob := api.Actor{AccountID: "acc_bob", SuperAdmin: true}

	sp, err := st.CreateSpace(ctx, api.CreateSpaceInput{
		Slug:  "occ-space",
		Name:  "OCC Space",
		Actor: alice,
		Now:   now.UnixMilli(),
	})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	v1Text := "# Hello v1"
	file, err := st.CreateFile(ctx, api.CreateFileInput{
		SpaceID:    sp.SpaceID,
		Name:       "notes.md",
		InlineText: &v1Text,
		MIMEType:   "text/markdown",
		Actor:      alice,
		Now:        now.UnixMilli(),
	})
	if err != nil || file.CurrentVersionNo != 1 {
		t.Fatalf("CreateFile: file=%+v err=%v", file, err)
	}

	// Verify realtime payload on create carries versionNo, blobHash, updatedAt, updatedBy.
	if p := rt.lastPayload(); p == nil || p["versionNo"] != float64(1) || p["blobHash"] != file.BlobHash || p["updatedBy"] != "acc_alice" || p["updatedAt"] == "" {
		t.Fatalf("unexpected realtime create payload: %+v", p)
	}

	// 1. Update v1 -> v2 with Idempotency-Key.
	v2Text := "# Hello v2"
	v2Node, err := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:        sp.SpaceID,
		NodeID:         file.NodeID,
		BaseVersionNo:  1,
		InlineText:     &v2Text,
		MIMEType:       "text/markdown",
		IdempotencyKey: "req-idem-1",
		Actor:          alice,
		Now:            now.Add(time.Second).UnixMilli(),
	})
	if err != nil || v2Node.CurrentVersionNo != 2 {
		t.Fatalf("UpdateFileContent v1->v2: node=%+v err=%v", v2Node, err)
	}
	if p := rt.lastPayload(); p == nil || p["versionNo"] != float64(2) || p["blobHash"] != v2Node.BlobHash || p["updatedBy"] != "acc_alice" {
		t.Fatalf("unexpected realtime update payload: %+v", p)
	}

	// 2. Content-Hash Short-Circuit: identical content even with stale BaseVersionNo=1 returns 200 OK with zero version burn.
	shortCircuitNode, err := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:       sp.SpaceID,
		NodeID:        file.NodeID,
		BaseVersionNo: 1,
		InlineText:    &v2Text,
		MIMEType:      "text/markdown",
		Actor:         alice,
		Now:           now.Add(2 * time.Second).UnixMilli(),
	})
	if err != nil || shortCircuitNode.CurrentVersionNo != 2 {
		t.Fatalf("expected hash short-circuit at v2, got node=%+v err=%v", shortCircuitNode, err)
	}

	// 3. Advance to v3 by Bob so Alice's v1->v2 request is now behind head.
	v3Text := "# Hello v3 by Bob"
	v3Node, err := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:       sp.SpaceID,
		NodeID:        file.NodeID,
		BaseVersionNo: 2,
		InlineText:    &v3Text,
		MIMEType:      "text/markdown",
		Actor:         bob,
		Now:           now.Add(3 * time.Second).UnixMilli(),
	})
	if err != nil || v3Node.CurrentVersionNo != 3 {
		t.Fatalf("UpdateFileContent v2->v3: node=%+v err=%v", v3Node, err)
	}

	// 4. Idempotency-Key replay for Alice's v1->v2 returns cached v2 Node (200 OK, zero 409) even though head is v3.
	replayed, err := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:        sp.SpaceID,
		NodeID:         file.NodeID,
		BaseVersionNo:  1,
		InlineText:     &v2Text,
		MIMEType:       "text/markdown",
		IdempotencyKey: "req-idem-1",
		Actor:          alice,
		Now:            now.Add(4 * time.Second).UnixMilli(),
	})
	if err != nil || replayed.CurrentVersionNo != 2 || replayed.BlobHash != v2Node.BlobHash {
		t.Fatalf("expected idempotency replay of v2, got node=%+v err=%v", replayed, err)
	}

	// 5. Reusing the same Idempotency-Key with different content returns ErrIdempotencyMismatch.
	differentText := "# Tampered payload"
	if _, err := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:        sp.SpaceID,
		NodeID:         file.NodeID,
		BaseVersionNo:  1,
		InlineText:     &differentText,
		MIMEType:       "text/markdown",
		IdempotencyKey: "req-idem-1",
		Actor:          alice,
		Now:            now.Add(5 * time.Second).UnixMilli(),
	}); !errors.Is(err, api.ErrIdempotencyMismatch) {
		t.Fatalf("expected ErrIdempotencyMismatch, got %v", err)
	}

	// 6. Stale BaseVersionNo with different content returns enriched ConflictError.
	staleText := "# Alice stale edit"
	_, err = st.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:       sp.SpaceID,
		NodeID:        file.NodeID,
		BaseVersionNo: 1,
		InlineText:    &staleText,
		MIMEType:      "text/markdown",
		Actor:         alice,
		Now:           now.Add(6 * time.Second).UnixMilli(),
	})
	var ce api.ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("expected ConflictError, got %v", err)
	}
	if ce.Reason != "version_mismatch" || ce.ExpectedVersionNo != 1 || ce.CurrentVersionNo != 3 {
		t.Fatalf("unexpected conflict versions: %+v", ce)
	}
	if ce.CurrentUpdatedBy != "acc_bob" || ce.SameActor {
		t.Fatalf("expected updatedBy=acc_bob sameActor=false, got %+v", ce)
	}
	if ce.CurrentContent != v3Text || ce.CurrentSource != api.SourceWebEdit || ce.CurrentUpdatedAt.IsZero() {
		t.Fatalf("expected enriched conflict metadata & content, got %+v", ce)
	}

	// 7. Concurrent identical Idempotency-Key calls under -race coalesce cleanly.
	v4Text := "# Concurrent v4"
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	vers := make(chan int64, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, uErr := st.UpdateFileContent(ctx, api.UpdateFileContentInput{
				SpaceID:        sp.SpaceID,
				NodeID:         file.NodeID,
				BaseVersionNo:  3,
				InlineText:     &v4Text,
				MIMEType:       "text/markdown",
				IdempotencyKey: "req-idem-concurrent",
				Actor:          bob,
				Now:            now.Add(7 * time.Second).UnixMilli(),
			})
			errs <- uErr
			vers <- n.CurrentVersionNo
		}()
	}
	wg.Wait()
	close(errs)
	close(vers)
	for uErr := range errs {
		if uErr != nil {
			t.Fatalf("concurrent idempotent update failed: %v", uErr)
		}
	}
	for v := range vers {
		if v != 4 {
			t.Fatalf("expected all concurrent callers to see version 4, got %d", v)
		}
	}
}
