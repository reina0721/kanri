package store

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
)

// IngestionGates collects passive-slot blobs.ingestion-gates@1 security/content scanners.
type IngestionGates struct {
	mu    sync.RWMutex
	seen  map[string]struct{}
	gates []ingestion.Gate
}

func NewIngestionGates() *IngestionGates {
	return &IngestionGates{seen: make(map[string]struct{})}
}

func IngestionGateID(g ingestion.Gate) string {
	if g == nil {
		return ""
	}
	return g.Name()
}

func (*IngestionGates) IngestionGateID(g ingestion.Gate) string {
	return IngestionGateID(g)
}

func (r *IngestionGates) AddIngestionGate(g ingestion.Gate) error {
	if g == nil || strings.TrimSpace(g.Name()) == "" {
		return errors.New("ingestion gate requires non-empty Name")
	}
	id := strings.TrimSpace(g.Name())
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.seen[id]; ok {
		return nil
	}
	r.seen[id] = struct{}{}
	r.gates = append(r.gates, g)
	return nil
}

func (r *IngestionGates) HasGates() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.gates) > 0
}

func actionSeverity(a ingestion.Action) int {
	switch a {
	case ingestion.ActionBlock:
		return 3
	case ingestion.ActionQuarantine:
		return 2
	case ingestion.ActionAlert:
		return 1
	default:
		return 0
	}
}

func (r *IngestionGates) Evaluate(ctx context.Context, in ingestion.Input) (ingestion.Verdict, error) {
	if r == nil {
		return ingestion.Verdict{Action: ingestion.ActionAllow}, nil
	}
	r.mu.RLock()
	gates := append([]ingestion.Gate(nil), r.gates...)
	r.mu.RUnlock()

	combined := ingestion.Verdict{Action: ingestion.ActionAllow}
	for _, g := range gates {
		v, err := g.Inspect(ctx, in)
		if err != nil {
			return ingestion.Verdict{Action: ingestion.ActionBlock, GateName: g.Name(), Reason: "ingestion_gate_error"}, err
		}
		combined.Findings = append(combined.Findings, v.Findings...)
		if actionSeverity(v.Action) > actionSeverity(combined.Action) {
			combined.Action = v.Action
			combined.GateName = v.GateName
			if v.Reason != "" {
				combined.Reason = v.Reason
			}
		}
	}
	return combined, nil
}
