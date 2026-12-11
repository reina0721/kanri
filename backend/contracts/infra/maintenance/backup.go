package maintenance

import (
	"context"
	"errors"
	"time"
)

var ErrBackupNotFound = errors.New("maintenance backup not found")

// BackupPolicy represents the Console-editable "system.backup" runtimecfg settings.
type BackupPolicy struct {
	BackupIntervalHours int    `json:"backupIntervalHours"`
	RetentionCount      int    `json:"retentionCount"`
	TargetBlobStoreID   string `json:"targetBlobStoreId"`
	IncludeBlobs        bool   `json:"includeBlobs"`
	EncryptionKeyRef    string `json:"encryptionKeyRef"`
}

func DefaultBackupPolicy() BackupPolicy {
	return BackupPolicy{
		BackupIntervalHours: 24,
		RetentionCount:      7,
		IncludeBlobs:        false,
	}
}

type BackupStoreArtifact struct {
	Roles       []string `json:"roles"`
	StoreID     string   `json:"storeId"`
	Driver      string   `json:"driver"`
	Format      string   `json:"format"` // "sqlite-snapshot" | "ndjson-gzip" | "blob-manifest"
	Key         string   `json:"key"`
	SizeBytes   int64    `json:"sizeBytes"`
	SHA256      string   `json:"sha256"`
	Collections []string `json:"collections,omitempty"`
	DocCount    int64    `json:"docCount"`
}

type BackupRecord struct {
	BackupID          string                `json:"backupId"`
	Status            string                `json:"status"` // "completed" | "failed"
	TargetBlobStoreID string                `json:"targetBlobStoreId"`
	IncludeBlobs      bool                  `json:"includeBlobs"`
	Artifacts         []BackupStoreArtifact `json:"artifacts"`
	ManifestKey       string                `json:"manifestKey"`
	ManifestSHA256    string                `json:"manifestSha256"`
	TotalBytes        int64                 `json:"totalBytes"`
	ActorAccountID    string                `json:"actorAccountId,omitempty"`
	ErrorMessage      string                `json:"errorMessage,omitempty"`
	CreatedAt         time.Time             `json:"createdAt"`
	CompletedAt       *time.Time            `json:"completedAt,omitempty"`
}

type CreateBackupOptions struct {
	TargetBlobStoreID string
	IncludeBlobs      bool
	RetentionCount    int
	ActorAccountID    string
}

type BackupVerifyResult struct {
	BackupID           string    `json:"backupId"`
	Valid              bool      `json:"valid"`
	VerifiedArtifacts  int       `json:"verifiedArtifacts"`
	MissingArtifacts   []string  `json:"missingArtifacts,omitempty"`
	CorruptedArtifacts []string  `json:"corruptedArtifacts,omitempty"`
	CheckedAt          time.Time `json:"checkedAt"`
}

// BackupService coordinates consistent cross-store backups and restore integrity verification ("maintenance.backup@1").
type BackupService interface {
	CreateBackup(ctx context.Context, opts CreateBackupOptions) (BackupRecord, error)
	ListBackups(ctx context.Context, page, pageSize int) ([]BackupRecord, int64, error)
	VerifyRestore(ctx context.Context, backupID string) (BackupVerifyResult, error)
}
