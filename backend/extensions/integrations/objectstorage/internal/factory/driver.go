package factory

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/localdriver"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/s3driver"
)

// LocalDriverFactory implements storage.DriverFactory for kind=blob, driver=local.
type LocalDriverFactory struct {
	clk    clock.Source
	rnd    io.Reader
	cipher secrets.EnvelopeCipher
}

func NewLocalDriverFactory(clk clock.Source, rnd io.Reader, envCipher ...secrets.EnvelopeCipher) *LocalDriverFactory {
	var c secrets.EnvelopeCipher
	if len(envCipher) > 0 {
		c = envCipher[0]
	}
	return &LocalDriverFactory{clk: clk, rnd: rnd, cipher: c}
}

func (*LocalDriverFactory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:      config.DriverLocal,
		SlotID:      "blob:local",
		Kind:        storage.KindBlob,
		DisplayName: "Local Filesystem",
		Description: "Jailed local filesystem object store (os.Root) with HMAC-signed direct upload/download tokens and optional chunked AES-256-GCM encryption at rest.",
		Fields: []storage.DriverFieldSpec{
			{Key: "root", Type: "string", Required: true, Placeholder: ".data/blobs"},
			{Key: "encryptAtRest", Type: "bool", Default: false},
		},
	}
}

func (f *LocalDriverFactory) Probe(ctx context.Context, spec storage.StoreSpec, opts storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	root := resolveLocalRoot(spec, opts.DataDir)
	if root == "" {
		return storage.ProbeResult{OK: false, Code: "blob.local.invalid_config", Message: "local blob store requires non-empty 'root'", LatencyMs: time.Since(start).Milliseconds()}
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return storage.ProbeResult{OK: false, Code: "blob.local.mkdir_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	tmp, err := os.CreateTemp(root, ".kanri-probe-*")
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "blob.local.not_writable", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	name := tmp.Name()
	// Best-effort cleanup of synthetic probe temp file; writeability was already confirmed.
	_ = tmp.Close()
	// Best-effort cleanup of synthetic probe temp file; writeability was already confirmed.
	_ = os.Remove(name)
	return storage.ProbeResult{
		OK:            true,
		Code:          "blob.local.ok",
		Message:       "Local object storage directory writable",
		LatencyMs:     time.Since(start).Milliseconds(),
		EngineVersion: "localfs",
		Details:       map[string]any{"root": root},
	}
}

func (f *LocalDriverFactory) Open(ctx context.Context, id string, spec storage.StoreSpec, opts storage.OpenOptions) (storage.OpenedStore, error) {
	root := resolveLocalRoot(spec, opts.DataDir)
	if root == "" {
		return storage.OpenedStore{}, errors.New("local blob store requires non-empty 'root'")
	}
	encryptAtRest := false
	switch v := spec.Config["encryptAtRest"].(type) {
	case bool:
		encryptAtRest = v
	case string:
		if parsed, pErr := strconv.ParseBool(strings.TrimSpace(v)); pErr == nil {
			encryptAtRest = parsed
		}
	}
	st := localdriver.New(localdriver.Options{
		RootDir:       root,
		SigningSecret: opts.SigningSecret,
		EncryptAtRest: encryptAtRest,
		Cipher:        f.cipher,
		Clock:         f.clk,
		Random:        f.rnd,
	})
	if err := st.Open(ctx); err != nil {
		return storage.OpenedStore{}, err
	}
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindBlob,
		Driver:        config.DriverLocal,
		EngineVersion: "localfs",
		Blob:          st,
		LocalTokens:   st,
		Ping: func(context.Context) error {
			info, err := os.Stat(root)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return errors.New("blob root is not a directory")
			}
			return nil
		},
		Close: func(context.Context) error { return st.Close() },
	}, nil
}

func resolveLocalRoot(spec storage.StoreSpec, dataDir string) string {
	raw, _ := spec.Config["root"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" && dataDir != "" {
		return filepath.Join(dataDir, "blobs")
	}
	if raw == "" {
		return ""
	}
	return filepath.Clean(raw)
}

// S3DriverFactory implements storage.DriverFactory for kind=blob, driver=s3.
type S3DriverFactory struct {
	httpClient *http.Client
	gates      dependency.Factory
	clk        clock.Source
}

func NewS3DriverFactory(httpClient *http.Client, gates dependency.Factory, clk clock.Source) *S3DriverFactory {
	return &S3DriverFactory{httpClient: httpClient, gates: gates, clk: clk}
}

