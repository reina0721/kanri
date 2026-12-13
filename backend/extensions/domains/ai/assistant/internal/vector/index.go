// Package vector provides an embedded pure-Go HNSW vector index (github.com/fogfish/hnsw, MIT),
// an optional external Qdrant HTTP REST adapter via outboundhttp.safe-client@1,
// deterministic local trigram embeddings, and Reciprocal Rank Fusion (RRF).
package vector

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/fogfish/hnsw"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/config"
)

type Candidate struct {
	ChunkID string
	Score   float64
}

// LocalHashEmbedding produces a deterministic 128-dim L2-normalized character/word trigram
// embedding vector suitable for zero-dependency offline semantic matching and testing.
func LocalHashEmbedding(text string) []float32 {
	const dims = 128
	vec := make([]float32, dims)
	clean := strings.ToLower(strings.TrimSpace(text))
	if clean == "" {
		return vec
	}
	runes := []rune(clean)
	addToken := func(tok string, weight float32) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(tok))
		v := h.Sum32()
		idx := v % dims
		sign := float32(1)
		if (v>>16)&1 == 1 {
			sign = -1
		}
		vec[idx] += sign * weight
	}
	for _, word := range strings.Fields(clean) {
		addToken("w:"+word, 2.0)
	}
	for i := 0; i+3 <= len(runes); i++ {
		addToken("g:"+string(runes[i:i+3]), 1.0)
	}
	var norm float64
	for _, v := range vec {
		norm += float64(v) * float64(v)
	}
	if norm > 0 {
		inv := float32(1.0 / math.Sqrt(norm))
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

type indexedVec struct {
	ID  string
	Vec []float32
}

type cosineSurface struct{}

func (cosineSurface) Equal(a, b indexedVec) bool { return a.ID == b.ID }
func (cosineSurface) Distance(a, b indexedVec) float32 {
	return float32(1.0 - CosineSimilarity(a.Vec, b.Vec))
}

// EmbeddedIndex wraps github.com/fogfish/hnsw (MIT, pure-Go cross-platform) with thread-safe hydration and CRUD.
type EmbeddedIndex struct {
	mu       sync.RWMutex
	hydrated bool
	graph    *hnsw.HNSW[indexedVec]
	vectors  map[string][]float32
	deleted  map[string]struct{}
}

func NewEmbeddedIndex() *EmbeddedIndex {
	return &EmbeddedIndex{
		graph:   hnsw.New[indexedVec](cosineSurface{}),
		vectors: map[string][]float32{},
		deleted: map[string]struct{}{},
	}
}

func (e *EmbeddedIndex) IsHydrated() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.hydrated
}

func (e *EmbeddedIndex) rebuildLocked() {
	g := hnsw.New[indexedVec](cosineSurface{})
	for id, vec := range e.vectors {
		g.Insert(indexedVec{ID: id, Vec: vec})
	}
	e.graph = g
	e.deleted = map[string]struct{}{}
}

func (e *EmbeddedIndex) Hydrate(chunks []api.Chunk) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.vectors = make(map[string][]float32, len(chunks))
	for _, c := range chunks {
		if len(c.Embedding) == 0 {
			continue
		}
		e.vectors[c.ChunkID] = c.Embedding
	}
	e.rebuildLocked()
	e.hydrated = true
}

func (e *EmbeddedIndex) Upsert(chunks []api.Chunk) {
	e.mu.Lock()
	defer e.mu.Unlock()
	needRebuild := false
	for _, c := range chunks {
		if len(c.Embedding) == 0 {
			continue
		}
		if _, exists := e.vectors[c.ChunkID]; exists {
			needRebuild = true
		}
		delete(e.deleted, c.ChunkID)
		e.vectors[c.ChunkID] = c.Embedding
		if !needRebuild {
			e.graph.Insert(indexedVec{ID: c.ChunkID, Vec: c.Embedding})
		}
	}
	if needRebuild {
		e.rebuildLocked()
	}
}

func (e *EmbeddedIndex) Delete(chunkIDs []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range chunkIDs {
		delete(e.vectors, id)
		e.deleted[id] = struct{}{}
	}
	if len(e.deleted) > 64 && len(e.deleted)*2 > len(e.vectors) {
		e.rebuildLocked()
	}
}

func (e *EmbeddedIndex) Search(queryVec []float32, topK int) []Candidate {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if len(queryVec) == 0 || len(e.vectors) == 0 || topK <= 0 {
		return nil
	}
	fetchK := topK + len(e.deleted)
	if fetchK > len(e.vectors)+len(e.deleted) {
		fetchK = len(e.vectors) + len(e.deleted)
	}
	ef := fetchK * 2
	if ef < 32 {
		ef = 32
	}
	results := e.graph.Search(indexedVec{Vec: queryVec}, fetchK, ef)
	out := make([]Candidate, 0, topK)
	seen := map[string]struct{}{}
	for _, node := range results {
		if _, dead := e.deleted[node.ID]; dead {
			continue
		}
		if _, dup := seen[node.ID]; dup {
			continue
		}
		seen[node.ID] = struct{}{}
		sim := CosineSimilarity(queryVec, node.Vec)
		out = append(out, Candidate{ChunkID: node.ID, Score: sim})
		if len(out) >= topK {
			break
		}
	}
	return out
}

