// Package graph validates labelled precedence edges between execution units.
package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Edge orders From before To. Reason identifies the declaration that introduced it.
type Edge struct{ From, To, Reason string }

type arc struct {
	to      string
	reasons []string
}

func adjacency(ids []string, edges []Edge) (map[string][]arc, map[string]int, error) {
	next := make(map[string][]arc, len(ids))
	degree := make(map[string]int, len(ids))
	for i, id := range ids {
		if strings.TrimSpace(id) == "" {
			return nil, nil, fmt.Errorf("graph: empty node ID")
		}
		if i > 0 && id == ids[i-1] {
			return nil, nil, fmt.Errorf("graph: duplicate node %q", id)
		}
		degree[id] = 0
	}
	es := slices.Clone(edges)
	slices.SortFunc(es, func(a, b Edge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Reason, b.Reason))
	})
	for _, e := range es {
		if _, ok := degree[e.From]; !ok {
			return nil, nil, fmt.Errorf("graph: missing predecessor %q for %q (%s)", e.From, e.To, e.Reason)
		}
		if _, ok := degree[e.To]; !ok {
			return nil, nil, fmt.Errorf("graph: missing successor %q of %q (%s)", e.To, e.From, e.Reason)
		}
		if strings.TrimSpace(e.Reason) == "" {
			return nil, nil, fmt.Errorf("graph: edge %q -> %q missing reason", e.From, e.To)
		}
		list := next[e.From]
		if n := len(list); n > 0 && list[n-1].to == e.To {
			reasons := list[n-1].reasons
			if reasons[len(reasons)-1] != e.Reason {
				list[n-1].reasons = append(reasons, e.Reason)
			}
			continue
		}
		next[e.From] = append(list, arc{e.To, []string{e.Reason}})
		degree[e.To]++
	}
	return next, degree, nil
}
