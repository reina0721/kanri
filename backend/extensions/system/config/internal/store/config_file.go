package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
)

const (
	DefaultDataDirName    = ".data"
	ConfigFileName        = "config.json"
	EmbeddedDBFileName    = "kanri.embedded.db"
	DefaultBlobsDirName   = "blobs"
	DefaultDBName         = "kanri"
	DefaultConsoleURLHint = "http://localhost:5174/setup"
)

// ResolveDataDir resolves the local state directory from KANRI_DATA_DIR or defaults to ./.data.
func ResolveDataDir(env map[string]string) string {
	if env != nil {
		if v := strings.TrimSpace(env["KANRI_DATA_DIR"]); v != "" {
			return filepath.Clean(v)
		}
	}
	if v := strings.TrimSpace(os.Getenv("KANRI_DATA_DIR")); v != "" {
		return filepath.Clean(v)
	}
	return DefaultDataDirName
}

// ConfigPath returns the canonical config.json path under dataDir.
func ConfigPath(dataDir string) string {
	return filepath.Join(filepath.Clean(dataDir), ConfigFileName)
}

// BuildDefaults computes safe default local paths under dataDir.
func BuildDefaults(dataDir string, consoleURLHint string) setup.Defaults {
	dir := filepath.Clean(dataDir)
	hint := strings.TrimSpace(consoleURLHint)
	if hint == "" {
		hint = DefaultConsoleURLHint
	}
	return setup.Defaults{
		DataDir:        dir,
		ConfigPath:     ConfigPath(dir),
		DBMode:         setup.DBModeEmbedded,
		EmbeddedPath:   filepath.Join(dir, EmbeddedDBFileName),
		DBName:         DefaultDBName,
		CacheMode:      setup.CacheModeMemory,
		StorageDriver:  setup.StorageDriverLocal,
		LocalRoot:      filepath.Join(dir, DefaultBlobsDirName),
		ConsoleURLHint: hint,
	}
}

// ReadConfigFile reads and validates <dataDir>/config.json. Returns (nil, nil) if absent.
func ReadConfigFile(dataDir string) (*setup.ConfigDocument, error) {
	p := ConfigPath(dataDir)
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, errors.New("unable to read local config.json")
	}
	var doc setup.ConfigDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("invalid local config.json")
	}
	if doc.Version < 1 {
		doc.Version = 1
	}
	return &doc, nil
}

