package hub

import (
	"context"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/api"
)

// Settings configures platform/realtimehub limits.
type Settings struct {
	MaxConnsPerAccount int
}

// LoadSettings reads realtime hub limits from the declared configuration section.
func LoadSettings(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	s := Settings{MaxConnsPerAccount: api.DefaultMaxConnsPerAccount}
	if section == nil {
		return s, nil
	}
	raw, ok := section.Lookup("REALTIME_MAX_CONNS_PER_ACCOUNT")
	if !ok || strings.TrimSpace(raw) == "" {
		return s, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 || n > 10000 {
		return Settings{}, &config.FieldError{Field: "REALTIME_MAX_CONNS_PER_ACCOUNT"}
	}
	s.MaxConnsPerAccount = n
	return s, nil
}
