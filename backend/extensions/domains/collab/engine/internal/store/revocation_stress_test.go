package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reearth/ygo/crdt"
	"github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
)

func makeParagraphUpdateV1(text string) []byte {
	d := crdt.New()
	frag := d.GetXmlFragment("blocks")
	d.Transact(func(txn *crdt.Transaction) {
		p := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		txt.Insert(txn, 0, text, nil)
		p.InsertText(txn, 0, txt)
		frag.InsertElement(txn, 0, p)
	})
	return crdt.EncodeStateAsUpdateV1(d, nil)
}

func publishACLInvalidation(ctx context.Context, broker *fakeBroker, spaceID string, epoch int64) {
	payload, _ := json.Marshal(map[string]any{
		"spaceId":  spaceID,
		"aclEpoch": epoch,
	})
	_ = broker.Publish(ctx, aclInvalidChannel, payload)
}

func assertNoPoisonInSnapshotsAndDoc(t *testing.T, eng *Engine, blobs *fakeBlobs, vw *fakeVersionWriter, spaceID, nodeID string, forbiddenSubstrings ...string) {
	t.Helper()
	// Check live in-memory room doc if loaded.
	key := docRecordID(spaceID, nodeID)
	eng.roomsMu.Lock()
	room := eng.rooms[key]
	eng.roomsMu.Unlock()
	if room != nil {
		room.mu.Lock()
		md := crdt.EncodeStateAsUpdateV1(room.doc, nil)
		room.mu.Unlock()
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(string(md), bad) {
				t.Fatalf("poison marker %q leaked into live authoritative Y.Doc", bad)
			}
		}
	}
	// Check every committed CAS snapshot in spaces.
	vw.mu.Lock()
	commits := append([]CommitFileInput(nil), vw.commits...)
	vw.mu.Unlock()
	blobs.mu.Lock()
	defer blobs.mu.Unlock()
	for i, c := range commits {
		content := string(blobs.data[c.BlobHash])
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(content, bad) {
				t.Fatalf("poison marker %q leaked into committed spaces CAS snapshot #%d (blob=%s):\n%s", bad, i+1, c.BlobHash, content)
			}
		}
	}
}

// Challenge Round 1: Handshake <-> SpaceACLEpoch Broadcast Time Window
func TestChallenge_HandshakeEpochBroadcastWindow_DowngradeAndRevoke(t *testing.T) {
	t.Run("stale_ticket_downgraded_before_join", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Base\n")

		// Alice gets a canEdit ticket at Epoch 1.
		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if sess.ReadOnly || sess.ACLEpoch != 1 {
			t.Fatalf("expected writable epoch=1 session, got %+v", sess)
		}

		// Before Alice calls JoinRoom, admin downgrades Alice to preview-only & bumps SpaceACLEpoch -> 2.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)

		// Alice joins with the stale Epoch 1 ticket.
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("expected downgraded read-only admission, got err: %v", err)
		}
		defer peer.Leave()

		if peer.CanWrite() {
			t.Fatal("stale Epoch 1 ticket was admitted with CanWrite()=true after Epoch 2 downgrade")
		}
		if peer.ACLEpoch() != ep2 {
			t.Fatalf("expected peer epoch=%d, got %d", ep2, peer.ACLEpoch())
		}

		// Try injecting updates (untagged, epoch 1, and forged epoch 2): ALL must be rejected.
		poison := makeParagraphUpdateV1("POISON_STALE_TICKET")
		peer.HandleBinary(ctx, wrapSyncUpdate(poison))
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, poison))
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, poison))
		peer.HandleBinary(ctx, WrapEpochSyncStep2(1, poison))

		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "POISON_STALE_TICKET")
	})

	t.Run("stale_ticket_fully_revoked_before_join", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, broker, _ := newTestEngine(t, "# Secret\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		// Admin revokes ALL access for Alice before JoinRoom executes.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
		publishACLInvalidation(ctx, broker, "spc_1", ep2)

		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if !errors.Is(err, api.ErrForbidden) {
			if peer != nil {
				peer.Leave()
			}
			t.Fatalf("expected ErrForbidden on revoked ticket join, got peer=%v err=%v", peer, err)
		}
		if cnt := eng.roomParticipantCount(docRecordID("spc_1", "nod_1")); cnt != 0 {
			t.Fatalf("expected 0 participants after rejected join, got %d", cnt)
		}
	})

	t.Run("deterministic_epoch_bump_mid_create_session_and_mid_join", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Barrier\n")

		// Seed a ticket at Epoch 1 first.
		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		// Hook Evaluate so the FIRST re-evaluation inside JoinRoom pauses while Admin bumps Epoch 2 -> 3 (full revoke).
		inEval := make(chan struct{})
		releaseEval := make(chan struct{})
		var hooked atomic.Bool
		acl.mu.Lock()
		acl.evalHook = func(accountID string, epoch int64) {
			if accountID == "u_alice" && epoch == 2 && hooked.CompareAndSwap(false, true) {
				close(inEval)
				<-releaseEval
			}
		}
		acl.mu.Unlock()

		// Bump Epoch 1 -> 2 (still canEdit) to force JoinRoom into its re-evaluation path.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)

		joinErrCh := make(chan error, 1)
		go func() {
			p, jErr := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if p != nil {
				p.Leave()
			}
			joinErrCh <- jErr
		}()

		select {
		case <-inEval:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for JoinRoom to hit ACL evaluation barrier")
		}

		// While JoinRoom is mid-ACL-eval at Epoch 2, Admin revokes Alice at Epoch 3 and broadcasts!
		ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
		publishACLInvalidation(ctx, broker, "spc_1", ep3)
		close(releaseEval)

		select {
		case jErr := <-joinErrCh:
			if !errors.Is(jErr, api.ErrForbidden) {
				t.Fatalf("expected ErrForbidden when revoked mid-JoinRoom, got %v", jErr)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for JoinRoom to finish")
		}

		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "POISON")
	})

	t.Run("high_concurrency_handshake_vs_epoch_broadcast_storm", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Storm\n")

		var wg sync.WaitGroup
		stop := make(chan struct{})

		// Admin goroutine rapidly cycles Alice between edit -> preview -> revoked -> edit,
		// advancing SpaceACLEpoch monotonically and broadcasting invalidations.
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 60; i++ {
				var caps []string
				switch i % 3 {
				case 0:
					caps = []string{"browse", "preview"} // downgraded read-only
				case 1:
					caps = nil // revoked
				case 2:
					caps = []string{"browse", "preview", "edit"} // restored
				}
				ep := acl.SetAndBumpEpoch("spc_1", "u_alice", caps)
				publishACLInvalidation(ctx, broker, "spc_1", ep)
				time.Sleep(time.Millisecond)
			}
			// End in revoked state so no further writes can enter.
			ep := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
			publishACLInvalidation(ctx, broker, "spc_1", ep)
			close(stop)
		}()

		// 12 concurrent clients racing CreateSession -> JoinRoom -> InitialSync -> HandleBinary -> Leave.
		for g := 0; g < 12; g++ {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stop:
						return
					default:
					}
					iter++
					sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
					if err != nil {
						continue
					}
					peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
					if err != nil {
						continue
					}
					_, _ = peer.InitialSyncFrames()
					// Always attempt stale Epoch 0 injection (must NEVER leak!).
					stale := makeParagraphUpdateV1(fmt.Sprintf("STALE_E0_W%d_%d", worker, iter))
					peer.HandleBinary(ctx, WrapEpochSyncUpdate(0, stale))
					peer.HandleBinary(ctx, WrapEpochSyncStep2(0, stale))
					// Also send a frame stamped with session's epoch.
					cur := makeParagraphUpdateV1(fmt.Sprintf("VALID_W%d_%d", worker, iter))
					peer.HandleBinary(ctx, WrapEpochSyncUpdate(sess.ACLEpoch, cur))
					peer.Leave()
				}
			}(g)
		}

		wg.Wait()
		// Archive via superadmin and ensure zero stale Epoch 0 markers ever entered.
		_, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "post-storm", api.Actor{AccountID: "u_admin", SuperAdmin: true})
		if err != nil {
			t.Fatalf("ArchiveMilestone: %v", err)
		}
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "STALE_E0_")
	})
}

// Challenge Round 2: Mid-Session In-Flight Update Injection + Saturated Channel Revocation Delivery
func TestChallenge_InFlightFramesAndSaturatedChannelRevocation(t *testing.T) {
	ctx := context.Background()
	eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Confidential\n")

	sessA, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession Alice: %v", err)
	}
	peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom Alice: %v", err)
	}
	defer peerA.Leave()

	// Alice makes one legitimate edit at Epoch 1.
	peerA.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("LEGIT_BEFORE_REVOKE")))

	// Saturate Alice's 128-frame outbound buffer completely via another editor (SuperAdmin)
	// WITHOUT Alice draining peerA.Frames().
	sessAdmin, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_admin", SuperAdmin: true})
	if err != nil {
		t.Fatalf("CreateSession Admin: %v", err)
	}
	peerAdmin, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessAdmin.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom Admin: %v", err)
	}
	defer peerAdmin.Leave()

	for i := 0; i < 200; i++ {
		peerAdmin.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1(fmt.Sprintf("ADMIN_FILL_%d", i))))
	}

	// Step 1: Admin downgrades Alice to read-only (Epoch 1 -> 2) while Alice's outbound buffer is 100% full!
	start := time.Now()
	ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
	publishACLInvalidation(ctx, broker, "spc_1", ep2)
	downgradeLatency := time.Since(start)

	if peerA.CanWrite() {
		t.Fatal("Alice CanWrite() still true after SpaceACLEpoch downgrade")
	}
	if downgradeLatency > 200*time.Millisecond {
		t.Fatalf("downgrade exceeded millisecond bound: %v", downgradeLatency)
	}

	// Blast 8 concurrent attacker goroutines injecting in-flight Epoch 1, untagged, and forged Epoch 2 frames.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				p := makeParagraphUpdateV1(fmt.Sprintf("INFLIGHT_POISON_%d_%d", id, i))
				peerA.HandleBinary(ctx, wrapSyncUpdate(p))
				peerA.HandleBinary(ctx, WrapEpochSyncUpdate(1, p))
				peerA.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, p))
				peerA.HandleBinary(ctx, WrapEpochSyncStep2(1, p))
			}
		}(g)
	}
	wg.Wait()

	// Drain Alice's outbound buffer and verify acl_updated(readOnly=true, aclEpoch=2) was NEVER dropped!
	sawDowngradeCtrl := false
	for len(peerA.Frames()) > 0 {
		wf := <-peerA.Frames()
		if wf.Control != nil && wf.Control.Type == "acl_updated" && wf.Control.ReadOnly != nil && *wf.Control.ReadOnly && wf.Control.ACLEpoch == ep2 {
			sawDowngradeCtrl = true
		}
	}
	if !sawDowngradeCtrl {
		t.Fatal("acl_updated(readOnly=true) control frame was dropped under saturated outbound buffer")
	}

	// Re-saturate Alice's channel before full revocation (Epoch 2 -> 3).
	for i := 0; i < 160; i++ {
		peerAdmin.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, makeParagraphUpdateV1(fmt.Sprintf("ADMIN_FILL2_%d", i))))
	}
	ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
	publishACLInvalidation(ctx, broker, "spc_1", ep3)

	// Alice must be removed from room presence immediately.
	pres, err := eng.ListRoomPresence(ctx, "spc_1", "nod_1", api.Actor{AccountID: "u_admin", SuperAdmin: true})
	if err != nil {
		t.Fatalf("ListRoomPresence: %v", err)
	}
	for _, p := range pres {
		if p.AccountID == "u_alice" {
			t.Fatalf("evicted peer u_alice still listed in room presence: %+v", pres)
		}
	}

	// InitialSyncFrames on evicted peer must refuse to leak document bytes.
	if _, syncErr := peerA.InitialSyncFrames(); !errors.Is(syncErr, api.ErrForbidden) {
		t.Fatalf("expected ErrForbidden on evicted peer InitialSyncFrames, got %v", syncErr)
	}

	// Drain channel until closed; MUST see acl_revoked AND Close 4403 despite full buffer!
	sawRevoked := false
	sawClose4403 := false
	deadline := time.After(2 * time.Second)
	for {
		select {
		case wf, ok := <-peerA.Frames():
			if !ok {
				goto drained
			}
			if wf.Control != nil && wf.Control.Type == "acl_revoked" {
				sawRevoked = true
			}
			if wf.Close == wsCloseAccessRevoked {
				sawClose4403 = true
			}
		case <-deadline:
			t.Fatalf("evicted peer channel did not close (sawRevoked=%v, sawClose4403=%v)", sawRevoked, sawClose4403)
		}
	}