// --- Optional External Qdrant HTTP Adapter (routed via api.OutboundDoer / outboundhttp.safe-client@1) ---

func doQdrant(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, method, path string, body any) ([]byte, int, error) {
	if doer == nil || strings.TrimSpace(cfg.QdrantURL) == "" {
		return nil, 0, fmt.Errorf("qdrant url or safe http client unavailable")
	}
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		payload = b
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if cfg.QdrantAPIKey != "" {
		headers["api-key"] = cfg.QdrantAPIKey
	}
	status, raw, err := doer(ctx, method, cfg.QdrantURL+path, headers, payload, cfg.AllowedCIDRs, cfg.AllowHTTPForAllowedCIDRs)
	if err != nil {
		return nil, 0, err
	}
	return raw, status, nil
}

func QdrantUpsert(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, chunks []api.Chunk) error {
	if len(chunks) == 0 {
		return nil
	}
	dim := len(chunks[0].Embedding)
	if dim == 0 {
		return nil
	}
	_, _, _ = doQdrant(ctx, doer, cfg, "PUT", "/collections/"+cfg.QdrantCollection, map[string]any{
		"vectors": map[string]any{"size": dim, "distance": "Cosine"},
	})
	points := make([]map[string]any, 0, len(chunks))
	for _, c := range chunks {
		if len(c.Embedding) != dim {
			continue
		}
		points = append(points, map[string]any{
			"id":     c.ChunkID,
			"vector": c.Embedding,
			"payload": map[string]any{
				"spaceId": c.SpaceID,
				"nodeId":  c.NodeID,
			},
		})
	}
	_, status, err := doQdrant(ctx, doer, cfg, "PUT", "/collections/"+cfg.QdrantCollection+"/points?wait=true", map[string]any{
		"points": points,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("qdrant upsert failed with status %d", status)
	}
	return nil
}

func QdrantDelete(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, chunkIDs []string) error {
	if len(chunkIDs) == 0 {
		return nil
	}
	_, status, err := doQdrant(ctx, doer, cfg, "POST", "/collections/"+cfg.QdrantCollection+"/points/delete?wait=true", map[string]any{
		"points": chunkIDs,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("qdrant delete failed with status %d", status)
	}
	return nil
}

func QdrantSearch(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings, queryVec []float32, spaceID string, topK int) ([]Candidate, error) {
	payload := map[string]any{
		"vector": queryVec,
		"limit":  topK,
	}
	if strings.TrimSpace(spaceID) != "" {
		payload["filter"] = map[string]any{
			"must": []map[string]any{
				{"key": "spaceId", "match": map[string]any{"value": strings.TrimSpace(spaceID)}},
			},
		}
	}
	raw, status, err := doQdrant(ctx, doer, cfg, "POST", "/collections/"+cfg.QdrantCollection+"/points/search", payload)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("qdrant search failed with status %d", status)
	}
	var parsed struct {
		Result []struct {
			ID    any     `json:"id"`
			Score float64 `json:"score"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(parsed.Result))
	for _, r := range parsed.Result {
		out = append(out, Candidate{ChunkID: fmt.Sprint(r.ID), Score: r.Score})
	}
	return out, nil
}

func QdrantProbe(ctx context.Context, doer api.OutboundDoer, cfg cfgpkg.Settings) error {
	_, status, err := doQdrant(ctx, doer, cfg, "GET", "/collections", nil)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("qdrant returned status %d", status)
	}
	return nil
}

// FuseRRF combines ranked vector candidates and keyword candidates using Reciprocal Rank Fusion.
func FuseRRF(vectorCands, keywordCands []Candidate) []struct {
	ChunkID      string
	Score        float64
	VectorScore  float64
	KeywordScore float64
} {
	const k = 60.0
	type entry struct {
		ChunkID      string
		Score        float64
		VectorScore  float64
		KeywordScore float64
	}
	merged := map[string]*entry{}
	for rank, c := range vectorCands {
		e := merged[c.ChunkID]
		if e == nil {
			e = &entry{ChunkID: c.ChunkID}
			merged[c.ChunkID] = e
		}
		e.Score += 1.0 / (k + float64(rank+1))
		e.VectorScore = c.Score
	}
	for rank, c := range keywordCands {
		e := merged[c.ChunkID]
		if e == nil {
			e = &entry{ChunkID: c.ChunkID}
			merged[c.ChunkID] = e
		}
		e.Score += 1.0 / (k + float64(rank+1))
		e.KeywordScore = c.Score
	}
	out := make([]struct {
		ChunkID      string
		Score        float64
		VectorScore  float64
		KeywordScore float64
	}, 0, len(merged))
	for _, e := range merged {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChunkID < out[j].ChunkID
	})
	return out
}
