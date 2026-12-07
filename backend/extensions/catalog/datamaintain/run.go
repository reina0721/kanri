package datamaintain

import (
	"context"
	"io"

	"github.com/reina0721/kanri/backend/extensions/assemble"
)

// Run executes the selected maintenance work and drains its owned resources.
func Run(ctx context.Context, diagnostics io.Writer) error {
	return assemble.RunOnce(ctx, Catalog(), diagnostics)
}