drained:
	if !sawRevoked || !sawClose4403 {
		t.Fatalf("missing revocation frames under saturated channel: sawRevoked=%v sawClose4403=%v", sawRevoked, sawClose4403)
	}

	// Archive and verify legitimate pre-revoke edit survived while zero poison frames leaked.
	res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Post-revocation audit", api.Actor{AccountID: "u_admin", SuperAdmin: true})
	if err != nil {
		t.Fatalf("ArchiveMilestone: %v", err)
	}
	saved := string(blobs.data[res.BlobHash])
	if !strings.Contains(saved, "LEGIT_BEFORE_REVOKE") {
		t.Fatalf("legitimate pre-revoke edit missing from CAS snapshot:\n%s", saved)
	}
	assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "INFLIGHT_POISON_")
}

// Challenge Round 3: Offline y-indexeddb Replay, Out-of-Order Epochs, Delayed Pubsub & Stale Broker Updates
func TestChallenge_OfflineIndexedDBReplayAndOutOfOrderEpochFrames(t *testing.T) {
	t.Run("offline_idb_replay_after_revoke_and_regrant_cycle", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Offline Sync\n")

		// Alice syncs at Epoch 1, then goes offline and edits local y-indexeddb.
		sess1, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession 1: %v", err)
		}
		peer1, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess1.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom 1: %v", err)
		}
		peer1.Leave()

		offlineDeltaE1 := makeParagraphUpdateV1("IDB_OFFLINE_STALE_E1")

		// While Alice is offline: Admin revokes Alice at Epoch 2, then later re-grants edit at Epoch 3.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)
		ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		publishACLInvalidation(ctx, broker, "spc_1", ep3)

		// Alice reconnects at Epoch 3 (canEdit=true).
		sess3, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession 3: %v", err)
		}
		if sess3.ACLEpoch != ep3 {
			t.Fatalf("expected session epoch=%d, got %d", ep3, sess3.ACLEpoch)
		}
		peer3, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess3.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom 3: %v", err)
		}
		defer peer3.Leave()

		// Out-of-order / stale / forged future epoch replay attempts (including y-indexeddb SyncStep2!).
		badEpochs := []int64{0, 1, 2, ep3 + 1, ep3 + 99}
		for _, ep := range badEpochs {
			peer3.HandleBinary(ctx, WrapEpochSyncStep2(ep, offlineDeltaE1))
			peer3.HandleBinary(ctx, WrapEpochSyncUpdate(ep, makeParagraphUpdateV1(fmt.Sprintf("OUT_OF_ORDER_E%d", ep))))
		}

		// Valid edit at current Epoch 3 must succeed.
		peer3.HandleBinary(ctx, WrapEpochSyncUpdate(ep3, makeParagraphUpdateV1("FRESH_VALID_E3_EDIT")))

		res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Epoch 3 checkpoint", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("ArchiveMilestone: %v", err)
		}
		saved := string(blobs.data[res.BlobHash])
		if !strings.Contains(saved, "FRESH_VALID_E3_EDIT") {
			t.Fatalf("expected valid Epoch 3 edit in CAS snapshot, got:\n%s", saved)
		}
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "IDB_OFFLINE_STALE_E1", "OUT_OF_ORDER_E")
	})

	t.Run("delayed_or_dropped_broker_pubsub_still_blocks_write_synchronously", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, _, _ := newTestEngine(t, "# Delayed Pubsub\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Admin revokes Alice in ACL store and bumps SpaceACLEpoch -> 2 WITHOUT publishing on broker!
		acl.SetAndBumpEpoch("spc_1", "u_alice", nil)

		// Alice sends an untagged in-flight frame AND an Epoch 1 frame before broker pubsub arrives.
		peer.HandleBinary(ctx, wrapSyncUpdate(makeParagraphUpdateV1("POISON_NO_PUBSUB_UNTAGGED")))
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("POISON_NO_PUBSUB_TAGGED")))

		if peer.CanWrite() {
			t.Fatal("expected synchronous epoch probe to fence and evict Alice even without broker pubsub")
		}
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "POISON_NO_PUBSUB_")
	})

	t.Run("cross_node_broker_rejects_stale_epoch_update", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# MultiNode\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Advance space epoch to 3.
		ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		ep3 = acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		publishACLInvalidation(ctx, broker, "spc_1", ep3)

		// Simulate a lagging peer node broadcasting a stale Epoch 1 update over the room broker.
		stalePayload := makeParagraphUpdateV1("STALE_BROKER_NODE_POISON")
		rawEnv, _ := json.Marshal(brokerRoomFrame{
			OriginNode: "remote-lagging-node",
			SenderID:   "remote-peer",
			Kind:       "update",
			DataB64:    base64.StdEncoding.EncodeToString(stalePayload),
			ACLEpoch:   1,
		})
		_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawEnv)

		_, err = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Multi-node audit", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("ArchiveMilestone: %v", err)
		}
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "STALE_BROKER_NODE_POISON")
	})
}

// Challenge Round 4: Out-of-Order Concurrent Re-Evaluation Completion Cannot Resurrect Revoked Peer
func TestChallenge_OutOfOrderReevalNeverResurrectsRevokedPeer(t *testing.T) {
	ctx := context.Background()
	eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Monotonic\n")

	sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	defer peer.Leave()

	// Pause the Epoch 2 evaluation (which still grants edit) while Epoch 3 (read-only downgrade) finishes first!
	enteredEp2 := make(chan struct{})
	releaseEp2 := make(chan struct{})
	var ep2Paused atomic.Bool
	acl.mu.Lock()
	acl.evalHook = func(accountID string, epoch int64) {
		if accountID == "u_alice" && epoch == 2 && ep2Paused.CompareAndSwap(false, true) {
			close(enteredEp2)
			<-releaseEp2
		}
	}
	acl.mu.Unlock()

	ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
	ep2Done := make(chan struct{})
	go func() {
		defer close(ep2Done)
		publishACLInvalidation(ctx, broker, "spc_1", ep2)
	}()

	select {
	case <-enteredEp2:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for slow Epoch 2 evaluation to pause")
	}

	// Epoch 3 downgrades Alice to read-only and finishes immediately!
	ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
	publishACLInvalidation(ctx, broker, "spc_1", ep3)

	if peer.CanWrite() {
		t.Fatal("expected Alice CanWrite()=false immediately at Epoch 3")
	}

	// Now unblock slow Epoch 2 evaluation (which saw canEdit=true!).
	close(releaseEp2)
	select {
	case <-ep2Done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for slow Epoch 2 goroutine to exit")
	}

	// Monotonic guard MUST prevent slow Epoch 2 from resurrecting CanWrite()=true!
	if peer.CanWrite() {
		t.Fatal("REGRESSION: slow Epoch 2 re-evaluation resurrected CanWrite()=true after Epoch 3 downgrade!")
	}
	peer.HandleBinary(ctx, WrapEpochSyncUpdate(ep3, makeParagraphUpdateV1("RESURRECTED_POISON")))
	peer.HandleBinary(ctx, wrapSyncUpdate(makeParagraphUpdateV1("RESURRECTED_UNTAGGED_POISON")))
	assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "RESURRECTED_")
}

