package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
)

const Namespace = "search.engine"

type Settings struct {
	Enabled              bool
	Driver               string
	Endpoint             string
	APIKey               string
	Username             string
	Password             string
	IndexName            string
	DataDir              string
	AllowedInternalCIDRs []string
	Analyzer             string
	ACLFilterMaxRounds   int
	IndexFolders         bool
	MaxExtractBytes      int64
	SnippetLength        int
	AutoIndexOnChange    bool
}

type rawSettings struct {
	Enabled              bool   `json:"enabled"`
	Driver               string `json:"driver"`
	Endpoint             string `json:"endpoint"`
	APIKey               string `json:"apiKey"`
	Username             string `json:"username"`
	Password             string `json:"password"`
	IndexName            string `json:"indexName"`
	DataDir              string `json:"dataDir"`
	AllowedInternalCIDRs string `json:"allowedInternalCidrs"`
	Analyzer             string `json:"analyzer"`
	ACLFilterMaxRounds   int    `json:"aclFilterMaxRounds"`
	IndexFolders         bool   `json:"indexFolders"`
	MaxExtractBytes      int64  `json:"maxExtractBytes"`
	SnippetLength        int    `json:"snippetLength"`
	AutoIndexOnChange    bool   `json:"autoIndexOnChange"`
}

func Defaults() Settings {
	return Settings{
		Enabled:            true,
		Driver:             "embedded",
		IndexName:          "kanri_nodes",
		DataDir:            "data/search-index",
		Analyzer:           "gse",
		ACLFilterMaxRounds: 4,
		IndexFolders:       true,
		MaxExtractBytes:    16 << 20, // 16 MiB
		SnippetLength:      200,
		AutoIndexOnChange:  true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:            d.Enabled,
		Driver:             d.Driver,
		IndexName:          d.IndexName,
		DataDir:            d.DataDir,
		Analyzer:           d.Analyzer,
		ACLFilterMaxRounds: d.ACLFilterMaxRounds,
		IndexFolders:       d.IndexFolders,
		MaxExtractBytes:    d.MaxExtractBytes,
		SnippetLength:      d.SnippetLength,
		AutoIndexOnChange:  d.AutoIndexOnChange,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:              loaded.Enabled,
		Driver:               strings.ToLower(strings.TrimSpace(loaded.Driver)),
		Endpoint:             strings.TrimRight(strings.TrimSpace(loaded.Endpoint), "/"),
		APIKey:               strings.TrimSpace(loaded.APIKey),
		Username:             strings.TrimSpace(loaded.Username),
		Password:             strings.TrimSpace(loaded.Password),
		IndexName:            strings.TrimSpace(loaded.IndexName),
		DataDir:              strings.TrimSpace(loaded.DataDir),
		AllowedInternalCIDRs: splitCSV(loaded.AllowedInternalCIDRs),
		Analyzer:             strings.ToLower(strings.TrimSpace(loaded.Analyzer)),
		ACLFilterMaxRounds:   loaded.ACLFilterMaxRounds,
		IndexFolders:         loaded.IndexFolders,
		MaxExtractBytes:      loaded.MaxExtractBytes,
		SnippetLength:        loaded.SnippetLength,
		AutoIndexOnChange:    loaded.AutoIndexOnChange,
	}
	if out.Driver == "" {
		out.Driver = d.Driver
	}
	if out.IndexName == "" {
		out.IndexName = d.IndexName
	}
	if out.DataDir == "" {
		out.DataDir = d.DataDir
	}
	switch out.Analyzer {
	case "gse", "cjk", "standard":
	default:
		out.Analyzer = d.Analyzer
	}
	if out.ACLFilterMaxRounds < 1 || out.ACLFilterMaxRounds > 10 {
		out.ACLFilterMaxRounds = d.ACLFilterMaxRounds
	}
	if out.MaxExtractBytes <= 0 || out.MaxExtractBytes > 128<<20 {
		out.MaxExtractBytes = d.MaxExtractBytes
	}
	if out.SnippetLength < 40 || out.SnippetLength > 1000 {
		out.SnippetLength = d.SnippetLength
	}
	return out
}

func ToIndexRuntimeSettings(s Settings) searchindex.RuntimeSettings {
	return searchindex.RuntimeSettings{
		Driver:               s.Driver,
		Endpoint:             s.Endpoint,
		APIKey:               s.APIKey,
		Username:             s.Username,
		Password:             s.Password,
		IndexName:            s.IndexName,
		DataDir:              s.DataDir,
		Analyzer:             s.Analyzer,
		AllowedInternalCIDRs: s.AllowedInternalCIDRs,
	}
}

func Schema() runtimecfg.SchemaSpec {
	minBytes := float64(64 << 10)
	maxBytes := float64(128 << 20)
	minSnip := 40.0
	maxSnip := 1000.0
	minRounds := 1.0
	maxRounds := 10.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.search",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "driver", Type: runtimecfg.TypeString, Default: "embedded", Enum: []string{"embedded", "meilisearch", "opensearch"}, HotReload: true},
			{Key: "endpoint", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "apiKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "username", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "password", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "indexName", Type: runtimecfg.TypeString, Default: "kanri_nodes", HotReload: true},
			{Key: "dataDir", Type: runtimecfg.TypeString, Default: "data/search-index", HotReload: true},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "analyzer", Type: runtimecfg.TypeString, Default: "gse", Enum: []string{"gse", "cjk", "standard"}, HotReload: true},
			{Key: "aclFilterMaxRounds", Type: runtimecfg.TypeInt, Default: 4, Min: &minRounds, Max: &maxRounds, HotReload: true},
			{Key: "indexFolders", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxExtractBytes", Type: runtimecfg.TypeInt, Default: 16 << 20, Min: &minBytes, Max: &maxBytes, HotReload: true},
			{Key: "snippetLength", Type: runtimecfg.TypeInt, Default: 200, Min: &minSnip, Max: &maxSnip, HotReload: true},
			{Key: "autoIndexOnChange", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
