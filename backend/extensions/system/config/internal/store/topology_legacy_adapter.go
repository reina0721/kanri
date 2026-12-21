package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var _ setup.LegacyConfigAdapter = (*TopologyFileStore)(nil)

func (t *TopologyFileStore) SpecForDatabase(cfg setup.DatabaseConfig) storage.StoreSpec {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	switch mode {
	case setup.DBModeExternal, "mongodb", "mongo":
		opts := map[string]any{
			"uri":      strings.TrimSpace(cfg.URI),
			"database": strings.TrimSpace(cfg.Name),
		}
		if u := strings.TrimSpace(cfg.Username); u != "" {
			opts["username"] = u
		}
		if cfg.Password != "" {
			opts["password"] = cfg.Password
		}
		return storage.StoreSpec{
			Kind:   storage.KindDatastore,
			Driver: "mongodb",
			Config: opts,
		}
	case "postgres", "postgresql":
		return storage.StoreSpec{
			Kind:   storage.KindDatastore,
			Driver: "postgres",
			Config: map[string]any{
				"dsn": strings.TrimSpace(cfg.URI),
			},
		}
	default:
		opts := map[string]any{}
		if p := strings.TrimSpace(cfg.EmbeddedPath); p != "" {
			opts["path"] = p
		}
		return storage.StoreSpec{
			Kind:   storage.KindDatastore,
			Driver: "sqlite",
			Config: opts,
		}
	}
}

func (t *TopologyFileStore) SpecForCache(cfg setup.CacheConfig) storage.StoreSpec {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == setup.CacheModeRemote || mode == "redis" {
		return storage.StoreSpec{
			Kind:   storage.KindCache,
			Driver: "redis",
			Config: map[string]any{
				"addr":      strings.TrimSpace(cfg.Addr),
				"password":  cfg.Password,
				"db":        cfg.DB,
				"keyPrefix": strings.TrimSpace(cfg.KeyPrefix),
			},
		}
	}
	return storage.StoreSpec{
		Kind:   storage.KindCache,
		Driver: "memory",
		Config: map[string]any{},
	}
}

func (t *TopologyFileStore) SpecForObjectStorage(cfg setup.ObjectStorageConfig) storage.StoreSpec {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == setup.StorageDriverS3 {
		return storage.StoreSpec{
			Kind:   storage.KindBlob,
			Driver: "s3",
			Config: map[string]any{
				"bucket":          strings.TrimSpace(cfg.Bucket),
				"region":          strings.TrimSpace(cfg.Region),
				"endpoint":        strings.TrimSpace(cfg.Endpoint),
				"accessKeyId":     strings.TrimSpace(cfg.AccessKeyID),
				"secretAccessKey": cfg.SecretAccessKey,
				"pathStyle":       cfg.PathStyle,
				"publicBaseUrl":   strings.TrimSpace(cfg.PublicBaseURL),
			},
		}
	}
	opts := map[string]any{}
	if root := strings.TrimSpace(cfg.LocalRoot); root != "" {
		opts["root"] = root
	}
	return storage.StoreSpec{
		Kind:   storage.KindBlob,
		Driver: "local",
		Config: opts,
	}
}

func (t *TopologyFileStore) TopologyFromSimpleConfigs(ctx context.Context, dbCfg setup.DatabaseConfig, cacheCfg setup.CacheConfig, storageCfg setup.ObjectStorageConfig) (storage.TopologyDocument, error) {
	td, err := t.DefaultTopology(ctx)
	if err != nil {
		return storage.TopologyDocument{}, err
	}
	dbMode := strings.ToLower(strings.TrimSpace(dbCfg.Mode))
	if dbMode != "" && dbMode != setup.DBModeEmbedded {
		spec := t.SpecForDatabase(dbCfg)
		spec.Label = "Primary Datastore"
		td.Stores["primary-db"] = spec
		td.Roles.Config = "primary-db"
		td.Roles.Data = "primary-db"
		td.Roles.Audit = "primary-db"
		td.Roles.Jobs = "primary-db"
		delete(td.Stores, "sqlite-config")
		delete(td.Stores, "sqlite-data")
		delete(td.Stores, "sqlite-audit")
		delete(td.Stores, "config-sqlite")
		delete(td.Stores, "data-sqlite")
		delete(td.Stores, "audit-sqlite")
	}
	cacheSpec := t.SpecForCache(cacheCfg)
	cacheSpec.Label = "Primary Cache"
	if cacheSpec.Driver != "memory" {
		td.Stores["remote-cache"] = cacheSpec
		td.Roles.Cache = "remote-cache"
		delete(td.Stores, "mem-cache")
	}
	objSpec := t.SpecForObjectStorage(storageCfg)
	objSpec.Label = "Primary Object Storage"
	if objSpec.Driver != "local" {
		td.Stores["remote-blobs"] = objSpec
		td.Roles.Blob = "remote-blobs"
		delete(td.Stores, "local-blobs")
	} else if root, _ := objSpec.Config["root"].(string); root != "" {
		if existing, ok := td.Stores["local-blobs"]; ok {
			existing.Config = map[string]any{"root": root}
			td.Stores["local-blobs"] = existing
		}
	}
	return td, nil
}