// Challenge Round 5: CAS Flush Batch Boundary Integrity (Mid-CAS Writes, Version Conflict & Revocation)
func TestChallenge_CASFlushBatchBoundary(t *testing.T) {
	t.Run("mid_cas_commit_writes_never_lost_or_pruned", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, vw, _, handle := newTestEngine(t, "# CAS Boundary\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("BATCH_1_BEFORE_CAS")))

		// Intercept first CommitFileVersion to pause right in the middle of slow CAS I/O!
		inCommit := make(chan struct{})
		releaseCommit := make(chan struct{})
		var paused atomic.Bool
		vw.mu.Lock()
		vw.commitHook = func(_ CommitFileInput) {
			if paused.CompareAndSwap(false, true) {
				close(inCommit)
				<-releaseCommit
			}
		}
		vw.mu.Unlock()

		v2ResCh := make(chan api.ArchiveResult, 1)
		v2ErrCh := make(chan error, 1)
		go func() {
			res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Batch 1", api.Actor{AccountID: "u_alice"})
			v2ResCh <- res
			v2ErrCh <- err
		}()

		select {
		case <-inCommit:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for CommitFileVersion hook")
		}

		// While V2 CommitFileVersion is mid-flight, Alice writes BATCH_2_MID_CAS and flushes WAL!
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("BATCH_2_MID_CAS")))
		key := docRecordID("spc_1", "nod_1")
		eng.roomsMu.Lock()
		room := eng.rooms[key]
		eng.roomsMu.Unlock()
		room.flushWAL(ctx)

		// Now let V2 CommitFileVersion complete!
		close(releaseCommit)
		if err := <-v2ErrCh; err != nil {
			t.Fatalf("V2 ArchiveMilestone failed: %v", err)
		}
		v2Res := <-v2ResCh
		if v2Res.VersionNo != 2 {
			t.Fatalf("expected V2, got %+v", v2Res)
		}

		// Verify room.dirty and DB colCollabDocs.dirty MUST remain true because BATCH_2_MID_CAS arrived during V2 I/O!
		room.mu.Lock()
		memDirty := room.dirty
		room.mu.Unlock()
		if !memDirty {
			t.Fatal("DATA LOSS BUG: room.dirty was cleared to false even though BATCH_2_MID_CAS arrived mid-CAS I/O")
		}

		st, err := handle.Store()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		var docRec CollabDocRecord
		found, err := st.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("_id", key), &docRec)
		if err != nil || !found {
			t.Fatalf("collab_docs lookup failed: found=%v err=%v", found, err)
		}
		if !docRec.Dirty {
			t.Fatal("DATA LOSS BUG: colCollabDocs.dirty was cleared despite newer WAL entry after snapWALSeq")
		}
		remainingWAL, err := datastore.FindAll[CollabUpdateRecord](
			ctx,
			st.Collection(colCollabUpdates),
			datastore.And(datastore.Eq("spaceId", "spc_1"), datastore.Eq("nodeId", "nod_1"), datastore.Gt("seq", docRec.CompactedUpToSeq)),
		)
		if err != nil {
			t.Fatalf("query remaining WAL: %v", err)
		}
		if len(remainingWAL) == 0 {
			t.Fatal("DATA LOSS BUG: uncompacted WAL entry for BATCH_2_MID_CAS was pruned by V2 checkpoint!")
		}

		// Second checkpoint (V3) must persist BATCH_2_MID_CAS cleanly and then flip dirty=false.
		v3Res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Batch 2", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("V3 ArchiveMilestone failed: %v", err)
		}
		if v3Res.VersionNo != 3 {
			t.Fatalf("expected V3, got %+v", v3Res)
		}
		savedV3 := string(blobs.data[v3Res.BlobHash])
		if !strings.Contains(savedV3, "BATCH_1_BEFORE_CAS") || !strings.Contains(savedV3, "BATCH_2_MID_CAS") {
			t.Fatalf("V3 missing expected batches:\n%s", savedV3)
		}
	})

	t.Run("external_cas_version_conflict_preserves_dirty_and_wal", func(t *testing.T) {
		ctx := context.Background()
		eng, _, _, vw, _, handle := newTestEngine(t, "# External CAS\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("UNCOMMITTED_COLLAB_EDIT")))

		// External writer (desktop sync / REST) advances spaces version 1 -> 2 behind collab room's back.
		vw.mu.Lock()
		vw.ver = 2
		vw.mu.Unlock()

		_, err = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Should conflict", api.Actor{AccountID: "u_alice"})
		if !errors.Is(err, api.ErrVersionConflict) {
			t.Fatalf("expected ErrVersionConflict when BaseVersionNo mismatched, got %v", err)
		}

		// Verify dirty flag & WAL survived the CAS conflict.
		key := docRecordID("spc_1", "nod_1")
		eng.roomsMu.Lock()
		room := eng.rooms[key]
		eng.roomsMu.Unlock()
		room.mu.Lock()
		stillDirty := room.dirty
		baseVer := room.baseVersionNo
		room.mu.Unlock()
		if !stillDirty || baseVer != 1 {
			t.Fatalf("CAS conflict corrupted room state: dirty=%v baseVersionNo=%d", stillDirty, baseVer)
		}
		st, _ := handle.Store()
		walRows, _ := datastore.FindAll[CollabUpdateRecord](ctx, st.Collection(colCollabUpdates), datastore.Eq("nodeId", "nod_1"))
		if len(walRows) == 0 {
			t.Fatal("WAL rows were unexpectedly deleted after CAS version conflict")
		}
	})

	t.Run("revocation_and_stale_frame_flood_at_cas_batch_boundary", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# CAS Revoke Boundary\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("CLEAN_BEFORE_CAS_REVOKE")))

		inCommit := make(chan struct{})
		releaseCommit := make(chan struct{})
		var paused atomic.Bool
		vw.mu.Lock()
		vw.commitHook = func(_ CommitFileInput) {
			if paused.CompareAndSwap(false, true) {
				close(inCommit)
				<-releaseCommit
			}
		}
		vw.mu.Unlock()

		cpErrCh := make(chan error, 1)
		go func() {
			_, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Boundary CAS", api.Actor{AccountID: "u_admin", SuperAdmin: true})
			cpErrCh <- err
		}()

		select {
		case <-inCommit:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for CAS boundary hook")
		}

		// Right at the CAS flush boundary: revoke Alice (Epoch 1 -> 2) AND launch concurrent stale-epoch flood
		// plus concurrent ArchiveMilestone / CheckpointDirtyDocs callers!
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)

		var wg sync.WaitGroup
		for g := 0; g < 6; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := 0; i < 30; i++ {
					poison := makeParagraphUpdateV1(fmt.Sprintf("POISON_CAS_BOUNDARY_%d_%d", id, i))
					peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, poison))
					peer.HandleBinary(ctx, WrapEpochSyncStep2(1, poison))
					peer.HandleBinary(ctx, wrapSyncUpdate(poison))
				}
			}(g)
		}
		for g := 0; g < 3; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = eng.CheckpointDirtyDocs(ctx)
				_, _ = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Concurrent CAS", api.Actor{AccountID: "u_admin", SuperAdmin: true})
			}()
		}

		// Release initial CAS commit while all attackers and concurrent checkpoints are running!
		close(releaseCommit)
		if err := <-cpErrCh; err != nil {
			t.Fatalf("initial CAS commit failed: %v", err)
		}
		wg.Wait()

		// Final authoritative snapshot check: monotonic CAS versions, zero poison anywhere!
		vw.mu.Lock()
		for i, c := range vw.commits {
			if c.BaseVersionNo != int64(i+1) {
				vw.mu.Unlock()
				t.Fatalf("non-monotonic CAS BaseVersionNo at commit %d: got %d want %d", i, c.BaseVersionNo, i+1)
			}
		}
		vw.mu.Unlock()
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "POISON_CAS_BOUNDARY_")
	})
}

// Challenge Round 6: High-Concurrency Multi-Goroutine Chaos Stress (-race -count=10)
func TestChallenge_HighConcurrencyChaosStress(t *testing.T) {
	ctx := context.Background()
	eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Chaos Stress\n")

	acl.Set("u_carol", []string{"browse", "preview", "download", "edit"})
	acl.Set("u_dave", []string{"browse", "preview"})

	// Long-lived peer for Carol that survives valid epochs while Alice is repeatedly revoked/restored.
	sessCarol, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})
	if err != nil {
		t.Fatalf("CreateSession Carol: %v", err)
	}
	peerCarol, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessCarol.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom Carol: %v", err)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// 1. Admin continuously bumps SpaceACLEpoch & rotates Alice's permissions + broadcasts invalidations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			var aliceCaps []string
			switch i % 4 {
			case 0:
				aliceCaps = []string{"browse", "preview"}
			case 1:
				aliceCaps = nil
			case 2:
				aliceCaps = []string{"browse", "preview", "edit"}
			case 3:
				aliceCaps = []string{"browse", "preview"}
			}
			ep := acl.SetAndBumpEpoch("spc_1", "u_alice", aliceCaps)
			publishACLInvalidation(ctx, broker, "spc_1", ep)
			if i%5 == 0 {
				_ = broker.Publish(ctx, teamsInvalidChannel, []byte(`{}`))
			}
			if i%7 == 0 {
				_ = broker.Publish(ctx, locksInvalidChannel, []byte(`{"spaceId":"spc_1"}`))
			}
			time.Sleep(500 * time.Microsecond)
		}
		ep := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
		publishACLInvalidation(ctx, broker, "spc_1", ep)
		close(stop)
	}()

	// 2. Drain Carol's outbound frames concurrently.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case _, ok := <-peerCarol.Frames():
				if !ok {
					return
				}
			}
		}
	}()

	// 3. Carol continuously writes valid updates at her current epoch (and stale Epoch 0 poison that must be dropped).
	wg.Add(1)
	go func() {
		defer wg.Done()
		i := 0
		for {
			select {
			case <-stop:
				return
			default:
			}
			i++
			curEp := peerCarol.ACLEpoch()
			peerCarol.HandleBinary(ctx, WrapEpochSyncUpdate(curEp, makeParagraphUpdateV1(fmt.Sprintf("CAROL_OK_%d", i))))
			peerCarol.HandleBinary(ctx, WrapEpochSyncStep2(0, makeParagraphUpdateV1(fmt.Sprintf("CHAOS_STALE_POISON_%d", i))))
			peerCarol.HandleSpotlight(ctx, []byte(`{"type":"spotlight","block":1}`))
		}
	}()

	// 4. 4 Alice sessions churn Connect/Write/Stale-Replay/Leave concurrently with revocations.
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			i := 0
			for {
				select {
				case <-stop:
					return
				default:
				}
				i++
				sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
				if err != nil {
					continue
				}
				p, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
				if err != nil {
					continue
				}
				p.HandleBinary(ctx, WrapEpochSyncUpdate(0, makeParagraphUpdateV1(fmt.Sprintf("CHAOS_ALICE_E0_%d_%d", id, i))))
				p.HandleBinary(ctx, WrapEpochSyncStep2(0, makeParagraphUpdateV1(fmt.Sprintf("CHAOS_ALICE_IDB_%d_%d", id, i))))
				p.HandleBinary(ctx, WrapEpochSyncUpdate(p.ACLEpoch(), makeParagraphUpdateV1(fmt.Sprintf("ALICE_LEGIT_%d_%d", id, i))))
				p.Leave()
			}
		}(w)
	}

	// 5. Read-only Dave tries malicious writes continuously.
	wg.Add(1)
	go func() {
		defer wg.Done()
		sessD, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_dave"})
		if err != nil {
			return
		}
		peerD, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessD.Ticket)
		if err != nil {
			return
		}
		defer peerD.Leave()
		i := 0
		for {
			select {
			case <-stop:
				return
			default:
			}
			i++
			peerD.HandleBinary(ctx, wrapSyncUpdate(makeParagraphUpdateV1(fmt.Sprintf("CHAOS_DAVE_RO_%d", i))))
			peerD.HandleBinary(ctx, WrapEpochSyncUpdate(peerD.ACLEpoch(), makeParagraphUpdateV1(fmt.Sprintf("CHAOS_DAVE_TAGGED_%d", i))))
		}
	}()

	// 6. 2 Persistence workers concurrently hammering ArchiveMilestone & CheckpointDirtyDocs.
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Chaos CP", api.Actor{AccountID: "u_admin", SuperAdmin: true})
				_, _ = eng.CheckpointDirtyDocs(ctx)
			}
		}()
	}

	wg.Wait()
	peerCarol.Leave()

	// Final CAS archive and strict zero-poison verification.
	_, err = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Final Chaos Audit", api.Actor{AccountID: "u_admin", SuperAdmin: true})
	if err != nil {
		t.Fatalf("final ArchiveMilestone: %v", err)
	}
	assertNoPoisonInSnapshotsAndDoc(
		t, eng, blobs, vw, "spc_1", "nod_1",
		"CHAOS_STALE_POISON_",
		"CHAOS_ALICE_E0_",
		"CHAOS_ALICE_IDB_",
		"CHAOS_DAVE_RO_",
		"CHAOS_DAVE_TAGGED_",
	)
}

