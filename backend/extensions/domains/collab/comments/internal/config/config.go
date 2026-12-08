package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "collab.comments"

type Settings struct {
	Enabled               bool
	MaxBodyLength         int
	MaxMentionsPerComment int
	AllowVersionAnchors   bool
	NotifyOnReply         bool
}

type rawSettings struct {
	Enabled               bool `json:"enabled"`
	MaxBodyLength         int  `json:"maxBodyLength"`
	MaxMentionsPerComment int  `json:"maxMentionsPerComment"`
	AllowVersionAnchors   bool `json:"allowVersionAnchors"`
	NotifyOnReply         bool `json:"notifyOnReply"`
}

func Defaults() Settings {
	return Settings{
		Enabled:               true,
		MaxBodyLength:         4000,
		MaxMentionsPerComment: 20,
		AllowVersionAnchors:   true,
		NotifyOnReply:         true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:               d.Enabled,
		MaxBodyLength:         d.MaxBodyLength,
		MaxMentionsPerComment: d.MaxMentionsPerComment,
		AllowVersionAnchors:   d.AllowVersionAnchors,
		NotifyOnReply:         d.NotifyOnReply,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:               loaded.Enabled,
		MaxBodyLength:         loaded.MaxBodyLength,
		MaxMentionsPerComment: loaded.MaxMentionsPerComment,
		AllowVersionAnchors:   loaded.AllowVersionAnchors,
		NotifyOnReply:         loaded.NotifyOnReply,
	}
	if out.MaxBodyLength < 50 || out.MaxBodyLength > 20000 {
		out.MaxBodyLength = d.MaxBodyLength
	}
	if out.MaxMentionsPerComment < 1 || out.MaxMentionsPerComment > 50 {
		out.MaxMentionsPerComment = d.MaxMentionsPerComment
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minBody := 50.0
	maxBody := 20000.0
	minMentions := 1.0
	maxMentions := 50.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.comments",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxBodyLength", Type: runtimecfg.TypeInt, Default: 4000, Min: &minBody, Max: &maxBody, HotReload: true},
			{Key: "maxMentionsPerComment", Type: runtimecfg.TypeInt, Default: 20, Min: &minMentions, Max: &maxMentions, HotReload: true},
			{Key: "allowVersionAnchors", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "notifyOnReply", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}
