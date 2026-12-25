package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	TopologyFileName     = "topology.json"
	ConfigDBFileName     = "config.db"
	DataDBFileName       = "data.db"
	AuditDBFileName      = "audit.db"
	JobsDBFileName       = "jobs.db"
	DefaultConfigStoreID = "sqlite-config"
	DefaultDataStoreID   = "sqlite-data"
	DefaultAuditStoreID  = "sqlite-audit"
	DefaultJobsStoreID   = "sqlite-jobs"
	DefaultCacheStoreID  = "mem-cache"
	DefaultBlobStoreID   = "local-blobs"
	DefaultPubSubStoreID = "mem-pubsub"
)

// TopologyPath returns the canonical <dataDir>/topology.json path.
func TopologyPath(dataDir string) string {
	return filepath.Join(filepath.Clean(dataDir), TopologyFileName)
}

// BuildDefaultTopology returns the clean zero-dependency v2 default topology with
// physically separated SQLite databases for control-plane config, business data, and audit logs.
func BuildDefaultTopology(dataDir string) storage.TopologyDocument {
	dir := filepath.Clean(dataDir)
	return storage.TopologyDocument{
		Version: storage.TopologyVersion,
		Stores: map[string]storage.StoreSpec{
			DefaultConfigStoreID: {
				Kind:   storage.KindDatastore,
				Driver: "sqlite",
				Label:  "Control Plane Config (SQLite)",
				Config: map[string]any{
					"path":          filepath.Join(dir, ConfigDBFileName),
					"busyTimeoutMs": 5000,
				},
			},
			DefaultDataStoreID: {
				Kind:   storage.KindDatastore,
				Driver: "sqlite",
				Label:  "Business Data (SQLite)",
				Config: map[string]any{
					"path":          filepath.Join(dir, DataDBFileName),
					"busyTimeoutMs": 5000,
				},
			},
			DefaultAuditStoreID: {
				Kind:   storage.KindDatastore,
				Driver: "sqlite",
				Label:  "Audit Facts (SQLite)",
				Config: map[string]any{
					"path":          filepath.Join(dir, AuditDBFileName),
					"busyTimeoutMs": 5000,
				},
			},
			DefaultJobsStoreID: {
				Kind:   storage.KindDatastore,
				Driver: "sqlite",
				Label:  "Background Jobs Queue (SQLite)",
				Config: map[string]any{
					"path":          filepath.Join(dir, JobsDBFileName),
					"busyTimeoutMs": 5000,
				},
			},
			DefaultCacheStoreID: {
				Kind:   storage.KindCache,
				Driver: "memory",
				Label:  "In-Process Cache",
				Config: map[string]any{},
			},
			DefaultBlobStoreID: {
				Kind:   storage.KindBlob,
				Driver: "local",
				Label:  "Local Object Storage",
				Config: map[string]any{
					"root": filepath.Join(dir, DefaultBlobsDirName),
				},
			},
			DefaultPubSubStoreID: {
				Kind:   storage.KindPubSub,
				Driver: "memory",
				Label:  "In-Process Event Bus",
				Config: map[string]any{},
			},
		},
		Roles: storage.RoleBindings{
			Config: DefaultConfigStoreID,
			Data:   DefaultDataStoreID,
			Audit:  DefaultAuditStoreID,
			Jobs:   DefaultJobsStoreID,
			Cache:  DefaultCacheStoreID,
			Blob:   DefaultBlobStoreID,
			PubSub: DefaultPubSubStoreID,
		},
		Bindings: map[string]storage.DomainBinding{},
	}
}

// ReadTopologyFile loads and parses <dataDir>/topology.json. Returns (nil, nil) if absent.
func ReadTopologyFile(dataDir string) (*storage.TopologyDocument, error) {
	p := TopologyPath(dataDir)
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read topology.json: %w", err)
	}
	var doc storage.TopologyDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse topology.json: %w", err)
	}
	if doc.Version < storage.TopologyVersion {
		doc.Version = storage.TopologyVersion
	}
	if doc.Bindings == nil {
		doc.Bindings = map[string]storage.DomainBinding{}
	}
	return &doc, nil
}

// FlattenTopology exports minimal process-level keys derived from topology.json (such as signing secret
// and boot readiness markers) without collapsing the multi-store graph into single-DB env vars.
func FlattenTopology(doc *storage.TopologyDocument) map[string]string {
	if doc == nil {
		return nil
	}
	out := map[string]string{
		"KANRI_TOPOLOGY_CONFIGURED": "true",
	}
	if secret := strings.TrimSpace(doc.SigningSecret); secret != "" {
		out["STORAGE_SIGNING_SECRET"] = secret
		out["OBJECT_STORAGE_SIGNING_SECRET"] = secret
	}
	return out
}

