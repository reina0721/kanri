package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "library.forms"

type Settings struct {
	MaxQuestionsPerForm      int   `json:"maxQuestionsPerForm"`
	GuestAttachmentsEnabled  bool  `json:"guestAttachmentsEnabled"`
	GuestMaxAttachmentBytes  int64 `json:"guestMaxAttachmentBytes"`
	PublicRateLimitPerMinute int   `json:"publicRateLimitPerMinute"`
	AllowPublicAnonymous     bool  `json:"allowPublicAnonymous"`
}

func Default() Settings {
	return Settings{
		MaxQuestionsPerForm:      120,
		GuestAttachmentsEnabled:  true,
		GuestMaxAttachmentBytes:  25 * 1024 * 1024,
		PublicRateLimitPerMinute: 30,
		AllowPublicAnonymous:     true,
	}
}

func Schema() runtimecfg.SchemaSpec {
	def := Default()
	minQ, maxQ := 1.0, 500.0
	minBytes, maxBytes := 1024.0, float64(512*1024*1024)
	minRate, maxRate := 0.0, 1000.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.forms",
		Fields: []runtimecfg.FieldSpec{
			{Key: "maxQuestionsPerForm", Type: runtimecfg.TypeInt, Default: def.MaxQuestionsPerForm, Min: &minQ, Max: &maxQ, HotReload: true},
			{Key: "guestAttachmentsEnabled", Type: runtimecfg.TypeBool, Default: def.GuestAttachmentsEnabled, HotReload: true},
			{Key: "guestMaxAttachmentBytes", Type: runtimecfg.TypeInt, Default: def.GuestMaxAttachmentBytes, Min: &minBytes, Max: &maxBytes, HotReload: true},
			{Key: "publicRateLimitPerMinute", Type: runtimecfg.TypeInt, Default: def.PublicRateLimitPerMinute, Min: &minRate, Max: &maxRate, HotReload: true},
			{Key: "allowPublicAnonymous", Type: runtimecfg.TypeBool, Default: def.AllowPublicAnonymous, HotReload: true},
		},
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	def := Default()
	if reader == nil {
		return def
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, def)
	if loaded.MaxQuestionsPerForm < 1 || loaded.MaxQuestionsPerForm > 500 {
		loaded.MaxQuestionsPerForm = def.MaxQuestionsPerForm
	}
	if loaded.GuestMaxAttachmentBytes < 1024 || loaded.GuestMaxAttachmentBytes > 512*1024*1024 {
		loaded.GuestMaxAttachmentBytes = def.GuestMaxAttachmentBytes
	}
	if loaded.PublicRateLimitPerMinute < 0 || loaded.PublicRateLimitPerMinute > 1000 {
		loaded.PublicRateLimitPerMinute = def.PublicRateLimitPerMinute
	}
	return loaded
}