// Flatten converts a persisted ConfigDocument into canonical Kanri configuration keys.
func Flatten(doc *setup.ConfigDocument, dataDir string) map[string]string {
	if doc == nil {
		return nil
	}
	defaults := BuildDefaults(dataDir, "")
	out := make(map[string]string, 24)

	dbMode := strings.ToLower(strings.TrimSpace(doc.Database.Mode))
	if dbMode == "" {
		if strings.TrimSpace(doc.Database.URI) != "" {
			dbMode = "mongodb"
		} else {
			dbMode = setup.DBModeEmbedded
		}
	}
	if dbMode == setup.DBModeExternal {
		dbMode = "mongodb"
	}
	out["DATABASE_MODE"] = dbMode
	dbName := strings.TrimSpace(doc.Database.Name)
	if dbName == "" {
		dbName = defaults.DBName
	}
	out["DATABASE_NAME"] = dbName

	if dbMode == setup.DBModeEmbedded {
		embPath := strings.TrimSpace(doc.Database.EmbeddedPath)
		if embPath == "" {
			embPath = defaults.EmbeddedPath
		}
		out["DATABASE_EMBEDDED_PATH"] = filepath.Clean(embPath)
	} else {
		if v := strings.TrimSpace(doc.Database.URI); v != "" {
			out["DATABASE_URI"] = v
		}
		if v := strings.TrimSpace(doc.Database.Username); v != "" {
			out["DATABASE_USERNAME"] = v
		}
		if v := doc.Database.Password; v != "" {
			out["DATABASE_PASSWORD"] = v
		}
		if v := strings.TrimSpace(doc.Database.TLSCABase64); v != "" {
			out["DATABASE_TLS_CA_BASE64"] = v
		}
		if v := strings.TrimSpace(doc.Database.TLSCertBase64); v != "" {
			out["DATABASE_TLS_CERT_BASE64"] = v
		}
		if v := strings.TrimSpace(doc.Database.TLSKeyBase64); v != "" {
			out["DATABASE_TLS_KEY_BASE64"] = v
		}
	}

	cacheMode := strings.ToLower(strings.TrimSpace(doc.Cache.Mode))
	if (cacheMode == setup.CacheModeRemote || cacheMode == "redis") && strings.TrimSpace(doc.Cache.Addr) != "" {
		addr := strings.TrimSpace(doc.Cache.Addr)
		out["CACHESTORE_ADDR"] = addr
		out["RATESTORE_ADDR"] = addr
		if doc.Cache.Password != "" {
			out["CACHESTORE_PASSWORD"] = doc.Cache.Password
			out["RATESTORE_PASSWORD"] = doc.Cache.Password
		}
		if doc.Cache.DB > 0 {
			dbStr := strconv.Itoa(doc.Cache.DB)
			out["CACHESTORE_DB"] = dbStr
			out["RATESTORE_DB"] = dbStr
		}
		if v := strings.TrimSpace(doc.Cache.KeyPrefix); v != "" {
			out["CACHESTORE_KEY_PREFIX"] = v
		}
	}

	driver := strings.ToLower(strings.TrimSpace(doc.ObjectStorage.Driver))
	if driver == "" {
		driver = setup.StorageDriverLocal
	}
	out["OBJECT_STORAGE_DRIVER"] = driver
	if driver == setup.StorageDriverLocal {
		localRoot := strings.TrimSpace(doc.ObjectStorage.LocalRoot)
		if localRoot == "" {
			localRoot = defaults.LocalRoot
		}
		out["OBJECT_STORAGE_LOCAL_ROOT"] = filepath.Clean(localRoot)
	} else {
		if v := strings.TrimSpace(doc.ObjectStorage.Endpoint); v != "" {
			out["OBJECT_STORAGE_ENDPOINT"] = v
		}
		if v := strings.TrimSpace(doc.ObjectStorage.Bucket); v != "" {
			out["OBJECT_STORAGE_BUCKET"] = v
		}
		if v := strings.TrimSpace(doc.ObjectStorage.Region); v != "" {
			out["OBJECT_STORAGE_REGION"] = v
		}
		if v := strings.TrimSpace(doc.ObjectStorage.AccessKeyID); v != "" {
			out["OBJECT_STORAGE_ACCESS_KEY_ID"] = v
		}
		if v := doc.ObjectStorage.SecretAccessKey; v != "" {
			out["OBJECT_STORAGE_SECRET_ACCESS_KEY"] = v
		}
		if doc.ObjectStorage.PathStyle {
			out["OBJECT_STORAGE_PATH_STYLE"] = "true"
		}
	}
	if v := strings.TrimSpace(doc.ObjectStorage.PublicBaseURL); v != "" {
		out["OBJECT_STORAGE_PUBLIC_BASE_URL"] = v
	}

	if v := strings.TrimSpace(doc.SigningSecret); v != "" {
		out["STORAGE_SIGNING_SECRET"] = v
		out["OBJECT_STORAGE_SIGNING_SECRET"] = v
	}
	return out
}

// FileStore implements setup.ConfigStore backed by <dataDir>/config.json.
type FileStore struct {
	readEnv func(context.Context) (map[string]string, error)
}

func NewFileStore(readEnv func(context.Context) (map[string]string, error)) *FileStore {
	return &FileStore{readEnv: readEnv}
}

