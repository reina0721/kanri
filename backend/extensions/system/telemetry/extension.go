package telemetry

import (
	"context"
	"log/slog"
	"os"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/system/telemetry/internal/logging"
)

func Load(ctx context.Context, section configport.Section) (slog.Level, error) {
	return logging.Level(ctx, section)
}
func Register(level slog.Level) (*slog.Logger, error) {
	return logging.New(os.Stdout, level).Logger(), nil
}
