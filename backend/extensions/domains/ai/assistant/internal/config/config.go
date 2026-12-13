package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "ai.assistant"

type Settings struct {
	Enabled                  bool
	ChatProvider             string // "openai_compatible" | "ollama" | "vllm"
	ChatBaseURL              string
	ChatAPIKey               string
	ChatModel                string
	EmbeddingProvider        string // "openai_compatible" | "ollama" | "local_hash"
	EmbeddingBaseURL         string
	EmbeddingAPIKey          string
	EmbeddingModel           string
	VectorBackend            string // "embedded_hnsw" | "qdrant"
	QdrantURL                string
	QdrantAPIKey             string
	QdrantCollection         string
	AllowedCIDRs             []string
	AllowHTTPForAllowedCIDRs bool
	AllowedSpaceIDs          []string
	RedactPIIBeforeLLM       bool
	DailyTokenQuotaPerUser   int64
	MaxContextChunks         int
	ChunkSizeChars           int
	SemanticSearchEnabled    bool
	RagEnabled               bool
	EditorAssistEnabled      bool
}

type rawSettings struct {
	Enabled                  bool   `json:"enabled"`
	ChatProvider             string `json:"chatProvider"`
	ChatBaseURL              string `json:"chatBaseUrl"`
	ChatAPIKey               string `json:"chatApiKey"`
	ChatModel                string `json:"chatModel"`
	EmbeddingProvider        string `json:"embeddingProvider"`
	EmbeddingBaseURL         string `json:"embeddingBaseUrl"`
	EmbeddingAPIKey          string `json:"embeddingApiKey"`
	EmbeddingModel           string `json:"embeddingModel"`
	VectorBackend            string `json:"vectorBackend"`
	QdrantURL                string `json:"qdrantUrl"`
	QdrantAPIKey             string `json:"qdrantApiKey"`
	QdrantCollection         string `json:"qdrantCollection"`
	AllowedCIDRs             string `json:"allowedCidrs"`
	AllowHTTPForAllowedCIDRs bool   `json:"allowHttpForAllowedCidrs"`
	AllowedSpaceIDs          string `json:"allowedSpaceIds"`
	RedactPIIBeforeLLM       bool   `json:"redactPiiBeforeLlm"`
	DailyTokenQuotaPerUser   int64  `json:"dailyTokenQuotaPerUser"`
	MaxContextChunks         int    `json:"maxContextChunks"`
	ChunkSizeChars           int    `json:"chunkSizeChars"`
	SemanticSearchEnabled    bool   `json:"semanticSearchEnabled"`
	RagEnabled               bool   `json:"ragEnabled"`
	EditorAssistEnabled      bool   `json:"editorAssistEnabled"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                  false,
		ChatProvider:             "openai_compatible",
		ChatBaseURL:              "",
		ChatModel:                "gpt-4o-mini",
		EmbeddingProvider:        "local_hash",
		EmbeddingBaseURL:         "",
		EmbeddingModel:           "text-embedding-3-small",
		VectorBackend:            "embedded_hnsw",
		QdrantCollection:         "kanri_chunks",
		AllowHTTPForAllowedCIDRs: false,
		RedactPIIBeforeLLM:       true,
		DailyTokenQuotaPerUser:   100000,
		MaxContextChunks:         6,
		ChunkSizeChars:           1000,
		SemanticSearchEnabled:    true,
		RagEnabled:               true,
		EditorAssistEnabled:      true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                  d.Enabled,
		ChatProvider:             d.ChatProvider,
		ChatModel:                d.ChatModel,
		EmbeddingProvider:        d.EmbeddingProvider,
		EmbeddingModel:           d.EmbeddingModel,
		VectorBackend:            d.VectorBackend,
		QdrantCollection:         d.QdrantCollection,
		AllowHTTPForAllowedCIDRs: d.AllowHTTPForAllowedCIDRs,
		RedactPIIBeforeLLM:       d.RedactPIIBeforeLLM,
		DailyTokenQuotaPerUser:   d.DailyTokenQuotaPerUser,
		MaxContextChunks:         d.MaxContextChunks,
		ChunkSizeChars:           d.ChunkSizeChars,
		SemanticSearchEnabled:    d.SemanticSearchEnabled,
		RagEnabled:               d.RagEnabled,
		EditorAssistEnabled:      d.EditorAssistEnabled,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)

	chatProv := strings.ToLower(strings.TrimSpace(loaded.ChatProvider))
	if chatProv != "openai_compatible" && chatProv != "ollama" && chatProv != "vllm" {
		chatProv = d.ChatProvider
	}
	embProv := strings.ToLower(strings.TrimSpace(loaded.EmbeddingProvider))
	if embProv != "openai_compatible" && embProv != "ollama" && embProv != "local_hash" {
		embProv = d.EmbeddingProvider
	}
	vecBackend := strings.ToLower(strings.TrimSpace(loaded.VectorBackend))
	if vecBackend != "embedded_hnsw" && vecBackend != "qdrant" {
		vecBackend = d.VectorBackend
	}
	qCol := strings.TrimSpace(loaded.QdrantCollection)
	if qCol == "" {
		qCol = d.QdrantCollection
	}
	quota := loaded.DailyTokenQuotaPerUser
	if quota < 1000 || quota > 10000000 {
		quota = d.DailyTokenQuotaPerUser
	}
	maxChunks := loaded.MaxContextChunks
	if maxChunks < 1 || maxChunks > 20 {
		maxChunks = d.MaxContextChunks
	}
	chunkSize := loaded.ChunkSizeChars
	if chunkSize < 200 || chunkSize > 4000 {
		chunkSize = d.ChunkSizeChars
	}
	return Settings{
		Enabled:                  loaded.Enabled,
		ChatProvider:             chatProv,
		ChatBaseURL:              strings.TrimRight(strings.TrimSpace(loaded.ChatBaseURL), "/"),
		ChatAPIKey:               strings.TrimSpace(loaded.ChatAPIKey),
		ChatModel:                strings.TrimSpace(loaded.ChatModel),
		EmbeddingProvider:        embProv,
		EmbeddingBaseURL:         strings.TrimRight(strings.TrimSpace(loaded.EmbeddingBaseURL), "/"),
		EmbeddingAPIKey:          strings.TrimSpace(loaded.EmbeddingAPIKey),
		EmbeddingModel:           strings.TrimSpace(loaded.EmbeddingModel),
		VectorBackend:            vecBackend,
		QdrantURL:                strings.TrimRight(strings.TrimSpace(loaded.QdrantURL), "/"),
		QdrantAPIKey:             strings.TrimSpace(loaded.QdrantAPIKey),
		QdrantCollection:         qCol,
		AllowedCIDRs:             splitCSV(loaded.AllowedCIDRs),
		AllowHTTPForAllowedCIDRs: loaded.AllowHTTPForAllowedCIDRs,
		AllowedSpaceIDs:          splitCSV(loaded.AllowedSpaceIDs),
		RedactPIIBeforeLLM:       loaded.RedactPIIBeforeLLM,
		DailyTokenQuotaPerUser:   quota,
		MaxContextChunks:         maxChunks,
		ChunkSizeChars:           chunkSize,
		SemanticSearchEnabled:    loaded.SemanticSearchEnabled,
		RagEnabled:               loaded.RagEnabled,
		EditorAssistEnabled:      loaded.EditorAssistEnabled,
	}
}

func Schema() runtimecfg.SchemaSpec {
	f := func(v float64) *float64 { return &v }
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.ai",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "chatProvider", Type: runtimecfg.TypeString, Default: "openai_compatible", Enum: []string{"openai_compatible", "ollama", "vllm"}, HotReload: true},
			{Key: "chatBaseUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "chatApiKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "chatModel", Type: runtimecfg.TypeString, Default: "gpt-4o-mini", HotReload: true},
			{Key: "embeddingProvider", Type: runtimecfg.TypeString, Default: "local_hash", Enum: []string{"openai_compatible", "ollama", "local_hash"}, HotReload: true},
			{Key: "embeddingBaseUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "embeddingApiKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "embeddingModel", Type: runtimecfg.TypeString, Default: "text-embedding-3-small", HotReload: true},
			{Key: "vectorBackend", Type: runtimecfg.TypeString, Default: "embedded_hnsw", Enum: []string{"embedded_hnsw", "qdrant"}, HotReload: true},
			{Key: "qdrantUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "qdrantApiKey", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "qdrantCollection", Type: runtimecfg.TypeString, Default: "kanri_chunks", HotReload: true},
			{Key: "allowedCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "allowHttpForAllowedCidrs", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "allowedSpaceIds", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "redactPiiBeforeLlm", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "dailyTokenQuotaPerUser", Type: runtimecfg.TypeInt, Default: 100000, Min: f(1000), Max: f(10000000), HotReload: true},
			{Key: "maxContextChunks", Type: runtimecfg.TypeInt, Default: 6, Min: f(1), Max: f(20), HotReload: true},
			{Key: "chunkSizeChars", Type: runtimecfg.TypeInt, Default: 1000, Min: f(200), Max: f(4000), HotReload: true},
			{Key: "semanticSearchEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "ragEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "editorAssistEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}

func splitCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
