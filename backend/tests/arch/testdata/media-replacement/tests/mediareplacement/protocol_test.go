package mediareplacement_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/videoindexworker"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type reservation struct{ Length, Metadata string }
type projected struct {
	ID                                 int64
	Title, Description, Category, Tags string
}
type peer struct {
	mu            sync.Mutex
	reserves      []reservation
	searches      []string
	updates       map[int64]projected
	removed       map[int64]bool
	writeAttempts []int64
	withdrawals   []int64
}

// Disconnect after observing the remote side effect, before sending any acknowledgement.
func dropAck(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	_ = conn.Close()
}

func newPeer(t *testing.T) (*peer, string) {
	t.Helper()
	p := &peer{updates: make(map[int64]projected), removed: make(map[int64]bool)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		switch r.URL.Path {
		case "/reserve":
			var v reservation
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
				return
			}
			p.reserves = append(p.reserves, v)
			if v.Length == "91" {
				dropAck(t, w)
				return
			}
			io.WriteString(w, `{"Location":"https://media.invalid/session/7"}`)
		case "/find":
			var v struct{ Keyword string }
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
				return
			}
			p.searches = append(p.searches, v.Keyword)
			if v.Keyword == "unavailable" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			io.WriteString(w, `{"IDs":[999,8,7,7]}`)
		case "/publish":
			var v projected
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
				return
			}
			p.updates[v.ID] = v
			p.writeAttempts = append(p.writeAttempts, v.ID)
			if v.ID == 9 {
				dropAck(t, w)
				return
			}
		case "/withdraw":
			var id int64
			if err := json.NewDecoder(r.Body).Decode(&id); err != nil {
				t.Error(err)
				return
			}
			p.removed[id] = true
			p.withdrawals = append(p.withdrawals, id)
			delete(p.updates, id)
		default:
			t.Errorf("unexpected vendor protocol %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return p, srv.URL
}

