package report

import (
	"context"
	"errors"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Output struct{}

func Register() (*Output, error) { return &Output{}, nil }
func (*Output) Record(ctx context.Context, result string, valid bool) error {
	info, ok := operation.From(ctx)
	if !ok || info.Name != "verify" {
		return errors.New("lost report operation")
	}
	trace.Write(trace.Event{Kind: "result", Owner: info.Owner, Detail: result, Valid: valid})
	return nil
}
