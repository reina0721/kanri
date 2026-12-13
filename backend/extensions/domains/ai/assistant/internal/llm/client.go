// Package llm implements OpenAI-compatible (OpenAI, Ollama /v1, vLLM, DeepSeek)
// Chat Completions and Embeddings clients routed via api.OutboundDoer.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/vector"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatResult struct {
	Content          string
	Model            string
	PromptTokens     int
	CompletionTokens int
}

type ProbeResult = api.ProbeResult

func doJSON(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, endpoint, apiKey string, body any) ([]byte, error) {
	if doer == nil {
		return nil, fmt.Errorf("%w: outbound transport unavailable", api.ErrLLMFailed)
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if strings.TrimSpace(apiKey) != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(apiKey)
	}
	status, out, err := doer(ctx, "POST", endpoint, headers, rawBody, cfg.AllowedCIDRs, cfg.AllowHTTPForAllowedCIDRs)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrLLMFailed, err)
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: upstream status %d", api.ErrLLMFailed, status)
	}
	return out, nil
}

func Embed(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if cfg.EmbeddingProvider == "local_hash" || strings.TrimSpace(cfg.EmbeddingBaseURL) == "" {
		vecs := make([][]float32, len(texts))
		for i, t := range texts {
			vecs[i] = vector.LocalHashEmbedding(t)
		}
		return vecs, nil
	}
	base := strings.TrimRight(cfg.EmbeddingBaseURL, "/")
	endpoint := base + "/embeddings"
	if !strings.HasSuffix(base, "/v1") && !strings.Contains(base, "/v1/") {
		endpoint = base + "/v1/embeddings"
	}
	raw, err := doJSON(ctx, doer, cfg, endpoint, cfg.EmbeddingAPIKey, map[string]any{
		"model": cfg.EmbeddingModel,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: invalid embedding payload", api.ErrLLMFailed)
	}
	vecs := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index >= 0 && d.Index < len(vecs) {
			vecs[d.Index] = d.Embedding
		}
	}
	for i := range vecs {
		if len(vecs[i]) == 0 {
			vecs[i] = vector.LocalHashEmbedding(texts[i])
		}
	}
	return vecs, nil
}

func ChatCompletion(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, messages []Message) (ChatResult, error) {
	if strings.TrimSpace(cfg.ChatBaseURL) == "" {
		return ChatResult{}, fmt.Errorf("%w: chatBaseUrl is not configured", api.ErrLLMFailed)
	}
	base := strings.TrimRight(cfg.ChatBaseURL, "/")
	endpoint := base + "/chat/completions"
	if !strings.HasSuffix(base, "/v1") && !strings.Contains(base, "/v1/") {
		endpoint = base + "/v1/chat/completions"
	}
	raw, err := doJSON(ctx, doer, cfg, endpoint, cfg.ChatAPIKey, map[string]any{
		"model":       cfg.ChatModel,
		"messages":    messages,
		"temperature": 0.2,
	})
	if err != nil {
		return ChatResult{}, err
	}
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return ChatResult{}, fmt.Errorf("%w: invalid chat completion payload", api.ErrLLMFailed)
	}
	model := parsed.Model
	if model == "" {
		model = cfg.ChatModel
	}
	promptTok := parsed.Usage.PromptTokens
	compTok := parsed.Usage.CompletionTokens
	if promptTok == 0 {
		for _, m := range messages {
			promptTok += len(m.Content)/4 + 1
		}
	}
	if compTok == 0 {
		compTok = len(parsed.Choices[0].Message.Content)/4 + 1
	}
	return ChatResult{
		Content:          strings.TrimSpace(parsed.Choices[0].Message.Content),
		Model:            model,
		PromptTokens:     promptTok,
		CompletionTokens: compTok,
	}, nil
}

func Probe(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings) ProbeResult {
	start := time.Now()
	res := ProbeResult{VectorOK: true}
	if cfg.VectorBackend == "qdrant" {
		if err := vector.QdrantProbe(ctx, doer, cfg); err != nil {
			res.VectorOK = false
			res.VectorError = "vector_probe_failed"
		}
	}
	if _, err := Embed(ctx, doer, cfg, []string{"kanri connectivity probe"}); err != nil {
		res.EmbeddingError = "embedding_probe_failed"
	} else {
		res.EmbeddingOK = true
	}
	if strings.TrimSpace(cfg.ChatBaseURL) == "" {
		res.ChatError = "chat_not_configured"
	} else if _, err := ChatCompletion(ctx, doer, cfg, []Message{{Role: "user", Content: "Reply with OK"}}); err != nil {
		res.ChatError = "chat_probe_failed"
	} else {
		res.ChatOK = true
	}
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}
