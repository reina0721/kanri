package realtimehub_test

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type drainSink struct {
	hooks []realtime.DrainHook
}

func (d *drainSink) AddDrainHook(h realtime.DrainHook) error {
	d.hooks = append(d.hooks, h)
	return nil
}

type unitSink struct {
	units []host.Unit
}

func (u *unitSink) Add(unit host.Unit) error {
	u.units = append(u.units, unit)
	return nil
}

// consumerHub mirrors the narrow local interface a domain leaf declares without
// importing platform/realtimehub/api.
type consumerHub interface {
	Register(accountID string) (struct {
		ID          string
		AccountID   string
		Send        <-chan realtime.Envelope
		Done        <-chan struct{}
		CloseReason func() string
		Close       func()
	}, error)
	Unregister(connID string)
	JoinRoom(ctx context.Context, connID, roomKey string) error
	LeaveRoom(ctx context.Context, connID, roomKey string)
	SendToConn(connID, event string, payload []byte) bool
	PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error
	PublishUser(ctx context.Context, accountID, event string, payload []byte) error
	RoomOnlineCount(roomKey string) int
	ActiveConnections() int
}

func TestBindHubProvidesNeutralInterfacesAndDrainHook(t *testing.T) {
	ds := &drainSink{}
	us := &unitSink{}
	out, err := realtimehub.BindHub(realtimehub.HubInputs{
		Units:    us,
		Settings: realtimehub.Settings{MaxConnsPerAccount: 5},
		Drain:    ds,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.hooks) != 1 || ds.hooks[0].ID != "realtimehub" || ds.hooks[0].Drain == nil {
		t.Fatalf("unexpected drain hooks: %+v", ds.hooks)
	}
	if len(us.units) != 1 || us.units[0].ID != "platform.realtimehub.hub" {
		t.Fatalf("unexpected units: %+v", us.units)
	}

	// Verify zero-import assignability to a consumer-owned narrow interface.
	var localHub consumerHub = out.Hub
	var pub realtime.Publisher = out.Publisher
	sess, err := localHub.Register("acct-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := localHub.JoinRoom(t.Context(), sess.ID, "video:abc"); err != nil {
		t.Fatal(err)
	}
	if err := pub.PublishRoom(t.Context(), "video:abc", "danmaku.new", []byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case env := <-sess.Send:
		if env.Event != "danmaku.new" || string(env.Payload) != `{"ok":true}` {
			t.Fatalf("unexpected frame: %+v", env)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame")
	}

	go func() {
		<-sess.Done
		sess.Close()
	}()
	if err := ds.hooks[0].Drain(t.Context(), time.Second); err != nil {
		t.Fatalf("drain hook failed: %v", err)
	}
	if localHub.ActiveConnections() != 0 {
		t.Fatalf("expected 0 active connections after drain")
	}
}
