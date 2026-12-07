package maintenance

import (
	"bytes"
	"context"
	"strings"
	"testing"

	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
)

type selectedRepairRunner func(context.Context, string, []port.Repair) ([]port.RepairResult, error)

func (run selectedRepairRunner) RunRepairs(ctx context.Context, mode string, jobs []port.Repair) ([]port.RepairResult, error) {
	return run(ctx, mode, jobs)
}

func TestRepairJobUsesOnlySelectedActionsAndRunner(t *testing.T) {
	repairs := new(Repairs)
	for _, id := range []string{"road.rows", "town.rows"} {
		action, err := port.NewRepair(id, 1, strings.Repeat("a", 64), func(port.Checkpoint) bool { return true }, func(_ context.Context, p port.Checkpoint, _ port.Batch) (port.Checkpoint, bool, error) {
			p.Checked++
			return p, true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := repairs.AddRepair(action); err != nil {
			t.Fatal(err)
		}
	}
	run := selectedRepairRunner(func(ctx context.Context, mode string, actions []port.Repair) ([]port.RepairResult, error) {
		if len(actions) != 1 || actions[0].ID != "town.rows" || mode != "verify" {
			t.Fatalf("invalid selection %s %v", mode, actions)
		}
		r := actions[0]
		p, done, err := r.Step(ctx, port.Checkpoint{Owner: r.ID, Version: r.Version}, port.Batch{Limit: 1})
		if err != nil || !done {
			t.Fatalf("owner returned %+v %v", p, err)
		}
		return []port.RepairResult{{ID: r.ID, Version: r.Version, State: "clean", Checked: p.Checked}}, nil
	})
	var output bytes.Buffer
	job, err := Job(Settings{Mode: "verify", Repair: "town.rows"}, run, new(Inspections), repairs, new(Reports), &output)
	if err != nil {
		t.Fatal(err)
	}
	if err = job.Start(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	const want = "{\"mode\":\"verify\",\"repairs\":[{\"id\":\"town.rows\",\"version\":1,\"state\":\"clean\",\"checked\":1,\"pending\":0,\"changed\":0,\"invalid\":0}]}\n"
	if output.String() != want {
		t.Fatalf("repair command bytes %q, want %q", output.String(), want)
	}
}