// TopologyFileStore implements storage.TopologyStore backed by <dataDir>/topology.json.
type TopologyFileStore struct {
	readEnv func(context.Context) (map[string]string, error)
}

func NewTopologyFileStore(readEnv func(context.Context) (map[string]string, error)) *TopologyFileStore {
	return &TopologyFileStore{readEnv: readEnv}
}

var _ storage.TopologyStore = (*TopologyFileStore)(nil)

func (t *TopologyFileStore) resolveDir(ctx context.Context) string {
	var envMap map[string]string
	if t.readEnv != nil {
		envMap, _ = t.readEnv(ctx)
	}
	return ResolveDataDir(envMap)
}

func (t *TopologyFileStore) DataDir(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return t.resolveDir(ctx), nil
}

func (t *TopologyFileStore) ConfigPath(ctx context.Context) (string, error) {
	dir, err := t.DataDir(ctx)
	if err != nil {
		return "", err
	}
	return TopologyPath(dir), nil
}

func (t *TopologyFileStore) Exists(ctx context.Context) (bool, error) {
	p, err := t.ConfigPath(ctx)
	if err != nil {
		return false, err
	}
	_, statErr := os.Stat(p)
	if statErr == nil {
		return true, nil
	}
	if errors.Is(statErr, os.ErrNotExist) {
		return false, nil
	}
	return false, statErr
}

func (t *TopologyFileStore) DefaultTopology(ctx context.Context) (storage.TopologyDocument, error) {
	dir, err := t.DataDir(ctx)
	if err != nil {
		return storage.TopologyDocument{}, err
	}
	return BuildDefaultTopology(dir), nil
}

func (t *TopologyFileStore) Load(ctx context.Context) (*storage.TopologyDocument, error) {
	dir, err := t.DataDir(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := ReadTopologyFile(dir)
	if err != nil {
		return nil, err
	}
	if doc != nil {
		applyTopologyEnvLocalLocks(doc)
	}
	return doc, nil
}

func (t *TopologyFileStore) Save(ctx context.Context, doc storage.TopologyDocument) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := doc.Validate(); err != nil {
		return err
	}
	dir, err := t.DataDir(ctx)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	doc.Version = storage.TopologyVersion
	if doc.ConfiguredAt == "" {
		doc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	}
	if strings.TrimSpace(doc.SigningSecret) == "" {
		secret, err := setup.GenerateSigningSecret()
		if err != nil {
			return fmt.Errorf("generate signing secret: %w", err)
		}
		doc.SigningSecret = secret
	}
	if doc.Bindings == nil {
		doc.Bindings = map[string]storage.DomainBinding{}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode topology.json: %w", err)
	}
	raw = append(raw, '\n')

	target := TopologyPath(dir)
	tmp, err := os.CreateTemp(dir, ".topology-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temporary topology file: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			// Best-effort cleanup of uncommitted temp file; atomic rename did not occur.
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		// Best-effort close on write failure; primary chmod error is returned and temp file is removed.
		_ = tmp.Close()
		return fmt.Errorf("chmod topology.json: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		// Best-effort close on write failure; primary write error is returned and temp file is removed.
		_ = tmp.Close()
		return fmt.Errorf("write topology.json: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		// Best-effort close on sync failure; primary sync error is returned and temp file is removed.
		_ = tmp.Close()
		return fmt.Errorf("sync topology.json: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close topology.json: %w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("commit topology.json: %w", err)
	}
	committed = true
	return nil
}

func (t *TopologyFileStore) Rollback(ctx context.Context) error {
	p, err := t.ConfigPath(ctx)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (t *TopologyFileStore) EnvOverrides(ctx context.Context) []string {
	var overrides []string
	for _, key := range []string{"KANRI_TOPOLOGY_LOCKED", "KANRI_TOPOLOGY_LOCAL_KEYS", "KANRI_DATA_DIR"} {
		if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
			overrides = append(overrides, key)
		}
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "KANRI_STORE_") && strings.TrimSpace(v) != "" {
			overrides = append(overrides, k)
		}
	}
	slices.Sort(overrides)
	return overrides
}

func applyTopologyEnvLocalLocks(doc *storage.TopologyDocument) {
	if doc == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("KANRI_TOPOLOGY_LOCKED")), "true") {
		if !slices.Contains(doc.LocalKeys, "*") {
			doc.LocalKeys = append(doc.LocalKeys, "*")
		}
	}
	if raw := strings.TrimSpace(os.Getenv("KANRI_TOPOLOGY_LOCAL_KEYS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			p := strings.TrimSpace(part)
			if p != "" && !slices.Contains(doc.LocalKeys, p) {
				doc.LocalKeys = append(doc.LocalKeys, p)
			}
		}
	}
}
