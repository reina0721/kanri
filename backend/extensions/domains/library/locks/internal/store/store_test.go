package store

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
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

func TestCollabSessionTicketAndWSBroadcast(t *testing.T) {
	st := New(Deps{
		ACL:      &stubACL{caps: map[string][]string{"u1": {"edit", "preview"}, "u2": {"edit", "preview"}}},
		Metadata: stubMeta{},
	})

	sess1, err := st.CreateCollabSession(context.Background(), "sp1", "n1", api.Actor{AccountID: "u1"})
	if err != nil || sess1.Ticket == "" {
		t.Fatalf("CreateCollabSession u1 failed: %v", err)
	}
	sess2, err := st.CreateCollabSession(context.Background(), "sp1", "n1", api.Actor{AccountID: "u2"})
	if err != nil || sess2.Ticket == "" {
		t.Fatalf("CreateCollabSession u2 failed: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.ServeCollabWS(w, r, "sp1", "n1", r.URL.Query().Get("ticket"))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c1, _, err := websocket.Dial(ctx, wsURL+"?ticket="+sess1.Ticket, nil)
	if err != nil {
		t.Fatalf("dial c1 failed: %v", err)
	}
	defer func() {
		// Close client 1 websocket at test end.
		_ = c1.Close(websocket.StatusNormalClosure, "done")
	}()

	c2, _, err := websocket.Dial(ctx, wsURL+"?ticket="+sess2.Ticket, nil)
	if err != nil {
		t.Fatalf("dial c2 failed: %v", err)
	}
	defer func() {
		// Close client 2 websocket at test end.
		_ = c2.Close(websocket.StatusNormalClosure, "done")
	}()

	// Send a Yjs SyncUpdate frame [0, 2, ...] from c1 and verify c2 receives it!
	frame := []byte{yjsMsgSync, yjsSyncUpdate, 1, 2, 3, 4}
	if err := c1.Write(ctx, websocket.MessageBinary, frame); err != nil {
		t.Fatalf("c1 write failed: %v", err)
	}
	msgType, got, err := c2.Read(ctx)
	if err != nil {
		t.Fatalf("c2 read failed: %v", err)
	}
	if msgType != websocket.MessageBinary || len(got) != len(frame) || got[2] != 1 {
		t.Fatalf("unexpected broadcast frame: type=%v data=%v", msgType, got)
	}
}
