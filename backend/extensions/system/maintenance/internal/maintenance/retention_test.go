package maintenance

import (
	"bytes"
	"context"
	"errors"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"testing"
	"time"
)

func TestRetentionPublishesNoPartialResults(t *testing.T) {
	ctx := t.Context()
	reports := new(Reports)
	for _, id := range []string{"one", "two"} {
		if err := reports.AddReport(port.Retention{ID: id, Version: 1, Count: func(context.Context, time.Time) ([]port.Tally, error) {
			if id == "two" {
				return nil, errors.New("private-input")
			}
			return []port.Tally{{Group: "first", Class: "records", Count: 3}}, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	unit, err := Job(Settings{Mode: "retention"}, nil, new(Inspections), new(Repairs), reports, &buf)
	if err != nil {
		t.Fatal(err)
	}
	err = unit.Start(ctx, nil, nil)
	if err == nil || bytes.Contains(buf.Bytes(), []byte("private-input")) || bytes.Contains(buf.Bytes(), []byte("first")) || !bytes.Contains(buf.Bytes(), []byte(`"failure":"database_or_definition"`)) {
		t.Fatal("partial or unsafe retention report")
	}
}
