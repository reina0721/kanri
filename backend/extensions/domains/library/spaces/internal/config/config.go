package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "library.spaces"

type Settings struct {
	BatchMaxItems                 int
	ZipMaxFiles                   int
	ZipMaxBytes                   int64
	LinksEnabled                  bool
	LinksAutoRewriteOnRename      bool
	LinksMaxSuggest               int
	ReviewReminderLeadDays        int
	ReviewReminderIntervalHours   int
	CapacitySnapshotRetentionDays int
	AnalyticsRetentionDays        int
}

type rawSettings struct {
	BatchMaxItems                 int   `json:"batchMaxItems"`
	ZipMaxFiles                   int   `json:"zipMaxFiles"`
	ZipMaxBytes                   int64 `json:"zipMaxBytes"`
	LinksEnabled                  bool  `json:"linksEnabled"`
	LinksAutoRewriteOnRename      bool  `json:"linksAutoRewriteOnRename"`
	LinksMaxSuggest               int   `json:"linksMaxSuggest"`
	ReviewReminderLeadDays        int   `json:"reviewReminderLeadDays"`
	ReviewReminderIntervalHours   int   `json:"reviewReminderIntervalHours"`
	CapacitySnapshotRetentionDays int   `json:"capacitySnapshotRetentionDays"`
	AnalyticsRetentionDays        int   `json:"analyticsRetentionDays"`
}

func Defaults() Settings {
	return Settings{
		BatchMaxItems:                 200,
		ZipMaxFiles:                   1000,
		ZipMaxBytes:                   2 << 30, // 2 GiB
		LinksEnabled:                  true,
		LinksAutoRewriteOnRename:      true,
		LinksMaxSuggest:               50,
		ReviewReminderLeadDays:        7,
		ReviewReminderIntervalHours:   12,
		CapacitySnapshotRetentionDays: 365,
		AnalyticsRetentionDays:        180,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	rawDef := rawSettings{
		BatchMaxItems:                 d.BatchMaxItems,
		ZipMaxFiles:                   d.ZipMaxFiles,
		ZipMaxBytes:                   d.ZipMaxBytes,
		LinksEnabled:                  d.LinksEnabled,
		LinksAutoRewriteOnRename:      d.LinksAutoRewriteOnRename,
		LinksMaxSuggest:               d.LinksMaxSuggest,
		ReviewReminderLeadDays:        d.ReviewReminderLeadDays,
		ReviewReminderIntervalHours:   d.ReviewReminderIntervalHours,
		CapacitySnapshotRetentionDays: d.CapacitySnapshotRetentionDays,
		AnalyticsRetentionDays:        d.AnalyticsRetentionDays,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, rawDef)
	out := Settings{
		BatchMaxItems:                 loaded.BatchMaxItems,
		ZipMaxFiles:                   loaded.ZipMaxFiles,
		ZipMaxBytes:                   loaded.ZipMaxBytes,
		LinksEnabled:                  loaded.LinksEnabled,
		LinksAutoRewriteOnRename:      loaded.LinksAutoRewriteOnRename,
		LinksMaxSuggest:               loaded.LinksMaxSuggest,
		ReviewReminderLeadDays:        loaded.ReviewReminderLeadDays,
		ReviewReminderIntervalHours:   loaded.ReviewReminderIntervalHours,
		CapacitySnapshotRetentionDays: loaded.CapacitySnapshotRetentionDays,
		AnalyticsRetentionDays:        loaded.AnalyticsRetentionDays,
	}
	if out.BatchMaxItems < 1 || out.BatchMaxItems > 2000 {
		out.BatchMaxItems = d.BatchMaxItems
	}
	if out.ZipMaxFiles < 1 || out.ZipMaxFiles > 20000 {
		out.ZipMaxFiles = d.ZipMaxFiles
	}
	if out.ZipMaxBytes < 1<<20 || out.ZipMaxBytes > 64<<30 {
		out.ZipMaxBytes = d.ZipMaxBytes
	}
	if out.LinksMaxSuggest < 5 || out.LinksMaxSuggest > 200 {
		out.LinksMaxSuggest = d.LinksMaxSuggest
	}
	if out.ReviewReminderLeadDays < 1 || out.ReviewReminderLeadDays > 90 {
		out.ReviewReminderLeadDays = d.ReviewReminderLeadDays
	}
	if out.ReviewReminderIntervalHours < 1 || out.ReviewReminderIntervalHours > 168 {
		out.ReviewReminderIntervalHours = d.ReviewReminderIntervalHours
	}
	if out.CapacitySnapshotRetentionDays < 7 || out.CapacitySnapshotRetentionDays > 3650 {
		out.CapacitySnapshotRetentionDays = d.CapacitySnapshotRetentionDays
	}
	if out.AnalyticsRetentionDays < 7 || out.AnalyticsRetentionDays > 3650 {
		out.AnalyticsRetentionDays = d.AnalyticsRetentionDays
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minBatch, maxBatch := 1.0, 2000.0
	minZipFiles, maxZipFiles := 1.0, 20000.0
	minZipBytes, maxZipBytes := float64(1<<20), float64(64<<30)
	minSuggest, maxSuggest := 5.0, 200.0
	minLead, maxLead := 1.0, 90.0
	minReviewHrs, maxReviewHrs := 1.0, 168.0
	minRetDays, maxRetDays := 7.0, 3650.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.spaces",
		Fields: []runtimecfg.FieldSpec{
			{Key: "batchMaxItems", Type: runtimecfg.TypeInt, Default: 200, Min: &minBatch, Max: &maxBatch, HotReload: true},
			{Key: "zipMaxFiles", Type: runtimecfg.TypeInt, Default: 1000, Min: &minZipFiles, Max: &maxZipFiles, HotReload: true},
			{Key: "zipMaxBytes", Type: runtimecfg.TypeInt, Default: int64(2 << 30), Min: &minZipBytes, Max: &maxZipBytes, HotReload: true},
			{Key: "linksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "linksAutoRewriteOnRename", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "linksMaxSuggest", Type: runtimecfg.TypeInt, Default: 50, Min: &minSuggest, Max: &maxSuggest, HotReload: true},
			{Key: "reviewReminderLeadDays", Type: runtimecfg.TypeInt, Default: 7, Min: &minLead, Max: &maxLead, HotReload: true},
			{Key: "reviewReminderIntervalHours", Type: runtimecfg.TypeInt, Default: 12, Min: &minReviewHrs, Max: &maxReviewHrs, HotReload: true},
			{Key: "capacitySnapshotRetentionDays", Type: runtimecfg.TypeInt, Default: 365, Min: &minRetDays, Max: &maxRetDays, HotReload: true},
			{Key: "analyticsRetentionDays", Type: runtimecfg.TypeInt, Default: 180, Min: &minRetDays, Max: &maxRetDays, HotReload: true},
		},
	}
}
