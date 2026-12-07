package primitivewire_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSelectedPrimitivesAcrossInstances(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, time.Minute)
	const actor, token = "time-fixture", "synthetic-session"
	if _, err := db.Collection("user-auths").InsertOne(ctx, bson.M{"UUID": actor, "uid": int64(37), "token": token, "userDataBootstrapHint": "synthetic-hint"}); err != nil {
		t.Fatal("seed failed")
	}
	if _, err := db.Collection("user-infos").InsertOne(ctx, bson.M{"UUID": actor, "uid": int64(37), "username": actor}); err != nil {
		t.Fatal("seed failed")
	}
	call := func(s *fixtures.Server, method, path, body string, want bool) []*http.Cookie {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, method, s.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		fixtures.SetSession(r, actor, token)
		r.AddCookie(&http.Cookie{Name: "uid", Value: "37"})
		r.Header.Set("Content-Type", "application/json")
		resp, err := s.Client().Do(r)
		if err != nil {
			t.Fatal("fixture request failed")
		}
		defer resp.Body.Close()
		var wire struct{ Success *bool }
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&wire) != nil || wire.Success == nil || *wire.Success != want {
			t.Fatalf("%s returned unexpected status or body", path)
		}
		return resp.Cookies()
	}
	a := time.Date(2032, 11, 7, 5, 30, 0, 0, time.UTC)
	b := a.Add(-time.Hour)
	start := func(at time.Time) *fixtures.Server {
		return fixtures.StartWithConfig(t, "dev", db, map[string]string{"FIXTURE_WALL_TIME": at.Format(time.RFC3339)})
	}
	left, right := start(a), start(b)
	var id bson.ObjectID
	for i, step := range []struct {
		server *fixtures.Server
		at     time.Time
	}{{left, a}, {right, b}, {left, a}} {
		call(step.server, http.MethodPost, "/history/merge", `{"uuid":"time-fixture","category":"video","id":"17"}`, true)
		var row struct {
			ID      bson.ObjectID `bson:"_id"`
			Updated int64         `bson:"lastUpdateDateTime"`
			Edited  int64         `bson:"editDateTime"`
		}
		if err := db.Collection("browsing-histories").FindOne(ctx, bson.M{"UUID": actor}).Decode(&row); err != nil || row.Updated != step.at.UnixMilli() || row.Edited != step.at.UnixMilli() {
			t.Fatal("history did not use its release's wall clock")
		}
		if i == 0 {
			id = row.ID
		} else if row.ID != id {
			t.Fatal("clock rollback replaced the durable key")
		}
		cookies := call(step.server, http.MethodPost, "/user/self", "{}", true)
		if len(cookies) != 2 {
			t.Fatal("self failed to refresh its two cookies")
		}
		for _, c := range cookies {
			if !c.Expires.Equal(step.at.Add(365 * 24 * time.Hour)) {
				t.Fatal("cookie expiry came from a different clock")
			}
		}
	}
	var before, after bson.Raw
	auth := db.Collection("user-auths")
	if err := auth.FindOne(ctx, bson.M{"UUID": actor}).Decode(&before); err != nil {
		t.Fatal("could not read account")
	}
	if cookies := call(left, http.MethodGet, "/user/logout", "", false); len(cookies) != 0 {
		t.Fatal("entropy failure invalidated browser session")
	}
	if err := auth.FindOne(ctx, bson.M{"UUID": actor}).Decode(&after); err != nil || string(before) != string(after) {
		t.Fatal("entropy failure changed stored session")
	}
	n, err := db.Collection("browsing-histories").CountDocuments(ctx, bson.M{"UUID": actor})
	if err != nil || n != 1 {
		t.Fatalf("history rows=%d", n)
	}
}
