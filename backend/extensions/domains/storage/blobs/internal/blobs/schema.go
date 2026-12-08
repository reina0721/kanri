package blobs

import (
	"context"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	StorageQuotasNamespace = "storage.quotas"
	SiteBrandingNamespace  = "site.branding"

	DefaultMaxFileBytes = int64(2) << 30
	DefaultGCGraceHours = 24
)

type QuotaSettings struct {
	GlobalQuotaBytes       int64
	GlobalWarningPercent   int
	DefaultSpaceQuotaBytes int64
	GlobalMaxFileBytes     int64
	GCGraceHours           int
}

type rawQuotaSettings struct {
	GlobalQuotaBytes       int64 `json:"globalQuotaBytes"`
	GlobalWarningPercent   int   `json:"globalWarningPercent"`
	DefaultSpaceQuotaBytes int64 `json:"defaultSpaceQuotaBytes"`
	GlobalMaxFileBytes     int64 `json:"globalMaxFileBytes"`
	GCGraceHours           int   `json:"gcGraceHours"`
}

type rawSiteBranding struct {
	PublicBaseURL string `json:"publicBaseUrl"`
}

func StorageQuotasSchema() runtimecfg.SchemaSpec {
	minZero := 0.0
	minWarn := 1.0
	maxWarn := 100.0
	minFile := 1024.0
	minGrace := 1.0
	maxGrace := 720.0
	return runtimecfg.SchemaSpec{
		Namespace: StorageQuotasNamespace,
		Owner:     "domains.blobs",
		Fields: []runtimecfg.FieldSpec{
			{Key: "globalQuotaBytes", Type: runtimecfg.TypeInt, Default: 0, Min: &minZero, HotReload: true},
			{Key: "globalWarningPercent", Type: runtimecfg.TypeInt, Default: 80, Min: &minWarn, Max: &maxWarn, HotReload: true},
			{Key: "defaultSpaceQuotaBytes", Type: runtimecfg.TypeInt, Default: 0, Min: &minZero, HotReload: true},
			{Key: "globalMaxFileBytes", Type: runtimecfg.TypeInt, Default: int(DefaultMaxFileBytes), Min: &minFile, HotReload: true},
			{Key: "gcGraceHours", Type: runtimecfg.TypeInt, Default: DefaultGCGraceHours, Min: &minGrace, Max: &maxGrace, HotReload: true},
		},
	}
}

func LoadQuotaSettings(ctx context.Context, cfg runtimecfg.Reader, fallbackMaxFile int64) QuotaSettings {
	maxFile := fallbackMaxFile
	if maxFile <= 0 {
		maxFile = DefaultMaxFileBytes
	}
	defaults := rawQuotaSettings{
		GlobalWarningPercent: 80,
		GlobalMaxFileBytes:   maxFile,
		GCGraceHours:         DefaultGCGraceHours,
	}
	loaded, _, _ := runtimecfg.Load(ctx, cfg, StorageQuotasNamespace, defaults)
	out := QuotaSettings{
		GlobalQuotaBytes:       max(loaded.GlobalQuotaBytes, 0),
		GlobalWarningPercent:   loaded.GlobalWarningPercent,
		DefaultSpaceQuotaBytes: max(loaded.DefaultSpaceQuotaBytes, 0),
		GlobalMaxFileBytes:     loaded.GlobalMaxFileBytes,
		GCGraceHours:           loaded.GCGraceHours,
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
	return out
}

func (q QuotaSettings) GCGrace() time.Duration {
	if q.GCGraceHours <= 0 {
		return DefaultGCGraceHours * time.Hour
	}
	return time.Duration(q.GCGraceHours) * time.Hour
}

func ResolvePublicBaseURL(ctx context.Context, cfg runtimecfg.Reader, fallback string) string {
	loaded, _, _ := runtimecfg.Load(ctx, cfg, SiteBrandingNamespace, rawSiteBranding{})
	if clean := strings.TrimRight(strings.TrimSpace(loaded.PublicBaseURL), "/"); clean != "" {
		return clean
	}
	return strings.TrimRight(strings.TrimSpace(fallback), "/")
}
