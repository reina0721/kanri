// Package schemas provides pure, storage-free runtimecfg schema collection,
// identifier validation, value constraint checking, and sensitive field redaction.
package schemas

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

// RedactedSentinel masks sensitive field values in admin read responses.
const RedactedSentinel = "********"

// ValidationIssue describes a domain-level schema validation failure without HTTP presentation text.
type ValidationIssue struct {
	Field  string
	Code   string
	Params map[string]any
}

// ValidNamespace reports whether ns is a safe lowercase dotted namespace identifier.
func ValidNamespace(ns string) bool {
	if len(ns) == 0 || len(ns) > 64 {
		return false
	}
	if ns[0] < 'a' || ns[0] > 'z' {
		return false
	}
	prevDot := false
	for i := 0; i < len(ns); i++ {
		c := ns[i]
		isAlpha := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if isAlpha || isDigit || c == '_' || c == '-' {
			prevDot = false
			continue
		}
		if c == '.' && !prevDot && i < len(ns)-1 {
			prevDot = true
			continue
		}
		return false
	}
	return true
}

// ValidFlagKey reports whether key is a safe lowercase feature flag identifier.
func ValidFlagKey(key string) bool {
	if len(key) == 0 || len(key) > 64 {
		return false
	}
	if key[0] < 'a' || key[0] > 'z' {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return !strings.HasSuffix(key, ".")
}

// Schemas collects declarative namespace schemas contributed via slot "runtimecfg.schemas@1".
type Schemas struct {
	seen  map[string]bool
	items []runtimecfg.SchemaSpec
}

// NewSchemas constructs an empty schema slot receiver for assembly.
func NewSchemas() *Schemas {
	return &Schemas{seen: map[string]bool{}}
}

// Namespace returns the stable slot contribution identity required by extcatalog.
func (*Schemas) Namespace(spec runtimecfg.SchemaSpec) string {
	return spec.Namespace
}

// AddSchema validates and registers one schema contribution.
func (s *Schemas) AddSchema(spec runtimecfg.SchemaSpec) error {
	if !ValidNamespace(spec.Namespace) {
		return fmt.Errorf("invalid runtimecfg schema namespace %q", spec.Namespace)
	}
	if s.seen[spec.Namespace] {
		return fmt.Errorf("duplicate runtimecfg schema namespace %q", spec.Namespace)
	}
	fieldSeen := make(map[string]bool, len(spec.Fields))
	for _, f := range spec.Fields {
		if strings.TrimSpace(f.Key) == "" {
			return fmt.Errorf("schema %q contains empty field key", spec.Namespace)
		}
		if fieldSeen[f.Key] {
			return fmt.Errorf("schema %q contains duplicate field %q", spec.Namespace, f.Key)
		}
		if !validFieldType(f.Type) {
			return fmt.Errorf("schema %q field %q has unsupported type %q", spec.Namespace, f.Key, f.Type)
		}
		fieldSeen[f.Key] = true
	}
	s.seen[spec.Namespace] = true
	s.items = append(s.items, cloneSchema(spec))
	return nil
}

// Snapshot returns a sorted copy of registered schemas including built-in defaults.
func (s *Schemas) Snapshot() []runtimecfg.SchemaSpec {
	builtins := []runtimecfg.SchemaSpec{
		DefaultSecurityHeadersSchema(),
		DefaultSiteBrandingSchema(),
		DefaultSitePortalSchema(),
		DefaultMailDeliverySchema(),
		DefaultSystemOutboxSchema(),
		DefaultSystemObservabilitySchema(),
		DefaultSystemBackupSchema(),
		DefaultStorageTelemetrySchema(),
		DefaultStorageMobilitySchema(),
	}
	seen := make(map[string]bool, len(builtins))
	out := make([]runtimecfg.SchemaSpec, 0, len(s.items)+len(builtins))
	if s != nil {
		for _, item := range s.items {
			seen[item.Namespace] = true
			out = append(out, cloneSchema(item))
		}
	}
	for _, b := range builtins {
		if !seen[b.Namespace] {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b runtimecfg.SchemaSpec) int {
		return strings.Compare(a.Namespace, b.Namespace)
	})
	return out
}

// Lookup finds the schema spec for namespace, falling back to built-in defaults.
func (s *Schemas) Lookup(namespace string) (runtimecfg.SchemaSpec, bool) {
	if s != nil {
		for _, item := range s.items {
			if item.Namespace == namespace {
				return cloneSchema(item), true
			}
		}
	}
	switch namespace {
	case "security.headers":
		return DefaultSecurityHeadersSchema(), true
	case "site.branding":
		return DefaultSiteBrandingSchema(), true
	case "site.portal":
		return DefaultSitePortalSchema(), true
	case "mail.delivery":
		return DefaultMailDeliverySchema(), true
	case "system.outbox":
		return DefaultSystemOutboxSchema(), true
	case "system.observability":
		return DefaultSystemObservabilitySchema(), true
	case "system.backup":
		return DefaultSystemBackupSchema(), true
	case "storage.telemetry":
		return DefaultStorageTelemetrySchema(), true
	case "storage.mobility":
		return DefaultStorageMobilitySchema(), true
	default:
		return runtimecfg.SchemaSpec{}, false
	}
}

// DefaultSystemOutboxSchema declares the console-editable schema for "system.outbox".
func DefaultSystemOutboxSchema() runtimecfg.SchemaSpec {
	def := domainevents.DefaultOutboxSettings()
	minPoll, maxPoll := 100.0, 60000.0
	minBatch, maxBatch := 1.0, 500.0
	minAttempts, maxAttempts := 1.0, 50.0
	minRetention, maxRetention := 1.0, 365.0
	minDLQ, maxDLQ := 100.0, 100000.0
	return runtimecfg.SchemaSpec{
		Namespace: "system.outbox",
		Owner:     "platform.domainevents",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: def.Enabled, HotReload: true, DescriptionKey: "system.outbox.enabled"},
			{Key: "pollIntervalMs", Type: runtimecfg.TypeInt, Default: def.PollIntervalMs, Min: &minPoll, Max: &maxPoll, HotReload: true, DescriptionKey: "system.outbox.poll_interval_ms"},
			{Key: "batchSize", Type: runtimecfg.TypeInt, Default: def.BatchSize, Min: &minBatch, Max: &maxBatch, HotReload: true, DescriptionKey: "system.outbox.batch_size"},
			{Key: "maxAttempts", Type: runtimecfg.TypeInt, Default: def.MaxAttempts, Min: &minAttempts, Max: &maxAttempts, HotReload: true, DescriptionKey: "system.outbox.max_attempts"},
			{Key: "retentionDays", Type: runtimecfg.TypeInt, Default: def.RetentionDays, Min: &minRetention, Max: &maxRetention, HotReload: true, DescriptionKey: "system.outbox.retention_days"},
			{Key: "deadLetterMaxKeep", Type: runtimecfg.TypeInt, Default: def.DeadLetterMaxKeep, Min: &minDLQ, Max: &maxDLQ, HotReload: true, DescriptionKey: "system.outbox.dead_letter_max_keep"},
		},
	}
}

