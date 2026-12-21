package config

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "collab.feedback"

var DefaultAllowedMIMETypes = []string{
	"image/png",
	"image/jpeg",
	"image/webp",
	"image/gif",
	"application/pdf",
	"text/plain",
	"text/markdown",
	"application/zip",
}

var DefaultCategories = []string{
	"bug",
	"feature",
	"ux",
	"performance",
	"security",
	"other",
}

type Settings struct {
	Enabled                     bool
	AllowAttachments            bool
	MaxAttachmentsPerSubmission int
	MaxAttachmentsPerReply      int
	MaxAttachmentSizeMB         int
	AllowedAttachmentMIMETypes  []string
	MaxTitleLength              int
	MaxDescriptionLength        int
	AllowUserReplies            bool
	AllowContextCapture         bool
	MaxSubmissionsPerHour       int
	Categories                  []string
	NotifyAdminsOnSubmit        bool
	NotifyUserOnReply           bool
	NotifyUserOnStatusChange    bool
	NotifyAccountIDs            []string
	RetentionDays               int
	AdminBulkMaxItems           int
}

type rawSettings struct {
	Enabled                     bool     `json:"enabled"`
	AllowAttachments            bool     `json:"allowAttachments"`
	MaxAttachmentsPerSubmission int      `json:"maxAttachmentsPerSubmission"`
	MaxAttachmentsPerReply      int      `json:"maxAttachmentsPerReply"`
	MaxAttachmentSizeMB         int      `json:"maxAttachmentSizeMb"`
	AllowedAttachmentMIMETypes  []string `json:"allowedAttachmentMimeTypes"`
	MaxTitleLength              int      `json:"maxTitleLength"`
	MaxDescriptionLength        int      `json:"maxDescriptionLength"`
	AllowUserReplies            bool     `json:"allowUserReplies"`
	AllowContextCapture         bool     `json:"allowContextCapture"`
	MaxSubmissionsPerHour       int      `json:"maxSubmissionsPerHour"`
	Categories                  []string `json:"categories"`
	NotifyAdminsOnSubmit        bool     `json:"notifyAdminsOnSubmit"`
	NotifyUserOnReply           bool     `json:"notifyUserOnReply"`
	NotifyUserOnStatusChange    bool     `json:"notifyUserOnStatusChange"`
	NotifyAccountIDs            []string `json:"notifyAccountIds"`
	RetentionDays               int      `json:"retentionDays"`
	AdminBulkMaxItems           int      `json:"adminBulkMaxItems"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                     true,
		AllowAttachments:            true,
		MaxAttachmentsPerSubmission: 5,
		MaxAttachmentsPerReply:      5,
		MaxAttachmentSizeMB:         10,
		AllowedAttachmentMIMETypes:  slices.Clone(DefaultAllowedMIMETypes),
		MaxTitleLength:              200,
		MaxDescriptionLength:        10000,
		AllowUserReplies:            true,
		AllowContextCapture:         true,
		MaxSubmissionsPerHour:       10,
		Categories:                  slices.Clone(DefaultCategories),
		NotifyAdminsOnSubmit:        true,
		NotifyUserOnReply:           true,
		NotifyUserOnStatusChange:    true,
		NotifyAccountIDs:            []string{},
		RetentionDays:               0,
		AdminBulkMaxItems:           100,
	}
}

func normalizeList(items []string, lower bool) []string {
	out := make([]string, 0, len(items))
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if lower {
			v = strings.ToLower(v)
		}
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                     d.Enabled,
		AllowAttachments:            d.AllowAttachments,
		MaxAttachmentsPerSubmission: d.MaxAttachmentsPerSubmission,
		MaxAttachmentsPerReply:      d.MaxAttachmentsPerReply,
		MaxAttachmentSizeMB:         d.MaxAttachmentSizeMB,
		AllowedAttachmentMIMETypes:  slices.Clone(d.AllowedAttachmentMIMETypes),
		MaxTitleLength:              d.MaxTitleLength,
		MaxDescriptionLength:        d.MaxDescriptionLength,
		AllowUserReplies:            d.AllowUserReplies,
		AllowContextCapture:         d.AllowContextCapture,
		MaxSubmissionsPerHour:       d.MaxSubmissionsPerHour,
		Categories:                  slices.Clone(d.Categories),
		NotifyAdminsOnSubmit:        d.NotifyAdminsOnSubmit,
		NotifyUserOnReply:           d.NotifyUserOnReply,
		NotifyUserOnStatusChange:    d.NotifyUserOnStatusChange,
		NotifyAccountIDs:            slices.Clone(d.NotifyAccountIDs),
		RetentionDays:               d.RetentionDays,
		AdminBulkMaxItems:           d.AdminBulkMaxItems,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                     loaded.Enabled,
		AllowAttachments:            loaded.AllowAttachments,
		MaxAttachmentsPerSubmission: loaded.MaxAttachmentsPerSubmission,
		MaxAttachmentsPerReply:      loaded.MaxAttachmentsPerReply,
		MaxAttachmentSizeMB:         loaded.MaxAttachmentSizeMB,
		AllowedAttachmentMIMETypes:  normalizeList(loaded.AllowedAttachmentMIMETypes, true),
		MaxTitleLength:              loaded.MaxTitleLength,
		MaxDescriptionLength:        loaded.MaxDescriptionLength,
		AllowUserReplies:            loaded.AllowUserReplies,
		AllowContextCapture:         loaded.AllowContextCapture,
		MaxSubmissionsPerHour:       loaded.MaxSubmissionsPerHour,
		Categories:                  normalizeList(loaded.Categories, true),
		NotifyAdminsOnSubmit:        loaded.NotifyAdminsOnSubmit,
		NotifyUserOnReply:           loaded.NotifyUserOnReply,
		NotifyUserOnStatusChange:    loaded.NotifyUserOnStatusChange,
		NotifyAccountIDs:            normalizeList(loaded.NotifyAccountIDs, false),
		RetentionDays:               loaded.RetentionDays,
		AdminBulkMaxItems:           loaded.AdminBulkMaxItems,
	}
	if out.AdminBulkMaxItems < 10 || out.AdminBulkMaxItems > 500 {
		out.AdminBulkMaxItems = d.AdminBulkMaxItems
	}
	if out.MaxAttachmentsPerSubmission < 0 || out.MaxAttachmentsPerSubmission > 20 {
		out.MaxAttachmentsPerSubmission = d.MaxAttachmentsPerSubmission
	}
	if out.MaxAttachmentsPerReply < 0 || out.MaxAttachmentsPerReply > 20 {
		out.MaxAttachmentsPerReply = d.MaxAttachmentsPerReply
	}
	if out.MaxAttachmentSizeMB < 1 || out.MaxAttachmentSizeMB > 100 {
		out.MaxAttachmentSizeMB = d.MaxAttachmentSizeMB
	}
	if len(out.AllowedAttachmentMIMETypes) == 0 {
		out.AllowedAttachmentMIMETypes = slices.Clone(d.AllowedAttachmentMIMETypes)
	}
	if out.MaxTitleLength < 20 || out.MaxTitleLength > 500 {
		out.MaxTitleLength = d.MaxTitleLength
	}
	if out.MaxDescriptionLength < 200 || out.MaxDescriptionLength > 50000 {
		out.MaxDescriptionLength = d.MaxDescriptionLength
	}
	if out.MaxSubmissionsPerHour < 1 || out.MaxSubmissionsPerHour > 200 {
		out.MaxSubmissionsPerHour = d.MaxSubmissionsPerHour
	}
	if len(out.Categories) == 0 {
		out.Categories = slices.Clone(d.Categories)
	}
	if out.RetentionDays < 0 || out.RetentionDays > 3650 {
		out.RetentionDays = d.RetentionDays
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	d := Defaults()
	minZero := 0.0
	maxAtt := 20.0
	minSize, maxSize := 1.0, 100.0
	minTitle, maxTitle := 20.0, 500.0
	minDesc, maxDesc := 200.0, 50000.0
	minRate, maxRate := 1.0, 200.0
	maxRetention := 3650.0
	minBulk, maxBulk := 10.0, 500.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.feedback",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: d.Enabled, HotReload: true},
			{Key: "allowAttachments", Type: runtimecfg.TypeBool, Default: d.AllowAttachments, HotReload: true},
			{Key: "maxAttachmentsPerSubmission", Type: runtimecfg.TypeInt, Default: d.MaxAttachmentsPerSubmission, Min: &minZero, Max: &maxAtt, HotReload: true},
			{Key: "maxAttachmentsPerReply", Type: runtimecfg.TypeInt, Default: d.MaxAttachmentsPerReply, Min: &minZero, Max: &maxAtt, HotReload: true},
			{Key: "maxAttachmentSizeMb", Type: runtimecfg.TypeInt, Default: d.MaxAttachmentSizeMB, Min: &minSize, Max: &maxSize, HotReload: true},
			{Key: "allowedAttachmentMimeTypes", Type: runtimecfg.TypeStringList, Default: d.AllowedAttachmentMIMETypes, HotReload: true},
			{Key: "maxTitleLength", Type: runtimecfg.TypeInt, Default: d.MaxTitleLength, Min: &minTitle, Max: &maxTitle, HotReload: true},
			{Key: "maxDescriptionLength", Type: runtimecfg.TypeInt, Default: d.MaxDescriptionLength, Min: &minDesc, Max: &maxDesc, HotReload: true},
			{Key: "allowUserReplies", Type: runtimecfg.TypeBool, Default: d.AllowUserReplies, HotReload: true},
			{Key: "allowContextCapture", Type: runtimecfg.TypeBool, Default: d.AllowContextCapture, HotReload: true},
			{Key: "maxSubmissionsPerHour", Type: runtimecfg.TypeInt, Default: d.MaxSubmissionsPerHour, Min: &minRate, Max: &maxRate, HotReload: true},
			{Key: "categories", Type: runtimecfg.TypeStringList, Default: d.Categories, HotReload: true},
			{Key: "notifyAdminsOnSubmit", Type: runtimecfg.TypeBool, Default: d.NotifyAdminsOnSubmit, HotReload: true},
			{Key: "notifyUserOnReply", Type: runtimecfg.TypeBool, Default: d.NotifyUserOnReply, HotReload: true},
			{Key: "notifyUserOnStatusChange", Type: runtimecfg.TypeBool, Default: d.NotifyUserOnStatusChange, HotReload: true},
			{Key: "notifyAccountIds", Type: runtimecfg.TypeStringList, Default: d.NotifyAccountIDs, HotReload: true},
			{Key: "retentionDays", Type: runtimecfg.TypeInt, Default: d.RetentionDays, Min: &minZero, Max: &maxRetention, HotReload: true},
			{Key: "adminBulkMaxItems", Type: runtimecfg.TypeInt, Default: d.AdminBulkMaxItems, Min: &minBulk, Max: &maxBulk, HotReload: true},
		},
	}
}
