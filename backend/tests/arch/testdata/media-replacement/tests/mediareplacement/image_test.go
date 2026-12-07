package mediareplacement_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// This peer accepts a JSON grant request. Its wire format and filenames differ from Cloudflare's multipart interface.
func TestSiteReplacesImageGrantProviderAndCancels(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	type request struct{ Kind, Planned string }
	var mu sync.Mutex
	var attempts []request
	var mode string
	entered, cancelled := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message struct{ Name string }
		if r.Method != "POST" || r.URL.Path != "/grant-image" {
			t.Errorf("unexpected image protocol %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
			t.Error(err)
			return
		}
		kind := "avatar"
		if strings.HasPrefix(message.Name, "video-cover-") {
			kind = "video"
		} else if strings.HasPrefix(message.Name, "feed-group-cover-") {
			kind = "group"
		}
		q := request{kind, message.Name}
		mu.Lock()
		attempts = append(attempts, q)
		current := mode
		mu.Unlock()
		switch current {
		case "cancel":
			close(entered)
			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-time.After(5 * time.Second):
				t.Error("client cancellation did not reach image service")
			}
		case "reject":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			if current == "mismatch" {
				message.Name = "unrelated-name"
			}
			if err := json.NewEncoder(w).Encode(struct{ URL, Filename string }{"https://images.invalid/" + q.Kind, message.Name}); err != nil {
				t.Error(err)
			}
		}
	}))
	defer upstream.Close()
	if _, err := db.Collection("user-auths").InsertOne(ctx, bson.M{"uid": int64(17), "UUID": "actor", "token": "local"}); err != nil {
		t.Fatal(err)
	}
	site := fixtures.StartWithConfig(t, "dev", db, map[string]string{"IMAGE_FIXTURE_ENDPOINT": upstream.URL})
	call := func(ctx context.Context, route, token string) (*http.Response, error) {
		rq, err := http.NewRequestWithContext(ctx, "GET", site.URL+route, nil)
		if err != nil {
			return nil, err
		}
		rq.Header.Set("Cookie", "uuid=actor; uid=17; token="+token)
		return site.Client().Do(rq)
	}
	avatar := "/user/avatar/preUpload"
	assertBytes := func(route, token, want string) {
		t.Helper()
		rs, err := call(ctx, route, token)
		if err != nil {
			t.Fatal(err)
		}
		defer rs.Body.Close()
		b, err := io.ReadAll(rs.Body)
		if strings.Contains(want, "@object@") {
			mu.Lock()
			want = strings.Replace(want, "@object@", attempts[len(attempts)-1].Planned, 1)
			mu.Unlock()
		}
		if err != nil || rs.StatusCode != 200 || rs.Header.Get("Content-Type") != "application/json; charset=utf-8" || string(b) != want+"\n" {
			t.Fatalf("%s: status=%d type=%q bytes=%q, want %q: %v", route, rs.StatusCode, rs.Header.Get("Content-Type"), b, want, err)
		}
	}
	assertBytes(avatar, "expired", `{"success":false,"message":"上传失败，无法获取上传权限"}`)
	assertBytes(avatar, "local", `{"success":true,"message":"准备开始上传头像","userAvatarUploadSignedUrl":"https://images.invalid/avatar","userAvatarFilename":"@object@"}`)
	assertBytes("/video/cover/preUpload", "local", `{"message":"获取视频封面图上传预签名 URL 成功","result":{"fileName":"@object@","signedUrl":"https://images.invalid/video"},"success":true}`)
	assertBytes("/feed/getFeedGroupCoverUploadSignedUrl", "local", `{"success":true,"message":"获取用于上传动态分组封面图的预签名 URL 成功","result":{"fileName":"@object@","signedUrl":"https://images.invalid/group"}}`)
	mu.Lock()
	mode = "reject"
	mu.Unlock()
	assertBytes(avatar, "local", `{"success":false,"message":"上传失败，无法生成图片上传 URL，请重新上传头像"}`)
	mu.Lock()
	mode = "mismatch"
	mu.Unlock()
	assertBytes(avatar, "local", `{"success":false,"message":"上传失败，无法生成图片上传 URL，请重新上传头像"}`)
	mu.Lock()
	mode = "cancel"
	mu.Unlock()
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	returned := make(chan error, 1)
	go func() {
		rs, err := call(reqCtx, avatar, "local")
		if rs != nil {
			rs.Body.Close()
		}
		returned <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("image grant never reached the peer")
	}
	cancel()
	select {
	case err := <-returned:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("caller cancellation", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("caller remained blocked")
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("image peer remained blocked")
	}
	mu.Lock()
	defer mu.Unlock()
	prefixes := []string{"avatar-17", "video-cover-17", "feed-group-cover-actor", "avatar-17", "avatar-17", "avatar-17"}
	if len(attempts) != len(prefixes) {
		t.Fatal("attempts", attempts)
	}
	seen := map[string]bool{}
	for n, req := range attempts {
		if seen[req.Planned] || !regexp.MustCompile("^"+prefixes[n]+"-[0-9a-f]{32}-[0-9]{13}$").MatchString(req.Planned) {
			t.Fatalf("unexpected or reused object %q", req.Planned)
		}
		seen[req.Planned] = true
	}
}