func (f *FileStore) Defaults(ctx context.Context) (setup.Defaults, error) {
	if err := ctx.Err(); err != nil {
		return setup.Defaults{}, err
	}
	envMap, _ := f.readEnv(ctx)
	dir := ResolveDataDir(envMap)
	hint := ""
	if envMap != nil {
		hint = envMap["KANRI_CONSOLE_URL"]
	}
	return BuildDefaults(dir, hint), nil
}

func (f *FileStore) Summary(ctx context.Context) (setup.RuntimeSummary, error) {
	if err := ctx.Err(); err != nil {
		return setup.RuntimeSummary{}, err
	}
	envMap, err := f.readEnv(ctx)
	if err != nil {
		return setup.RuntimeSummary{}, err
	}
	dir := ResolveDataDir(envMap)
	defaults := BuildDefaults(dir, envMap["KANRI_CONSOLE_URL"])
	doc, err := ReadConfigFile(dir)
	if err != nil {
		return setup.RuntimeSummary{}, err
	}
	topoDoc, err := ReadTopologyFile(dir)
	if err != nil {
		return setup.RuntimeSummary{}, err
	}
	if topoDoc != nil {
		dbDriver := "sqlite"
		if st, ok := topoDoc.Stores[topoDoc.Roles.Data]; ok && st.Driver != "" {
			dbDriver = st.Driver
		}
		cacheDriver := "memory"
		if st, ok := topoDoc.Stores[topoDoc.Roles.Cache]; ok && st.Driver != "" {
			cacheDriver = st.Driver
		}
		blobDriver := "local"
		if st, ok := topoDoc.Stores[topoDoc.Roles.Blob]; ok && st.Driver != "" {
			blobDriver = st.Driver
		}
		rolesCopy := topoDoc.Roles
		return setup.RuntimeSummary{
			Configured:    true,
			Mode:          setup.ModeRunning,
			DBMode:        dbDriver,
			CacheMode:     cacheDriver,
			StorageDriver: blobDriver,
			ConfiguredAt:  topoDoc.ConfiguredAt,
			StoreCount:    len(topoDoc.Stores),
			Roles:         &rolesCopy,
		}, nil
	}

	hasEnvDB := strings.TrimSpace(envMap["DATABASE_URI"]) != "" || strings.TrimSpace(envMap["DATABASE_MODE"]) != "" || strings.EqualFold(strings.TrimSpace(envMap["KANRI_TOPOLOGY_CONFIGURED"]), "true")
	configured := doc != nil || hasEnvDB
	if !configured {
		return setup.RuntimeSummary{
			Configured: false,
			Mode:       setup.ModeSetup,
			Defaults:   &defaults,
		}, nil
	}

	dbMode := strings.ToLower(strings.TrimSpace(envMap["DATABASE_MODE"]))
	if dbMode == "" {
		if doc != nil && strings.TrimSpace(doc.Database.Mode) != "" {
			dbMode = strings.ToLower(strings.TrimSpace(doc.Database.Mode))
		} else {
			dbMode = "mongodb"
		}
	}
	if dbMode == setup.DBModeExternal {
		dbMode = "mongodb"
	}
	cacheMode := setup.CacheModeMemory
	if strings.TrimSpace(envMap["CACHESTORE_ADDR"]) != "" || (doc != nil && (strings.EqualFold(doc.Cache.Mode, setup.CacheModeRemote) || strings.EqualFold(doc.Cache.Mode, "redis")) && strings.TrimSpace(doc.Cache.Addr) != "") {
		cacheMode = "redis"
	}
	storageDriver := strings.ToLower(strings.TrimSpace(envMap["OBJECT_STORAGE_DRIVER"]))
	if storageDriver == "" {
		if doc != nil && strings.TrimSpace(doc.ObjectStorage.Driver) != "" {
			storageDriver = strings.ToLower(strings.TrimSpace(doc.ObjectStorage.Driver))
		} else {
			storageDriver = setup.StorageDriverLocal
		}
	}
	configuredAt := ""
	if doc != nil {
		configuredAt = doc.ConfiguredAt
	}
	return setup.RuntimeSummary{
		Configured:    true,
		Mode:          setup.ModeRunning,
		DBMode:        dbMode,
		CacheMode:     cacheMode,
		StorageDriver: storageDriver,
		ConfiguredAt:  configuredAt,
	}, nil
}