// Challenge Round 8A: Scoped-token preservation across re-eval, fail-closed on ACL error,
// and MsgSyncStep1 exfiltration defense when broker pubsub is delayed.
func TestChallenge_ScopedTokenAndFailClosedAndSyncStep1Defense(t *testing.T) {
	t.Run("scoped_preview_only_token_never_escalates_on_epoch_bump", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Scoped\n")

		// Alice has full edit ACL in the space, but connects using a scoped token with only files:preview.
		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{
			AccountID:    "u_alice",
			Scopes:       []string{"files:preview"},
			AllowedSpace: map[string]struct{}{"spc_1": {}},
		})
		if err != nil {
			t.Fatalf("CreateSession scoped: %v", err)
		}
		if !sess.ReadOnly {
			t.Fatal("expected files:preview-only token to be ReadOnly")
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom scoped: %v", err)
		}
		defer peer.Leave()

		// Admin bumps SpaceACLEpoch while Alice still has space edit ACL.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)

		if peer.CanWrite() {
			t.Fatal("PRIVILEGE ESCALATION: files:preview-only token became CanWrite()=true after SpaceACLEpoch re-eval!")
		}
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, makeParagraphUpdateV1("SCOPED_ESCALATION_POISON")))
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "SCOPED_ESCALATION_POISON")
	})

	t.Run("transient_acl_error_fails_closed", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, _, _ := newTestEngine(t, "# FailClosed\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Inject transient SpaceACLEpoch lookup failure.
		acl.mu.Lock()
		acl.epochErr = errors.New("datastore timeout")
		acl.mu.Unlock()

		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("FAIL_OPEN_POISON")))
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "FAIL_OPEN_POISON")

		// Restore epoch lookup and simulate Evaluate failure during epoch bump -> must fence CanWrite=false!
		acl.mu.Lock()
		acl.epochErr = nil
		acl.evaluateErr = errors.New("acl backend timeout")
		acl.mu.Unlock()
		ep2 := acl.BumpEpoch("spc_1")
		eng.NotifySpaceACLEpoch(ctx, "spc_1", ep2)
		if peer.CanWrite() {
			t.Fatal("peer remained CanWrite()=true when ACL evaluation failed transiently")
		}
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, makeParagraphUpdateV1("FAIL_OPEN_EVAL_POISON")))
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "FAIL_OPEN_EVAL_POISON")
	})

	t.Run("revoked_peer_blocked_from_syncstep1_pull_without_pubsub", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Secret Pull\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Revoke Alice in ACL store WITHOUT broker pubsub delivery.
		acl.SetAndBumpEpoch("spc_1", "u_alice", nil)

		// Alice sends SyncStep1 hoping to exfiltrate document state before pubsub arrives.
		enc := encoding.NewEncoder()
		enc.WriteVarUint(yjsMsgSync)
		req := append(enc.Bytes(), ysync.EncodeSyncStep1(crdt.New())...)
		peer.HandleBinary(ctx, req)

		// Drain channel: MUST contain NO binary SyncStep2 document reply, and MUST end with Close 4403!
		sawClose4403 := false
		for wf := range peer.Frames() {
			if len(wf.Binary) > 0 {
				t.Fatalf("DATA LEAK: revoked peer received %d binary bytes on SyncStep1!", len(wf.Binary))
			}
			if wf.Close == wsCloseAccessRevoked {
				sawClose4403 = true
			}
		}
		if !sawClose4403 {
			t.Fatal("expected Close 4403 when revoked peer attempted SyncStep1 pull")
		}
	})
}

// Challenge Round 8B: WAL 64-frame burst overflow + NotifyExternalVersion + concurrent Drain race.
func TestChallenge_WALBurstOverflowAndDrainRace(t *testing.T) {
	ctx := context.Background()
	eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Burst\n")

	sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
	if err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	var wg sync.WaitGroup
	// Fire 90 updates (> maxBufferedWALUpdates=64) to trigger immediate synchronous flushNow paths
	// while another goroutine calls NotifyExternalVersion and another triggers Drain!
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 90; i++ {
			peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1(fmt.Sprintf("BURST_%d", i))))
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = eng.CheckpointDirtyDocs(ctx)
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		extBlob, _ := blobs.PutBytes(ctx, []byte("# External Sync\n"), "text/markdown", "u_desktop", time.Now().UnixMilli())
		_ = eng.NotifyExternalVersion(ctx, "spc_1", "nod_1", 1, extBlob.SHA256)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(2 * time.Millisecond)
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
		publishACLInvalidation(ctx, broker, "spc_1", ep2)
		_ = eng.Drain(ctx, 2*time.Second)
	}()

	wg.Wait()
	peer.Leave()

	// After Drain, new sessions and joins must be rejected with ErrUnavailable.
	if _, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_admin", SuperAdmin: true}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable after Drain, got %v", err)
	}
	_ = vw
}

type staticRuntimeCfg []byte

func (s staticRuntimeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	return s, 1, true, nil
}

