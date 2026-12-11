package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
	"go.yaml.in/yaml/v3"
)

type metaResponder struct{ stubResponder }

func (metaResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func TestAdminListClientsRemoteSearchPlatformAndPagination(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("sync-search")
	st := store.New(memstore.NewRouter(ds, nil).For(store.OwnerID))

	mustReg := func(in api.RegisterClientInput) api.SyncClient {
		t.Helper()
		c, err := st.RegisterClient(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	mustReg(api.RegisterClientInput{
		ClientID: "cli-win-1", AccountID: "acc-1", DeviceName: "Alice-ThinkPad",
		Platform: "windows", OSVersion: "Windows 11 24H2", LastIP: "10.0.0.5", Now: 1000,
	})
	mustReg(api.RegisterClientInput{
		ClientID: "cli-mac-1", AccountID: "acc-2", DeviceName: "Bob-MacBookPro",
		Platform: "macos", OSVersion: "macOS 15.1", LastIP: "10.0.0.8", Now: 2000,
	})
	mustReg(api.RegisterClientInput{
		ClientID: "cli-mac-2", AccountID: "acc-3", DeviceName: "Carol-MacMini",
		Platform: "macos", OSVersion: "macOS 14.6", LastIP: "192.168.1.20", Now: 3000,
	})
	rev := mustReg(api.RegisterClientInput{
		ClientID: "cli-mac-rev", AccountID: "acc-4", DeviceName: "Old-MacBook",
		Platform: "macos", OSVersion: "macOS 13.0", LastIP: "10.0.0.99", Now: 4000,
	})
	if err := st.RevokeClient(ctx, rev.ClientID, "admin", true, 4001); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	rec := &routeRecorder{}
	h := Handlers{
		Store:     st,
		Guard:     stubGuard{p: access.Principal{AccountID: "admin", UID: 1}},
		Responder: metaResponder{},
	}
	if err := h.Register(rec); err != nil {
		t.Fatal(err)
	}
	for _, rt := range rec.routes {
		mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	}

	query := func(rawURL string) (int, []clientDTO, *transport.PageMeta) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, rawURL, nil))
		var env struct {
			Data struct {
				Items []clientDTO `json:"items"`
			} `json:"data"`
			Meta *transport.Meta `json:"meta"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode %s: %v (%s)", rawURL, err, w.Body.String())
		}
		var page *transport.PageMeta
		if env.Meta != nil {
			page = env.Meta.Page
		}
		return w.Code, env.Data.Items, page
	}

	// 1. Filter by platform=macos with pageSize=1 -> excludes revoked by default, total=2, hasMore=true.
	code, items, page := query("/api/v1/admin/sync/clients?platform=macos&page=1&pageSize=1")
	if code != http.StatusOK || len(items) != 1 || items[0].ClientID != "cli-mac-2" || page == nil || page.Total != 2 || !page.HasMore {
		t.Fatalf("platform=macos page 1 mismatch: code=%d items=%+v page=%+v", code, items, page)
	}

	// 2. Search by deviceName substring ("thinkpad").
	code, items, page = query("/api/v1/admin/sync/clients?q=thinkpad")
	if code != http.StatusOK || len(items) != 1 || items[0].ClientID != "cli-win-1" || page.Total != 1 {
		t.Fatalf("q=thinkpad mismatch: code=%d items=%+v page=%+v", code, items, page)
	}

	// 3. Search by OS version ("15.1").
	code, items, _ = query("/api/v1/admin/sync/clients?q=15.1")
	if code != http.StatusOK || len(items) != 1 || items[0].ClientID != "cli-mac-1" {
		t.Fatalf("q=15.1 mismatch: code=%d items=%+v", code, items)
	}

	// 4. Search by IP ("192.168.1.20") + platform.
	code, items, _ = query("/api/v1/admin/sync/clients?platform=macos&q=192.168.1.20")
	if code != http.StatusOK || len(items) != 1 || items[0].ClientID != "cli-mac-2" {
		t.Fatalf("platform+IP mismatch: code=%d items=%+v", code, items)
	}

	// 5. Negative control: revoked client excluded unless includeRevoked=true.
	code, items, _ = query("/api/v1/admin/sync/clients?q=Old-MacBook")
	if code != http.StatusOK || len(items) != 0 {
		t.Fatalf("negative control failed: revoked client leaked without includeRevoked=true: %+v", items)
	}
	code, items, _ = query("/api/v1/admin/sync/clients?q=Old-MacBook&includeRevoked=true")
	if code != http.StatusOK || len(items) != 1 || items[0].ClientID != "cli-mac-rev" {
		t.Fatalf("expected revoked client with includeRevoked=true, got %+v", items)
	}

	// 6. Manifest <-> OpenAPI 1:1 route parity check.
	manifestRaw, err := os.ReadFile("../../extension.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					declared[id] = true
				}
			}
		}
	}
	openapiRaw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapiRaw, &doc); err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for p, methods := range doc.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" "+p] = true
		}
	}
	for id := range declared {
		if !documented[id] {
			t.Errorf("declared route %q missing from sync/desktop/openapi.yaml", id)
		}
	}
	for id := range documented {
		if !declared[id] {
			t.Errorf("sync/desktop/openapi.yaml route %q missing from sync/desktop/extension.json", id)
		}
	}
}