func TestSiteConsumesNeutralMediaProtocols(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	p, url := newPeer(t)
	add := func(name string, doc bson.M) {
		t.Helper()
		if _, err := db.Collection(name).InsertOne(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	add("rbac-roles", bson.M{"roleName": "media", "apiPathPermissions": bson.A{"/video/tus", "/video/pending/approved"}})
	add("user-auths", bson.M{"uid": int64(17), "UUID": "actor", "token": "local", "email": "actor@invalid.test", "roles": bson.A{"media"}})
	add("user-infos", bson.M{"uid": int64(17), "UUID": "actor", "username": "actor"})
	add("videos", bson.M{"videoId": int64(7), "title": "visible", "uploaderUUID": "actor", "pendingReview": false})
	add("videos", bson.M{"videoId": int64(8), "title": "pending", "uploaderUUID": "actor", "pendingReview": true, "description": nil, "videoTagList": bson.A{}})
	add("videos", bson.M{"videoId": int64(9), "pendingReview": true, "uploaderUUID": "actor", "title": "ack lost"})
	site := fixtures.StartWithConfig(t, "dev", db, map[string]string{"MEDIA_FIXTURE_ENDPOINT": url})
	call := func(method, path, body, length string, wantStatus int) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, site.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "uid=17; uuid=actor; token=local")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if method == "POST" && path == "/video/tus" {
			req.Header.Set("Upload-Length", length)
			req.Header.Set("Upload-Metadata", "name c29uZw==")
		}
		resp, err := site.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != wantStatus {
			t.Fatalf("response %d %q %v", resp.StatusCode, data, err)
		}
		return resp, string(data)
	}
	for _, raw := range []string{"17bytes", "bad"} {
		resp, body := call("POST", "/video/tus", "", raw, 200)
		if body != "true" || resp.Header.Get("Location") != "https://media.invalid/session/7" {
			t.Fatal(body, resp.Header)
		}
	}
	_, result := call("GET", "/video/search?keyword=matrix", "", "", 200)
	var view struct {
		Success     bool
		VideosCount int
		Videos      []struct{ VideoID int64 }
	}
	if err := json.Unmarshal([]byte(result), &view); err != nil || !view.Success || view.VideosCount != 1 || len(view.Videos) != 1 || view.Videos[0].VideoID != 7 {
		t.Fatal(result, err)
	}
	_, body := call("POST", "/video/pending/approved", `{"videoId":8}`, "", 200)
	if body != "{\"success\":true,\"message\":\"通过待审核视频成功\"}\n" {
		t.Fatal(body)
	}
	failedTUS, body := call("POST", "/video/tus", "", "91", 500)
	if body != "Internal Server Error" || failedTUS.Header.Get("Location") != "" {
		t.Fatal(body, failedTUS.Header)
	}
	_, body = call("GET", "/video/search?keyword=unavailable", "", "", 200)
	if body != `{"success":false,"message":"使用关键字搜索视频失败，搜索失败","videosCount":0,"videos":[]}`+"\n" {
		t.Fatal(body)
	}
	_, body = call("POST", "/video/pending/approved", `{"videoId":9}`, "", 200)
	if body != `{"success":false,"message":"通过一个待审核视频时出错，请求更新时出错"}`+"\n" {
		t.Fatal(body)
	}
	if n, err := db.Collection("videos").CountDocuments(ctx, bson.M{"videoId": 9, "pendingReview": true}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := db.Collection("video-index-repairs").CountDocuments(ctx, bson.M{"_id": int64(9), "state": "waiting"}); err != nil || n != 1 {
		t.Fatal("missing durable repair after unconfirmed remote write", n, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !slices.Equal(p.writeAttempts, []int64{8, 9}) || !slices.Equal(p.withdrawals, []int64{9}) || !p.removed[9] {
		t.Fatal("unconfirmed upstream write was repeated or not reconciled", p.writeAttempts, p.withdrawals)
	}
	if !slices.Equal(p.reserves, []reservation{{"17", "name c29uZw=="}, {"NaN", "name c29uZw=="}, {"91", "name c29uZw=="}}) || !slices.Equal(p.searches, []string{"matrix", "unavailable"}) {
		t.Fatal(p.reserves, p.searches)
	}
	if got := p.updates[8]; got != (projected{8, `"pending"`, "null", "", "[]"}) {
		t.Fatalf("missing, null or empty array changed: %#v", got)
	}
	if n, err := db.Collection("videos").CountDocuments(ctx, bson.M{"videoId": 8, "pendingReview": false}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestWorkerRepairsThroughNeutralProjection(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, time.Minute)
	p, url := newPeer(t)
	for collection, row := range map[string]bson.M{"videos": {"videoId": int64(41), "pendingReview": false, "title": "recovered"}, "removed-videos": {"videoId": int64(42)}} {
		if _, err := db.Collection(collection).InsertOne(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	cfg := map[string]string{"DATABASE_NAME": db.Name(), "DATABASE_URI": os.Getenv("KANRI_TEST_MONGODB_URI"), "MEDIA_FIXTURE_ENDPOINT": url,
		"VIDEO_INDEX_REPAIR_POLL": "40ms", "VIDEO_INDEX_REPAIR_HOLD": "100ms", "VIDEO_INDEX_REPAIR_LEASE": "4s", "VIDEO_INDEX_REPAIR_ATTEMPT_TIMEOUT": "2s", "VIDEO_INDEX_REPAIR_INVENTORY_INTERVAL": "80ms"}
	plan, err := assemble.Build(ctx, videoindexworker.Catalog(), func(_ context.Context, keys []string) (map[string]string, error) {
		v := map[string]string{}
		for _, k := range keys {
			if s, ok := cfg[k]; ok {
				v[k] = s
			}
		}
		return v, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app, err := host.New(plan, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		drain, done := context.WithTimeout(context.Background(), 8*time.Second)
		defer done()
		if err := app.Stop(drain); err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(22 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		ok := p.updates[41].Title == `"recovered"` && p.removed[42]
		p.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("worker did not restore live and removed projections")
}
