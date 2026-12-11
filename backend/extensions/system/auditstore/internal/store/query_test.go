package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

func TestBuildQueryFilter(t *testing.T) {
	if got := buildQueryFilter(audit.QueryFilter{}); got.Op != datastore.OpAll {
		t.Fatalf("empty filter op = %q, want %q", got.Op, datastore.OpAll)
	}

	loc := time.FixedZone("UTC+8", 8*3600)
	from := time.Date(2026, 6, 1, 10, 0, 0, 0, loc)
	to := time.Date(2026, 6, 2, 18, 30, 0, 0, loc)

	got := buildQueryFilter(audit.QueryFilter{
		Action:  "  secrets.read  ",
		Actor:   " uuid:abc ",
		Object:  " uid:123 ",
		Outcome: " succeeded ",
		From:    &from,
		To:      &to,
	})
	want := datastore.And(
		datastore.Eq("action", "secrets.read"),
		datastore.Eq("actor", "uuid:abc"),
		datastore.Eq("object", "uid:123"),
		datastore.Eq("outcome", "succeeded"),
		datastore.Gte("occurredAt", from.UTC()),
		datastore.Lte("occurredAt", to.UTC()),
	)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildQueryFilter = %#v, want %#v", got, want)
	}

	onlyFrom := buildQueryFilter(audit.QueryFilter{From: &from})
	if !reflect.DeepEqual(onlyFrom, datastore.Gte("occurredAt", from.UTC())) {
		t.Fatalf("from-only filter = %#v", onlyFrom)
	}

	onlyTo := buildQueryFilter(audit.QueryFilter{To: &to})
	if !reflect.DeepEqual(onlyTo, datastore.Lte("occurredAt", to.UTC())) {
		t.Fatalf("to-only filter = %#v", onlyTo)
	}
}

func TestNormalizePaginationBounds(t *testing.T) {
	cases := []struct {
		name     string
		page     int
		pageSize int
		wantPage int
		wantSize int
		wantSkip int64
	}{
		{name: "zero defaults", page: 0, pageSize: 0, wantPage: 1, wantSize: 50, wantSkip: 0},
		{name: "negative clamped", page: -3, pageSize: -10, wantPage: 1, wantSize: 50, wantSkip: 0},
		{name: "normal page 1", page: 1, pageSize: 25, wantPage: 1, wantSize: 25, wantSkip: 0},
		{name: "normal page 3", page: 3, pageSize: 20, wantPage: 3, wantSize: 20, wantSkip: 40},
		{name: "max boundary exact", page: 2, pageSize: 500, wantPage: 2, wantSize: 500, wantSkip: 500},
		{name: "exceeds max clamped to 500", page: 2, pageSize: 9999, wantPage: 2, wantSize: 500, wantSkip: 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPage, gotSize, gotSkip := normalizePagination(tc.page, tc.pageSize)
			if gotPage != tc.wantPage || gotSize != tc.wantSize || gotSkip != tc.wantSkip {
				t.Fatalf("normalizePagination(%d, %d) = (%d, %d, %d), want (%d, %d, %d)",
					tc.page, tc.pageSize, gotPage, gotSize, gotSkip, tc.wantPage, tc.wantSize, tc.wantSkip)
			}
		})
	}
}

func TestSchemasMatchSpec(t *testing.T) {
	specs := Schemas()
	if len(specs) != 3 || specs[0].Collection != factsCollection || specs[1].Collection != chainHeadsCollection || specs[2].Collection != chainCheckpointsCollection {
		t.Fatalf("Schemas() = %#v", specs)
	}
	indexes := specs[0].Indexes
	if len(indexes) != 7 {
		t.Fatalf("index count = %d, want 7", len(indexes))
	}
	if !indexes[0].TTL || indexes[0].Name != "audit_confirmed_expiry" {
		t.Fatalf("expected TTL expiry index first, got %#v", indexes[0])
	}
	wantRead := [][]datastore.IndexKey{
		{{Field: "occurredAt", Desc: true}},
		{{Field: "action"}, {Field: "occurredAt", Desc: true}},
		{{Field: "actor"}, {Field: "occurredAt", Desc: true}},
		{{Field: "object"}, {Field: "occurredAt", Desc: true}},
	}
	for i, want := range wantRead {
		if !reflect.DeepEqual(indexes[i+1].Keys, want) {
			t.Errorf("read index[%d] keys = %#v, want %#v", i, indexes[i+1].Keys, want)
		}
	}
}

