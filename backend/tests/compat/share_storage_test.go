package compat_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

// TestShareAdmissionAcrossDatastores exercises the release HTTP surface including
// browser-bound byte streams, saved reference removal, and last-view accounting.
func TestShareAdmissionAcrossDatastores(t *testing.T) {
	for _, driver := range []string{"mongodb", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			cfg := map[string]any{}
			switch driver {
			case "mongodb":
				uri := os.Getenv("KANRI_TEST_MONGODB_URI")
				if uri == "" {
					t.Skip("requires a dedicated test MongoDB replica set")
				}
				_, db := mongotest.MongoDatabase(t, time.Minute)
				cfg["uri"], cfg["database"] = uri, db.Name()
			case "postgres":
				dsn := os.Getenv("KANRI_TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("requires a dedicated test PostgreSQL server")
				}
				schema := fmt.Sprintf("share_test_%d", time.Now().UnixNano())
				conn, err := pgx.Connect(t.Context(), dsn)
				if err != nil {
					t.Fatal("could not connect to test PostgreSQL")
				}
				t.Cleanup(func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
						t.Error(err)
					}
					if err := conn.Close(ctx); err != nil {
						t.Error(err)
					}
				})
				cfg["dsn"], cfg["schema"] = dsn, schema
			}
			base, admin, _ := startServerfullForTest(t, t.TempDir(), nil)
			origin := map[string]string{"Origin": base}
			req := func(c *http.Client, want int, method, path string, body any) map[string]any {
				t.Helper()
				status, env, _ := doJSONReq(t, c, method, base+path, body, origin)
				if status != want {
					t.Fatalf("%s: expected %d, got %d (%v)", method, want, status, env["error"])
				}
				return env
			}
			status := mustDataMap(t, req(admin, 200, "GET", "/api/v1/system/setup/status", nil))
			topology := status["defaultTopology"].(map[string]any)
			dataID := topology["roles"].(map[string]any)["data"].(string)
			topology["stores"].(map[string]any)[dataID] = map[string]any{"kind": "datastore", "driver": driver, "config": cfg}
			req(admin, 200, "POST", "/api/v1/system/setup/apply", map[string]any{"topology": topology, "admin": map[string]any{"email": "share@example.test", "username": "shareadmin", "password": "StorageShare123!", "nickname": "Share Admin"}})
			req(admin, 200, "PUT", "/api/v1/admin/runtime-config/site.branding", map[string]any{"values": map[string]any{"publicBaseUrl": "https://public.example.test/outside"}})
			path := "/api/v1/spaces"
			space := mustDataMap(t, req(admin, 201, "POST", path, map[string]any{"slug": "shared", "name": "Shared documents"}))["spaceId"].(string)
			path += "/" + space
			file := func(name, body string) string {
				return mustDataMap(t, req(admin, 201, "POST", path+"/files", map[string]any{"name": name, "content": body}))["nodeId"].(string)
			}
			const bytes = "share attachment body"
			id := file("attachment.txt", bytes)
			content := "[attachment](kanri-node://" + space + "/" + id + ")"
			doc := file("document.md", content)
			candidates := mustDataMap(t, req(admin, 200, "GET", path+"/nodes/"+doc+"/share-attachments", nil))
			if len(candidates["items"].([]any)) != 1 {
				t.Fatal("missing attachment candidate")
			}
			share := mustDataMap(t, req(admin, 201, "POST", path+"/shares", map[string]any{"nodeId": doc, "accessScope": "public", "attachmentNodeIds": []string{id}, "documentVersionNo": 1, "maxViews": 1, "password": "reader"}))
			link := "/api/v1/shares/" + share["token"].(string)
			jar, _ := cookiejar.New(nil)
			viewer := &http.Client{Jar: jar, Timeout: 10 * time.Second}
			open := map[string]any{"openingId": "first-open", "password": "reader"}
			req(viewer, 200, "GET", link, nil)
			req(viewer, 404, "POST", link+"/nodes/outside/access", map[string]any{"password": "reader"})
			req(viewer, 403, "POST", link+"/access", map[string]any{"openingId": "bad", "password": "wrong"})
			res := mustDataMap(t, req(viewer, 200, "POST", link+"/access", open))
			view := res["viewToken"].(string)
			if retry := mustDataMap(t, req(viewer, 200, "POST", link+"/access", open)); retry["viewToken"] != view {
				t.Fatal("idempotent retry opened another view")
			}
			req(viewer, http.StatusGone, "POST", link+"/access", map[string]any{"openingId": "different", "password": "reader"})
			target := link + "/nodes/" + id + "/access"
			session := map[string]any{"viewToken": view}
			getStream := func() string { return mustDataMap(t, req(viewer, 200, "POST", target, session))["previewUrl"].(string) }
			stream := func(client *http.Client, url string, expectedBody string) {
				t.Helper()
				if !strings.HasPrefix(url, "/") {
					t.Fatal("expected local stream URL")
				}
				request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+url, nil)
				if err != nil {
					t.Fatal(err)
				}
				r, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Body.Close()
				b, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				if expectedBody != "" && (r.StatusCode != 200 || string(b) != expectedBody) {
					t.Fatalf("stream = %d, %d bytes", r.StatusCode, len(b))
				}
				if expectedBody == "" && r.StatusCode != 403 && r.StatusCode != 404 && r.StatusCode != 410 && r.StatusCode != 401 {
					t.Fatalf("revoked stream = %d", r.StatusCode)
				}
			}
			stream(viewer, res["previewUrl"].(string), content)
			url := getStream()
			stream(viewer, url, bytes)
			stream(&http.Client{Timeout: 10 * time.Second}, url, "")
			setAttachmentPolicy := func(allow bool) {
				req(admin, 200, "PUT", "/api/v1/admin/runtime-config/site.portal", map[string]any{"values": map[string]any{"allowShareAttachments": allow}})
			}
			setAttachmentPolicy(false)
			stream(viewer, url, "")
			stream(viewer, res["previewUrl"].(string), content)
			setAttachmentPolicy(true)
			stream(viewer, url, bytes)
			edit := func(v int, body string) {
				req(admin, 200, "PUT", path+"/nodes/"+doc+"/content", map[string]any{"baseVersionNo": v, "content": body})
			}
			edit(1, "removed")
			stream(viewer, url, "")
			edit(2, content)
			stream(viewer, url, "")
			req(viewer, 404, "POST", target, session)
			shares := mustDataSlice(t, req(admin, 200, "GET", path+"/shares?nodeId="+doc, nil))
			record := shares[0].(map[string]any)
			if len(record["attachmentNodeIds"].([]any)) != 0 || record["viewCount"] != float64(1) {
				t.Fatal("selection or count persisted incorrectly")
			}
			req(admin, 200, "PUT", path+"/shares/"+share["shareId"].(string)+"/attachments", map[string]any{"expectedRevision": record["revision"], "documentVersionNo": 3, "attachmentNodeIds": []string{id}})
			stream(viewer, url, "")
			fresh := getStream()
			stream(viewer, fresh, bytes)
			req(admin, 204, "DELETE", path+"/shares/"+share["shareId"].(string), nil)
			stream(viewer, fresh, "")
			limited := mustDataMap(t, req(admin, 201, "POST", path+"/shares", map[string]any{"nodeId": doc, "maxViews": 1, "accessScope": "public"}))
			limitedPath := "/api/v1/shares/" + limited["token"].(string)
			const contenders = 4
			start := make(chan struct{})
			codes := make(chan int, contenders)
			var wg sync.WaitGroup
			for i := range contenders {
				jar, _ := cookiejar.New(nil)
				browser := &http.Client{Timeout: 10 * time.Second, Jar: jar}
				req(browser, 200, "GET", limitedPath, nil)
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					code, _, _ := doJSONReq(t, browser, "POST", base+limitedPath+"/access", map[string]any{"openingId": fmt.Sprintf("view-%d", i)}, origin)
					codes <- code
				}()
			}
			close(start)
			wg.Wait()
			close(codes)
			winners := 0
			for code := range codes {
				switch code {
				case 200:
					winners++
				case http.StatusGone:
				default:
					t.Fatalf("unexpected competing opening status %d", code)
				}
			}
			if winners != 1 {
				t.Fatalf("%d last-view winners", winners)
			}

		})
	}
}

