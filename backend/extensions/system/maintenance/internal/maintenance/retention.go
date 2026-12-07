package maintenance

import (
	"context"
	"errors"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"time"
)

type Reports struct{ catalog[port.Retention] }

func (*Reports) Identity(r port.Retention) string { return r.ID }
func (s *Reports) AddReport(r port.Retention) error {
	if !r.Valid() {
		return errors.New("invalid retention report")
	}
	return s.add(r.ID, r)
}

type count struct {
	Owner string `json:"owner"`
	View  string `json:"view"`
	Class string `json:"class"`
	Count int64  `json:"count"`
}

func retention(ctx context.Context, reports []port.Retention, asOf time.Time) ([]count, error) {
	out := []count{}
	for _, r := range reports {
		rows, err := r.Count(ctx, asOf)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if !row.Valid() {
				return nil, errors.New("invalid retention observation")
			}
			out = append(out, count{r.ID, row.Group, row.Class, row.Count})
		}
	}
	return out, nil
}
