package memorycheck

import (
	"context"
	"strings"
)

type Input interface {
	Next(context.Context) ([]byte, error)
}
type Report interface {
	Record(context.Context, string, bool) error
}
type Verifier struct {
	input  Input
	report Report
}

func Register(input Input, report Report) (*Verifier, error) { return &Verifier{input, report}, nil }
func (v *Verifier) Check(ctx context.Context) error {
	in, err := v.input.Next(ctx)
	if err != nil {
		return err
	}
	return v.report.Record(ctx, strings.ToUpper(string(in)), true)
}