// Challenge Round 9: Deterministic Regression Suite for Eviction/CAS Split-Brain,
// Mid-CAS WAL Compaction Regression, Seqlock Fail-Closed, L1 Hotcache Fresh-Read,
// Delayed-Pubsub Broadcast Leak, Epoch-0 Cross-Node Fence, Untagged Epoch-Crossing,
// Cross-Leaf spaces.ConflictError Mapping, and Broker External Reconciliation.
func TestChallenge_Round9_HardeningRegressions(t *testing.T) {
	t.Run("evict_room_serialized_with_inflight_checkpoint_no_split_brain", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, vw, _, _ := newTestEngine(t, "# Evict Serial\n")

		sessA, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession A: %v", err)
		}
		peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom A: %v", err)
		}
		peerA.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("PEER_A_EXIT_EDIT")))

		inCommit := make(chan struct{})
		releaseCommit := make(chan struct{})
		var paused atomic.Bool
		vw.mu.Lock()
		vw.commitHook = func(_ CommitFileInput) {
			if paused.CompareAndSwap(false, true) {
				close(inCommit)
				<-releaseCommit
			}
		}
		vw.mu.Unlock()

		// Peer A leaves as last participant -> triggers exit checkpointRoom and pauses inside CommitFileVersion.
		leaveADone := make(chan struct{})
		go func() {
			defer close(leaveADone)
			peerA.Leave()
		}()

		select {
		case <-inCommit:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for Peer A exit checkpoint")
		}

		// Peer B joins and immediately leaves while Peer A's checkpointRoom is still mid-CommitFileVersion!
		// Before the fix, Peer B's leaveRoom called evictRoomIfEmpty without checkpointMu and evicted r1,
		// causing the next ArchiveMilestone to reload stale baseVersionNo=1 and fail with ErrVersionConflict!
		sessB, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
		if err != nil {
			t.Fatalf("CreateSession B: %v", err)
		}
		peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom B: %v", err)
		}
		leaveBDone := make(chan struct{})
		go func() {
			defer close(leaveBDone)
			peerB.Leave()
		}()

		// Give Peer B a brief window to hit checkpointMu / evictRoomIfEmpty serialization.
		time.Sleep(15 * time.Millisecond)
		close(releaseCommit)

		<-leaveADone
		<-leaveBDone

		// Subsequent milestone archive MUST succeed cleanly with monotonic CAS version (no ErrVersionConflict!).
		res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Post-evict milestone", api.Actor{AccountID: "u_admin", SuperAdmin: true})
		if err != nil {
			t.Fatalf("ArchiveMilestone failed after concurrent leave/evict: %v", err)
		}
		if res.VersionNo != 3 {
			t.Fatalf("expected version 3 (V1->V2 exit->V3 milestone), got %d", res.VersionNo)
		}
		saved := string(blobs.data[res.BlobHash])
		if !strings.Contains(saved, "PEER_A_EXIT_EDIT") {
			t.Fatalf("Peer A exit edit lost across eviction boundary:\n%s", saved)
		}
	})

	t.Run("mid_cas_wal_compaction_never_regressed_by_older_checkpoint", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, vw, _, _ := newTestEngine(t, "# Compact Race\n")
		eng.runtimeCfg = staticRuntimeCfg(`{"maxUpdateHistoryEntries":100}`)

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}

		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("COMPACT_EDIT_1")))

		inCommit := make(chan struct{})
		releaseCommit := make(chan struct{})
		var paused atomic.Bool
		vw.mu.Lock()
		vw.commitHook = func(_ CommitFileInput) {
			if paused.CompareAndSwap(false, true) {
				close(inCommit)
				<-releaseCommit
			}
		}
		vw.mu.Unlock()

		cpErrCh := make(chan error, 1)
		go func() {
			_, cpErr := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "V2 slow CAS", api.Actor{AccountID: "u_alice"})
			cpErrCh <- cpErr
		}()

		select {
		case <-inCommit:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for slow CAS commit")
		}

		// While V2 (walSeq=1) is mid-CommitFileVersion, write 105 edits flushing WAL each time so
		// compactRoomWAL fires at seq=101, compacts edits 2..101 into compactedStateB64, and prunes WAL <= 101!
		key := docRecordID("spc_1", "nod_1")
		eng.roomsMu.Lock()
		room := eng.rooms[key]
		eng.roomsMu.Unlock()
		for i := 2; i <= 106; i++ {
			peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1(fmt.Sprintf("COMPACT_EDIT_%d", i))))
			room.flushWAL(ctx)
		}

		// Release V2 CommitFileVersion; Step 3 MUST NOT overwrite compactedStateB64 (at seq 101) with V2's old seq-1 snapshot!
		close(releaseCommit)
		if err := <-cpErrCh; err != nil {
			t.Fatalf("V2 ArchiveMilestone: %v", err)
		}

		// Force eviction of in-memory room (without checkpointing V3 first) so reload MUST reconstruct from datastore.
		room.mu.Lock()
		delete(room.peers, peer.(*roomPeer).id)
		room.mu.Unlock()
		eng.evictRoomIfEmpty(room, true)

		// Reload room from datastore and archive V3 -> ALL edits (1, 50, 101, 106) MUST survive!
		res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Post-reload audit", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("V3 ArchiveMilestone after reload: %v", err)
		}
		saved := string(blobs.data[res.BlobHash])
		for _, marker := range []string{"COMPACT_EDIT_1", "COMPACT_EDIT_50", "COMPACT_EDIT_101", "COMPACT_EDIT_106"} {
			if !strings.Contains(saved, marker) {
				t.Fatalf("DATA LOSS: marker %q missing after mid-CAS WAL compaction + reload!", marker)
			}
		}
	})

	t.Run("seqlock_exhaustion_fails_completely_closed", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Seqlock\n")

		// Continuously advance SpaceACLEpoch on every single read so ep1 != ep2 across all retries.
		var counter atomic.Int64
		counter.Store(1)
		acl.mu.Lock()
		acl.epochHook = func(_ context.Context, _ string) (int64, bool, error) {
			return counter.Add(1), true, nil
		}
		acl.mu.Unlock()

		// CreateSession MUST fail closed with ErrStaleEpoch rather than granting read-only access!
		if _, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrStaleEpoch) {
			t.Fatalf("expected ErrStaleEpoch on continuous epoch drift, got %v", err)
		}
	})

	t.Run("hotcache_fresh_read_bypasses_stale_l1_acl_cache_on_invalidation", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# Hotcache\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Simulate real access/acl L1 hotcache staleness when collab/engine's broker subscriber runs
		// BEFORE access/acl's own cache-eviction subscriber: non-fresh reads still see Epoch 1 + edit,
		// while hotcache.IsFreshRead(ctx) sees the authoritative primary DB state (Epoch 2 + revoked)!
		acl.mu.Lock()
		acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
			if !hotcache.IsFreshRead(readCtx) {
				return 1, true, nil
			}
			return 2, true, nil
		}
		acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
			if !hotcache.IsFreshRead(readCtx) {
				return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
			}
			return ACLDecision{Capabilities: nil}, true, nil
		}
		acl.mu.Unlock()

		// Publish the exact real access/acl payload (NO aclEpoch field, only spaceId!).
		raw, _ := json.Marshal(map[string]string{"spaceId": "spc_1"})
		_ = broker.Publish(ctx, aclInvalidChannel, raw)

		if peer.CanWrite() {
			t.Fatal("STALE CACHE BYPASS: Alice remained CanWrite()=true when broker payload lacked aclEpoch and L1 cache was stale!")
		}
		// Must have been evicted with Close 4403.
		sawClose4403 := false
		for wf := range peer.Frames() {
			if wf.Close == wsCloseAccessRevoked {
				sawClose4403 = true
			}
		}
		if !sawClose4403 {
			t.Fatal("expected Close 4403 when fresh read observed full revocation")
		}
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(2, makeParagraphUpdateV1("STALE_CACHE_POISON")))
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "STALE_CACHE_POISON")
	})

	t.Run("lagging_acl_store_behind_floor_fails_closed_with_stale_epoch", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Floor\n")

		// Advance engine floor to 5 via NotifySpaceACLEpoch while ACL store lags at epoch 2.
		eng.advanceSpaceFloor("spc_1", 5)
		acl.mu.Lock()
		acl.epochs["spc_1"] = 2
		acl.mu.Unlock()

		if _, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrStaleEpoch) {
			t.Fatalf("expected ErrStaleEpoch when ACL store lags behind space floor, got %v", err)
		}
	})

	t.Run("delayed_pubsub_never_leaks_broadcasts_to_revoked_passive_peer", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Confidential Broadcast\n")
		acl.Set("u_carol", []string{"browse", "preview"})

		sessA, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		sessB, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
		sessC, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})

		peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Alice: %v", err)
		}
		defer peerA.Leave()
		peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Bob: %v", err)
		}
		defer peerB.Leave()
		peerC, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessC.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Carol: %v", err)
		}
		defer peerC.Leave()

		// Admin revokes Bob completely (Epoch 1 -> 2) WITHOUT broker pubsub!
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_bob", nil)

		// Alice writes a confidential Epoch-2 edit.
		peerA.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, makeParagraphUpdateV1("TOP_SECRET_E2_DATA")))

		// Bob MUST receive ZERO binary bytes containing TOP_SECRET_E2_DATA and MUST be evicted with 4403!
		sawClose4403 := false
		for wf := range peerB.Frames() {
			if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "TOP_SECRET_E2_DATA") {
				t.Fatal("DATA LEAK: revoked passive peer Bob received confidential Epoch-2 broadcast!")
			}
			if wf.Close == wsCloseAccessRevoked {
				sawClose4403 = true
			}
		}
		if !sawClose4403 {
			t.Fatal("expected revoked passive peer Bob to be evicted with Close 4403 on Alice's write")
		}

		// Carol (still authorized at Epoch 2) MUST receive TOP_SECRET_E2_DATA!
		carolSawSecret := false
		for len(peerC.Frames()) > 0 {
			wf := <-peerC.Frames()
			if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "TOP_SECRET_E2_DATA") {
				carolSawSecret = true
			}
		}
		if !carolSawSecret {
			t.Fatal("authorized peer Carol did not receive Epoch-2 edit")
		}
	})

	t.Run("zero_initial_epoch_cross_node_broker_fence_and_untagged_inflight_epoch_crossing", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, blobs, vw, broker, _ := newTestEngine(t, "# ZeroEpoch\n")

		// Reset space epoch to 0 (the real initial SpaceACLEpoch in access/acl for new spaces).
		acl.mu.Lock()
		acl.epochs["spc_1"] = 0
		acl.mu.Unlock()
		eng.roomsMu.Lock()
		eng.spaceEpochFloor["spc_1"] = 0
		eng.roomsMu.Unlock()

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession E0: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom E0: %v", err)
		}
		defer peer.Leave()

		// Advance epoch 0 -> 1_000_000 (access/acl spaceEp*1_000_000 scaling).
		acl.mu.Lock()
		acl.epochs["spc_1"] = 1_000_000
		acl.mu.Unlock()
		eng.NotifySpaceACLEpoch(ctx, "spc_1", 1_000_000)

		// Inject a remote lagging node's Epoch-0 update over broker: MUST be dropped!
		staleE0 := makeParagraphUpdateV1("BROKER_EPOCH_ZERO_POISON")
		rawEnv, _ := json.Marshal(brokerRoomFrame{
			OriginNode: "lagging-node-e0",
			SenderID:   "remote-p",
			Kind:       "update",
			DataB64:    base64.StdEncoding.EncodeToString(staleE0),
			ACLEpoch:   0,
		})
		_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawEnv)

		// Test untagged legacy in-flight frame entering at Epoch 1_000_000, pausing right after
		// Step 1 readSpaceACLEpoch while Admin revokes (2_000_000) and re-grants (3_000_000)!
		enteredProbe := make(chan struct{})
		releaseProbe := make(chan struct{})
		var probeHooked atomic.Bool
		acl.mu.Lock()
		acl.epochHook = func(_ context.Context, _ string) (int64, bool, error) {
			if probeHooked.CompareAndSwap(false, true) {
				close(enteredProbe)
				<-releaseProbe
				return 1_000_000, true, nil
			}
			return 0, false, nil
		}
		acl.mu.Unlock()

		writeDone := make(chan struct{})
		go func() {
			defer close(writeDone)
			peer.HandleBinary(ctx, wrapSyncUpdate(makeParagraphUpdateV1("UNTAGGED_CROSS_EPOCH_POISON")))
		}()

		select {
		case <-enteredProbe:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for untagged write probe hook")
		}

		// Revoke Alice at 2_000_000, then re-grant Alice at 3_000_000 while untagged write is paused at 1_000_000!
		acl.mu.Lock()
		acl.epochHook = nil
		acl.caps["u_alice"] = []string{"browse", "preview"}
		acl.epochs["spc_1"] = 2_000_000
		acl.mu.Unlock()
		eng.NotifySpaceACLEpoch(ctx, "spc_1", 2_000_000)

		acl.mu.Lock()
		acl.caps["u_alice"] = []string{"browse", "preview", "edit"}
		acl.epochs["spc_1"] = 3_000_000
		acl.mu.Unlock()
		eng.NotifySpaceACLEpoch(ctx, "spc_1", 3_000_000)

		close(releaseProbe)
		<-writeDone

		_, err = eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Zero/Untagged audit", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("ArchiveMilestone: %v", err)
		}
		assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "BROKER_EPOCH_ZERO_POISON", "UNTAGGED_CROSS_EPOCH_POISON")
	})

	t.Run("spaces_conflict_error_mapping_and_external_version_broker_reconcile", func(t *testing.T) {
		ctx := context.Background()
		eng, _, blobs, vw, broker, handle := newTestEngine(t, "# Initial\n")

		sess, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("DIRTY_PRE_EXTERNAL")))

		// 1. Verify cross-leaf spaces.ConflictError string ("conflict: version_mismatch") maps to api.ErrVersionConflict!
		vw.mu.Lock()
		vw.commitErr = errors.New("conflict: version_mismatch")
		vw.mu.Unlock()
		if _, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Conflict test", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrVersionConflict) {
			t.Fatalf("expected api.ErrVersionConflict for spaces conflict error, got %v", err)
		}
		vw.mu.Lock()
		vw.commitErr = nil
		vw.mu.Unlock()

		// 2. Simulate real spaces.publishSpaceUpdated broker payload (NO versionNo or blobHash in JSON!).
		extBlob, _ := blobs.PutBytes(ctx, []byte("# Desktop Sync V2\n"), "text/markdown", "u_desktop", time.Now().UnixMilli())
		vw.meta.mu.Lock()
		vw.meta.node.CurrentVersionNo = 2
		vw.meta.node.BlobHash = extBlob.SHA256
		vw.meta.mu.Unlock()
		vw.mu.Lock()
		vw.ver = 2
		vw.mu.Unlock()

		extPayload, _ := json.Marshal(map[string]any{
			"spaceId":      "spc_1",
			"nodeId":       "nod_1",
			"headRevision": 20,
			"source":       "desktop_sync",
		})
		_ = broker.Publish(ctx, "collab:external-version:v1", extPayload)

		// Leave & reload room: reconciled V2 content must persist and old DIRTY_PRE_EXTERNAL WAL must NOT resurrect!
		peer.Leave()
		res, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "Post-external V3", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("ArchiveMilestone after external reconcile: %v", err)
		}
		if res.VersionNo != 3 {
			t.Fatalf("expected V3 on top of external V2, got %d", res.VersionNo)
		}
		saved := string(blobs.data[res.BlobHash])
		if !strings.Contains(saved, "Desktop Sync V2") {
			t.Fatalf("expected reconciled external V2 content, got:\n%s", saved)
		}
		if strings.Contains(saved, "DIRTY_PRE_EXTERNAL") {
			t.Fatalf("superseded pre-reconcile WAL resurrected:\n%s", saved)
		}
		st, _ := handle.Store()
		var docRec CollabDocRecord
		if found, _ := st.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("_id", docRecordID("spc_1", "nod_1")), &docRec); found && docRec.Dirty {
			t.Fatal("expected colCollabDocs.dirty=false after clean V3 archive")
		}
	})
}

