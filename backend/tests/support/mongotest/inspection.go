package mongotest

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type IndexPlan = struct {
	ID, Collection string
	Keys           bson.D
	Fields         []string
	Unique, Legacy bool
}

// IndexProbe records the plan supplied by one leaf to the native maintenance reader.
type IndexProbe struct {
	ctx   context.Context
	plans []IndexPlan
	fail  error
}

func (p *IndexProbe) InspectMongo(ctx context.Context, plans []IndexPlan) ([]maintenance.Finding, error) {
	p.ctx, p.plans = ctx, plans
	return []maintenance.Finding{{ID: "fixture", Class: "index", Count: 1}}, p.fail
}

func (p *IndexProbe) Check(t *testing.T, action maintenance.Inspection, owner, id, collection string, unique, legacy bool, keys ...string) {
	t.Helper()
	if !action.Valid() || action.ID != owner || action.Version != 1 || p.ctx != nil {
		t.Fatalf("inspection registration %s version %d, eager read %v", action.ID, action.Version, p.ctx != nil)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result, err := action.Inspect(ctx)
	if err != nil || p.ctx != ctx || len(result) != 1 || result[0].ID != "fixture" {
		t.Fatalf("inspection result %v, %v", result, err)
	}
	found := 0
	for _, plan := range p.plans {
		if plan.ID != id {
			continue
		}
		found++
		var actual []string
		for _, element := range plan.Keys {
			key := element.Key
			switch element.Value {
			case -1:
				key = "-" + key
			case 1:
				key = "+" + key
			case 0:
			default:
				t.Fatalf("unsupported native index direction for %s: %v", key, element.Value)
			}
			actual = append(actual, key)
		}
		if plan.Collection != collection || plan.Unique != unique || plan.Legacy != legacy || !slices.Equal(actual, keys) {
			t.Fatalf("plan %s: %+v", id, plan)
		}
	}
	if found != 1 {
		t.Fatalf("found %d declarations of %s", found, id)
	}
	p.fail = errors.New("reader unavailable")
	if _, err := action.Inspect(ctx); !errors.Is(err, p.fail) {
		t.Fatalf("reader failure: %v", err)
	}
}
