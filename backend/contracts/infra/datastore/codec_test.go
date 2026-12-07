package datastore

import (
	"testing"
	"time"
)

func TestCodecPreservesTypesAndTimeOrdering(t *testing.T) {
	type doc struct {
		ID      string    `json:"_id"`
		BigNum  int64     `json:"bigNum"`
		When    time.Time `json:"when"`
		Omitted string    `json:"omitted,omitempty"`
		Tags    []string  `json:"tags,omitempty"`
	}

	t1 := time.Date(2026, 5, 1, 8, 30, 0, 5000000, time.UTC)
	t2 := time.Date(2026, 5, 1, 8, 30, 0, 120000000, time.UTC)
	if !(FormatCanonicalTime(t1) < FormatCanonicalTime(t2)) {
		t.Fatalf("canonical time ordering failed: %q vs %q", FormatCanonicalTime(t1), FormatCanonicalTime(t2))
	}

	in := doc{ID: "x1", BigNum: 9007199254740993, When: t1, Tags: []string{"a", "b"}}
	m, err := EncodeDocument(in)
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if _, exists := m["omitted"]; exists {
		t.Fatalf("expected omitempty field to be omitted")
	}
	if got, ok := m["bigNum"].(int64); !ok || got != 9007199254740993 {
		t.Fatalf("expected exact int64, got %T %v", m["bigNum"], m["bigNum"])
	}
	if _, ok := m["when"].(time.Time); !ok {
		t.Fatalf("expected native time.Time in map, got %T", m["when"])
	}

	raw, err := EncodeJSON(in)
	if err != nil {
		t.Fatalf("EncodeJSON: %v", err)
	}
	var out doc
	if err := DecodeJSON(raw, &out); err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if out.BigNum != in.BigNum || !out.When.Equal(in.When) || out.ID != in.ID || len(out.Tags) != 2 {
		t.Fatalf("roundtrip mismatch: got %+v want %+v", out, in)
	}
}

func TestCodecSupportsDSTagsForPersistenceStructs(t *testing.T) {
	type nested struct {
		Count int64 `ds:"count"`
	}
	type record struct {
		ID      string            `ds:"_id"`
		Name    string            `ds:"name"`
		Payload []byte            `ds:"payload,omitempty"`
		Meta    map[string]string `ds:"meta,omitempty"`
		Nested  *nested           `ds:"nested,omitempty"`
		At      time.Time         `ds:"at"`
		Omit    string            `ds:"omit,omitempty"`
	}
	when := time.Date(2026, 8, 1, 9, 15, 0, 123000000, time.UTC)
	in := record{
		ID:      "rec-1",
		Name:    "alpha",
		Payload: []byte("hello"),
		Meta:    map[string]string{"k": "v"},
		Nested:  &nested{Count: 42},
		At:      when,
	}
	m, err := EncodeDocument(in)
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if m["_id"] != "rec-1" || m["name"] != "alpha" {
		t.Fatalf("unexpected encoded map: %#v", m)
	}
	if _, has := m["omit"]; has {
		t.Fatalf("expected omit to be omitted")
	}
	var fromDoc record
	if err := DecodeDocument(m, &fromDoc); err != nil {
		t.Fatalf("DecodeDocument: %v", err)
	}
	if fromDoc.ID != in.ID || fromDoc.Name != in.Name || string(fromDoc.Payload) != "hello" || fromDoc.Nested == nil || fromDoc.Nested.Count != 42 || !fromDoc.At.Equal(when) {
		t.Fatalf("DecodeDocument mismatch: %+v", fromDoc)
	}
	raw, err := EncodeJSON(in)
	if err != nil {
		t.Fatalf("EncodeJSON: %v", err)
	}
	var fromJSON record
	if err := DecodeJSON(raw, &fromJSON); err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if fromJSON.ID != in.ID || fromJSON.Name != in.Name || string(fromJSON.Payload) != "hello" || fromJSON.Meta["k"] != "v" || fromJSON.Nested == nil || fromJSON.Nested.Count != 42 || !fromJSON.At.Equal(when) {
		t.Fatalf("DecodeJSON mismatch: %+v", fromJSON)
	}
}