// TestShareStreamRevocationAcrossInstances warms the reader's ordinary ACL, team
// and download-policy caches. The writer has an independent in-memory broker.
func TestShareStreamRevocationAcrossInstances(t *testing.T) {
	if os.Getenv("KANRI_TEST_MONGODB_URI") == "" {
		t.Skip("requires a dedicated test MongoDB replica set")
	}
	t.Chdir(t.TempDir())
	_, db := mongotest.MongoDatabase(t, time.Minute)
	conf := map[string]string{"STORAGE_SIGNING_SECRET": "cross-instance-test-grant-signing-secret-12345678"}
	writer := fixtures.StartWithConfig(t, "dev", db, conf)
	admin := newAPIClient(t, writer)
	admin.mustJSON(201, "POST", "/api/v1/auth/bootstrap", map[string]any{"email": "admin@example.test", "password": "AdminPassword#2026", "username": "manager"}, nil)
	reader := fixtures.StartWithConfig(t, "dev", db, conf)
	readerAdmin := newAPIClient(t, reader)
	readerAdmin.mustJSON(200, "POST", "/api/v1/auth/login", map[string]any{"email": "admin@example.test", "password": "AdminPassword#2026"}, nil)
	employee := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/admin/users", map[string]any{"email": "employee@example.test", "username": "employee", "password": "EmployeePassword#2026"}, nil))["accountId"].(string)
	issuer := newAPIClient(t, reader)
	issuer.mustJSON(200, "POST", "/api/v1/auth/login", map[string]any{"email": "employee@example.test", "password": "EmployeePassword#2026"}, nil)
	space := mustDataMap(t, readerAdmin.mustJSON(201, "POST", "/api/v1/spaces", map[string]any{"slug": "cross-instance", "name": "Shared"}, nil))["spaceId"].(string)
	prefix := "/api/v1/spaces/" + space
	const body = "share stream"
	node := mustDataMap(t, readerAdmin.mustJSON(201, "POST", prefix+"/files", map[string]any{"name": "shared.txt", "content": body}, nil))["nodeId"].(string)
	team := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/admin/teams", map[string]any{"slug": "publishers", "name": "Publishers", "kind": "group"}, nil))["teamId"].(string)
	memberPath := "/api/v1/admin/teams/" + team + "/members/" + employee
	addMember := func() { admin.mustJSON(200, "PUT", memberPath, map[string]any{"role": "member"}, nil) }
	addMember()
	grant := mustDataMap(t, admin.mustJSON(201, "POST", prefix+"/acl/rules", map[string]any{"principalKind": "team", "principalId": team, "capabilities": []string{"browse", "preview", "download", "share"}, "inheritToChildren": true}, nil))
	rule := grant["rules"].([]any)[0].(map[string]any)["ruleId"].(string)
	issuer.mustJSON(200, "GET", prefix+"/nodes/"+node, nil, nil)
	issuer.mustJSON(201, "POST", prefix+"/nodes/"+node+"/download-session", nil, nil)
	share := mustDataMap(t, issuer.mustJSON(201, "POST", prefix+"/shares", map[string]any{"nodeId": node, "mode": "preview_and_download", "accessScope": "public", "maxViews": 1}, nil))
	visitor := newAPIClient(t, reader)
	visit := mustDataMap(t, visitor.mustJSON(200, "POST", "/api/v1/shares/"+share["token"].(string)+"/access", map[string]any{"openingId": "view"}, nil))
	preview, download := visit["previewUrl"].(string), visit["downloadUrl"].(string)
	stream := func(path string, want bool) {
		t.Helper()
		code, data, _ := visitor.doJSON("GET", path, nil, nil)
		if want && (code != 200 || string(data) != body) {
			t.Fatalf("stream status %d, length %d", code, len(data))
		}
		if !want && code != 403 && code != 404 {
			t.Fatalf("revoked stream status %d", code)
		}
	}
	stream(preview, true)
	stream(download, true)
	admin.mustJSON(204, "DELETE", memberPath, nil, nil)
	stream(preview, false)
	addMember()
	stream(preview, true)
	nodePolicy := prefix + "/nodes/" + node + "/acl/policy"
	admin.mustJSON(200, "PUT", nodePolicy, map[string]any{"allowedCidrs": []string{"192.0.2.0/24"}}, nil)
	stream(download, false)
	stream(preview, true)
	admin.mustJSON(200, "PUT", nodePolicy, map[string]any{"allowedCidrs": []string{}}, nil)
	stream(download, true)
	updateDLP := func(cidrs string) {
		admin.mustJSON(200, "PUT", "/api/v1/admin/runtime-config/security.dlp", map[string]any{"values": map[string]any{"downloadAllowedCidrs": cidrs}}, nil)
	}
	updateDLP("192.0.2.0/24")
	stream(download, false)
	stream(preview, true)
	updateDLP("")
	stream(download, true)
	admin.mustJSON(204, "DELETE", prefix+"/acl/rules/"+rule, nil, nil)
	stream(preview, false)
}
