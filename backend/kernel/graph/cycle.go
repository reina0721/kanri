package graph

import (
	"fmt"
	"strings"
)

func cycle(ids []string, next map[string][]arc, remaining map[string]int) error {
	color := map[string]uint8{}
	parent := map[string]Edge{}
	var visit func(string) string
	visit = func(id string) string {
		color[id] = 1
		for _, a := range next[id] {
			if remaining[a.to] == 0 {
				continue
			}
			edge := Edge{id, a.to, strings.Join(a.reasons, ", ")}
			switch color[a.to] {
			case 0:
				parent[a.to] = edge
				if path := visit(a.to); path != "" {
					return path
				}
			case 1:
				back := []Edge{edge}
				for u := id; u != a.to; {
					e := parent[u]
					back = append(back, e)
					u = e.From
				}
				var b strings.Builder
				b.WriteString(a.to)
				for i := len(back) - 1; i >= 0; i-- {
					fmt.Fprintf(&b, " -[%s]-> %s", back[i].Reason, back[i].To)
				}
				return b.String()
			}
		}
		color[id] = 2
		return ""
	}
	for _, id := range ids {
		if remaining[id] > 0 && color[id] == 0 {
			if path := visit(id); path != "" {
				return fmt.Errorf("graph: cycle %s", path)
			}
		}
	}
	panic("graph: unresolved subgraph without cycle")
}
