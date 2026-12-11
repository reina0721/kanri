package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/reearth/ygo/crdt"
	yenc "github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/store"
)

type collabSettings string

func (c collabSettings) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return []byte(c), 1, true, nil
}

func TestCollabSessionTicketAndWSBroadcast(t *testing.T) {
	router := memstore.NewRouter(memstore.New("collab"), nil)
	st := store.New(store.Deps{Handle: router.For(store.OwnerID), RuntimeCfg: collabSettings(`{"maxRoomParticipants":2}`)})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{spaceId}/{nodeId}", Handlers{Store: st}.serveCollabWS)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/space/node?ticket="
	ticket := func() string {
		t.Helper()
		session, err := st.CreateCollabSession(ctx, "space", "node", api.Actor{AccountID: "editor", SuperAdmin: true})
		if err != nil {
			t.Fatal(err)
		}
		return session.Ticket
	}
	dial := func(ticket string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, url+ticket, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		return c
	}

	seed, err := st.JoinCollabRoom(ctx, "space", "node", ticket())
	if err != nil {
		t.Fatal(err)
	}
	initial := []byte{0, 1, 9}
	seed.ApplyFrame(ctx, initial)
	seed.Leave()

	resp, err := server.Client().Get(server.URL + "/space/node?ticket=" + ticket())
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("request without an upgrade = %d", resp.StatusCode)
	}

	first, second, third := ticket(), ticket(), ticket()
	writer, reader := dial(first), dial(second)
	if _, resp, err := websocket.Dial(ctx, url+first, nil); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket handshake = %v, %v", resp, err)
	}
	full := dial(third)
	if _, _, err := full.Read(ctx); websocket.CloseStatus(err) != websocket.StatusTryAgainLater {
		t.Fatalf("full room close = %v", err)
	}
	frame := []byte{0, 2, 1, 2, 3, 4}
	if err := writer.Write(ctx, websocket.MessageBinary, frame); err != nil {
		t.Fatal(err)
	}
	kind, got, err := reader.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || !bytes.Equal(got, initial) {
		t.Fatalf("history frame = %v, %v, %v; want binary %v", kind, got, err, initial)
	}
	kind, got, err = reader.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(got) != `{"type":"synced"}` {
		t.Fatalf("synced frame = %v, %q, %v; want text {\"type\":\"synced\"}", kind, string(got), err)
	}
	kind, got, err = reader.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || !bytes.Equal(got, frame) {
		t.Fatalf("broadcast = %v, %v, %v; want binary %v", kind, got, err, frame)
	}
	if err := st.Drain(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("idle connection after drain = %v (deadline %v)", err, ctx.Err())
	}
}

func TestCollabWSOriginValidation(t *testing.T) {
	router := memstore.NewRouter(memstore.New("collab-origin"), nil)
	st := store.New(store.Deps{
		Handle:     router.For(store.OwnerID),
		RuntimeCfg: collabSettings(`{"allowedOrigins":["https://trusted.kanri.test"]}`),
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{spaceId}/{nodeId}", Handlers{Store: st}.serveCollabWS)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	sess, err := st.CreateCollabSession(ctx, "sp", "nd", api.Actor{AccountID: "editor", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/sp/nd?ticket=" + sess.Ticket
	if _, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
	}); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("untrusted origin = %v, %v; want 403", resp, err)
	}
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://trusted.kanri.test"}},
	})
	if err != nil {
		t.Fatalf("trusted origin rejected: %v", err)
	}
	_ = conn.CloseNow()
}

type wsSeedMeta struct {
	node store.NodeDetail
}

