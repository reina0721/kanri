package config

import (
	"context"
	"io"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/system/config/internal/envelope"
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

type EnvelopeSettings = envelope.Settings

func LoadEnvelope(ctx context.Context, s configport.Section) (EnvelopeSettings, error) {
	return envelope.Load(ctx, s)
}

type EnvelopeInputs struct {
	Settings EnvelopeSettings
	Random   io.Reader
}

// RegisterEnvelope provides the process-wide AES-256-GCM envelope encryption keyring ("secrets.envelope@1").
func RegisterEnvelope(in EnvelopeInputs) (cipher secrets.EnvelopeCipher, err error) {
	return envelope.Build(in.Settings, in.Random)
}
