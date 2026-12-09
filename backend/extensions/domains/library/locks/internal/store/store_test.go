package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
)

type stubACL struct {
	caps map[string][]string
}

func (a *stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	return ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
}

type stubMeta struct{}

func (stubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Kind: "file", Name: "doc.md"}, nil
}

func TestReadOnlyCollabPeer(t *testing.T) {
	db := memstore.New("collab")
	st := New(Deps{
		Handle:   memstore.NewRouter(db, nil).For(OwnerID),
		ACL:      &stubACL{caps: map[string][]string{"editor": {"edit"}, "reader": {"preview"}}},
		Metadata: stubMeta{},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	join := func(accountID string) api.CollabPeer {
		t.Helper()
		session, err := st.CreateCollabSession(ctx, "space", "node", api.Actor{AccountID: accountID})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := st.JoinCollabRoom(ctx, "space", "node", session.Ticket)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(peer.Leave)
		if _, err := st.JoinCollabRoom(ctx, "space", "node", session.Ticket); !errors.Is(err, api.ErrInvalidTicket) {
			t.Fatalf("reused ticket = %v", err)
		}
		return peer
	}
	editor, reader := join("editor"), join("reader")
	update := []byte{yjsMsgSync, yjsSyncUpdate, 42}
	awareness := []byte{yjsMsgAwareness, 7}
	reader.ApplyFrame(ctx, []byte{yjsMsgSync, yjsSyncStep2, 1})
	reader.ApplyFrame(ctx, update)
	reader.ApplyFrame(ctx, awareness)
	editor.ApplyFrame(ctx, update)
	editor.SaveSnapshot(ctx, "editor text")
	reader.SaveSnapshot(ctx, "read-only text")
	var snapshot collabDocRecord
	found, err := db.Collection(colCollabDocs).FindOne(ctx, datastore.Eq("nodeId", "node"), &snapshot)
	if err != nil || !found || snapshot.SnapshotText != "editor text" {
		t.Fatalf("snapshot = %+v, found %v, err %v", snapshot, found, err)
	}
	history, err := reader.History(ctx)
	if err != nil || len(history) != 1 || !bytes.Equal(history[0], update) {
		t.Fatalf("history = %v, %v", history, err)
	}
	for _, tc := range []struct {
		peer api.CollabPeer
		want []byte
	}{{editor, awareness}, {reader, update}} {
		select {
		case got := <-tc.peer.Updates():
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("received %v, want %v", got, tc.want)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := st.Drain(ctx, 0); err != nil {
		t.Fatal(err)
	}
	for _, peer := range []api.CollabPeer{reader, editor} {
		if _, open := <-peer.Updates(); open {
			t.Fatal("drain left a peer subscribed")
		}
		peer.Leave()
	}
	if n := st.roomParticipantCount(roomKey("space", "node")); n != 0 {
		t.Fatalf("participants after drain = %d", n)
	}
}
