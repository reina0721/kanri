package blobs

import (
	"context"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	StorageQuotasNamespace = "storage.quotas"

	UploadTransportProxy  = "proxy"
	UploadTransportAuto   = "auto"
	UploadTransportDirect = "direct"

	DefaultMaxFileBytes                = int64(2) << 30
	DefaultGCGraceHours                = 24
	DefaultGCSweepIntervalHours        = 6
	DefaultTrashPurgeIntervalHours     = 6
	DefaultUsageReconcileIntervalHours = 12
	DefaultUploadTimeoutSeconds        = 600
)

type QuotaSettings struct {
	GlobalQuotaBytes            int64
	GlobalWarningPercent        int
	DefaultSpaceQuotaBytes      int64
	GlobalMaxFileBytes          int64
	GCGraceHours                int
	GCSweepIntervalHours        int
	TrashPurgeIntervalHours     int
	UsageReconcileIntervalHours int
	UploadTransportMode         string
	UploadTimeoutSeconds        int
}

type rawQuotaSettings struct {
	GlobalQuotaBytes            int64  `json:"globalQuotaBytes"`
	GlobalWarningPercent        int    `json:"globalWarningPercent"`
	DefaultSpaceQuotaBytes      int64  `json:"defaultSpaceQuotaBytes"`
	GlobalMaxFileBytes          int64  `json:"globalMaxFileBytes"`
	GCGraceHours                int    `json:"gcGraceHours"`
	GCSweepIntervalHours        int    `json:"gcSweepIntervalHours"`
	TrashPurgeIntervalHours     int    `json:"trashPurgeIntervalHours"`
	UsageReconcileIntervalHours int    `json:"usageReconcileIntervalHours"`
	UploadTransportMode         string `json:"uploadTransportMode"`
	UploadTimeoutSeconds        int    `json:"uploadTimeoutSeconds"`
}

func NormalizeUploadTransportMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case UploadTransportProxy, UploadTransportAuto, UploadTransportDirect:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return UploadTransportProxy
	}
}

func StorageQuotasSchema() runtimecfg.SchemaSpec {
	minZero := 0.0
	minWarn := 1.0
	maxWarn := 100.0
	minFile := 1024.0
	minGrace := 1.0
	maxGrace := 720.0
	minInterval := 1.0
	maxInterval := 168.0
	minUploadTimeout := 30.0
	maxUploadTimeout := 3600.0
	return runtimecfg.SchemaSpec{
		Namespace: StorageQuotasNamespace,
		Owner:     "domains.blobs",
		Fields: []runtimecfg.FieldSpec{
			{Key: "globalQuotaBytes", Type: runtimecfg.TypeInt, Default: 0, Min: &minZero, HotReload: true},
			{Key: "globalWarningPercent", Type: runtimecfg.TypeInt, Default: 80, Min: &minWarn, Max: &maxWarn, HotReload: true},
			{Key: "defaultSpaceQuotaBytes", Type: runtimecfg.TypeInt, Default: 0, Min: &minZero, HotReload: true},
			{Key: "globalMaxFileBytes", Type: runtimecfg.TypeInt, Default: int(DefaultMaxFileBytes), Min: &minFile, HotReload: true},
			{Key: "gcGraceHours", Type: runtimecfg.TypeInt, Default: DefaultGCGraceHours, Min: &minGrace, Max: &maxGrace, HotReload: true},
			{Key: "gcSweepIntervalHours", Type: runtimecfg.TypeInt, Default: DefaultGCSweepIntervalHours, Min: &minInterval, Max: &maxInterval, HotReload: true},
			{Key: "trashPurgeIntervalHours", Type: runtimecfg.TypeInt, Default: DefaultTrashPurgeIntervalHours, Min: &minInterval, Max: &maxInterval, HotReload: true},
			{Key: "usageReconcileIntervalHours", Type: runtimecfg.TypeInt, Default: DefaultUsageReconcileIntervalHours, Min: &minInterval, Max: &maxInterval, HotReload: true},
			{Key: "uploadTransportMode", Type: runtimecfg.TypeString, Default: UploadTransportProxy, Enum: []string{UploadTransportProxy, UploadTransportAuto, UploadTransportDirect}, HotReload: true},
			{Key: "uploadTimeoutSeconds", Type: runtimecfg.TypeInt, Default: DefaultUploadTimeoutSeconds, Min: &minUploadTimeout, Max: &maxUploadTimeout, HotReload: true},
		},
	}
}