func TestStoreQueryHandlesDisabledAndUninitializedPrimary(t *testing.T) {
	var nilStore *Store
	if _, err := nilStore.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, audit.ErrDisabled) {
		t.Fatalf("nil store Query err = %v, want audit.ErrDisabled", err)
	}

	disabled := New(Settings{}, nil, nil)
	if _, err := disabled.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, audit.ErrDisabled) {
		t.Fatalf("disabled store Query err = %v, want audit.ErrDisabled", err)
	}

	uninitialized := New(Settings{Database: "audit_only"}, nil, nil)
	if _, err := uninitialized.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, errReaderUnavailable) {
		t.Fatalf("uninitialized store Query err = %v, want errReaderUnavailable", err)
	}

	typedNil := New(Settings{Database: "audit_only"}, nil, nil)
	typedNil.primary = (*primary)(nil)
	if _, err := typedNil.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, errReaderUnavailable) {
		t.Fatalf("typed nil primary Query err = %v, want errReaderUnavailable", err)
	}

	nonQueryable := New(Settings{Database: "audit_only"}, nil, nil)
	nonQueryable.primary = unavailable{}
	if _, err := nonQueryable.Query(context.Background(), audit.QueryFilter{}); !errors.Is(err, errReaderUnavailable) {
		t.Fatalf("non-queryable primary Query err = %v, want errReaderUnavailable", err)
	}
}

func TestDocumentToFactRoundTrip(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	occurred := time.Date(2026, 6, 1, 14, 0, 0, 0, loc)
	in := audit.Fact{
		ID:            "00000000000000000000000000000001",
		CorrelationID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Action:        "rbac.grant",
		Actor:         audit.UUID("admin").String(),
		Object:        audit.UID(42).String(),
		Outcome:       string(audit.Succeeded),
		OccurredAt:    occurred,
	}
	doc := entry(in, 30, occurred)
	got := doc.toFact()
	in.OccurredAt = occurred.UTC()
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("toFact() = %+v, want %+v", got, in)
	}
}

func TestQueryPaginationAndOrder(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("audit-test")
	for _, spec := range Schemas() {
		if err := ds.EnsureSchema(ctx, spec); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Settings{Database: "audit_test", Journal: filepath.Join(mongotest.PrivateDir(t), "query.db"), Capacity: 10, Days: 30}
	s := local(t, cfg, &primary{handle: staticHandle{ds: ds}, days: 30}, nil)

	base := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	actorA := audit.UUID("actor-a").String()
	actorB := audit.UUID("actor-b").String()
	obj1 := audit.UID(100).String()

	fixtures := []audit.Fact{
		{ID: "00000000000000000000000000000011", CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Action: "users.ban", Actor: actorA, Object: obj1, Outcome: string(audit.Succeeded), OccurredAt: base.Add(1 * time.Minute)},
		{ID: "00000000000000000000000000000012", CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Action: "users.ban", Actor: actorA, Object: obj1, Outcome: string(audit.Denied), OccurredAt: base.Add(2 * time.Minute)},
		{ID: "00000000000000000000000000000013", CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Action: "users.ban", Actor: actorB, Object: obj1, Outcome: string(audit.Succeeded), OccurredAt: base.Add(3 * time.Minute)},
		{ID: "00000000000000000000000000000014", CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Action: "roles.grant", Actor: actorA, Object: obj1, Outcome: string(audit.Succeeded), OccurredAt: base.Add(4 * time.Minute)},
	}
	for _, f := range fixtures {
		if err := s.Store(ctx, f); err != nil {
			t.Fatalf("store %s: %v", f.ID, err)
		}
	}

	p1, err := s.Query(ctx, audit.QueryFilter{Page: 1, PageSize: 2})
	if err != nil || p1.Total != 4 || len(p1.Items) != 2 || p1.Items[0].ID != fixtures[3].ID || p1.Items[1].ID != fixtures[2].ID {
		t.Fatalf("page 1 = (%+v, %v)", p1, err)
	}
	p2, err := s.Query(ctx, audit.QueryFilter{Page: 2, PageSize: 2})
	if err != nil || p2.Total != 4 || len(p2.Items) != 2 || p2.Items[0].ID != fixtures[1].ID || p2.Items[1].ID != fixtures[0].ID {
		t.Fatalf("page 2 = (%+v, %v)", p2, err)
	}
	p3, err := s.Query(ctx, audit.QueryFilter{Page: 3, PageSize: 2})
	if err != nil || p3.Total != 4 || len(p3.Items) != 0 || p3.Items == nil {
		t.Fatalf("page 3 = (%+v, %v)", p3, err)
	}
	from := base.Add(90 * time.Second)
	to := base.Add(150 * time.Second)
	filtered, err := s.Query(ctx, audit.QueryFilter{
		Action: "users.ban",
		Actor:  actorA,
		Object: obj1,
		From:   &from,
		To:     &to,
	})
	if err != nil || filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].ID != fixtures[1].ID {
		t.Fatalf("filtered query = (%+v, %v)", filtered, err)
	}
}
