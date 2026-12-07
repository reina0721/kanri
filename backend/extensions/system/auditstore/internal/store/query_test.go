package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"path/filepath"
)

func TestBuildQueryFilter(t *testing.T) {
	if got := buildQueryFilter(audit.QueryFilter{}); len(got) != 0 {
		t.Fatalf("empty filter produced non-empty query: %+v", got)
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
	want := bson.M{
		"action":  "secrets.read",
		"actor":   "uuid:abc",
		"object":  "uid:123",
		"outcome": "succeeded",
		"occurredAt": bson.M{
			"$gte": from.UTC(),
			"$lte": to.UTC(),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildQueryFilter = %#v, want %#v", got, want)
	}

	onlyFrom := buildQueryFilter(audit.QueryFilter{From: &from})
	if !reflect.DeepEqual(onlyFrom, bson.M{"occurredAt": bson.M{"$gte": from.UTC()}}) {
		t.Fatalf("from-only filter = %#v", onlyFrom)
	}

	onlyTo := buildQueryFilter(audit.QueryFilter{To: &to})
	if !reflect.DeepEqual(onlyTo, bson.M{"occurredAt": bson.M{"$lte": to.UTC()}}) {
		t.Fatalf("to-only filter = %#v", onlyTo)
	}
}

func TestNormalizePaginationBounds(t *testing.T) {
	cases := []struct {
		name      string
		page      int
		pageSize  int
		wantPage  int
		wantSize  int
		wantSkip  int64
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

func TestReadIndexesMatchSpec(t *testing.T) {
	models := readIndexes()
	wantKeys := []bson.D{
		{{Key: "occurredAt", Value: -1}},
		{{Key: "action", Value: 1}, {Key: "occurredAt", Value: -1}},
		{{Key: "actor", Value: 1}, {Key: "occurredAt", Value: -1}},
		{{Key: "object", Value: 1}, {Key: "occurredAt", Value: -1}},
	}
	if len(models) != len(wantKeys) {
		t.Fatalf("readIndexes len = %d, want %d", len(models), len(wantKeys))
	}
	for i, want := range wantKeys {
		if !reflect.DeepEqual(models[i].Keys, want) {
			t.Errorf("index[%d] keys = %#v, want %#v", i, models[i].Keys, want)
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

func testQueryPaginationAndOrder(t *testing.T, ctx context.Context, db *mongo.Database) {
	coll := db.Collection(factsCollection)
	if _, err := coll.Indexes().CreateMany(ctx, readIndexes()); err != nil {
		t.Fatal(err)
	}
	cfg := Settings{Database: db.Name(), Journal: filepath.Join(mongotest.PrivateDir(t), "query.db"), Capacity: 10, Days: 30}
	s := local(t, cfg, &primary{facts: coll, days: 30}, nil)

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

	// Page 1, size 2 across all facts -> sorted by occurredAt DESC (14, 13).
	p1, err := s.Query(ctx, audit.QueryFilter{Page: 1, PageSize: 2})
	if err != nil || p1.Total != 4 || len(p1.Items) != 2 || p1.Items[0].ID != fixtures[3].ID || p1.Items[1].ID != fixtures[2].ID {
		t.Fatalf("page 1 = (%+v, %v)", p1, err)
	}
	// Page 2, size 2 -> (12, 11).
	p2, err := s.Query(ctx, audit.QueryFilter{Page: 2, PageSize: 2})
	if err != nil || p2.Total != 4 || len(p2.Items) != 2 || p2.Items[0].ID != fixtures[1].ID || p2.Items[1].ID != fixtures[0].ID {
		t.Fatalf("page 2 = (%+v, %v)", p2, err)
	}
	// Page 3 past end -> empty slice with Total preserved.
	p3, err := s.Query(ctx, audit.QueryFilter{Page: 3, PageSize: 2})
	if err != nil || p3.Total != 4 || len(p3.Items) != 0 || p3.Items == nil {
		t.Fatalf("page 3 = (%+v, %v)", p3, err)
	}
	// Multi-dimensional filter: action + actor + time window.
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
