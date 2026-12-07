package mediarollback

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/sys/windows"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func digest(t *testing.T, p string) string {
	t.Helper()
	f, e := os.Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		t.Fatal(e)
	}
	return hex.EncodeToString(h.Sum(nil))
}
func localEnvironment(db string) []string {
	env := []string{"MONGODB_URI=" + os.Getenv("KANRI_TEST_MONGODB_URI"), "MONGODB_NAME=" + db, "SERVER_ENV=dev", "SERVER_TLS_MODE=proxy", "SERVER_HOST=127.0.0.1", "LOG_LEVEL=error"}
	for _, k := range []string{"SYSTEMROOT", "WINDIR", "PATH", "TMP", "TEMP"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}
func child(exe, work string, env []string) *exec.Cmd {
	cmd := exec.Command(exe)
	cmd.Dir = work
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_CONSOLE}
	return cmd
}
func bounded(t *testing.T, cmd *exec.Cmd) (wait chan error, exited *bool) {
	t.Helper()
	must(t, cmd.Start())
	wait = make(chan error, 1)
	exited = new(bool)
	go func() { wait <- cmd.Wait() }()
	t.Cleanup(func() {
		if !*exited {
			_ = cmd.Process.Kill()
			select {
			case <-wait:
			case <-time.After(5 * time.Second):
			}
		}
	})
	return
}

