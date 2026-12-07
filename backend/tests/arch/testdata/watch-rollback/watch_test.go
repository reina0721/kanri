package watchrollback

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestConfirmedWatchAcrossServerArtifacts(t *testing.T) {
	old, next := os.Getenv("WATCH_ROLLBACK_OLD"), os.Getenv("WATCH_ROLLBACK_NEW")
	if old == "" || next == "" {
		t.Fatal("WATCH_ROLLBACK_OLD and WATCH_ROLLBACK_NEW must reference the archived servers")
	}
	ctx, db := mongotest.MongoDatabase(t, time.Minute*2)
	for coll, doc := range map[string]bson.M{
		"user-auths": {"UUID": "reader", "uid": int64(7), "token": "active"},
		"user-infos": {"UUID": "owner", "uid": int64(8), "username": "Owner"},
		"videos":     {"videoId": int64(41), "title": "Watch", "pendingReview": false, "uploaderUUID": "owner", "watchedCount": int64(9)},
	} {
		if _, err := db.Collection(coll).InsertOne(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	history := db.Collection("browsing-histories")
	watch := db.Collection("video-watch-records")
	started := time.Now()
	var first bson.Raw
	for _, step := range []struct{ exe, mode, anchor string }{{old, "sync", "18"}, {next, "coalesce", "4"}, {next, "sync", "2"}, {old, "sync", "1"}} {
		t.Run(filepath.Base(step.exe)+"-"+step.mode+"-"+step.anchor, func(t *testing.T) {
			file, err := os.Open(step.exe)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.New()
			_, err = io.Copy(digest, file)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("server SHA256 %x", digest.Sum(nil))
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			address := l.Addr().(*net.TCPAddr)
			if err = l.Close(); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			executable, err := filepath.Abs(step.exe)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, executable)
			cmd.Dir = dir
			for _, key := range []string{"SYSTEMROOT", "WINDIR", "PATH", "TMP", "TEMP"} {
				if value, ok := os.LookupEnv(key); ok {
					cmd.Env = append(cmd.Env, key+"="+value)
				}
			}
			cmd.Env = append(cmd.Env, "SERVER_ENV=dev", "SERVER_HOST=127.0.0.1", "SERVER_TLS_MODE=proxy", fmt.Sprintf("SERVER_PORT=%d", address.Port), "MONGODB_URI="+os.Getenv("KANRI_TEST_MONGODB_URI"), "MONGODB_NAME="+db.Name(), "LOG_LEVEL=error", "HISTORY_WATCH_MODE="+step.mode)
			var output bytes.Buffer
			cmd.Stdout = &output
			cmd.Stderr = &output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var stopped bool
			defer func() {
				if !stopped {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			root := "http://" + address.String()
			cl := http.Client{Timeout: 3 * time.Second}
			defer cl.CloseIdleConnections()
			deadline, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			for {
				req, err := http.NewRequestWithContext(deadline, http.MethodGet, root+"/readyz", nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := cl.Do(req)
				if err == nil {
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						break
					}
				}
				select {
				case <-deadline.Done():
					t.Fatal("server did not become ready", deadline.Err())
				case <-time.After(30 * time.Millisecond):
				}
			}
			request := func(method, path, payload string) []byte {
				t.Helper()
				req, err := http.NewRequestWithContext(ctx, method, root+path, strings.NewReader(payload))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Cookie", "uuid=reader; token=active; uid=7")
				if payload != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				resp, err := cl.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				raw, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				var reply struct{ Success bool }
				if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &reply) != nil || !reply.Success {
					t.Fatalf("%s returned %d %s", path, resp.StatusCode, raw)
				}
				return raw
			}
			if first == nil {
				// First use of the archived synchronous executable must create a
				// real fact. Success must already be visible before stopping it.
				request(http.MethodGet, "/video?videoId=41", "")
				first, err = watch.FindOne(ctx, bson.M{"UUID": "reader", "uid": 7, "videoId": 41}).Raw()
				if err != nil {
					t.Fatal(err)
				}
			}
			raw := request(http.MethodPost, "/history/merge", fmt.Sprintf(`{"uuid":"reader","category":"video","id":"41","anchor":%q}`, step.anchor))
			var reply struct{ Result struct{ Anchor string } }
			if err = json.Unmarshal(raw, &reply); err != nil || reply.Result.Anchor != step.anchor {
				t.Fatal("incorrect explicit merge", reply, err)
			}
			request(http.MethodGet, "/video?videoId=41", "")
			if err = cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err = cmd.Wait(); err == nil {
				t.Fatal("server was not killed")
			}
			stopped = true
			observed := time.Now()
			maxRows := int64(1)
			if observed.Year() != started.Year() || observed.YearDay() != started.YearDay() {
				maxRows = 2
			}
			if n, err := watch.CountDocuments(ctx, bson.M{}); err != nil || n < 1 || n > maxRows {
				t.Fatal("confirmed watch count after killing server", n, err, output.String())
			}
			stored, err := watch.FindOne(ctx, bson.M{"_id": first.Lookup("_id").ObjectID()}).Raw()
			if err != nil || !bytes.Equal(first, stored) {
				t.Fatal("confirmed fact changed after restart", err)
			}
			var row struct{ Anchor string }
			if err = history.FindOne(ctx, bson.M{"UUID": "reader", "uid": 7, "category": "video", "id": "41"}).Decode(&row); err != nil || row.Anchor != step.anchor {
				t.Fatal("independent history changed", row, err)
			}
		})
	}
}