// Challenge Round 10: Deterministic Regression Suite for:
// 1. Handshake-to-InitialSync revocation window leak (fenced peer / delayed pubsub / stale L1 cache),
// 2. Cross-node higher-epoch broker ("update" & "reconcile") broadcast leak,
// 3. Stale L1 hotcache on delayed-pubsub live epoch probes (handlePeerWriteUpdate & MsgSyncStep1).
func TestChallenge_Round10_WindowAndBrokerAndHotcacheHardening(t *testing.T) {
	t.Run("handshake_to_initial_sync_fenced_and_delayed_pubsub_never_leaks_doc", func(t *testing.T) {
		t.Run("writable_peer_fenced_during_phase2_eval", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# TOP_SECRET_INITIAL_SYNC_DOC\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Pause ONLY the first Phase-2 Evaluate call (from NotifySpaceACLEpoch) so peer sits in
			// peerStateFenced while InitialSyncSnapshot runs between JoinRoom and websocket sync.
			enteredPhase2 := make(chan struct{})
			releasePhase2 := make(chan struct{})
			var paused atomic.Bool
			acl.mu.Lock()
			acl.evalHook = func(accountID string, epoch int64) {
				if accountID == "u_alice" && epoch == 2 && paused.CompareAndSwap(false, true) {
					close(enteredPhase2)
					<-releasePhase2
				}
			}
			acl.mu.Unlock()

			ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", nil)
			notifyDone := make(chan struct{})
			go func() {
				defer close(notifyDone)
				eng.NotifySpaceACLEpoch(ctx, "spc_1", ep2)
			}()

			select {
			case <-enteredPhase2:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for Phase-2 ACL evaluation barrier")
			}

			// Peer is fenced in Phase 1 while Phase 2 has not evicted it yet.
			frames, canWrite, _, syncErr := peer.(*roomPeer).InitialSyncSnapshot()
			close(releasePhase2)
			<-notifyDone

			if !errors.Is(syncErr, api.ErrForbidden) {
				t.Fatalf("DATA LEAK: expected api.ErrForbidden for fenced revoked peer on InitialSyncSnapshot, got err=%v canWrite=%v frames=%d", syncErr, canWrite, len(frames))
			}
			if len(frames) != 0 {
				t.Fatalf("DATA LEAK: received %d Y.Doc frames on failed InitialSyncSnapshot", len(frames))
			}
		})

		t.Run("readonly_peer_unverified_during_phase2_eval", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# TOP_SECRET_RO_INITIAL_SYNC\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
			if err != nil {
				t.Fatalf("CreateSession Bob: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Bob: %v", err)
			}
			defer peer.Leave()

			enteredPhase2 := make(chan struct{})
			releasePhase2 := make(chan struct{})
			var paused atomic.Bool
			acl.mu.Lock()
			acl.evalHook = func(accountID string, epoch int64) {
				if accountID == "u_bob" && epoch == 2 && paused.CompareAndSwap(false, true) {
					close(enteredPhase2)
					<-releasePhase2
				}
			}
			acl.mu.Unlock()

			ep2 := acl.SetAndBumpEpoch("spc_1", "u_bob", nil)
			notifyDone := make(chan struct{})
			go func() {
				defer close(notifyDone)
				eng.NotifySpaceACLEpoch(ctx, "spc_1", ep2)
			}()

			select {
			case <-enteredPhase2:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for Phase-2 ACL evaluation barrier for read-only peer")
			}

			frames, _, _, syncErr := peer.(*roomPeer).InitialSyncSnapshot()
			close(releasePhase2)
			<-notifyDone

			if !errors.Is(syncErr, api.ErrForbidden) {
				t.Fatalf("DATA LEAK: expected api.ErrForbidden for unverified revoked read-only peer, got err=%v frames=%d", syncErr, len(frames))
			}
			if len(frames) != 0 {
				t.Fatalf("DATA LEAK: received %d Y.Doc frames for revoked read-only peer", len(frames))
			}
		})

		t.Run("delayed_pubsub_and_stale_l1_hotcache_blocks_initial_sync", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# TOP_SECRET_DELAYED_PUBSUB_SYNC\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Revoke Alice at Epoch 2 without broker pubsub while L1 hotcache still returns Epoch 1 + edit.
			acl.mu.Lock()
			acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return 1, true, nil
				}
				return 2, true, nil
			}
			acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
				}
				return ACLDecision{Capabilities: nil}, true, nil
			}
			acl.mu.Unlock()

			frames, _, _, syncErr := peer.(*roomPeer).InitialSyncSnapshot()
			if !errors.Is(syncErr, api.ErrForbidden) {
				t.Fatalf("DATA LEAK: expected api.ErrForbidden when revoked with delayed pubsub + stale L1 cache, got err=%v frames=%d", syncErr, len(frames))
			}
			if len(frames) != 0 {
				t.Fatalf("DATA LEAK: received %d Y.Doc frames despite Epoch 2 revocation", len(frames))
			}
		})

		t.Run("downgrade_before_initial_sync_reports_readonly_and_new_epoch", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# Downgraded Initial Sync\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Downgrade Alice to preview-only at Epoch 2 without broker pubsub and with stale L1 hotcache.
			acl.mu.Lock()
			acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return 1, true, nil
				}
				return 2, true, nil
			}
			acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
				}
				return ACLDecision{Capabilities: []string{"browse", "preview"}}, true, nil
			}
			acl.mu.Unlock()

			frames, canWrite, syncEpoch, syncErr := peer.(*roomPeer).InitialSyncSnapshot()
			if syncErr != nil {
				t.Fatalf("expected read-only initial sync to succeed, got %v", syncErr)
			}
			if canWrite || syncEpoch != 2 {
				t.Fatalf("expected canWrite=false syncEpoch=2, got canWrite=%v syncEpoch=%d", canWrite, syncEpoch)
			}
			if len(frames) != 1 {
				t.Fatalf("expected only 1 frame (SyncStep2 without writable SyncStep1), got %d", len(frames))
			}
		})

		t.Run("transient_acl_error_on_initial_sync_fails_closed", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# TOP_SECRET_TRANSIENT_ERR\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Bump epoch while ACL Evaluate fails transiently: peer stays fenced and MUST NOT receive Y.Doc!
			acl.mu.Lock()
			acl.epochs["spc_1"] = 2
			acl.evaluateErr = errors.New("acl backend timeout")
			acl.mu.Unlock()

			frames, _, _, syncErr := peer.(*roomPeer).InitialSyncSnapshot()
			if !errors.Is(syncErr, api.ErrForbidden) {
				t.Fatalf("expected api.ErrForbidden when peer cannot be verified during InitialSyncSnapshot, got err=%v frames=%d", syncErr, len(frames))
			}
			if len(frames) != 0 {
				t.Fatalf("DATA LEAK: received %d Y.Doc frames when peer stayed fenced on transient ACL error", len(frames))
			}
		})
	})

	t.Run("cross_node_higher_epoch_broker_frame_fences_and_never_leaks", func(t *testing.T) {
		t.Run("update_frame_higher_epoch_evicts_revoked_and_downgrades_before_broadcast", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, broker, _ := newTestEngine(t, "# MultiNode Higher Epoch\n")
			acl.Set("u_carol", []string{"browse", "preview"})

			sessA, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			sessB, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
			sessC, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})

			peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Alice: %v", err)
			}
			defer peerA.Leave()
			peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Bob: %v", err)
			}
			defer peerB.Leave()
			peerC, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessC.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Carol: %v", err)
			}
			defer peerC.Leave()

			// Authoritative ACL advances to Epoch 2 (Bob revoked, Alice downgraded to preview, Carol stays preview)
			// WITHOUT acl:space-invalidated having reached this local node yet.
			acl.mu.Lock()
			acl.caps["u_bob"] = nil
			acl.caps["u_alice"] = []string{"browse", "preview"}
			acl.epochs["spc_1"] = 2
			acl.mu.Unlock()

			// Remote node (already at Epoch 2) publishes a confidential Epoch-2 update over the room broker.
			secretUpdate := makeParagraphUpdateV1("REMOTE_NODE_SECRET_E2")
			rawEnv, _ := json.Marshal(brokerRoomFrame{
				OriginNode: "remote-node-e2",
				SenderID:   "remote-editor",
				Kind:       "update",
				DataB64:    base64.StdEncoding.EncodeToString(secretUpdate),
				ACLEpoch:   2,
			})
			_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawEnv)

			if floor := eng.spaceFloor("spc_1"); floor != 2 {
				t.Fatalf("expected spaceEpochFloor=2 after higher-epoch broker frame, got %d", floor)
			}
			if peerA.CanWrite() {
				t.Fatal("Alice remained CanWrite()=true after higher-epoch broker frame signaled Epoch 2")
			}

			// Bob (revoked at Epoch 2) MUST receive ZERO bytes of REMOTE_NODE_SECRET_E2 and MUST be closed with 4403!
			sawBobClose4403 := false
			bobDeadline := time.After(2 * time.Second)
			for {
				select {
				case wf, ok := <-peerB.Frames():
					if !ok {
						goto bobDone
					}
					if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "REMOTE_NODE_SECRET_E2") {
						t.Fatal("DATA LEAK: revoked local peer Bob received higher-epoch remote broker update!")
					}
					if wf.Close == wsCloseAccessRevoked {
						sawBobClose4403 = true
					}
				case <-bobDeadline:
					t.Fatal("timed out waiting for revoked local peer Bob to be evicted on higher-epoch broker frame")
				}
			}
		bobDone:
			if !sawBobClose4403 {
				t.Fatal("expected Close 4403 for revoked local peer Bob on higher-epoch broker frame")
			}

			// Carol (authorized at Epoch 2) MUST still receive the remote Epoch-2 update!
			carolSawSecret := false
			for len(peerC.Frames()) > 0 {
				wf := <-peerC.Frames()
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "REMOTE_NODE_SECRET_E2") {
					carolSawSecret = true
				}
			}
			if !carolSawSecret {
				t.Fatal("authorized local peer Carol did not receive higher-epoch remote broker update")
			}
		})

		t.Run("reconcile_frame_higher_epoch_evicts_revoked_before_broadcast", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, broker, _ := newTestEngine(t, "# MultiNode Reconcile\n")
			acl.Set("u_carol", []string{"browse", "preview"})

			sessB, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
			sessC, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})

			peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Bob: %v", err)
			}
			defer peerB.Leave()
			peerC, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessC.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Carol: %v", err)
			}
			defer peerC.Leave()

			// Revoke Bob at Epoch 2 without acl:space-invalidated arriving locally.
			acl.mu.Lock()
			acl.caps["u_bob"] = nil
			acl.epochs["spc_1"] = 2
			acl.mu.Unlock()

			reconcileFrame := wrapSyncUpdate(makeParagraphUpdateV1("REMOTE_RECONCILE_SECRET_E2"))
			rawEnv, _ := json.Marshal(brokerRoomFrame{
				OriginNode: "remote-node-reconcile",
				SenderID:   "",
				Kind:       "reconcile",
				DataB64:    base64.StdEncoding.EncodeToString(reconcileFrame),
				VersionNo:  2,
				ACLEpoch:   2,
			})
			_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawEnv)

			if floor := eng.spaceFloor("spc_1"); floor != 2 {
				t.Fatalf("expected spaceEpochFloor=2 after higher-epoch reconcile frame, got %d", floor)
			}

			sawBobClose4403 := false
			bobDeadline := time.After(2 * time.Second)
			for {
				select {
				case wf, ok := <-peerB.Frames():
					if !ok {
						goto bobReconcileDone
					}
					if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "REMOTE_RECONCILE_SECRET_E2") {
						t.Fatal("DATA LEAK: revoked local peer Bob received higher-epoch remote reconcile broadcast!")
					}
					if wf.Close == wsCloseAccessRevoked {
						sawBobClose4403 = true
					}
				case <-bobDeadline:
					t.Fatal("timed out waiting for revoked local peer Bob to be evicted on higher-epoch reconcile frame")
				}
			}
		bobReconcileDone:
			if !sawBobClose4403 {
				t.Fatal("expected Close 4403 for revoked local peer Bob on higher-epoch reconcile frame")
			}

			carolSawReconcile := false
			for len(peerC.Frames()) > 0 {
				wf := <-peerC.Frames()
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "REMOTE_RECONCILE_SECRET_E2") {
					carolSawReconcile = true
				}
			}
			if !carolSawReconcile {
				t.Fatal("authorized local peer Carol did not receive higher-epoch remote reconcile broadcast")
			}
		})

		t.Run("lagging_local_acl_store_on_higher_epoch_broker_frame_fails_closed_then_catches_up", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, broker, _ := newTestEngine(t, "# MultiNode Lagging Store\n")
			acl.Set("u_carol", []string{"browse", "preview"})

			sessB, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
			sessC, _ := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})

			peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Bob: %v", err)
			}
			defer peerB.Leave()
			peerC, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessC.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom Carol: %v", err)
			}
			defer peerC.Leave()

			// Local ACL store is STILL lagging at Epoch 1 when remote node broadcasts an Epoch-2 update!
			secretUpdate := makeParagraphUpdateV1("LAG_STORE_SECRET_E2")
			rawEnv, _ := json.Marshal(brokerRoomFrame{
				OriginNode: "remote-node-fast",
				SenderID:   "remote-editor",
				Kind:       "update",
				DataB64:    base64.StdEncoding.EncodeToString(secretUpdate),
				ACLEpoch:   2,
			})
			_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawEnv)

			// Neither Bob nor Carol should have received the unverified Epoch-2 broadcast while local ACL lagged.
			for len(peerB.Frames()) > 0 {
				wf := <-peerB.Frames()
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "LAG_STORE_SECRET_E2") {
					t.Fatal("DATA LEAK: Bob received Epoch-2 update while local ACL store was lagging at Epoch 1!")
				}
			}
			for len(peerC.Frames()) > 0 {
				wf := <-peerC.Frames()
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "LAG_STORE_SECRET_E2") {
					t.Fatal("Carol received Epoch-2 update before being verified at Epoch 2!")
				}
			}

			// Now local ACL store catches up to Epoch 2 (Bob revoked, Carol authorized) and notifies the engine.
			acl.mu.Lock()
			acl.caps["u_bob"] = nil
			acl.epochs["spc_1"] = 2
			acl.mu.Unlock()
			eng.NotifySpaceACLEpoch(ctx, "spc_1", 2)

			// Bob must be evicted with Close 4403 and NEVER receive LAG_STORE_SECRET_E2.
			sawBobClose4403 := false
			for wf := range peerB.Frames() {
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "LAG_STORE_SECRET_E2") {
					t.Fatal("DATA LEAK: revoked Bob received LAG_STORE_SECRET_E2 after catchup!")
				}
				if wf.Close == wsCloseAccessRevoked {
					sawBobClose4403 = true
				}
			}
			if !sawBobClose4403 {
				t.Fatal("expected Close 4403 for Bob once local ACL caught up to Epoch 2")
			}

			// Carol must receive the missed Epoch-2 state via automatic catchup SyncStep2.
			carolCaughtUp := false
			for len(peerC.Frames()) > 0 {
				wf := <-peerC.Frames()
				if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "LAG_STORE_SECRET_E2") {
					carolCaughtUp = true
				}
			}
			if !carolCaughtUp {
				t.Fatal("expected authorized Carol to receive missed Epoch-2 update via catchup after local ACL caught up")
			}
		})
	})

	t.Run("stale_l1_hotcache_on_delayed_pubsub_write_and_syncstep1_probes", func(t *testing.T) {
		t.Run("write_probe_bypasses_stale_l1_hotcache", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, blobs, vw, _, _ := newTestEngine(t, "# Stale L1 Write Probe\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Dropped broker pubsub + stale L1 hotcache: non-fresh reads keep seeing Epoch 1 + edit,
			// while fresh primary reads see Epoch 2 + full revocation!
			acl.mu.Lock()
			acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return 1, true, nil
				}
				return 2, true, nil
			}
			acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
				}
				return ACLDecision{Capabilities: nil}, true, nil
			}
			acl.mu.Unlock()

			// Alice attempts untagged and Epoch-1 writes.
			peer.HandleBinary(ctx, wrapSyncUpdate(makeParagraphUpdateV1("STALE_L1_WRITE_UNTAGGED")))
			peer.HandleBinary(ctx, WrapEpochSyncUpdate(1, makeParagraphUpdateV1("STALE_L1_WRITE_E1")))

			if peer.CanWrite() {
				t.Fatal("STALE L1 BYPASS: Alice remained CanWrite()=true when live write probe missed fresh read")
			}

			sawClose4403 := false
			deadline := time.After(2 * time.Second)
			for {
				select {
				case wf, ok := <-peer.Frames():
					if !ok {
						goto writeEvicted
					}
					if wf.Close == wsCloseAccessRevoked {
						sawClose4403 = true
					}
				case <-deadline:
					t.Fatal("timed out waiting for Close 4403 on stale L1 write probe")
				}
			}
		writeEvicted:
			if !sawClose4403 {
				t.Fatal("expected Close 4403 when write probe detected Epoch 2 revocation via fresh read")
			}
			assertNoPoisonInSnapshotsAndDoc(t, eng, blobs, vw, "spc_1", "nod_1", "STALE_L1_WRITE_")
		})

		t.Run("syncstep1_probe_bypasses_stale_l1_hotcache", func(t *testing.T) {
			ctx := context.Background()
			eng, acl, _, _, _, _ := newTestEngine(t, "# Stale L1 SyncStep1 Secret\n")

			sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
			if err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}
			defer peer.Leave()

			// Dropped broker pubsub + stale L1 hotcache.
			acl.mu.Lock()
			acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return 1, true, nil
				}
				return 2, true, nil
			}
			acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
				if !hotcache.IsFreshRead(readCtx) {
					return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
				}
				return ACLDecision{Capabilities: nil}, true, nil
			}
			acl.mu.Unlock()

			enc := encoding.NewEncoder()
			enc.WriteVarUint(yjsMsgSync)
			req := append(enc.Bytes(), ysync.EncodeSyncStep1(crdt.New())...)
			peer.HandleBinary(ctx, req)

			sawClose4403 := false
			deadline := time.After(2 * time.Second)
			for {
				select {
				case wf, ok := <-peer.Frames():
					if !ok {
						goto syncEvicted
					}
					if len(wf.Binary) > 0 {
						t.Fatalf("DATA LEAK: revoked peer received %d binary bytes on SyncStep1 under stale L1 cache!", len(wf.Binary))
					}
					if wf.Close == wsCloseAccessRevoked {
						sawClose4403 = true
					}
				case <-deadline:
					t.Fatal("timed out waiting for Close 4403 on stale L1 SyncStep1 probe")
				}
			}
		syncEvicted:
			if !sawClose4403 {
				t.Fatal("expected Close 4403 when SyncStep1 probe detected Epoch 2 revocation via fresh read")
			}
		})
	})
}

