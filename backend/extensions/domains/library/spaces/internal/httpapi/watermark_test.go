package httpapi

import (
	"encoding/json"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestAdminWatermarkPreview(t *testing.T) {
	guard := &stubGuard{p: &access.Principal{}}
	h := Handlers{Guard: guard, Responder: stubResponder{}}
	mux := http.NewServeMux()
	if err := h.Register(stubRouteMux{mux}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, expected string }{
		{jsonLegacyWatermark, "Docs Alice 192.0.2.1"},
		{"{\"template\":\"\"}", "Alice"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/spaces/watermark-preview", strings.NewReader(tc.input)))
		var got struct {
			Data struct {
				DefaultTemplate, Text string
				Variables             []string
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || got.Data.Text != tc.expected || !slices.Contains(got.Data.Variables, "{ip}") || got.Data.DefaultTemplate == "" {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}

const jsonLegacyWatermark = "{\"spaceName\":\"Docs\",\"template\":\"{spaceName} {{user}} {{ip}}\"}"
