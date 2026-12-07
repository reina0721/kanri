package config

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/system/config/internal/source"
)

// Source samples the environment once and returns only the selected owners' keys.
func Source(ctx context.Context, keys []string) (map[string]string, error) {
	values, err := source.Read(ctx)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := values[k]; ok {
			selected[k] = v
		}
	}
	return selected, nil
}

func Register() error { return nil }
