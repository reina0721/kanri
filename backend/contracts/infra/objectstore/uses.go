package objectstore

import "context"

// BlobUsageScanner is contributed passively by domain leaves to slot "blobs.uses@1"
// so the orphan blob garbage collector discovers every live or historical SHA-256 reference
// without cross-leaf imports.
type BlobUsageScanner struct {
	ID               string
	ReferencedHashes func(ctx context.Context) (map[string]struct{}, error)
}

// BlobUsageSink collects blob reference scanners during assembly.
type BlobUsageSink interface {
	AddBlobUsageScanner(BlobUsageScanner) error
}