func (m wsSeedMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (store.NodeDetail, error) {
	if m.node.SpaceID == spaceID && m.node.NodeID == nodeID {
		return m.node, nil
	}
	return store.NodeDetail{}, nil
}

func (m wsSeedMeta) GetSpaceBrief(_ context.Context, spaceID string) (store.SpaceBrief, error) {
	return store.SpaceBrief{Exists: true, SpaceID: spaceID, Name: "Docs"}, nil
}

type wsSeedBlobs struct {
	data map[string][]byte
}

func (wsSeedBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, now int64) (store.BlobInfo, error) {
	return store.BlobInfo{SHA256: "put", SizeBytes: int64(len(data)), MIMEType: mimeType, CreatedAt: now}, nil
}

func (b wsSeedBlobs) ReadBounded(_ context.Context, sha256 string, _ int64) ([]byte, store.BlobInfo, error) {
	raw, ok := b.data[sha256]
	if !ok {
		return nil, store.BlobInfo{}, api.ErrNotFound
	}
	return bytes.Clone(raw), store.BlobInfo{SHA256: sha256, SizeBytes: int64(len(raw))}, nil
}

func decodeWSYjsUpdateFrame(t *testing.T, frame []byte) []byte {
	t.Helper()
	dec := yenc.NewDecoder(frame)
	msgType, err := dec.ReadVarUint()
	if err != nil || msgType != 0 {
		t.Fatalf("expected outer sync msgType=0, got %d (err=%v)", msgType, err)
	}
	syncType, payload, err := ysync.ReadSyncMessage(dec.RemainingBytes())
	if err != nil || syncType != ysync.MsgUpdate {
		t.Fatalf("expected sync update frame, got type=%d err=%v", syncType, err)
	}
	return payload
}

func TestCollabWSSimultaneousFirstJoinSeedAndSyncedFrame(t *testing.T) {
	db := memstore.New("collab-ws-seed")
	for _, spec := range store.Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	const wantText = "# Collaborative Spec\nSingle canonical copy."
	st := store.New(store.Deps{
		Handle: memstore.NewRouter(db, nil).For(store.OwnerID),
		Metadata: wsSeedMeta{
			node: store.NodeDetail{
				Exists:   true,
				SpaceID:  "sp1",
				NodeID:   "doc1",
				Name:     "spec.md",
				Kind:     "file",
				BlobHash: "hash-spec",
				MIMEType: "text/markdown",
			},
		},
		Blobs: wsSeedBlobs{
			data: map[string][]byte{"hash-spec": []byte(wantText)},
		},
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{spaceId}/{nodeId}", Handlers{Store: st}.serveCollabWS)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	wsBase := "ws" + strings.TrimPrefix(server.URL, "http") + "/sp1/doc1?ticket="

	s1, err := st.CreateCollabSession(ctx, "sp1", "doc1", api.Actor{AccountID: "u1", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := st.CreateCollabSession(ctx, "sp1", "doc1", api.Actor{AccountID: "u2", SuperAdmin: true})
	if err != nil {
		t.Fatal(err)
	}

	tickets := []string{s1.Ticket, s2.Ticket}
	received := make([][]byte, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, tk := range tickets {
		wg.Add(1)
		go func(idx int, ticket string) {
			defer wg.Done()
			<-start
			conn, _, err := websocket.Dial(ctx, wsBase+ticket, nil)
			if err != nil {
				t.Errorf("dial %d: %v", idx, err)
				return
			}
			defer func() { _ = conn.CloseNow() }()
			kind, binFrame, err := conn.Read(ctx)
			if err != nil || kind != websocket.MessageBinary {
				t.Errorf("peer %d first frame = (%v, %v), want binary seed", idx, kind, err)
				return
			}
			received[idx] = binFrame
			kind, txtFrame, err := conn.Read(ctx)
			if err != nil || kind != websocket.MessageText || string(txtFrame) != `{"type":"synced"}` {
				t.Errorf("peer %d second frame = (%v, %q, %v), want text synced", idx, kind, string(txtFrame), err)
				return
			}
		}(i, tk)
	}
	close(start)
	wg.Wait()

	if t.Failed() {
		return
	}
	if !bytes.Equal(received[0], received[1]) {
		t.Fatalf("concurrent WS first joiners received different initial Yjs frames")
	}
	doc := crdt.New()
	for i := 0; i < 2; i++ {
		if err := crdt.ApplyUpdateV1(doc, decodeWSYjsUpdateFrame(t, received[i]), nil); err != nil {
			t.Fatalf("ApplyUpdateV1(%d): %v", i, err)
		}
	}
	if got := doc.GetText("codemirror").ToString(); got != wantText {
		t.Fatalf("Y.Text(codemirror) = %q, want %q", got, wantText)
	}
}
