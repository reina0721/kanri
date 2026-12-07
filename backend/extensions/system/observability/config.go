package observability

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/system/observability/internal/tracing"
)

type Settings = tracing.Settings

func Load(ctx context.Context, section config.Section) (Settings, error) {
	return tracing.Load(ctx, section)
}