func LoadQuotaSettings(ctx context.Context, cfg runtimecfg.Reader, fallbackMaxFile int64) QuotaSettings {
	maxFile := fallbackMaxFile
	if maxFile <= 0 {
		maxFile = DefaultMaxFileBytes
	}
	defaults := rawQuotaSettings{
		GlobalWarningPercent:        80,
		GlobalMaxFileBytes:          maxFile,
		GCGraceHours:                DefaultGCGraceHours,
		GCSweepIntervalHours:        DefaultGCSweepIntervalHours,
		TrashPurgeIntervalHours:     DefaultTrashPurgeIntervalHours,
		UsageReconcileIntervalHours: DefaultUsageReconcileIntervalHours,
		UploadTransportMode:         UploadTransportProxy,
		UploadTimeoutSeconds:        DefaultUploadTimeoutSeconds,
	}
	loaded, _, _ := runtimecfg.Load(ctx, cfg, StorageQuotasNamespace, defaults)
	out := QuotaSettings{
		GlobalQuotaBytes:            max(loaded.GlobalQuotaBytes, 0),
		GlobalWarningPercent:        loaded.GlobalWarningPercent,
		DefaultSpaceQuotaBytes:      max(loaded.DefaultSpaceQuotaBytes, 0),
		GlobalMaxFileBytes:          loaded.GlobalMaxFileBytes,
		GCGraceHours:                loaded.GCGraceHours,
		GCSweepIntervalHours:        loaded.GCSweepIntervalHours,
		TrashPurgeIntervalHours:     loaded.TrashPurgeIntervalHours,
		UsageReconcileIntervalHours: loaded.UsageReconcileIntervalHours,
		UploadTransportMode:         NormalizeUploadTransportMode(loaded.UploadTransportMode),
		UploadTimeoutSeconds:        loaded.UploadTimeoutSeconds,
	}
	if out.UploadTimeoutSeconds < 30 || out.UploadTimeoutSeconds > 3600 {
		out.UploadTimeoutSeconds = DefaultUploadTimeoutSeconds
	}
	if out.GlobalWarningPercent < 1 || out.GlobalWarningPercent > 100 {
		out.GlobalWarningPercent = 80
	}
	if out.GlobalMaxFileBytes < 1024 {
		out.GlobalMaxFileBytes = maxFile
	}
	if out.GCGraceHours < 1 || out.GCGraceHours > 720 {
		out.GCGraceHours = DefaultGCGraceHours
	}
	if out.GCSweepIntervalHours < 1 || out.GCSweepIntervalHours > 168 {
		out.GCSweepIntervalHours = DefaultGCSweepIntervalHours
	}
	if out.TrashPurgeIntervalHours < 1 || out.TrashPurgeIntervalHours > 168 {
		out.TrashPurgeIntervalHours = DefaultTrashPurgeIntervalHours
	}
	if out.UsageReconcileIntervalHours < 1 || out.UsageReconcileIntervalHours > 168 {
		out.UsageReconcileIntervalHours = DefaultUsageReconcileIntervalHours
	}
	return out
}

func (q QuotaSettings) GCGrace() time.Duration {
	if q.GCGraceHours <= 0 {
		return DefaultGCGraceHours * time.Hour
	}
	return time.Duration(q.GCGraceHours) * time.Hour
}

func (q QuotaSettings) GCSweepInterval() time.Duration {
	if q.GCSweepIntervalHours <= 0 {
		return DefaultGCSweepIntervalHours * time.Hour
	}
	return time.Duration(q.GCSweepIntervalHours) * time.Hour
}
