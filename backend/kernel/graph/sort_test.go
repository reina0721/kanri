package graph_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/graph"
)

func TestStableDependencies(t *testing.T) {
	ids := []string{"last", "x", "a", "b"}
	edges := []graph.Edge{{"a", "b", "needs:v"}, {"a", "b", "after"}, {"b", "last", "ready"}, {"a", "b", "needs:v"}}
	for range 2 {
		order, err := graph.Sort(ids, edges)
		if err != nil || !slices.Equal(order, []string{"a", "b", "last", "x"}) {
			t.Fatalf("order %v: %v", order, err)
		}
		slices.Reverse(ids)
		slices.Reverse(edges)
	}
	if plan, err := graph.Sort(nil, nil); err != nil || len(plan) != 0 {
		t.Fatalf("empty graph: %v, %v", plan, err)
	}
}

func TestClosedCycleReasonsExcludeDownstream(t *testing.T) {
	ids := []string{"a", "b", "c", "blocked"}
	edges := []graph.Edge{{"a", "c", "input"}, {"c", "a", "after"}, {"a", "c", "needs"}, {"c", "blocked", "later"}}
	_, first := graph.Sort(ids, edges)
	slices.Reverse(ids)
	slices.Reverse(edges)
	_, reverse := graph.Sort(ids, edges)
	if first == nil || reverse == nil || first.Error() != reverse.Error() || !strings.Contains(first.Error(), "a -[input, needs]-> c -[after]-> a") || strings.Contains(first.Error(), "blocked") {
		t.Fatalf("cycles %v / %v", first, reverse)
	}
}

func TestInvalidGraphs(t *testing.T) {
	for _, tt := range []struct {
		name  string
		ids   []string
		edges []graph.Edge
		want  string
	}{
		{"empty", []string{" "}, nil, "empty"}, {"duplicate", []string{"a", "a"}, nil, "duplicate"},
		{"missing", []string{"a"}, []graph.Edge{{"b", "a", "requires:x"}}, "missing predecessor"},
		{"missing-target", []string{"a"}, []graph.Edge{{"a", "b", "after"}}, "missing successor"},
		{"unlabelled", []string{"a", "b"}, []graph.Edge{{"a", "b", ""}}, "reason"},
		{"self", []string{"a"}, []graph.Edge{{"a", "a", "provider"}}, "a -[provider]-> a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := graph.Sort(tt.ids, tt.edges); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