func (*S3DriverFactory) Meta() storage.DriverMeta {
	return storage.DriverMeta{
		Driver:       config.DriverS3,
		SlotID:       "blob:s3",
		Kind:         storage.KindBlob,
		DisplayName:  "S3 / R2 / MinIO",
		Description:  "S3-compatible object storage with presigned direct upload/download and multipart support.",
		SecretFields: []string{"secretAccessKey"},
		Fields: []storage.DriverFieldSpec{
			{Key: "endpoint", Type: "string", Placeholder: "https://<account>.r2.cloudflarestorage.com"},
			{Key: "bucket", Type: "string", Required: true, Placeholder: "kanri-blobs"},
			{Key: "region", Type: "string", Default: "auto", Placeholder: "auto"},
			{Key: "accessKeyId", Type: "string", Required: true, Placeholder: "Access Key ID"},
			{Key: "secretAccessKey", Type: "secret", Required: true, Sensitive: true, Placeholder: "Secret Access Key"},
			{Key: "pathStyle", Type: "bool", Default: true},
			{Key: "uploadMode", Type: "enum", Default: "inherit", Options: []string{"inherit", "proxy", "auto", "direct"}},
			{Key: "sseMode", Type: "enum", Default: "none", Options: []string{"none", "sse-s3", "sse-kms"}},
			{Key: "sseKmsKeyId", Type: "string", Placeholder: "Optional KMS Key ARN / ID (for sse-kms)"},
			{Key: "publicBaseUrl", Type: "string", Placeholder: "Optional public endpoint for direct presigned URLs"},
		},
	}
}

func parseS3Options(spec storage.StoreSpec, httpClient *http.Client, gate dependency.Gate, clk clock.Source) (s3driver.Options, error) {
	bucket, _ := spec.Config["bucket"].(string)
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return s3driver.Options{}, errors.New("s3 blob store requires non-empty 'bucket'")
	}
	endpoint, _ := spec.Config["endpoint"].(string)
	publicBaseURL, _ := spec.Config["publicBaseUrl"].(string)
	uploadMode, _ := spec.Config["uploadMode"].(string)
	sseMode, _ := spec.Config["sseMode"].(string)
	sseKMSKeyID, _ := spec.Config["sseKmsKeyId"].(string)
	region, _ := spec.Config["region"].(string)
	if strings.TrimSpace(region) == "" {
		region = "auto"
	}
	accessKey, _ := spec.Config["accessKeyId"].(string)
	secretKey, _ := spec.Config["secretAccessKey"].(string)
	pathStyle := true
	switch v := spec.Config["pathStyle"].(type) {
	case bool:
		pathStyle = v
	case string:
		if parsed, parseErr := strconv.ParseBool(strings.TrimSpace(v)); parseErr == nil {
			pathStyle = parsed
		}
	}
	return s3driver.Options{
		Endpoint:        strings.TrimSpace(endpoint),
		PublicBaseURL:   strings.TrimSpace(publicBaseURL),
		UploadMode:      strings.TrimSpace(uploadMode),
		SSEMode:         strings.TrimSpace(sseMode),
		SSEKMSKeyID:     strings.TrimSpace(sseKMSKeyID),
		Bucket:          bucket,
		Region:          strings.TrimSpace(region),
		AccessKeyID:     strings.TrimSpace(accessKey),
		SecretAccessKey: secretKey,
		PathStyle:       pathStyle,
		HTTPClient:      httpClient,
		Gate:            gate,
		Clock:           clk,
	}, nil
}

func (f *S3DriverFactory) Probe(ctx context.Context, spec storage.StoreSpec, opts storage.OpenOptions) storage.ProbeResult {
	start := time.Now()
	httpClient := f.httpClient
	if httpClient == nil {
		httpClient = opts.HTTPClient
	}
	s3Opts, err := parseS3Options(spec, httpClient, nil, f.clk)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "blob.s3.invalid_config", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	st := s3driver.New(s3Opts)
	pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := st.ListPrefix(pCtx, ".kanri-probe/", 1, ""); err != nil {
		return storage.ProbeResult{OK: false, Code: "blob.s3.probe_failed", Message: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	return storage.ProbeResult{
		OK:            true,
		Code:          "blob.s3.ok",
		Message:       "S3 bucket reachable",
		LatencyMs:     time.Since(start).Milliseconds(),
		EngineVersion: "s3",
		Details:       map[string]any{"bucket": s3Opts.Bucket, "region": s3Opts.Region},
	}
}

func (f *S3DriverFactory) Open(ctx context.Context, id string, spec storage.StoreSpec, opts storage.OpenOptions) (storage.OpenedStore, error) {
	httpClient := f.httpClient
	if httpClient == nil {
		httpClient = opts.HTTPClient
	}
	gate, err := dependency.OpenReusable(f.gates, dependency.Descriptor{Purpose: dependency.NormalizeScopedName("storage.objects.", id)}, dependency.Policy{})
	if err != nil {
		return storage.OpenedStore{}, err
	}
	s3Opts, err := parseS3Options(spec, httpClient, gate, f.clk)
	if err != nil {
		return storage.OpenedStore{}, err
	}
	st := s3driver.New(s3Opts)
	if err := st.Open(ctx); err != nil {
		return storage.OpenedStore{}, err
	}
	return storage.OpenedStore{
		ID:            id,
		Kind:          storage.KindBlob,
		Driver:        config.DriverS3,
		EngineVersion: "s3",
		Blob:          st,
		LocalTokens:   disabledLocalTokens{},
		Ping: func(pCtx context.Context) error {
			_, err := st.ListPrefix(pCtx, ".kanri-health/", 1, "")
			return err
		},
		Close: func(context.Context) error { return st.Close() },
	}, nil
}
