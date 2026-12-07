package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/config/internal/source"
	configstore "github.com/reina0721/kanri/backend/extensions/system/config/internal/store"
)

// Source samples the environment, .env, persisted config.json, and safe local dev defaults once
// and returns only the selected owners' keys.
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

// RegisterSetupStore provides the local config.json persistence port for Setup Mode.
func RegisterSetupStore() (store setup.ConfigStore, err error) {
	return configstore.NewFileStore(source.Read), nil
}

// RegisterTopologyStore provides the local topology.json (v2) multi-store persistence port.
func RegisterTopologyStore() (store storage.TopologyStore, err error) {
	return configstore.NewTopologyFileStore(source.Read), nil
}