// Stop the process through its private console so its host drains normally.
func stop(t *testing.T, cmd *exec.Cmd, done chan error, ended *bool) {
	t.Helper()
	k := windows.NewLazySystemDLL("kernel32.dll")
	free := k.NewProc("FreeConsole")
	free.Call()
	if ok, _, e := k.NewProc("AttachConsole").Call(uintptr(cmd.Process.Pid)); ok == 0 {
		t.Fatal(e)
	}
	defer free.Call()
	handler := k.NewProc("SetConsoleCtrlHandler")
	if ok, _, e := handler.Call(0, 1); ok == 0 {
		t.Fatal(e)
	}
	defer handler.Call(0, 0)
	if ok, _, e := k.NewProc("GenerateConsoleCtrlEvent").Call(0, 0); ok == 0 {
		t.Fatal(e)
	}
	select {
	case e := <-done:
		*ended = true
		must(t, e)
	case <-time.After(30 * time.Second):
		t.Fatal("CTRL_C shutdown expired")
	}
}
func TestMediaRollback(t *testing.T) {
	var reserves, queries, writes atomic.Int64
	ctx, db := mongotest.MongoDatabase(t, 2*time.Minute)
	// Both binaries share this single disposable database and these three synthetic upstream routes.
	witness := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/session" && r.Method == "POST" && r.Header.Get("Authorization") == "Bearer local-stream":
			if r.Header.Get("Upload-Length") != "17" || r.Header.Get("Upload-Metadata") != "name c29uZw==" {
				t.Errorf("TUS request lost metadata or length: %v", r.Header)
			}
			reserves.Add(1)
			w.Header().Set("Location", "https://stream.invalid/upload/7")
			w.WriteHeader(201)
		case r.URL.Path == "/fixture/_search" && r.Method == "POST":
			user, _, ok := r.BasicAuth()
			if !ok || user != "reader" {
				t.Error("wrong reader credential")
			}
			queries.Add(1)
			io.WriteString(w, `{"hits":{"hits":[{"_source":{"kvid":999}},{"_source":{"kvid":7}},{"_source":{"kvid":7}}]}}`)
		case strings.HasPrefix(r.URL.Path, "/fixture/_doc/") && r.Method == "PUT":
			user, _, ok := r.BasicAuth()
			if !ok || user != "writer" {
				t.Error("wrong writer credential")
			}
			var p map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
			}
			id := strings.TrimPrefix(r.URL.Path, "/fixture/_doc/")
			if string(p["kvid"]) != id || string(p["title"]) != `"pending"` || string(p["description"]) != "null" || p["videoCategory"] != nil || string(p["videoTagList"]) != "[]" {
				t.Error("projection shape changed", p)
			}
			writes.Add(1)
			io.WriteString(w, `{"result":"updated"}`)
		default:
			t.Errorf("unexpected upstream %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer witness.Close()
	put := func(col string, doc bson.M) { _, err := db.Collection(col).InsertOne(ctx, doc); must(t, err) }
	put("rbac-roles", bson.M{"roleName": "media", "apiPathPermissions": bson.A{"/video/tus", "/video/pending/approved"}})
	put("user-auths", bson.M{"uid": int64(17), "UUID": "actor", "token": "local", "email": "actor@invalid.test", "roles": bson.A{"media"}})
	put("user-infos", bson.M{"uid": int64(17), "UUID": "actor", "username": "actor"})
	put("videos", bson.M{"videoId": int64(7), "title": "visible", "uploaderUUID": "actor", "pendingReview": false})
	for i := 0; i < 4; i++ {
		put("videos", bson.M{"videoId": int64(8 + i), "title": "pending", "uploaderUUID": "actor", "pendingReview": true, "description": nil, "videoTagList": bson.A{}})
	}
	root := t.TempDir()
	old, newer := os.Getenv("MEDIA_ROLLBACK_OLD"), os.Getenv("MEDIA_ROLLBACK_NEW")
	if old == "" || newer == "" || digest(t, old) == digest(t, newer) {
		t.Fatal("two distinct native releases are required")
	}
	var previous string
	for i, path := range []string{old, newer, old, newer} {
		socket, err := net.Listen("tcp4", "127.0.0.1:0")
		must(t, err)
		base := "http://" + socket.Addr().String()
		port := socket.Addr().(*net.TCPAddr).Port
		must(t, socket.Close())
		env := append(localEnvironment(db.Name()), fmt.Sprintf("SERVER_PORT=%d", port), "VIDEO_UPLOAD_ENDPOINT="+witness.URL+"/session", "VIDEO_UPLOAD_BEARER_TOKEN=local-stream", "VIDEO_SEARCH_TARGET=fixture", "VIDEO_SEARCH_ENDPOINTS="+witness.URL, "VIDEO_SEARCH_READ_USER=reader", "VIDEO_SEARCH_READ_PASSWORD=fixture-r", "VIDEO_SEARCH_WRITE_USER=writer", "VIDEO_SEARCH_WRITE_PASSWORD=fixture-w")
		cmd := child(path, root, env)
		log, err := os.Create(filepath.Join(root, fmt.Sprintf("process-%d.txt", i)))
		must(t, err)
		cmd.Stdout = log
		cmd.Stderr = log
		done, ended := bounded(t, cmd)
		client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
		ready := false
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			res, err := client.Get(base + "/readyz")
			if err == nil {
				res.Body.Close()
				if res.StatusCode == 200 {
					ready = true
					break
				}
			}
		}
		if !ready {
			t.Fatal("release not ready", i)
		}
		call := func(method, route, body string) (string, http.Header) {
			rq, err := http.NewRequestWithContext(ctx, method, base+route, strings.NewReader(body))
			must(t, err)
			rq.Header.Set("Cookie", "uid=17; uuid=actor; token=local")
			if route == "/video/tus" {
				rq.Header.Set("Upload-Length", "17bytes")
				rq.Header.Set("Upload-Metadata", "name c29uZw==")
			} else if body != "" {
				rq.Header.Set("Content-Type", "application/json")
			}
			rs, err := client.Do(rq)
			must(t, err)
			defer rs.Body.Close()
			buf, err := io.ReadAll(rs.Body)
			must(t, err)
			if rs.StatusCode != 200 {
				t.Fatal(rs.StatusCode, string(buf))
			}
			return string(buf), rs.Header
		}
		body, headers := call("POST", "/video/tus", "")
		if body != "true" || headers.Get("Location") != "https://stream.invalid/upload/7" {
			t.Fatal(body, headers)
		}
		view, _ := call("GET", "/video/search?keyword=matrix", "")
		if !strings.Contains(view, `"videosCount":1`) || !strings.Contains(view, `"videoId":7`) || i > 0 && view != previous {
			t.Fatal(view, previous)
		}
		previous = view
		approved, _ := call("POST", "/video/pending/approved", fmt.Sprintf(`{"videoId":%d}`, 8+i))
		if approved != "{\"success\":true,\"message\":\"通过待审核视频成功\"}\n" {
			t.Fatal(approved)
		}
		n, err := db.Collection("videos").CountDocuments(ctx, bson.M{"pendingReview": false})
		must(t, err)
		if n != int64(i+2) || reserves.Load() != int64(i+1) || queries.Load() != int64(i+1) || writes.Load() != int64(i+1) {
			t.Fatal("state or upstream counts diverged", n, reserves.Load(), queries.Load(), writes.Load())
		}
		stop(t, cmd, done, ended)
		must(t, log.Close())
		client.CloseIdleConnections()
		t.Logf("cycle=%d binary=%s search-wire=%x published=%d reserve/search/write=%d/%d/%d", i+1, digest(t, path), sha256.Sum256([]byte(view)), n, reserves.Load(), queries.Load(), writes.Load())
	}
}
