package source

import (
	"context"
	"errors"
	"maps"
	"os"
	"runtime"
	"strings"

	"github.com/joho/godotenv"
	"github.com/reina0721/kanri/backend/extensions/system/config/internal/store"
)

// Read loads layered configuration with precedence:
// os.Environ() > .env > <dataDir>/config.json > local dev safe defaults.
func Read(ctx context.Context) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dotenv, err := godotenv.Read(".env")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("unable to read .env")
	}

	// Resolve KANRI_DATA_DIR using env > .env > default ./.data.
	preMerged := merge(maps.Clone(dotenv), os.Environ(), runtime.GOOS == "windows")
	dataDir := store.ResolveDataDir(preMerged)

	doc, err := store.ReadConfigFile(dataDir)
	if err != nil {
		return nil, err
	}
	topoDoc, err := store.ReadTopologyFile(dataDir)
	if err != nil {
		return nil, err
	}

	base := make(map[string]string)
	// Layer 1: safe local dev defaults (only when SERVER_ENV is empty or "dev").
	serverEnv := strings.ToLower(strings.TrimSpace(preMerged["SERVER_ENV"]))
	if serverEnv == "" || serverEnv == "dev" {
		defaults := store.BuildDefaults(dataDir, preMerged["KANRI_CONSOLE_URL"])
		base["SERVER_HOST"] = "127.0.0.1"
		base["SERVER_PORT"] = "30000"
		base["SERVER_TLS_MODE"] = "proxy"
		base["OBJECT_STORAGE_DRIVER"] = defaults.StorageDriver
		base["OBJECT_STORAGE_LOCAL_ROOT"] = defaults.LocalRoot
	}
	// Layer 2: persisted config.json / topology.json written by Setup Wizard or Storage Topology UI.
	if doc != nil {
		maps.Copy(base, store.Flatten(doc, dataDir))
	}
	if topoDoc != nil {
		maps.Copy(base, store.FlattenTopology(topoDoc))
	}
	// Layer 3: .env overrides config.json and defaults.
	if dotenv != nil {
		maps.Copy(base, dotenv)
	}
	// Layer 4: process environment overrides everything (including explicit empty values).
	return merge(base, os.Environ(), runtime.GOOS == "windows"), nil
}
