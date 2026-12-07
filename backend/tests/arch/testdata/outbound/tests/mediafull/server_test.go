package mediafull_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestServerfullMediaRoutes(t *testing.T) {
	if os.Getenv("KANRI_TEST_MONGODB_URI") == "" {
		t.Fatal("missing test replica set")
	}
	c := serverfull.Catalog()
	selected, err := assemble.Resolve(c.Profile, c.Manifests)
	if err != nil {
		t.Fatal(err)
	}
	required := []struct{ consumer, capability, provider string }{
		{"domains.assets.avatars", "media.image-upload@1", "integrations.imageupload.sign"},
		{"domains.assets.covers", "media.image-upload@1", "integrations.imageupload.sign"},
		{"domains.assets.streams", "media.resumable-upload@2", "integrations.videoupload.create"},
		{"domains.avatars.http", "assets.avatar@1", "domains.assets.avatars"},
		{"domains.feedgroups.http", "assets.group-cover@1", "domains.assets.covers"},
		{"domains.videos.transfers", "assets.video-cover@1", "domains.assets.covers"},
		{"domains.videos.transfers", "assets.video-stream@2", "domains.assets.streams"},
		{"domains.videos.read-http", "video-search.candidates@1", "integrations.videosearch.index"},
		{"domains.videos.management-http", "video-search.projection@1", "integrations.videosearch.index"},
	}
	observed := map[string]map[string]string{}
	for _, edge := range required {
		provider := selected.Providers[edge.consumer][edge.capability]
		if provider != edge.provider {
			t.Fatalf("%s requires %s from %s, resolved %q", edge.consumer, edge.capability, edge.provider, provider)
		}
		if observed[edge.consumer] == nil {
			observed[edge.consumer] = map[string]string{}
		}
		observed[edge.consumer][edge.capability] = provider
		if observed[provider] == nil {
			observed[provider] = map[string]string{"outboundhttp.client@1": selected.Providers[provider]["outboundhttp.client@1"]}
		}
	}
	b, err := json.Marshal(observed)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("media-bindings", string(b))
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	if _, err = db.Collection("rbac-roles").InsertOne(ctx, bson.M{"roleUuid": "media-role", "roleName": "media", "apiPathPermissions": bson.A{"/video/tus"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Collection("user-auths").InsertOne(ctx, bson.M{"uid": int64(17), "UUID": "actor", "token": "synthetic", "email": "actor@invalid.test", "emailLowerCase": "actor@invalid.test", "roles": bson.A{"media"}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var received []string
	var redirect atomic.Bool
	var redirected, rejectedRequests atomic.Int32
	otherOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		rejectedRequests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer otherOrigin.Close()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if redirect.Load() && (r.URL.Path == "/images" || r.URL.Path == "/stream") {
			redirected.Add(1)
			http.Redirect(w, r, otherOrigin.URL, http.StatusTemporaryRedirect)
			return
		}
		switch r.URL.Path {
		case "/images":
			if err := r.ParseMultipartForm(4096); err != nil {
				t.Error(err)
				return
			}
			defer r.MultipartForm.RemoveAll()
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer synthetic" {
				t.Error("invalid images request")
			}
			name := r.FormValue("id")
			if len(name) < 47 {
				t.Error("missing generated image id")
				return
			}
			received = append(received, name[:len(name)-47])
			fmt.Fprint(w, `{"success":true,"result":{"uploadURL":"https://upload.example/signed"}}`)
		case "/stream":
			if r.Method != "POST" || r.ContentLength != 0 || r.Header.Get("Upload-Length") != "17" || r.Header.Get("Upload-Metadata") != "name ZmlsZQ==" {
				t.Error("invalid TUS request")
			}
			received = append(received, "stream")
			w.Header().Set("Location", "https://upload.example/tus")
			w.WriteHeader(201)
		case "/catalog/_search":
			if u, p, ok := r.BasicAuth(); !ok || u != "index" || p != "synthetic" || r.Method != "POST" {
				t.Error("invalid ES request")
			}
			received = append(received, "search")
			fmt.Fprint(w, `{"hits":{"hits":[]}}`)
		default:
			t.Error("unexpected upstream path", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer peer.Close()
	server := fixtures.StartWithConfig(t, "dev", db, map[string]string{"IMAGE_UPLOAD_ENDPOINT": peer.URL + "/images", "IMAGE_UPLOAD_BEARER_TOKEN": "synthetic", "VIDEO_UPLOAD_ENDPOINT": peer.URL + "/stream", "VIDEO_UPLOAD_BEARER_TOKEN": "synthetic", "VIDEO_SEARCH_ENDPOINTS": peer.URL, "VIDEO_SEARCH_SHARED_USER": "index", "VIDEO_SEARCH_SHARED_PASSWORD": "synthetic", "VIDEO_SEARCH_TARGET": "catalog"})
	for _, action := range []struct{ method, path, prefix string }{
		{"GET", "/user/avatar/preUpload", "avatar-17"},
		{"GET", "/feed/getFeedGroupCoverUploadSignedUrl", "feed-group-cover-actor"},
		{"GET", "/video/cover/preUpload", "video-cover-17"},
		{"POST", "/video/tus", "stream"},
		{"GET", "/video/search?keyword=matrix", "search"},
	} {
		req, err := http.NewRequestWithContext(ctx, action.method, server.URL+action.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "uuid=actor; uid=17; token=synthetic")
		if action.prefix == "stream" {
			req.Header.Set("Upload-Length", "17bytes")
			req.Header.Set("Upload-Metadata", "name ZmlsZQ==")
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s status %d, %v", action.path, resp.StatusCode, err)
		}
		if action.prefix == "stream" {
			if string(data) != "true" || resp.Header.Get("Location") != "https://upload.example/tus" || resp.Header.Get("Access-Control-Expose-Headers") != "Location" {
				t.Fatal("TUS response changed")
			}
			continue
		}
		var reply struct {
			Success                                                bool
			Message, UserAvatarFilename, UserAvatarUploadSignedUrl string
			Result                                                 json.RawMessage
		}
		if err = json.Unmarshal(data, &reply); err != nil || !reply.Success {
			t.Fatalf("%s %v: %s", action.path, err, data)
		}
		if action.prefix == "search" {
			if reply.Message != "使用关键字搜索视频成功，但搜索结果为空" {
				t.Fatalf("empty keyword result: %s", data)
			}
			continue
		}
		name, url := reply.UserAvatarFilename, reply.UserAvatarUploadSignedUrl
		if action.prefix != "avatar-17" {
			var obj struct{ FileName, SignedURL string }
			if err := json.Unmarshal(reply.Result, &obj); err != nil {
				t.Fatal(err)
			}
			name, url = obj.FileName, obj.SignedURL
		}
		if !strings.HasPrefix(name, action.prefix+"-") || url != "https://upload.example/signed" {
			t.Fatal("signed response changed for", action.path)
		}
	}
	// A provider redirect is handled at the server. A successful upload URL
	// for the browser, checked above, can still name a different origin.
	redirect.Store(true)
	for _, action := range []struct{ method, path string }{{"GET", "/user/avatar/preUpload"}, {"POST", "/video/tus"}} {
		req, err := http.NewRequestWithContext(ctx, action.method, server.URL+action.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "uuid=actor; uid=17; token=synthetic")
		req.Header.Set("Upload-Length", "17")
		req.Header.Set("Upload-Metadata", "name ZmlsZQ==")
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.Header.Get("Location") != "" {
			t.Fatal("invalid failure response", err)
		}
		if action.method == "POST" {
			if response.StatusCode != 500 || string(body) != "Internal Server Error" {
				t.Fatal("rejected Stream redirect changed its public failure")
			}
		} else {
			var reply struct {
				Success *bool
				Message string
			}
			if response.StatusCode != 200 || json.Unmarshal(body, &reply) != nil || reply.Success == nil || *reply.Success ||
				reply.Message != "上传失败，无法生成图片上传 URL，请重新上传头像" {
				t.Fatal("rejected Images redirect changed its public failure")
			}
		}
	}
	if redirected.Load() != 2 || rejectedRequests.Load() != 0 {
		t.Fatal("unexpected number of initial or redirected creations", redirected.Load(), rejectedRequests.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(received, []string{"avatar-17", "feed-group-cover-actor", "video-cover-17", "stream", "search"}) {
		t.Fatal("actual upstream calls", received)
	}
	fmt.Println("media-routes", strings.Join(received, ","))
}
