package compat_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

func TestModernAPIEnvelopeWireShapeAndHeaders(t *testing.T) {
	// 1. Minimal success envelope (Decision D5): {"data":...} with optional "meta", never legacy "success"/"message".
	rawOK, err := json.Marshal(transport.Envelope[map[string]string]{
		Data: map[string]string{"status": "ok"},
		Meta: &transport.Meta{Page: &transport.PageMeta{Page: 1, PageSize: 20, Total: 42, HasMore: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawOK, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, legacy := decoded["success"]; legacy {
		t.Fatalf("success envelope leaked legacy 'success': %s", rawOK)
	}
	if _, legacy := decoded["message"]; legacy {
		t.Fatalf("success envelope leaked top-level 'message': %s", rawOK)
	}
	if _, ok := decoded["data"]; !ok {
		t.Fatalf("success envelope missing 'data': %s", rawOK)
	}

	// 2. Dual-track error envelope carries stable machine code + localized message + params + details + requestId.
	cat := expression.LazyCatalog("sample", fstest.MapFS{
		"en.json":      &fstest.MapFile{Data: []byte(`{"sample.invalid":"Value {field} must be <= {max}."}`)},
		"zh-Hans.json": &fstest.MapFile{Data: []byte(`{"sample.invalid":"字段 {field} 必须小于等于 {max}。"}`)},
	})
	if _, err := cat.Validate(); err != nil {
		t.Fatal(err)
	}
	loc, msg := cat.Render([]string{"zh-Hans", "en"}, "sample.invalid", map[string]any{"field": "pageSize", "max": 100})
	if loc != "zh-Hans" || msg != "字段 pageSize 必须小于等于 100。" {
		t.Fatalf("unexpected render: loc=%q msg=%q", loc, msg)
	}
	errEnv := transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:      "sample.invalid",
			Message:   msg,
			Params:    map[string]any{"field": "pageSize", "max": 100},
			RequestID: "req-123",
		},
	}
	rawErr, err := json.Marshal(errEnv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawErr), `"code":"sample.invalid"`) || !strings.Contains(string(rawErr), `"requestId":"req-123"`) {
		t.Fatalf("malformed error envelope: %s", rawErr)
	}

	// 3. MergeVary preserves CORS Origin while adding Accept-Language without duplicates.
	h := http.Header{}
	h.Add("Vary", "Origin")
	transport.MergeVary(h, "Accept-Language", "origin")
	joined := strings.Join(h.Values("Vary"), ", ")
	if !strings.Contains(joined, "Origin") || !strings.Contains(joined, "Accept-Language") {
		t.Fatalf("MergeVary clobbered headers: %q", joined)
	}
}

func TestServerfullModernErrorEnvelopeLive(t *testing.T) {
	_, db := mongotest.MongoDatabase(t, 0)
	site := fixtures.Start(t, "dev", db)

	// Unknown JSON field on /api/v1/auth/login must return 400 http.bad_request in modern error envelope.
	req := httptest.NewRequest(http.MethodPost, site.URL+"/api/v1/auth/login", strings.NewReader(`{"email":"a@b.c","password":"x","unexpected":1}`))
	req.RequestURI = ""
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Language", "zh-CN")
	resp, err := site.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Content-Language") != "zh-Hans" {
		t.Fatalf("unexpected live decode error: status=%d lang=%q", resp.StatusCode, resp.Header.Get("Content-Language"))
	}
	var env transport.ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || env.Error.Code != "http.bad_request" {
		t.Fatalf("unexpected live error envelope: %+v (%v)", env, err)
	}
}
