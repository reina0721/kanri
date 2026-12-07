package httpapi

import (
	"context"
	"errors"

	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func toSetupProbe(driver string, res storage.ProbeResult) setupport.ProbeResult {
	var details map[string]any
	if res.EngineVersion != "" || driver != "" {
		details = map[string]any{}
		if driver != "" {
			details["driver"] = driver
		}
		if res.EngineVersion != "" {
			details["engineVersion"] = res.EngineVersion
		}
	}
	return setupport.ProbeResult{
		OK:        res.OK,
		Code:      res.Code,
		Message:   res.Message,
		LatencyMs: res.LatencyMs,
		Details:   details,
	}
}

func probeDatabase(ctx context.Context, tester setupport.DatabaseTester, catalog storage.DriverCatalog, topoStore storage.TopologyStore, cfg setupport.DatabaseConfig) setupport.ProbeResult {
	if tester != nil {
		return tester.TestDatabase(ctx, cfg)
	}
	adapter, ok := topoStore.(setupport.LegacyConfigAdapter)
	if catalog == nil || !ok {
		return setupport.ProbeResult{OK: false, Code: "probe.unavailable"}
	}
	spec := adapter.SpecForDatabase(cfg)
	dataDir := resolveDataDir(ctx, topoStore)
	return toSetupProbe(spec.Driver, catalog.Probe(ctx, spec, storage.OpenOptions{DataDir: dataDir}))
}

func probeCache(ctx context.Context, tester setupport.CacheTester, catalog storage.DriverCatalog, topoStore storage.TopologyStore, cfg setupport.CacheConfig) setupport.ProbeResult {
	if tester != nil {
		return tester.TestCache(ctx, cfg)
	}
	adapter, ok := topoStore.(setupport.LegacyConfigAdapter)
	if catalog == nil || !ok {
		return setupport.ProbeResult{OK: false, Code: "probe.unavailable"}
	}
	spec := adapter.SpecForCache(cfg)
	dataDir := resolveDataDir(ctx, topoStore)
	return toSetupProbe(spec.Driver, catalog.Probe(ctx, spec, storage.OpenOptions{DataDir: dataDir}))
}

func probeObjectStorage(ctx context.Context, tester setupport.StorageTester, catalog storage.DriverCatalog, topoStore storage.TopologyStore, cfg setupport.ObjectStorageConfig) setupport.ProbeResult {
	if tester != nil {
		return tester.TestStorage(ctx, cfg)
	}
	adapter, ok := topoStore.(setupport.LegacyConfigAdapter)
	if catalog == nil || !ok {
		return setupport.ProbeResult{OK: false, Code: "probe.unavailable"}
	}
	spec := adapter.SpecForObjectStorage(cfg)
	dataDir := resolveDataDir(ctx, topoStore)
	return toSetupProbe(spec.Driver, catalog.Probe(ctx, spec, storage.OpenOptions{DataDir: dataDir}))
}

func resolveDataDir(ctx context.Context, topoStore storage.TopologyStore) string {
	if topoStore == nil {
		return ""
	}
	dir, _ := topoStore.DataDir(ctx)
	return dir
}

func buildTopologyFromSimpleConfigs(ctx context.Context, topoStore storage.TopologyStore, dbCfg setupport.DatabaseConfig, cacheCfg setupport.CacheConfig, storageCfg setupport.ObjectStorageConfig) (storage.TopologyDocument, error) {
	adapter, ok := topoStore.(setupport.LegacyConfigAdapter)
	if !ok {
		return storage.TopologyDocument{}, errors.New("topology adapter unavailable")
	}
	return adapter.TopologyFromSimpleConfigs(ctx, dbCfg, cacheCfg, storageCfg)
}
