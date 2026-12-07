package memory

import (
	"context"
	"errors"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Source struct{}

func Register() (*Source, error) { return &Source{}, nil }
func (*Source) Next(ctx context.Context) ([]byte, error) {
	info, ok := operation.From(ctx)
	if !ok {
		return nil, errors.New("missing memory input operation")
	}
	trace.Emit("read", info.Owner, info.Name)
	return []byte("portable task"), nil
}