func (f *FileStore) Save(ctx context.Context, doc setup.ConfigDocument) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	envMap, _ := f.readEnv(ctx)
	dir := ResolveDataDir(envMap)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	if doc.Version < 1 {
		doc.Version = 1
	}
	if doc.ConfiguredAt == "" {
		doc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	}
	if doc.SigningSecret == "" {
		secret, err := setup.GenerateSigningSecret()
		if err != nil {
			return fmt.Errorf("generate signing secret: %w", err)
		}
		doc.SigningSecret = secret
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config.json: %w", err)
	}
	raw = append(raw, '\n')

	target := ConfigPath(dir)
	tmp, err := os.CreateTemp(dir, ".config-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temporary config file: %w", err)
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName) // best-effort cleanup of uncommitted temp file
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close() // primary chmod error is already returned
		return fmt.Errorf("chmod config file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close() // primary write error is already returned
		return fmt.Errorf("write config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() // primary sync error is already returned
		return fmt.Errorf("sync config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close config file: %w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("commit config file: %w", err)
	}
	success = true
	return nil
}

func (f *FileStore) Rollback(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	envMap, _ := f.readEnv(ctx)
	dir := ResolveDataDir(envMap)
	err := os.Remove(ConfigPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

var trackedInfraEnvKeys = []string{
	"DATABASE_MODE",
	"DATABASE_URI",
	"DATABASE_EMBEDDED_PATH",
	"DATABASE_NAME",
	"DATABASE_USERNAME",
	"DATABASE_PASSWORD",
	"CACHESTORE_ADDR",
	"CACHESTORE_PASSWORD",
	"OBJECT_STORAGE_DRIVER",
	"OBJECT_STORAGE_LOCAL_ROOT",
	"OBJECT_STORAGE_ENDPOINT",
	"OBJECT_STORAGE_BUCKET",
	"OBJECT_STORAGE_REGION",
	"OBJECT_STORAGE_ACCESS_KEY_ID",
	"OBJECT_STORAGE_SECRET_ACCESS_KEY",
}

func detectEnvOverrides() []string {
	overrides := make([]string, 0)
	for _, key := range trackedInfraEnvKeys {
		if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
			overrides = append(overrides, key)
		}
	}
	return overrides
}

func mergePreservingSecrets(existing *setup.ConfigDocument, patch setup.ConfigDocument) setup.ConfigDocument {
	merged := patch
	if existing != nil {
		if merged.Version < existing.Version {
			merged.Version = existing.Version
		}
		if merged.SigningSecret == "" {
			merged.SigningSecret = existing.SigningSecret
		}
		if merged.Database.Password == "" && existing.Database.Password != "" {
			merged.Database.Password = existing.Database.Password
		}
		if merged.Database.TLSCABase64 == "" && existing.Database.TLSCABase64 != "" {
			merged.Database.TLSCABase64 = existing.Database.TLSCABase64
		}
		if merged.Database.TLSCertBase64 == "" && existing.Database.TLSCertBase64 != "" {
			merged.Database.TLSCertBase64 = existing.Database.TLSCertBase64
		}
		if merged.Database.TLSKeyBase64 == "" && existing.Database.TLSKeyBase64 != "" {
			merged.Database.TLSKeyBase64 = existing.Database.TLSKeyBase64
		}
		if merged.Cache.Password == "" && existing.Cache.Password != "" {
			merged.Cache.Password = existing.Cache.Password
		}
		if merged.ObjectStorage.SecretAccessKey == "" && existing.ObjectStorage.SecretAccessKey != "" {
			merged.ObjectStorage.SecretAccessKey = existing.ObjectStorage.SecretAccessKey
		}
	}
	if merged.Version < 1 {
		merged.Version = 1
	}
	return merged
}

func redactConfigDocument(doc *setup.ConfigDocument, defaults setup.Defaults, envMap map[string]string) setup.RedactedInfrastructureConfig {
	res := setup.RedactedInfrastructureConfig{
		Version:      1,
		ConfigPath:   defaults.ConfigPath,
		EnvOverrides: detectEnvOverrides(),
		Database: setup.RedactedDatabaseConfig{
			Mode:         defaults.DBMode,
			EmbeddedPath: defaults.EmbeddedPath,
			Name:         defaults.DBName,
		},
		Cache: setup.RedactedCacheConfig{
			Mode: defaults.CacheMode,
		},
		ObjectStorage: setup.RedactedObjectStorageConfig{
			Driver:    defaults.StorageDriver,
			LocalRoot: defaults.LocalRoot,
		},
	}
	if doc != nil {
		res.Version = doc.Version
		res.ConfiguredAt = doc.ConfiguredAt
		dbMode := strings.ToLower(strings.TrimSpace(doc.Database.Mode))
		if dbMode == setup.DBModeExternal {
			dbMode = "mongodb"
		}
		if dbMode != "" {
			res.Database.Mode = dbMode
		}
		if doc.Database.EmbeddedPath != "" {
			res.Database.EmbeddedPath = doc.Database.EmbeddedPath
		}
		res.Database.URI = doc.Database.URI
		if doc.Database.Name != "" {
			res.Database.Name = doc.Database.Name
		}
		res.Database.Username = doc.Database.Username
		res.Database.HasPassword = doc.Database.Password != ""
		res.Database.HasTLS = strings.TrimSpace(doc.Database.TLSCABase64) != "" ||
			strings.TrimSpace(doc.Database.TLSCertBase64) != "" ||
			strings.TrimSpace(doc.Database.TLSKeyBase64) != ""

		cacheMode := strings.ToLower(strings.TrimSpace(doc.Cache.Mode))
		if cacheMode == setup.CacheModeRemote {
			cacheMode = "redis"
		}
		if cacheMode != "" {
			res.Cache.Mode = cacheMode
		}
		res.Cache.Addr = doc.Cache.Addr
		res.Cache.DB = doc.Cache.DB
		res.Cache.KeyPrefix = doc.Cache.KeyPrefix
		res.Cache.HasPassword = doc.Cache.Password != ""

		driver := strings.ToLower(strings.TrimSpace(doc.ObjectStorage.Driver))
		if driver != "" {
			res.ObjectStorage.Driver = driver
		}
		if doc.ObjectStorage.LocalRoot != "" {
			res.ObjectStorage.LocalRoot = doc.ObjectStorage.LocalRoot
		}
		res.ObjectStorage.Endpoint = doc.ObjectStorage.Endpoint
		res.ObjectStorage.Bucket = doc.ObjectStorage.Bucket
		res.ObjectStorage.Region = doc.ObjectStorage.Region
		res.ObjectStorage.AccessKeyID = doc.ObjectStorage.AccessKeyID
		res.ObjectStorage.HasSecretAccessKey = doc.ObjectStorage.SecretAccessKey != ""
		res.ObjectStorage.PathStyle = doc.ObjectStorage.PathStyle
		res.ObjectStorage.PublicBaseURL = doc.ObjectStorage.PublicBaseURL
		return res
	}
	// When booted solely from env/.env without config.json, reflect non-sensitive effective fields.
	if envMap != nil {
		if v := strings.ToLower(strings.TrimSpace(envMap["DATABASE_MODE"])); v != "" {
			if v == setup.DBModeExternal {
				v = "mongodb"
			}
			res.Database.Mode = v
		} else if strings.TrimSpace(envMap["DATABASE_URI"]) != "" {
			res.Database.Mode = "mongodb"
		}
		if v := strings.TrimSpace(envMap["DATABASE_EMBEDDED_PATH"]); v != "" {
			res.Database.EmbeddedPath = v
		}
		if v := strings.TrimSpace(envMap["DATABASE_URI"]); v != "" {
			res.Database.URI = v
		}
		if v := strings.TrimSpace(envMap["DATABASE_NAME"]); v != "" {
			res.Database.Name = v
		}
		if v := strings.TrimSpace(envMap["DATABASE_USERNAME"]); v != "" {
			res.Database.Username = v
		}
		res.Database.HasPassword = envMap["DATABASE_PASSWORD"] != ""
		if v := strings.TrimSpace(envMap["CACHESTORE_ADDR"]); v != "" {
			res.Cache.Mode = "redis"
			res.Cache.Addr = v
		}
		res.Cache.HasPassword = envMap["CACHESTORE_PASSWORD"] != ""
		if v := strings.ToLower(strings.TrimSpace(envMap["OBJECT_STORAGE_DRIVER"])); v != "" {
			res.ObjectStorage.Driver = v
		}
		if v := strings.TrimSpace(envMap["OBJECT_STORAGE_LOCAL_ROOT"]); v != "" {
			res.ObjectStorage.LocalRoot = v
		}
		if v := strings.TrimSpace(envMap["OBJECT_STORAGE_ENDPOINT"]); v != "" {
			res.ObjectStorage.Endpoint = v
		}
		if v := strings.TrimSpace(envMap["OBJECT_STORAGE_BUCKET"]); v != "" {
			res.ObjectStorage.Bucket = v
		}
		if v := strings.TrimSpace(envMap["OBJECT_STORAGE_REGION"]); v != "" {
			res.ObjectStorage.Region = v
		}
		if v := strings.TrimSpace(envMap["OBJECT_STORAGE_ACCESS_KEY_ID"]); v != "" {
			res.ObjectStorage.AccessKeyID = v
		}
		res.ObjectStorage.HasSecretAccessKey = envMap["OBJECT_STORAGE_SECRET_ACCESS_KEY"] != ""
	}
	return res
}

func (f *FileStore) LoadRedacted(ctx context.Context) (setup.RedactedInfrastructureConfig, error) {
	if err := ctx.Err(); err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	envMap, err := f.readEnv(ctx)
	if err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	dir := ResolveDataDir(envMap)
	defaults := BuildDefaults(dir, envMap["KANRI_CONSOLE_URL"])
	doc, err := ReadConfigFile(dir)
	if err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	return redactConfigDocument(doc, defaults, envMap), nil
}

func (f *FileStore) ResolveForProbe(ctx context.Context, patch setup.ConfigDocument) (setup.ConfigDocument, error) {
	if err := ctx.Err(); err != nil {
		return setup.ConfigDocument{}, err
	}
	envMap, err := f.readEnv(ctx)
	if err != nil {
		return setup.ConfigDocument{}, err
	}
	dir := ResolveDataDir(envMap)
	existing, err := ReadConfigFile(dir)
	if err != nil {
		return setup.ConfigDocument{}, err
	}
	return mergePreservingSecrets(existing, patch), nil
}

func (f *FileStore) UpdatePreservingSecrets(ctx context.Context, patch setup.ConfigDocument) (setup.RedactedInfrastructureConfig, error) {
	if err := ctx.Err(); err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	envMap, err := f.readEnv(ctx)
	if err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	dir := ResolveDataDir(envMap)
	defaults := BuildDefaults(dir, envMap["KANRI_CONSOLE_URL"])
	existing, err := ReadConfigFile(dir)
	if err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	merged := mergePreservingSecrets(existing, patch)
	merged.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := f.Save(ctx, merged); err != nil {
		return setup.RedactedInfrastructureConfig{}, err
	}
	return redactConfigDocument(&merged, defaults, envMap), nil
}