// Challenge Round 11: Adversarial Review Regressions
//  1. JoinRoom advancing room.aclEpoch on delayed pubsub must re-evaluate existing peers
//     (evicting revoked peers with Close 4403 and un-fencing authorized peers).
//  2. Monotonic acl_updated ordering & pre-InitialSync stale control frame hygiene
//     (a client must never receive an older-epoch acl_updated after synced or after a newer acl_updated).
//  3. ListRoomPresence and ArchiveMilestone must bypass stale L1 hotcache (using real hotcache.GetOrLoad).
//  4. High-concurrency remote higher-epoch broker flood ("update" + "reconcile") racing with
//     JoinRoom, HandleBinary, leaveRoom, and Close().
func TestChallenge_Round11_AdversarialReviewRegressions(t *testing.T) {
	t.Run("join_room_advancing_epoch_evicts_existing_revoked_and_unfences_authorized_peers", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# JoinRoom Reeval\n")
		acl.Set("u_carol", []string{"browse", "preview"})

		// Bob (writable) and Carol (read-only) join at Epoch 1.
		sessB, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
		if err != nil {
			t.Fatalf("CreateSession Bob: %v", err)
		}
		// Give Bob edit rights before joining so Bob is writable at Epoch 1.
		acl.Set("u_bob", []string{"browse", "preview", "edit"})
		sessB, err = eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_bob"})
		if err != nil {
			t.Fatalf("CreateSession Bob editable: %v", err)
		}
		peerB, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessB.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Bob: %v", err)
		}
		defer peerB.Leave()

		sessC, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_carol"})
		if err != nil {
			t.Fatalf("CreateSession Carol: %v", err)
		}
		peerC, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessC.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Carol: %v", err)
		}
		defer peerC.Leave()

		// Admin revokes Bob completely at Epoch 2 (Carol stays preview, Alice stays edit)
		// WITHOUT broker pubsub arriving at this node.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_bob", nil)

		// Alice creates a fresh Epoch-2 session and joins the existing Epoch-1 room.
		sessA, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession Alice: %v", err)
		}
		if sessA.ACLEpoch != ep2 {
			t.Fatalf("expected Alice session epoch=%d, got %d", ep2, sessA.ACLEpoch)
		}
		peerA, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sessA.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom Alice: %v", err)
		}
		defer peerA.Leave()

		// Bob MUST be evicted with Close 4403 promptly, not left zombie-fenced in room.peers!
		sawBobClose4403 := false
		bobDeadline := time.After(2 * time.Second)
		for {
			select {
			case wf, ok := <-peerB.Frames():
				if !ok {
					goto bobEvicted
				}
				if wf.Close == wsCloseAccessRevoked {
					sawBobClose4403 = true
				}
			case <-bobDeadline:
				t.Fatal("ZOMBIE PEER BUG: Bob was fenced by Alice's JoinRoom at Epoch 2 but never re-evaluated or evicted with Close 4403!")
			}
		}
	bobEvicted:
		if !sawBobClose4403 {
			t.Fatal("expected Close 4403 for revoked existing peer Bob")
		}

		// Alice sends an Epoch-2 edit; authorized Carol MUST receive it (must not stay silently black-holed at Epoch 1!).
		peerA.HandleBinary(ctx, WrapEpochSyncUpdate(ep2, makeParagraphUpdateV1("ALICE_E2_FOR_CAROL")))
		carolSawEdit := false
		for len(peerC.Frames()) > 0 {
			wf := <-peerC.Frames()
			if len(wf.Binary) > 0 && strings.Contains(string(wf.Binary), "ALICE_E2_FOR_CAROL") {
				carolSawEdit = true
			}
		}
		if !carolSawEdit {
			t.Fatal("BLACK-HOLED PEER BUG: authorized peer Carol never received Alice's Epoch-2 broadcast after JoinRoom bumped room.aclEpoch!")
		}
	})

	t.Run("initial_sync_prunes_stale_pre_sync_acl_updated_frames", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# PreSync Order\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Between JoinRoom and InitialSyncSnapshot: downgrade to read-only at Epoch 2,
		// then re-grant edit at Epoch 3.
		ep2 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview"})
		eng.NotifySpaceACLEpoch(ctx, "spc_1", ep2)
		ep3 := acl.SetAndBumpEpoch("spc_1", "u_alice", []string{"browse", "preview", "edit"})
		eng.NotifySpaceACLEpoch(ctx, "spc_1", ep3)

		_, canWrite, syncEpoch, err := peer.(*roomPeer).InitialSyncSnapshot()
		if err != nil {
			t.Fatalf("InitialSyncSnapshot: %v", err)
		}
		if !canWrite || syncEpoch != ep3 {
			t.Fatalf("expected canWrite=true syncEpoch=%d, got canWrite=%v syncEpoch=%d", ep3, canWrite, syncEpoch)
		}

		// After InitialSyncSnapshot reports synced(readOnly=false, aclEpoch=3),
		// peer.Frames() MUST NOT deliver stale Epoch-2 acl_updated(readOnly=true)!
		for len(peer.Frames()) > 0 {
			wf := <-peer.Frames()
			if wf.Control != nil && wf.Control.Type == "acl_updated" && wf.Control.ACLEpoch < syncEpoch {
				t.Fatalf("STALE CONTROL REGRESSION: received obsolete acl_updated(epoch=%d, readOnly=%v) after synced(epoch=%d)",
					wf.Control.ACLEpoch, wf.Control.ReadOnly != nil && *wf.Control.ReadOnly, syncEpoch)
			}
		}
	})

	t.Run("concurrent_epoch_transitions_deliver_strictly_monotonic_acl_updated_frames", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Monotonic Controls\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		_, _, _, err = peer.(*roomPeer).InitialSyncSnapshot()
		if err != nil {
			t.Fatalf("InitialSyncSnapshot: %v", err)
		}

		var lastEpoch atomic.Int64
		lastEpoch.Store(1)
		var outOfOrder atomic.Bool
		doneRead := make(chan struct{})
		stopRead := make(chan struct{})
		go func() {
			defer close(doneRead)
			for {
				select {
				case <-stopRead:
					return
				case wf, ok := <-peer.Frames():
					if !ok {
						return
					}
					if wf.Control != nil && wf.Control.Type == "acl_updated" {
						prev := lastEpoch.Load()
						if wf.Control.ACLEpoch < prev {
							outOfOrder.Store(true)
						}
						if wf.Control.ACLEpoch > prev {
							lastEpoch.Store(wf.Control.ACLEpoch)
						}
					}
				}
			}
		}()

		var wg sync.WaitGroup
		for i := 0; i < 40; i++ {
			caps := []string{"browse", "preview", "edit"}
			if i%2 == 0 {
				caps = []string{"browse", "preview"}
			}
			ep := acl.SetAndBumpEpoch("spc_1", "u_alice", caps)
			wg.Add(1)
			go func(targetEp int64) {
				defer wg.Done()
				eng.NotifySpaceACLEpoch(ctx, "spc_1", targetEp)
			}(ep)
		}
		wg.Wait()
		close(stopRead)
		<-doneRead

		if outOfOrder.Load() {
			t.Fatal("OUT-OF-ORDER CONTROL BUG: peer.Frames() observed acl_updated with decreasing ACLEpoch!")
		}
	})

	t.Run("list_presence_and_archive_bypass_stale_l1_hotcache", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, _, _ := newTestEngine(t, "# Presence Hotcache\n")

		sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: "u_alice"})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
		if err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		defer peer.Leave()

		// Simulate delayed pubsub + stale L1 hotcache using real hotcache.IsFreshRead contract.
		acl.mu.Lock()
		acl.epochHook = func(readCtx context.Context, _ string) (int64, bool, error) {
			if !hotcache.IsFreshRead(readCtx) {
				return 1, true, nil
			}
			return 2, true, nil
		}
		acl.evalOverride = func(readCtx context.Context, _ ACLEvaluateInput) (ACLDecision, bool, error) {
			if !hotcache.IsFreshRead(readCtx) {
				return ACLDecision{Capabilities: []string{"browse", "preview", "edit"}}, true, nil
			}
			return ACLDecision{Capabilities: nil}, true, nil
		}
		acl.mu.Unlock()

		if _, err := eng.ListRoomPresence(ctx, "spc_1", "nod_1", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("STALE L1 PRESENCE LEAK: expected api.ErrForbidden for revoked Alice on ListRoomPresence, got %v", err)
		}
		if _, err := eng.ArchiveMilestone(ctx, "spc_1", "nod_1", "stale archive", api.Actor{AccountID: "u_alice"}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("STALE L1 ARCHIVE LEAK: expected api.ErrForbidden for revoked Alice on ArchiveMilestone, got %v", err)
		}
	})

	t.Run("broker_higher_epoch_flood_racing_with_join_leave_and_close", func(t *testing.T) {
		ctx := context.Background()
		eng, acl, _, _, broker, _ := newTestEngine(t, "# Broker Flood\n")
		acl.Set("u_carol", []string{"browse", "preview"})

		var wg sync.WaitGroup
		stop := make(chan struct{})

		// Flood broker with higher-epoch "update" and "reconcile" frames from remote nodes.
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 1; i <= 30; i++ {
				ep := int64(i + 1)
				acl.mu.Lock()
				acl.epochs["spc_1"] = ep
				if i%3 == 0 {
					acl.caps["u_bob"] = nil
				} else {
					acl.caps["u_bob"] = []string{"browse", "preview"}
				}
				acl.mu.Unlock()

				upd := makeParagraphUpdateV1(fmt.Sprintf("REMOTE_FLOOD_%d", i))
				rawUpd, _ := json.Marshal(brokerRoomFrame{
					OriginNode: "remote-flood-node",
					SenderID:   "remote-u",
					Kind:       "update",
					DataB64:    base64.StdEncoding.EncodeToString(upd),
					ACLEpoch:   ep,
				})
				_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawUpd)

				rawRec, _ := json.Marshal(brokerRoomFrame{
					OriginNode: "remote-flood-node",
					SenderID:   "",
					Kind:       "reconcile",
					DataB64:    base64.StdEncoding.EncodeToString(wrapSyncUpdate(upd)),
					VersionNo:  int64(i),
					ACLEpoch:   ep,
				})
				_ = broker.Publish(ctx, roomBrokerPrefix+docRecordID("spc_1", "nod_1"), rawRec)
			}
			close(stop)
		}()

		// Concurrently churn peers joining, syncing, writing, and leaving.
		for _, acct := range []string{"u_alice", "u_bob", "u_carol"} {
			wg.Add(1)
			go func(accountID string) {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
					}
					sess, err := eng.CreateSession(ctx, "spc_1", "nod_1", "", api.Actor{AccountID: accountID})
					if err != nil {
						continue
					}
					peer, err := eng.JoinRoom(ctx, "spc_1", "nod_1", sess.Ticket)
					if err != nil {
						continue
					}
					_, _, _, _ = peer.(*roomPeer).InitialSyncSnapshot()
					peer.HandleBinary(ctx, WrapEpochSyncUpdate(sess.ACLEpoch, makeParagraphUpdateV1("LOCAL_"+accountID)))
					peer.Leave()
				}
			}(acct)
		}

		wg.Wait()
		if err := eng.Close(); err != nil {
			t.Fatalf("Engine.Close: %v", err)
		}
	})
}
