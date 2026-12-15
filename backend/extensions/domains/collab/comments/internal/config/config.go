package config

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "collab.comments"

var DefaultAllowedAttachmentMIMETypes = []string{
	"image/png",
	"image/jpeg",
	"image/webp",
	"image/gif",
	"application/pdf",
	"text/plain",
	"text/markdown",
	"application/zip",
}

type Settings struct {
	Enabled                    bool
	MaxBodyLength              int
	MaxMentionsPerComment      int
	AllowVersionAnchors        bool
	NotifyOnReply              bool
	AllowAttachments           bool
	MaxAttachmentsPerComment   int
	MaxAttachmentSizeMB        int
	AllowedAttachmentMIMETypes []string
}

type rawSettings struct {
	Enabled                    bool     `json:"enabled"`
	MaxBodyLength              int      `json:"maxBodyLength"`
	MaxMentionsPerComment      int      `json:"maxMentionsPerComment"`
	AllowVersionAnchors        bool     `json:"allowVersionAnchors"`
	NotifyOnReply              bool     `json:"notifyOnReply"`
	AllowAttachments           bool     `json:"allowAttachments"`
	MaxAttachmentsPerComment   int      `json:"maxAttachmentsPerComment"`
	MaxAttachmentSizeMB        int      `json:"maxAttachmentSizeMb"`
	AllowedAttachmentMIMETypes []string `json:"allowedAttachmentMimeTypes"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                    true,
		MaxBodyLength:              4000,
		MaxMentionsPerComment:      20,
		AllowVersionAnchors:        true,
		NotifyOnReply:              true,
		AllowAttachments:           true,
		MaxAttachmentsPerComment:   5,
		MaxAttachmentSizeMB:        10,
		AllowedAttachmentMIMETypes: slices.Clone(DefaultAllowedAttachmentMIMETypes),
	}
}

func normalizeMIMEs(items []string) []string {
	out := make([]string, 0, len(items))
	for _, raw := range items {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                    d.Enabled,
		MaxBodyLength:              d.MaxBodyLength,
		MaxMentionsPerComment:      d.MaxMentionsPerComment,
		AllowVersionAnchors:        d.AllowVersionAnchors,
		NotifyOnReply:              d.NotifyOnReply,
		AllowAttachments:           d.AllowAttachments,
		MaxAttachmentsPerComment:   d.MaxAttachmentsPerComment,
		MaxAttachmentSizeMB:        d.MaxAttachmentSizeMB,
		AllowedAttachmentMIMETypes: slices.Clone(d.AllowedAttachmentMIMETypes),
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                    loaded.Enabled,
		MaxBodyLength:              loaded.MaxBodyLength,
		MaxMentionsPerComment:      loaded.MaxMentionsPerComment,
		AllowVersionAnchors:        loaded.AllowVersionAnchors,
		NotifyOnReply:              loaded.NotifyOnReply,
		AllowAttachments:           loaded.AllowAttachments,
		MaxAttachmentsPerComment:   loaded.MaxAttachmentsPerComment,
		MaxAttachmentSizeMB:        loaded.MaxAttachmentSizeMB,
		AllowedAttachmentMIMETypes: normalizeMIMEs(loaded.AllowedAttachmentMIMETypes),
	}
	if out.MaxBodyLength < 50 || out.MaxBodyLength > 20000 {
		out.MaxBodyLength = d.MaxBodyLength
	}
	if out.MaxMentionsPerComment < 1 || out.MaxMentionsPerComment > 50 {
		out.MaxMentionsPerComment = d.MaxMentionsPerComment
	}
	if out.MaxAttachmentsPerComment < 0 || out.MaxAttachmentsPerComment > 10 {
		out.MaxAttachmentsPerComment = d.MaxAttachmentsPerComment
	}
	if out.MaxAttachmentSizeMB < 1 || out.MaxAttachmentSizeMB > 100 {
		out.MaxAttachmentSizeMB = d.MaxAttachmentSizeMB
	}
	if len(out.AllowedAttachmentMIMETypes) == 0 {
		out.AllowedAttachmentMIMETypes = slices.Clone(d.AllowedAttachmentMIMETypes)
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	d := Defaults()
	minBody := 50.0
	maxBody := 20000.0
	minMentions := 1.0
	maxMentions := 50.0
	minAtt, maxAtt := 0.0, 10.0
	minSize, maxSize := 1.0, 100.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.comments",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxBodyLength", Type: runtimecfg.TypeInt, Default: 4000, Min: &minBody, Max: &maxBody, HotReload: true},
			{Key: "maxMentionsPerComment", Type: runtimecfg.TypeInt, Default: 20, Min: &minMentions, Max: &maxMentions, HotReload: true},
			{Key: "allowVersionAnchors", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "notifyOnReply", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowAttachments", Type: runtimecfg.TypeBool, Default: d.AllowAttachments, HotReload: true},
			{Key: "maxAttachmentsPerComment", Type: runtimecfg.TypeInt, Default: d.MaxAttachmentsPerComment, Min: &minAtt, Max: &maxAtt, HotReload: true},
			{Key: "maxAttachmentSizeMb", Type: runtimecfg.TypeInt, Default: d.MaxAttachmentSizeMB, Min: &minSize, Max: &maxSize, HotReload: true},
			{Key: "allowedAttachmentMimeTypes", Type: runtimecfg.TypeStringList, Default: d.AllowedAttachmentMIMETypes, HotReload: true},
		},
	}
}