// DefaultSystemObservabilitySchema declares the console-editable schema for "system.observability".
func DefaultSystemObservabilitySchema() runtimecfg.SchemaSpec {
	def := telemetry.DefaultTraceRuntimeSettings()
	minRatio, maxRatio := 0.0, 1.0
	return runtimecfg.SchemaSpec{
		Namespace: "system.observability",
		Owner:     "system.observability",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: def.Enabled, HotReload: true, DescriptionKey: "system.observability.enabled"},
			{Key: "sampleRatio", Type: runtimecfg.TypeFloat, Default: def.SampleRatio, Min: &minRatio, Max: &maxRatio, HotReload: true, DescriptionKey: "system.observability.sample_ratio"},
			{Key: "enabledSpanGroups", Type: runtimecfg.TypeStringList, Default: def.EnabledSpanGroups, HotReload: true, DescriptionKey: "system.observability.enabled_span_groups"},
		},
	}
}

// DefaultSystemBackupSchema declares the console-editable schema for "system.backup".
func DefaultSystemBackupSchema() runtimecfg.SchemaSpec {
	minInterval, maxInterval := 0.0, 720.0
	minRetention, maxRetention := 1.0, 365.0
	return runtimecfg.SchemaSpec{
		Namespace: "system.backup",
		Owner:     "system.maintenance",
		Fields: []runtimecfg.FieldSpec{
			{Key: "backupIntervalHours", Type: runtimecfg.TypeInt, Default: 24, Min: &minInterval, Max: &maxInterval, HotReload: true, DescriptionKey: "system.backup.backup_interval_hours"},
			{Key: "retentionCount", Type: runtimecfg.TypeInt, Default: 7, Min: &minRetention, Max: &maxRetention, HotReload: true, DescriptionKey: "system.backup.retention_count"},
			{Key: "targetBlobStoreId", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "system.backup.target_blob_store_id"},
			{Key: "targetBlobStoreIds", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true, DescriptionKey: "system.backup.target_blob_store_ids"},
			{Key: "includeBlobs", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "system.backup.include_blobs"},
			{Key: "encryptionKeyRef", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "system.backup.encryption_key_ref"},
			{Key: "autoVerifyAfterBackup", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "system.backup.auto_verify_after_backup"},
			{Key: "verifyDrillIntervalHours", Type: runtimecfg.TypeInt, Default: 0, Min: &minInterval, Max: &maxInterval, HotReload: true, DescriptionKey: "system.backup.verify_drill_interval_hours"},
			{Key: "useWriteFenceOnBackup", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "system.backup.use_write_fence_on_backup"},
		},
	}
}

