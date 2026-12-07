package localrepair

import (
	"context"
	"errors"
	"strings"

	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

type Sink interface{ AddRepair(port.Repair) error }
type Runner struct{}

func Register(out Sink) (runner Runner, err error) {
	action, err := port.NewRepair("fixture.rows", 1, strings.Repeat("b", 64),
		func(p port.Checkpoint) bool { return p.Phase <= 2 },
		func(_ context.Context, p port.Checkpoint, request port.Batch) (port.Checkpoint, bool, error) {
			if request.Limit != 1 || request.Apply {
				return p, false, errors.New("unexpected batch")
			}
			p.Phase++
			p.Checked++
			return p, p.Phase == 2, nil
		})
	if err != nil {
		return runner, err
	}
	return runner, out.AddRepair(action)
}

func (Runner) RunRepairs(ctx context.Context, mode string, actions []port.Repair) ([]port.RepairResult, error) {
	if mode != "verify" || len(actions) != 1 {
		return nil, errors.New("unexpected repair selection")
	}
	r := actions[0]
	p := port.Checkpoint{Owner: r.ID, Version: r.Version}
	for {
		next, done, err := r.Step(ctx, p, port.Batch{Limit: 1})
		if err != nil {
			return nil, err
		}
		if done {
			return []port.RepairResult{{ID: r.ID, Version: r.Version, State: "clean", Checked: next.Checked}}, nil
		}
		p = next
	}
}
