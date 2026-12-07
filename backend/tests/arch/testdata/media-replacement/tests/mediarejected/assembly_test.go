package mediarejected_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/extensions/catalog/videoindexworker"
)

func TestMissingProjectionStopsBeforeConfiguration(t *testing.T) {
	for _, catalog := range []assemble.Catalog{serverfull.Catalog(), videoindexworker.Catalog()} {
		calls := 0
		_, err := assemble.Build(t.Context(), catalog, func(context.Context, []string) (map[string]string, error) { calls++; return nil, nil })
		if err == nil || calls != 0 {
			t.Fatalf("missing projection accepted or configuration read: %v, reads=%d", err, calls)
		}
	}
}
