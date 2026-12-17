package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace = "library.spaces"

	OnOwnerTeamDeletedDetachToParent = "detach_to_parent"
	OnOwnerTeamDeletedDetach         = "detach"
	OnOwnerTeamDeletedBlock          = "block"
)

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
	ImportEnabled                 bool
	ImportMaxArchiveMB            int
	ImportMaxFiles                int
	ImportMaxDepth                int
	RecentMaxPerUser              int
	MaxSpacesPerUser              int
	AllowTeamOwnersCreateSpaces   bool
	AllowCrossDepartmentSpaces    bool
	OnOwnerTeamDeleted            string
	DefaultPublicAccessPreset     string
	MaxInlineTextBytes            int64
}

type rawSettings struct {
	BatchMaxItems                 int    `json:"batchMaxItems"`
	ZipMaxFiles                   int    `json:"zipMaxFiles"`
	ZipMaxBytes                   int64  `json:"zipMaxBytes"`
	LinksEnabled                  bool   `json:"linksEnabled"`
	LinksAutoRewriteOnRename      bool   `json:"linksAutoRewriteOnRename"`
	LinksMaxSuggest               int    `json:"linksMaxSuggest"`
	ReviewReminderLeadDays        int    `json:"reviewReminderLeadDays"`
	ReviewReminderIntervalHours   int    `json:"reviewReminderIntervalHours"`
	CapacitySnapshotRetentionDays int    `json:"capacitySnapshotRetentionDays"`
	AnalyticsRetentionDays        int    `json:"analyticsRetentionDays"`
	ImportEnabled                 bool   `json:"importEnabled"`
	ImportMaxArchiveMB            int    `json:"importMaxArchiveMb"`
	ImportMaxFiles                int    `json:"importMaxFiles"`
	ImportMaxDepth                int    `json:"importMaxDepth"`
	RecentMaxPerUser              int    `json:"recentMaxPerUser"`
	MaxSpacesPerUser              int    `json:"maxSpacesPerUser"`
	AllowTeamOwnersCreateSpaces   bool   `json:"allowTeamOwnersCreateSpaces"`
	AllowCrossDepartmentSpaces    bool   `json:"allowCrossDepartmentSpaces"`
	OnOwnerTeamDeleted            string `json:"onOwnerTeamDeleted"`
	DefaultPublicAccessPreset     string `json:"defaultPublicAccessPreset"`
	MaxInlineTextBytes            int64  `json:"maxInlineTextBytes"`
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
		ImportEnabled:                 true,
		ImportMaxArchiveMB:            200,
		ImportMaxFiles:                5000,
		ImportMaxDepth:                20,
		RecentMaxPerUser:              100,
		MaxSpacesPerUser:              0,
		AllowTeamOwnersCreateSpaces:   true,
		AllowCrossDepartmentSpaces:    true,
		OnOwnerTeamDeleted:            OnOwnerTeamDeletedDetachToParent,
		DefaultPublicAccessPreset:     "none",
		MaxInlineTextBytes:            4 << 20,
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
		ImportEnabled:                 d.ImportEnabled,
		ImportMaxArchiveMB:            d.ImportMaxArchiveMB,
		ImportMaxFiles:                d.ImportMaxFiles,
		ImportMaxDepth:                d.ImportMaxDepth,
		RecentMaxPerUser:              d.RecentMaxPerUser,
		MaxSpacesPerUser:              d.MaxSpacesPerUser,
		AllowTeamOwnersCreateSpaces:   d.AllowTeamOwnersCreateSpaces,
		AllowCrossDepartmentSpaces:    d.AllowCrossDepartmentSpaces,
		OnOwnerTeamDeleted:            d.OnOwnerTeamDeleted,
		DefaultPublicAccessPreset:     d.DefaultPublicAccessPreset,
		MaxInlineTextBytes:            d.MaxInlineTextBytes,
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
		ImportEnabled:                 loaded.ImportEnabled,
		ImportMaxArchiveMB:            loaded.ImportMaxArchiveMB,
		ImportMaxFiles:                loaded.ImportMaxFiles,
		ImportMaxDepth:                loaded.ImportMaxDepth,
		RecentMaxPerUser:              loaded.RecentMaxPerUser,
		MaxSpacesPerUser:              loaded.MaxSpacesPerUser,
		AllowTeamOwnersCreateSpaces:   loaded.AllowTeamOwnersCreateSpaces,
		AllowCrossDepartmentSpaces:    loaded.AllowCrossDepartmentSpaces,
		OnOwnerTeamDeleted:            loaded.OnOwnerTeamDeleted,
		DefaultPublicAccessPreset:     loaded.DefaultPublicAccessPreset,
		MaxInlineTextBytes:            loaded.MaxInlineTextBytes,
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
	if out.ImportMaxArchiveMB < 1 || out.ImportMaxArchiveMB > 2048 {
		out.ImportMaxArchiveMB = d.ImportMaxArchiveMB
	}
	if out.ImportMaxFiles < 10 || out.ImportMaxFiles > 50000 {
		out.ImportMaxFiles = d.ImportMaxFiles
	}
	if out.ImportMaxDepth < 1 || out.ImportMaxDepth > 64 {
		out.ImportMaxDepth = d.ImportMaxDepth
	}
	if out.RecentMaxPerUser < 10 || out.RecentMaxPerUser > 500 {
		out.RecentMaxPerUser = d.RecentMaxPerUser
	}
	if out.MaxSpacesPerUser < 0 || out.MaxSpacesPerUser > 10000 {
		out.MaxSpacesPerUser = d.MaxSpacesPerUser
	}
	switch out.OnOwnerTeamDeleted {
	case OnOwnerTeamDeletedDetachToParent, OnOwnerTeamDeletedDetach, OnOwnerTeamDeletedBlock:
	default:
		out.OnOwnerTeamDeleted = d.OnOwnerTeamDeleted
	}
	switch out.DefaultPublicAccessPreset {
	case "none", "viewer", "reader":
	default:
		out.DefaultPublicAccessPreset = d.DefaultPublicAccessPreset
	}
	if out.MaxInlineTextBytes < 65536 || out.MaxInlineTextBytes > 64<<20 {
		out.MaxInlineTextBytes = d.MaxInlineTextBytes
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
	minImportMB, maxImportMB := 1.0, 2048.0
	minImportFiles, maxImportFiles := 10.0, 50000.0
	minImportDepth, maxImportDepth := 1.0, 64.0
	minRecent, maxRecent := 10.0, 500.0
	minMaxSpaces, maxMaxSpaces := 0.0, 10000.0
	minInlineText, maxInlineText := float64(65536), float64(64<<20)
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
			{Key: "importEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "importMaxArchiveMb", Type: runtimecfg.TypeInt, Default: 200, Min: &minImportMB, Max: &maxImportMB, HotReload: true},
			{Key: "importMaxFiles", Type: runtimecfg.TypeInt, Default: 5000, Min: &minImportFiles, Max: &maxImportFiles, HotReload: true},
			{Key: "importMaxDepth", Type: runtimecfg.TypeInt, Default: 20, Min: &minImportDepth, Max: &maxImportDepth, HotReload: true},
			{Key: "recentMaxPerUser", Type: runtimecfg.TypeInt, Default: 100, Min: &minRecent, Max: &maxRecent, HotReload: true},
			{Key: "maxSpacesPerUser", Type: runtimecfg.TypeInt, Default: 0, Min: &minMaxSpaces, Max: &maxMaxSpaces, HotReload: true, DescriptionKey: "spaces.cfg_max_spaces_per_user"},
			{Key: "allowTeamOwnersCreateSpaces", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "spaces.cfg_allow_team_owners_create_spaces"},
			{Key: "allowCrossDepartmentSpaces", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "spaces.cfg_allow_cross_department_spaces"},
			{Key: "onOwnerTeamDeleted", Type: runtimecfg.TypeString, Default: OnOwnerTeamDeletedDetachToParent, Enum: []string{OnOwnerTeamDeletedDetachToParent, OnOwnerTeamDeletedDetach, OnOwnerTeamDeletedBlock}, HotReload: true, DescriptionKey: "spaces.cfg_on_owner_team_deleted"},
			{Key: "defaultPublicAccessPreset", Type: runtimecfg.TypeString, Default: "none", Enum: []string{"none", "viewer", "reader"}, HotReload: true, DescriptionKey: "spaces.cfg_default_public_access_preset"},
			{Key: "maxInlineTextBytes", Type: runtimecfg.TypeInt, Default: int64(4 << 20), Min: &minInlineText, Max: &maxInlineText, HotReload: true, DescriptionKey: "spaces.cfg_max_inline_text_bytes"},
		},
	}
}