// DefaultStorageTelemetrySchema declares the console-editable schema for "storage.telemetry".
func DefaultStorageTelemetrySchema() runtimecfg.SchemaSpec {
	def := storage.DefaultRuntimeSettings().Telemetry
	minZero := 0.0
	minPct, maxPct := 1.0, 100.0
	minHours, maxHours := 1.0, 720.0
	minWin, maxWin := 10.0, 3600.0
	return runtimecfg.SchemaSpec{
		Namespace: "storage.telemetry",
		Owner:     "system.storage",
		Fields: []runtimecfg.FieldSpec{
			{Key: "defaultSoftBudgetBytes", Type: runtimecfg.TypeInt, Default: int(def.DefaultSoftBudgetBytes), Min: &minZero, HotReload: true, DescriptionKey: "storage.telemetry.default_soft_budget_bytes"},
			{Key: "warnThresholdPct", Type: runtimecfg.TypeInt, Default: def.WarnThresholdPct, Min: &minPct, Max: &maxPct, HotReload: true, DescriptionKey: "storage.telemetry.warn_threshold_pct"},
			{Key: "critThresholdPct", Type: runtimecfg.TypeInt, Default: def.CritThresholdPct, Min: &minPct, Max: &maxPct, HotReload: true, DescriptionKey: "storage.telemetry.crit_threshold_pct"},
			{Key: "inventoryScanIntervalHours", Type: runtimecfg.TypeInt, Default: def.InventoryScanIntervalHours, Min: &minHours, Max: &maxHours, HotReload: true, DescriptionKey: "storage.telemetry.inventory_scan_interval_hours"},
			{Key: "orphanGraceHours", Type: runtimecfg.TypeInt, Default: def.OrphanGraceHours, Min: &minHours, Max: &maxHours, HotReload: true, DescriptionKey: "storage.telemetry.orphan_grace_hours"},
			{Key: "liveWindowSeconds", Type: runtimecfg.TypeInt, Default: def.LiveWindowSeconds, Min: &minWin, Max: &maxWin, HotReload: true, DescriptionKey: "storage.telemetry.live_window_seconds"},
		},
	}
}

// DefaultStorageMobilitySchema declares the console-editable schema for "storage.mobility".
func DefaultStorageMobilitySchema() runtimecfg.SchemaSpec {
	def := storage.DefaultRuntimeSettings().Mobility
	minMBps, maxMBps := 1.0, 2000.0
	minIOPS, maxIOPS := 10.0, 50000.0
	minConc, maxConc := 1.0, 64.0
	minRTT, maxRTT := 10.0, 5000.0
	minGrace, maxGrace := 0.0, 3600.0
	minDays, maxDays := 1.0, 365.0
	minJobs, maxJobs := 1.0, 16.0
	minFlush, maxFlush := 50.0, 5000.0
	minFence, maxFence := 500.0, 30000.0
	return runtimecfg.SchemaSpec{
		Namespace: "storage.mobility",
		Owner:     "system.storage",
		Fields: []runtimecfg.FieldSpec{
			{Key: "defaultMaxMBps", Type: runtimecfg.TypeInt, Default: def.DefaultMaxMBps, Min: &minMBps, Max: &maxMBps, HotReload: true, DescriptionKey: "storage.mobility.default_max_mbps"},
			{Key: "defaultMaxIOPS", Type: runtimecfg.TypeInt, Default: def.DefaultMaxIOPS, Min: &minIOPS, Max: &maxIOPS, HotReload: true, DescriptionKey: "storage.mobility.default_max_iops"},
			{Key: "defaultConcurrency", Type: runtimecfg.TypeInt, Default: def.DefaultConcurrency, Min: &minConc, Max: &maxConc, HotReload: true, DescriptionKey: "storage.mobility.default_concurrency"},
			{Key: "sourceDbRttBackoffMs", Type: runtimecfg.TypeInt, Default: def.SourceDBRTTBackoffMs, Min: &minRTT, Max: &maxRTT, HotReload: true, DescriptionKey: "storage.mobility.source_db_rtt_backoff_ms"},
			{Key: "cacheDrainGraceSeconds", Type: runtimecfg.TypeInt, Default: def.CacheDrainGraceSeconds, Min: &minGrace, Max: &maxGrace, HotReload: true, DescriptionKey: "storage.mobility.cache_drain_grace_seconds"},
			{Key: "pubsubBridgeSeconds", Type: runtimecfg.TypeInt, Default: def.PubSubBridgeSeconds, Min: &minGrace, Max: &maxGrace, HotReload: true, DescriptionKey: "storage.mobility.pubsub_bridge_seconds"},
			{Key: "bitrotScrubIntervalDays", Type: runtimecfg.TypeInt, Default: def.BitrotScrubIntervalDays, Min: &minDays, Max: &maxDays, HotReload: true, DescriptionKey: "storage.mobility.bitrot_scrub_interval_days"},
			{Key: "maxConcurrentJobs", Type: runtimecfg.TypeInt, Default: def.MaxConcurrentJobs, Min: &minJobs, Max: &maxJobs, HotReload: true, DescriptionKey: "storage.mobility.max_concurrent_jobs"},
			{Key: "changeLogFlushBatchSize", Type: runtimecfg.TypeInt, Default: 500, Min: &minFlush, Max: &maxFlush, HotReload: true, DescriptionKey: "storage.mobility.change_log_flush_batch_size"},
			{Key: "writeFenceTimeoutMs", Type: runtimecfg.TypeInt, Default: 5000, Min: &minFence, Max: &maxFence, HotReload: true, DescriptionKey: "storage.mobility.write_fence_timeout_ms"},
		},
	}
}

