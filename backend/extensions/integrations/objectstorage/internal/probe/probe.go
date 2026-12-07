package probe

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
)

// Tester validates local disk or S3-compatible object storage targets during Setup Mode.
type Tester struct {
	httpClient *http.Client
}

func New(httpClient *http.Client) Tester {
	return Tester{httpClient: httpClient}
}

func (t Tester) TestStorage(ctx context.Context, cfg setup.ObjectStorageConfig) setup.ProbeResult {
	start := time.Now()
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = setup.StorageDriverLocal
	}

	switch driver {
	case setup.StorageDriverLocal:
		root := strings.TrimSpace(cfg.LocalRoot)
		if root == "" || strings.ContainsRune(root, '\x00') {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.invalid_local_root",
				Message:   "Local object storage directory path is required.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		clean := filepath.Clean(root)
		if err := os.MkdirAll(clean, 0o700); err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.local_unavailable",
				Message:   "Unable to create local storage directory.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		tmp, err := os.CreateTemp(clean, ".kanri-storage-probe-*")
		if err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.local_not_writable",
				Message:   "Local storage directory is not writable.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		name := tmp.Name()
		_, wErr := tmp.Write([]byte("ok"))
		cErr := tmp.Close()
		_ = os.Remove(name) // best-effort removal of ephemeral write-probe temp file
		if wErr != nil || cErr != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.local_not_writable",
				Message:   "Local storage write test failed.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		return setup.ProbeResult{
			OK:        true,
			Code:      "setup.storage.local_ok",
			Message:   "Local object storage directory is writable.",
			LatencyMs: time.Since(start).Milliseconds(),
			Details:   map[string]any{"driver": setup.StorageDriverLocal},
		}

	case setup.StorageDriverS3:
		bucket := strings.TrimSpace(cfg.Bucket)
		accessKey := strings.TrimSpace(cfg.AccessKeyID)
		secretKey := cfg.SecretAccessKey
		if bucket == "" || accessKey == "" || secretKey == "" {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.s3_missing_fields",
				Message:   "S3 bucket, access key ID, and secret access key are required.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		region := strings.TrimSpace(cfg.Region)
		if region == "" {
			region = "us-east-1"
		}
		endpoint := strings.TrimSpace(cfg.Endpoint)

		s3Opts := s3.Options{
			Region:       region,
			Credentials:  credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
			UsePathStyle: cfg.PathStyle,
		}
		if endpoint != "" {
			s3Opts.BaseEndpoint = aws.String(endpoint)
		}
		if t.httpClient != nil {
			s3Opts.HTTPClient = t.httpClient
		}
		client := s3.New(s3Opts)
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := client.HeadBucket(probeCtx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
			return setup.ProbeResult{
				OK:        false,
				Code:      "setup.storage.s3_unreachable",
				Message:   "S3 HeadBucket failed. Check endpoint, bucket, region, credentials, or path-style setting.",
				LatencyMs: time.Since(start).Milliseconds(),
			}
		}
		return setup.ProbeResult{
			OK:        true,
			Code:      "setup.storage.s3_ok",
			Message:   "S3 bucket verified via HeadBucket.",
			LatencyMs: time.Since(start).Milliseconds(),
			Details:   map[string]any{"driver": setup.StorageDriverS3, "bucket": bucket},
		}

	default:
		return setup.ProbeResult{
			OK:        false,
			Code:      "setup.storage.invalid_driver",
			Message:   "Unsupported object storage driver.",
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}
}
