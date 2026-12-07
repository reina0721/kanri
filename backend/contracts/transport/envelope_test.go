package transport_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestAcceptedLocalesAndMergeVary(t *testing.T) {
	if got := transport.AcceptedLocales(context.Background()); !slices.Equal(got, []string{"en"}) {
		t.Fatalf("default locales = %v, want [en]", got)
	}
	ctx := transport.WithAcceptedLocales(context.Background(), []string{"zh-Hans", "en"})
	if got := transport.AcceptedLocales(ctx); !slices.Equal(got, []string{"zh-Hans", "en"}) {
		t.Fatalf("attached locales = %v", got)
	}
	h := http.Header{}
	h.Add("Vary", "Origin")
	transport.MergeVary(h, "Accept-Language", "origin", "accept-language")
	joined := h.Values("Vary")
	if !slices.Equal(joined, []string{"Origin", "Accept-Language"}) {
		t.Fatalf("MergeVary = %v, want [Origin Accept-Language]", joined)
	}
}

func TestOptionalTriStateJSON(t *testing.T) {
	type patch struct {
		Bio transport.Optional[string] `json:"bio"`
	}
	var absent, explicitNull, present patch
	if err := json.Unmarshal([]byte(`{}`), &absent); err != nil {
		t.Fatal(err)
	}
	if absent.Bio.Set || absent.Bio.Null {
		t.Fatalf("absent = %+v", absent.Bio)
	}
	if err := json.Unmarshal([]byte(`{"bio":null}`), &explicitNull); err != nil {
		t.Fatal(err)
	}
	if !explicitNull.Bio.Set || !explicitNull.Bio.Null || explicitNull.Bio.Value != "" {
		t.Fatalf("explicitNull = %+v", explicitNull.Bio)
	}
	if err := json.Unmarshal([]byte(`{"bio":"hello"}`), &present); err != nil {
		t.Fatal(err)
	}
	if !present.Bio.Set || present.Bio.Null || present.Bio.Value != "hello" {
		t.Fatalf("present = %+v", present.Bio)
	}
}

func TestParseOffsetAndCursorPages(t *testing.T) {
	p, errs := transport.ParseOffsetPage(url.Values{"page": {"2"}, "pageSize": {"50"}, "sortBy": {"createdAt"}, "sortOrder": {"asc"}}, 20, 100, []string{"createdAt", "views"}, "createdAt", "desc")
	if len(errs) != 0 || p.Page != 2 || p.PageSize != 50 || p.Skip() != 50 || p.SortDirection() != 1 {
		t.Fatalf("valid offset page = %+v errs=%v", p, errs)
	}
	_, errs = transport.ParseOffsetPage(url.Values{"page": {"0"}, "pageSize": {"500"}, "sortBy": {"bad"}, "sortOrder": {"sideways"}}, 20, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(errs) != 4 {
		t.Fatalf("expected 4 validation errors, got %v", errs)
	}
	cp, cerrs := transport.ParseCursorPage(url.Values{"cursor": {"abc"}, "limit": {"25"}}, 20, 100)
	if len(cerrs) != 0 || cp.Cursor != "abc" || cp.Limit != 25 {
		t.Fatalf("valid cursor page = %+v errs=%v", cp, cerrs)
	}
	_, cerrs = transport.ParseCursorPage(url.Values{"limit": {"0"}}, 20, 100)
	if len(cerrs) != 1 || cerrs[0].Field != "limit" {
		t.Fatalf("expected limit error, got %v", cerrs)
	}
	_, errs = transport.ParseOffsetPage(url.Values{"page": {"501"}, "pageSize": {"20"}}, 20, 100, nil, "", "")
	if len(errs) != 1 || errs[0].Field != "page" {
		t.Fatalf("expected offset cap error for page=501 size=20, got %v", errs)
	}
	type sampleCursor struct {
		T  int64 `json:"t"`
		ID int64 `json:"id"`
	}
	tok, err := transport.EncodeCursor(sampleCursor{T: 1700000000000, ID: 42})
	if err != nil || tok == "" {
		t.Fatalf("EncodeCursor failed: %v", err)
	}
	var decoded sampleCursor
	if err := transport.DecodeCursor(tok, &decoded); err != nil || decoded.T != 1700000000000 || decoded.ID != 42 {
		t.Fatalf("DecodeCursor failed: %+v (%v)", decoded, err)
	}
	if err := transport.DecodeCursor("!!!invalid!!!", &decoded); err == nil {
		t.Fatal("expected invalid cursor error")
	}
}