// DefaultSiteBrandingSchema declares the built-in schema for "site.branding".
func DefaultSiteBrandingSchema() runtimecfg.SchemaSpec {
	def := api.DefaultSiteBrandingPolicy()
	return runtimecfg.SchemaSpec{
		Namespace: "site.branding",
		Owner:     "domains.runtimeconfig",
		Fields: []runtimecfg.FieldSpec{
			{Key: "siteName", Type: runtimecfg.TypeString, Default: def.SiteName, HotReload: true, DescriptionKey: "site.branding.site_name"},
			{Key: "siteTagline", Type: runtimecfg.TypeString, Default: def.SiteTagline, HotReload: true, DescriptionKey: "site.branding.site_tagline"},
			{Key: "logoUrl", Type: runtimecfg.TypeString, Default: def.LogoURL, HotReload: true, DescriptionKey: "site.branding.logo_url"},
			{Key: "faviconUrl", Type: runtimecfg.TypeString, Default: def.FaviconURL, HotReload: true, DescriptionKey: "site.branding.favicon_url"},
			{Key: "publicBaseUrl", Type: runtimecfg.TypeString, Default: def.PublicBaseURL, HotReload: true, DescriptionKey: "site.branding.public_base_url"},
			{Key: "defaultLocale", Type: runtimecfg.TypeString, Default: def.DefaultLocale, Enum: []string{"en", "zh-Hans", "zh-Hant", "ja", "ko"}, HotReload: true, DescriptionKey: "site.branding.default_locale"},
			{Key: "customFooterText", Type: runtimecfg.TypeString, Default: def.CustomFooterText, HotReload: true, DescriptionKey: "site.branding.custom_footer_text"},
			{Key: "announcementEnabled", Type: runtimecfg.TypeBool, Default: def.AnnouncementEnabled, HotReload: true, DescriptionKey: "site.branding.announcement_enabled"},
			{Key: "announcementLevel", Type: runtimecfg.TypeString, Default: def.AnnouncementLevel, Enum: []string{"info", "warning", "critical"}, HotReload: true, DescriptionKey: "site.branding.announcement_level"},
			{Key: "announcementTitle", Type: runtimecfg.TypeString, Default: def.AnnouncementTitle, HotReload: true, DescriptionKey: "site.branding.announcement_title"},
			{Key: "announcementText", Type: runtimecfg.TypeString, Default: def.AnnouncementText, HotReload: true, DescriptionKey: "site.branding.announcement_text"},
			{Key: "announcementLinkUrl", Type: runtimecfg.TypeString, Default: def.AnnouncementLinkURL, HotReload: true, DescriptionKey: "site.branding.announcement_link_url"},
			{Key: "announcementLinkLabel", Type: runtimecfg.TypeString, Default: def.AnnouncementLinkLabel, HotReload: true, DescriptionKey: "site.branding.announcement_link_label"},
			{Key: "announcementStartsAt", Type: runtimecfg.TypeString, Default: def.AnnouncementStartsAt, HotReload: true, DescriptionKey: "site.branding.announcement_starts_at"},
			{Key: "announcementEndsAt", Type: runtimecfg.TypeString, Default: def.AnnouncementEndsAt, HotReload: true, DescriptionKey: "site.branding.announcement_ends_at"},
			{Key: "announcementDismissible", Type: runtimecfg.TypeBool, Default: def.AnnouncementDismissible, HotReload: true, DescriptionKey: "site.branding.announcement_dismissible"},
			{Key: "announcementSurfaces", Type: runtimecfg.TypeStringList, Default: def.AnnouncementSurfaces, HotReload: true, DescriptionKey: "site.branding.announcement_surfaces"},
			{Key: "supportEmail", Type: runtimecfg.TypeString, Default: def.SupportEmail, HotReload: true, DescriptionKey: "site.branding.support_email"},
		},
	}
}

