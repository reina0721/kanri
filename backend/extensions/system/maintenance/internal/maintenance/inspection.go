package maintenance

import (
	"cmp"
	"context"
	"errors"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"slices"
	"strings"
)

type finding struct {
	ID    string `json:"id"`
	Class string `json:"class"`
	Field string `json:"field,omitempty"`
	Type  string `json:"type,omitempty"`
	Count int64  `json:"count"`
}

func inspect(ctx context.Context, actions []port.Inspection) ([]finding, error) {
	out := []finding{}
	for _, action := range actions {
		facts, err := action.Inspect(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range facts {
			if !f.Valid() || !strings.HasPrefix(f.ID, action.ID+".") {
				return nil, errors.New("invalid inspection observation")
			}
			out = append(out, finding{f.ID, f.Class, f.Dimension, f.Representation, f.Count})
		}
	}
	slices.SortFunc(out, func(a, b finding) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Class, b.Class), cmp.Compare(a.Field, b.Field), cmp.Compare(a.Type, b.Type))
	})
	return out, nil
}
