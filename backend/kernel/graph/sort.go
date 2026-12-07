package graph

import (
	"container/heap"
	"slices"
)

type ready []string

func (h ready) Len() int { return len(h) }

func (h ready) Less(i, j int) bool { return h[i] < h[j] }

func (h ready) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *ready) Push(v any) { *h = append(*h, v.(string)) }

func (h *ready) Pop() any {
	last := len(*h) - 1
	id := (*h)[last]
	*h = (*h)[:last]
	return id
}

// Sort returns an ID-stable topological order or a concrete labelled cycle.
func Sort(ids []string, edges []Edge) ([]string, error) {
	nodes := slices.Sorted(slices.Values(ids))
	next, degree, err := adjacency(nodes, edges)
	if err != nil {
		return nil, err
	}
	h := ready{}
	for _, id := range nodes {
		if degree[id] == 0 {
			heap.Push(&h, id)
		}
	}
	order := make([]string, 0, len(nodes))
	for h.Len() > 0 {
		id := heap.Pop(&h).(string)
		order = append(order, id)
		for _, a := range next[id] {
			degree[a.to]--
			if degree[a.to] == 0 {
				heap.Push(&h, a.to)
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, cycle(nodes, next, degree)
	}
	return order, nil
}