// DefaultSitePortalSchema declares the built-in schema for "site.portal".
func DefaultSitePortalSchema() runtimecfg.SchemaSpec {
	def := api.DefaultSitePortalPolicy()
	minThreshold, maxThreshold := 5.0, 128.0
	minChunk, maxChunk := 5.0, 64.0
	minConc, maxConc := 1.0, 8.0
	minRetries, maxRetries := 0.0, 5.0
	minAvatar, maxAvatar := 1.0, 20.0
	minShareExp, maxShareExp := 0.0, 365.0
	minView, maxView := 1.0, 1440.0
	minPage, maxPage := 20.0, 100.0
	minDebounce, maxDebounce := 100.0, 1000.0
	minEdConc, maxEdConc := 1.0, 10.0
	minEdBatch, maxEdBatch := 1.0, 100.0
	minEdAutoSaveDebounce, maxEdAutoSaveDebounce := 400.0, 10000.0
	minEdAutoSaveMaxWait, maxEdAutoSaveMaxWait := 2000.0, 60000.0
	minEdSaveRetries, maxEdSaveRetries := 0.0, 5.0
	return runtimecfg.SchemaSpec{
		Namespace: "site.portal",
		Owner:     "domains.runtimeconfig",
		Fields: []runtimecfg.FieldSpec{
			{Key: "consoleUrl", Type: runtimecfg.TypeString, Default: def.ConsoleURL, HotReload: true, DescriptionKey: "site.portal.console_url"},
			{Key: "uploadMultipartThresholdMb", Type: runtimecfg.TypeInt, Default: def.UploadMultipartThresholdMB, Min: &minThreshold, Max: &maxThreshold, HotReload: true, DescriptionKey: "site.portal.upload_multipart_threshold_mb"},
			{Key: "uploadChunkSizeMb", Type: runtimecfg.TypeInt, Default: def.UploadChunkSizeMB, Min: &minChunk, Max: &maxChunk, HotReload: true, DescriptionKey: "site.portal.upload_chunk_size_mb"},
			{Key: "uploadConcurrency", Type: runtimecfg.TypeInt, Default: def.UploadConcurrency, Min: &minConc, Max: &maxConc, HotReload: true, DescriptionKey: "site.portal.upload_concurrency"},
			{Key: "uploadHashConcurrency", Type: runtimecfg.TypeInt, Default: def.UploadHashConcurrency, Min: &minConc, Max: &maxConc, HotReload: true, DescriptionKey: "site.portal.upload_hash_concurrency"},
			{Key: "uploadMaxTransientRetries", Type: runtimecfg.TypeInt, Default: def.UploadMaxTransientRetries, Min: &minRetries, Max: &maxRetries, HotReload: true, DescriptionKey: "site.portal.upload_max_transient_retries"},
			{Key: "avatarMaxSizeMb", Type: runtimecfg.TypeInt, Default: def.AvatarMaxSizeMB, Min: &minAvatar, Max: &maxAvatar, HotReload: true, DescriptionKey: "site.portal.avatar_max_size_mb"},
			{Key: "avatarAllowedMimeTypes", Type: runtimecfg.TypeStringList, Default: def.AvatarAllowedMIMETypes, HotReload: true, DescriptionKey: "site.portal.avatar_allowed_mime_types"},
			{Key: "directorySearchEnabled", Type: runtimecfg.TypeBool, Default: def.DirectorySearchEnabled, HotReload: true, DescriptionKey: "site.portal.directory_search_enabled"},
			{Key: "directoryShowEmail", Type: runtimecfg.TypeBool, Default: def.DirectoryShowEmail, HotReload: true, DescriptionKey: "site.portal.directory_show_email"},
			{Key: "allowPublicShares", Type: runtimecfg.TypeBool, Default: def.AllowPublicShares, HotReload: true, DescriptionKey: "site.portal.allow_public_shares"},
			{Key: "allowShareAttachments", Type: runtimecfg.TypeBool, Default: def.AllowShareAttachments, HotReload: true, DescriptionKey: "site.portal.allow_share_attachments"},
			{Key: "allowTokenRevealAfterCreate", Type: runtimecfg.TypeBool, Default: def.AllowTokenRevealAfterCreate, HotReload: true, DescriptionKey: "site.portal.allow_token_reveal_after_create"},
			{Key: "shareViewTtlMinutes", Type: runtimecfg.TypeInt, Default: def.ShareViewTTLMinutes, Min: &minView, Max: &maxView, HotReload: true, DescriptionKey: "site.portal.share_view_ttl_minutes"},
			{Key: "shareDefaultExpiryDays", Type: runtimecfg.TypeInt, Default: def.ShareDefaultExpiryDays, Min: &minShareExp, Max: &maxShareExp, HotReload: true, DescriptionKey: "site.portal.share_default_expiry_days"},
			{Key: "realtimeEnabled", Type: runtimecfg.TypeBool, Default: def.RealtimeEnabled, HotReload: true, DescriptionKey: "site.portal.realtime_enabled"},
			{Key: "realtimeAutoRefresh", Type: runtimecfg.TypeBool, Default: def.RealtimeAutoRefresh, HotReload: true, DescriptionKey: "site.portal.realtime_auto_refresh"},
			{Key: "realtimeBaseUrl", Type: runtimecfg.TypeString, Default: def.RealtimeBaseURL, HotReload: true, DescriptionKey: "site.portal.realtime_base_url"},
			{Key: "defaultPageSize", Type: runtimecfg.TypeInt, Default: def.DefaultPageSize, Min: &minPage, Max: &maxPage, HotReload: true, DescriptionKey: "site.portal.default_page_size"},
			{Key: "searchDebounceMs", Type: runtimecfg.TypeInt, Default: def.SearchDebounceMs, Min: &minDebounce, Max: &maxDebounce, HotReload: true, DescriptionKey: "site.portal.search_debounce_ms"},
			{Key: "editorPasteUploadEnabled", Type: runtimecfg.TypeBool, Default: def.EditorPasteUploadEnabled, HotReload: true, DescriptionKey: "site.portal.editor_paste_upload_enabled"},
			{Key: "editorDropUploadEnabled", Type: runtimecfg.TypeBool, Default: def.EditorDropUploadEnabled, HotReload: true, DescriptionKey: "site.portal.editor_drop_upload_enabled"},
			{Key: "editorMaxConcurrentUploads", Type: runtimecfg.TypeInt, Default: def.EditorMaxConcurrentUploads, Min: &minEdConc, Max: &maxEdConc, HotReload: true, DescriptionKey: "site.portal.editor_max_concurrent_uploads"},
			{Key: "editorMaxFilesPerBatch", Type: runtimecfg.TypeInt, Default: def.EditorMaxFilesPerBatch, Min: &minEdBatch, Max: &maxEdBatch, HotReload: true, DescriptionKey: "site.portal.editor_max_files_per_batch"},
			{Key: "editorAttachmentSubfolder", Type: runtimecfg.TypeString, Default: def.EditorAttachmentSubfolder, HotReload: true, DescriptionKey: "site.portal.editor_attachment_subfolder"},
			{Key: "editorConflictPolicy", Type: runtimecfg.TypeString, Default: def.EditorConflictPolicy, Enum: []string{"auto_merge_clean", "prompt_always", "auto_branch_copy"}, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_editor_conflict_policy"},
			{Key: "editorAutoSaveDebounceMs", Type: runtimecfg.TypeInt, Default: def.EditorAutoSaveDebounceMs, Min: &minEdAutoSaveDebounce, Max: &maxEdAutoSaveDebounce, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_editor_auto_save_debounce_ms"},
			{Key: "editorAutoSaveMaxWaitMs", Type: runtimecfg.TypeInt, Default: def.EditorAutoSaveMaxWaitMs, Min: &minEdAutoSaveMaxWait, Max: &maxEdAutoSaveMaxWait, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_editor_auto_save_max_wait_ms"},
			{Key: "editorMaxTransientSaveRetries", Type: runtimecfg.TypeInt, Default: def.EditorMaxTransientSaveRetries, Min: &minEdSaveRetries, Max: &maxEdSaveRetries, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_editor_max_transient_save_retries"},
			{Key: "workspaceEnabledSuites", Type: runtimecfg.TypeStringList, Default: def.WorkspaceEnabledSuites, Enum: []string{"doc", "sheet", "bitable", "form", "whiteboard", "mindnote"}, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_enabled_suites"},
			{Key: "workspaceDefaultHomeModules", Type: runtimecfg.TypeStringList, Default: def.WorkspaceDefaultHomeModules, Enum: []string{"quick_launch", "spaces", "bookmarks", "recent", "reviews", "activity"}, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_default_home_modules"},
			{Key: "workspaceZeroModalCreation", Type: runtimecfg.TypeBool, Default: def.WorkspaceZeroModalCreation, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_zero_modal_creation"},
			{Key: "workspaceDefaultDocWidth", Type: runtimecfg.TypeString, Default: def.WorkspaceDefaultDocWidth, Enum: []string{"reading", "wide", "full"}, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_default_doc_width"},
			{Key: "workspaceSidePeekEnabled", Type: runtimecfg.TypeBool, Default: def.WorkspaceSidePeekEnabled, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_side_peek_enabled"},
			{Key: "workspaceAutoCollapseTreeOnFocusRoutes", Type: runtimecfg.TypeBool, Default: def.WorkspaceAutoCollapseTreeOnFocusRoutes, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_auto_collapse_tree_on_focus_routes"},
			{Key: "workspaceTabStripMode", Type: runtimecfg.TypeString, Default: def.WorkspaceTabStripMode, Enum: []string{"hidden", "compact"}, HotReload: true, DescriptionKey: "runtimeconfig.site_portal_workspace_tab_strip_mode"},
		},
	}
}

// DefaultMailDeliverySchema declares the built-in vendor-neutral schema for "mail.delivery".
func DefaultMailDeliverySchema() runtimecfg.SchemaSpec {
	def := api.DefaultMailDeliveryPolicy()
	minPort, maxPort := 1.0, 65535.0
	minTimeout, maxTimeout := 1.0, 120.0
	return runtimecfg.SchemaSpec{
		Namespace: "mail.delivery",
		Owner:     "domains.runtimeconfig",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: def.Enabled, HotReload: true, DescriptionKey: "mail.delivery.enabled"},
			{Key: "host", Type: runtimecfg.TypeString, Default: def.Host, HotReload: true, DescriptionKey: "mail.delivery.host"},
			{Key: "port", Type: runtimecfg.TypeInt, Default: def.Port, Min: &minPort, Max: &maxPort, HotReload: true, DescriptionKey: "mail.delivery.port"},
			{Key: "tlsMode", Type: runtimecfg.TypeString, Default: def.TLSMode, Enum: []string{"mandatory", "opportunistic", "implicit", "none"}, HotReload: true, DescriptionKey: "mail.delivery.tls_mode"},
			{Key: "username", Type: runtimecfg.TypeString, Default: def.Username, HotReload: true, DescriptionKey: "mail.delivery.username"},
			{Key: "password", Type: runtimecfg.TypeString, Default: def.Password, Sensitive: true, HotReload: true, DescriptionKey: "mail.delivery.password"},
			{Key: "fromAddress", Type: runtimecfg.TypeString, Default: def.FromAddress, HotReload: true, DescriptionKey: "mail.delivery.from_address"},
			{Key: "fromName", Type: runtimecfg.TypeString, Default: def.FromName, HotReload: true, DescriptionKey: "mail.delivery.from_name"},
			{Key: "timeoutSeconds", Type: runtimecfg.TypeInt, Default: def.TimeoutSeconds, Min: &minTimeout, Max: &maxTimeout, HotReload: true, DescriptionKey: "mail.delivery.timeout_seconds"},
		},
	}
}

// RequiresRestart reports whether any modified key in values has HotReload == false.
func RequiresRestart(spec runtimecfg.SchemaSpec, values map[string]any) bool {
	for _, f := range spec.Fields {
		if !f.HotReload {
			if _, present := values[f.Key]; present {
				return true
			}
		}
	}
	return false
}

// DefaultSecurityHeadersSchema declares the built-in schema for "security.headers".
func DefaultSecurityHeadersSchema() runtimecfg.SchemaSpec {
	defaults := api.DefaultSecurityHeadersPolicy()
	return runtimecfg.SchemaSpec{
		Namespace: "security.headers",
		Owner:     "domains.runtimeconfig",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "enabled",
				Type:           runtimecfg.TypeBool,
				Default:        defaults.Enabled,
				HotReload:      true,
				DescriptionKey: "security.headers.enabled",
			},
			{
				Key:            "hsts",
				Type:           runtimecfg.TypeString,
				Default:        defaults.HSTS,
				HotReload:      true,
				DescriptionKey: "security.headers.hsts",
			},
			{
				Key:            "frameOptions",
				Type:           runtimecfg.TypeString,
				Default:        defaults.FrameOptions,
				Enum:           []string{"DENY", "SAMEORIGIN", ""},
				HotReload:      true,
				DescriptionKey: "security.headers.frame_options",
			},
			{
				Key:            "referrerPolicy",
				Type:           runtimecfg.TypeString,
				Default:        defaults.ReferrerPolicy,
				HotReload:      true,
				DescriptionKey: "security.headers.referrer_policy",
			},
			{
				Key:            "permissionsPolicy",
				Type:           runtimecfg.TypeString,
				Default:        defaults.PermissionsPolicy,
				HotReload:      true,
				DescriptionKey: "security.headers.permissions_policy",
			},
		},
	}
}

// DefaultValues builds the default map from a SchemaSpec.
func DefaultValues(spec runtimecfg.SchemaSpec) map[string]any {
	out := make(map[string]any, len(spec.Fields))
	for _, f := range spec.Fields {
		out[f.Key] = f.Default
	}
	return out
}

// ValidateValues validates submitted values strictly against spec and returns normalized values.
func ValidateValues(spec runtimecfg.SchemaSpec, incoming map[string]any, existing map[string]any) (map[string]any, []ValidationIssue) {
	if incoming == nil {
		return nil, []ValidationIssue{{
			Field: "values",
			Code:  "validation.required",
		}}
	}
	fieldMap := make(map[string]runtimecfg.FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields {
		fieldMap[f.Key] = f
	}
	var issues []ValidationIssue
	normalized := make(map[string]any, len(incoming))
	keys := make([]string, 0, len(incoming))
	for k := range incoming {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		rawVal := incoming[k]
		fieldSpec, ok := fieldMap[k]
		if !ok {
			issues = append(issues, ValidationIssue{
				Field: "values." + k,
				Code:  "validation.unknown_field",
			})
			continue
		}
		if fieldSpec.Sensitive {
			if s, ok := rawVal.(string); ok && s == RedactedSentinel {
				if prev, exists := existing[k]; exists {
					normalized[k] = prev
				}
				continue
			}
		}
		val, issue := validateFieldValue(fieldSpec, rawVal)
		if issue != nil {
			issues = append(issues, *issue)
			continue
		}
		normalized[k] = val
	}
	if len(issues) > 0 {
		return nil, issues
	}
	return normalized, nil
}

// RedactSensitive replaces non-empty sensitive fields with RedactedSentinel for read responses.
func RedactSensitive(spec runtimecfg.SchemaSpec, values map[string]any) map[string]any {
	out := api.CloneValues(values)
	for _, f := range spec.Fields {
		if !f.Sensitive {
			continue
		}
		if v, exists := out[f.Key]; exists && v != nil {
			if s, ok := v.(string); ok && s == "" {
				continue
			}
			out[f.Key] = RedactedSentinel
		}
	}
	return out
}

func validateFieldValue(spec runtimecfg.FieldSpec, raw any) (any, *ValidationIssue) {
	fieldPath := "values." + spec.Key
	switch spec.Type {
	case runtimecfg.TypeBool:
		b, ok := raw.(bool)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		return b, nil
	case runtimecfg.TypeInt:
		n, ok := asFloat64(raw)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_integer"}
		}
		if issue := checkBounds(fieldPath, n, spec.Min, spec.Max); issue != nil {
			return nil, issue
		}
		return int64(n), nil
	case runtimecfg.TypeFloat:
		n, ok := asFloat64(raw)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_number"}
		}
		if issue := checkBounds(fieldPath, n, spec.Min, spec.Max); issue != nil {
			return nil, issue
		}
		return n, nil
	case runtimecfg.TypeString:
		s, ok := raw.(string)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		if len(spec.Enum) > 0 && !slices.Contains(spec.Enum, s) {
			return nil, &ValidationIssue{
				Field:  fieldPath,
				Code:   "validation.invalid_enum",
				Params: map[string]any{"allowed": spec.Enum},
			}
		}
		return s, nil
	case runtimecfg.TypeDuration:
		s, ok := raw.(string)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		if _, err := time.ParseDuration(s); err != nil {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_duration"}
		}
		return s, nil
	case runtimecfg.TypeStringList:
		list, err := asStringList(raw)
		if err != nil {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		if len(spec.Enum) > 0 {
			for _, item := range list {
				if !slices.Contains(spec.Enum, item) {
					return nil, &ValidationIssue{
						Field:  fieldPath,
						Code:   "validation.invalid_enum",
						Params: map[string]any{"allowed": spec.Enum},
					}
				}
			}
		}
		return list, nil
	case runtimecfg.TypeJSON:
		return raw, nil
	default:
		return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
	}
}

func checkBounds(fieldPath string, n float64, minVal, maxVal *float64) *ValidationIssue {
	if minVal != nil && n < *minVal {
		return &ValidationIssue{
			Field:  fieldPath,
			Code:   "validation.out_of_range",
			Params: map[string]any{"min": *minVal},
		}
	}
	if maxVal != nil && n > *maxVal {
		return &ValidationIssue{
			Field:  fieldPath,
			Code:   "validation.out_of_range",
			Params: map[string]any{"max": *maxVal},
		}
	}
	return nil
}

func asFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	default:
		return 0, false
	}
}

func asStringList(v any) ([]string, error) {
	switch arr := v.(type) {
	case []string:
		return slices.Clone(arr), nil
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			s, ok := item.(string)
			if !ok {
				return nil, errors.New("non-string element")
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, errors.New("not a string array")
	}
}

func validFieldType(t runtimecfg.FieldType) bool {
	switch t {
	case runtimecfg.TypeBool,
		runtimecfg.TypeInt,
		runtimecfg.TypeFloat,
		runtimecfg.TypeString,
		runtimecfg.TypeDuration,
		runtimecfg.TypeStringList,
		runtimecfg.TypeJSON:
		return true
	default:
		return false
	}
}

func cloneSchema(spec runtimecfg.SchemaSpec) runtimecfg.SchemaSpec {
	cp := runtimecfg.SchemaSpec{
		Namespace: spec.Namespace,
		Owner:     spec.Owner,
		Fields:    make([]runtimecfg.FieldSpec, len(spec.Fields)),
	}
	for i, f := range spec.Fields {
		fc := f
		if f.Min != nil {
			m := *f.Min
			fc.Min = &m
		}
		if f.Max != nil {
			m := *f.Max
			fc.Max = &m
		}
		if len(f.Enum) > 0 {
			fc.Enum = slices.Clone(f.Enum)
		}
		cp.Fields[i] = fc
	}
	return cp
}
