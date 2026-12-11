package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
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
	for _, want := range [][]byte{initial, frame} {
		kind, got, err := reader.Read(ctx)
		if err != nil || kind != websocket.MessageBinary || !bytes.Equal(got, want) {
			t.Fatalf("broadcast = %v, %v, %v; want %v", kind, got, err, want)
		}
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
