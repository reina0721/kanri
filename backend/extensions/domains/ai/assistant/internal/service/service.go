// Package service implements ACL-isolated hybrid semantic search, RAG Q&A with citations,
// PII redaction, token quota enforcement, and incremental vector indexing.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/llm"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/pii"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/vector"
)

type Service struct {
	Store      api.Store
	Blobs      api.BlobStore
	Metadata   api.MetadataReader
	ACL        api.ACLEvaluator
	Outbound   api.OutboundDoer
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Index      *vector.EmbeddedIndex
}

func New(s Service) *Service {
	if s.Index == nil {
		s.Index = vector.NewEmbeddedIndex()
	}
	return &s
}

func (s *Service) cfg(ctx context.Context) cfgpkg.Settings {
	return cfgpkg.Load(ctx, s.RuntimeCfg)
}

func (s *Service) today() string {
	return clock.Now(s.Clock).UTC().Format("2006-01-02")
}

func (s *Service) GetPublicAIInfo(ctx context.Context) (api.PublicAIInfo, error) {
	cfg := s.cfg(ctx)
	return api.PublicAIInfo{
		Enabled:               cfg.Enabled,
		SemanticSearchEnabled: cfg.Enabled && cfg.SemanticSearchEnabled,
		RagEnabled:            cfg.Enabled && cfg.RagEnabled,
		EditorAssistEnabled:   cfg.Enabled && cfg.EditorAssistEnabled,
	}, nil
}

func isSpaceAllowed(cfg cfgpkg.Settings, spaceID string) bool {
	if len(cfg.AllowedSpaceIDs) == 0 {
		return true
	}
	return slices.Contains(cfg.AllowedSpaceIDs, strings.TrimSpace(spaceID))
}

func SplitIntoChunks(text string, chunkChars int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if chunkChars < 200 {
		chunkChars = 1000
	}
	runes := []rune(text)
	overlap := chunkChars / 5
	var out []string
	for start := 0; start < len(runes); {
		end := start + chunkChars
		if end > len(runes) {
			end = len(runes)
		}
		seg := strings.TrimSpace(string(runes[start:end]))
		if seg != "" {
			out = append(out, seg)
		}
		if end == len(runes) {
			break
		}
		start = end - overlap
		if start < 0 {
			start = 0
		}
	}
	return out
}

func (s *Service) ensureHydrated(ctx context.Context) {
	if s.Store == nil || s.Index.IsHydrated() {
		return
	}
	chunks, err := s.Store.ListAllChunks(ctx)
	if err == nil {
		s.Index.Hydrate(chunks)
	}
}

func (s *Service) IndexTextDocument(ctx context.Context, spaceID, nodeID string, ancestorIDs []string, title, path, blobHash, text string) error {
	cfg := s.cfg(ctx)
	if !isSpaceAllowed(cfg, spaceID) {
		return nil
	}
	parts := SplitIntoChunks(text, cfg.ChunkSizeChars)
	if len(parts) == 0 {
		return s.DeleteNode(ctx, spaceID, nodeID)
	}
	embedInputs := make([]string, len(parts))
	for i, p := range parts {
		embedInputs[i] = title + "\n" + p
	}
	vecs, err := llm.Embed(ctx, s.Outbound, cfg, embedInputs)
	if err != nil {
		return err
	}
	now := clock.Now(s.Clock).UnixMilli()
	chunks := make([]api.Chunk, 0, len(parts))
	for i, p := range parts {
		chunks = append(chunks, api.Chunk{
			ChunkID:     fmt.Sprintf("%s:%s:%d", spaceID, nodeID, i),
			SpaceID:     spaceID,
			NodeID:      nodeID,
			AncestorIDs: ancestorIDs,
			Title:       title,
			Path:        path,
			Content:     p,
			BlobHash:    blobHash,
			Embedding:   vecs[i],
			UpdatedAt:   now,
		})
	}
	if err := s.Store.UpsertNodeChunks(ctx, spaceID, nodeID, chunks); err != nil {
		return err
	}
	if cfg.VectorBackend == "qdrant" {
		_ = vector.QdrantUpsert(ctx, s.Outbound, cfg, chunks)
	} else {
		s.ensureHydrated(ctx)
		s.Index.Upsert(chunks)
	}
	return nil
}

func (s *Service) IndexNode(ctx context.Context, spaceID, nodeID string) error {
	if s.Metadata == nil || s.Blobs == nil || s.Store == nil {
		return nil
	}
	cfg := s.cfg(ctx)
	if !cfg.Enabled || !isSpaceAllowed(cfg, spaceID) {
		return nil
	}
	detail, err := s.Metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil || !detail.Exists || detail.BlobHash == "" {
		return s.DeleteNode(ctx, spaceID, nodeID)
	}
	raw, _, err := s.Blobs.ReadBounded(ctx, detail.BlobHash, 512<<10)
	if err != nil || !utf8.Valid(raw) {
		return nil
	}
	return s.IndexTextDocument(ctx, detail.SpaceID, detail.NodeID, detail.AncestorIDs, detail.Name, detail.Name, detail.BlobHash, string(raw))
}

func (s *Service) DeleteNode(ctx context.Context, spaceID, nodeID string) error {
	if s.Store == nil {
		return nil
	}
	ids, err := s.Store.DeleteNodeChunks(ctx, spaceID, nodeID)
	if err != nil {
		return err
	}
	cfg := s.cfg(ctx)
	if cfg.VectorBackend == "qdrant" {
		_ = vector.QdrantDelete(ctx, s.Outbound, cfg, ids)
	} else {
		s.Index.Delete(ids)
	}
	return nil
}

func (s *Service) DeleteSpace(ctx context.Context, spaceID string) error {
	if s.Store == nil {
		return nil
	}
	ids, err := s.Store.DeleteSpaceChunks(ctx, spaceID)
	if err != nil {
		return err
	}
	cfg := s.cfg(ctx)
	if cfg.VectorBackend == "qdrant" {
		_ = vector.QdrantDelete(ctx, s.Outbound, cfg, ids)
	} else {
		s.Index.Delete(ids)
	}
	return nil
}

func (s *Service) EnqueueIndexNode(ctx context.Context, spaceID, nodeID string) error {
	if s.Enqueuer == nil {
		return s.IndexNode(ctx, spaceID, nodeID)
	}
	payload, _ := json.Marshal(map[string]string{"spaceId": spaceID, "nodeId": nodeID})
	_, err := s.Enqueuer.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueGeneral,
		Kind:      "ai.index-node",
		DedupeKey: "ai:index:" + spaceID + ":" + nodeID,
		Payload:   payload,
	})
	return err
}

func (s *Service) EnqueueDeleteNode(ctx context.Context, spaceID, nodeID string) error {
	if s.Enqueuer == nil {
		return s.DeleteNode(ctx, spaceID, nodeID)
	}
	payload, _ := json.Marshal(map[string]string{"spaceId": spaceID, "nodeId": nodeID})
	_, err := s.Enqueuer.Enqueue(ctx, jobs.Request{
		Queue:     jobs.QueueGeneral,
		Kind:      "ai.delete-node",
		DedupeKey: "ai:delete:" + spaceID + ":" + nodeID,
		Payload:   payload,
	})
	return err
}

func (s *Service) HandleNodeJob(ctx context.Context, payload []byte, del bool) error {
	var p struct {
		SpaceID string `json:"spaceId"`
		NodeID  string `json:"nodeId"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if del {
		return s.DeleteNode(ctx, p.SpaceID, p.NodeID)
	}
	return s.IndexNode(ctx, p.SpaceID, p.NodeID)
}

func (s *Service) ReindexAll(ctx context.Context, targetSpaceID string) (int, error) {
	if s.Metadata == nil {
		return 0, nil
	}
	cfg := s.cfg(ctx)
	var spaces []string
	if strings.TrimSpace(targetSpaceID) != "" {
		spaces = []string{strings.TrimSpace(targetSpaceID)}
	} else {
		list, err := s.Metadata.ListActiveSpaceIDs(ctx)
		if err != nil {
			return 0, err
		}
		spaces = list
	}
	indexed := 0
	for _, sid := range spaces {
		if !isSpaceAllowed(cfg, sid) {
			continue
		}
		cursor := ""
		for {
			nodes, next, err := s.Metadata.ListSpaceFileNodes(ctx, sid, cursor, 100)
			if err != nil {
				break
			}
			for _, n := range nodes {
				if err := s.IndexNode(ctx, sid, n.NodeID); err == nil {
					indexed++
				}
			}
			if next == "" {
				break
			}
			cursor = next
		}
	}
	return indexed, nil
}

// HybridSearch executes hybrid vector + keyword RRF retrieval with strict FAIL-CLOSED
// real-time acl.evaluator@1 batch filtering so unauthorized nodes NEVER leak titles or snippets.
func (s *Service) HybridSearch(ctx context.Context, accountID string, superAdmin bool, query, spaceID string, limit int) ([]api.SearchHit, error) {
	cfg := s.cfg(ctx)
	if !cfg.Enabled || !cfg.SemanticSearchEnabled {
		return nil, api.ErrDisabled
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, api.ErrInvalidInput
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	// Fail-closed: if ACL evaluator is unavailable, NEVER return unverified documents.
	if s.ACL == nil {
		return []api.SearchHit{}, nil
	}

	overfetch := limit * 5
	if overfetch < 24 {
		overfetch = 24
	}

	vecs, err := llm.Embed(ctx, s.Outbound, cfg, []string{query})
	var vecCands []vector.Candidate
	if err == nil && len(vecs) == 1 && len(vecs[0]) > 0 {
		if cfg.VectorBackend == "qdrant" {
			vecCands, _ = vector.QdrantSearch(ctx, s.Outbound, cfg, vecs[0], spaceID, overfetch)
		} else {
			s.ensureHydrated(ctx)
			vecCands = s.Index.Search(vecs[0], overfetch)
		}
	}

	kwChunks, _ := s.Store.KeywordSearchChunks(ctx, query, spaceID, overfetch)
	kwCands := make([]vector.Candidate, 0, len(kwChunks))
	for i, c := range kwChunks {
		kwCands = append(kwCands, vector.Candidate{ChunkID: c.ChunkID, Score: 1.0 / float64(i+1)})
	}

	fused := vector.FuseRRF(vecCands, kwCands)
	if len(fused) == 0 {
		return []api.SearchHit{}, nil
	}

	ids := make([]string, 0, len(fused))
	for _, f := range fused {
		ids = append(ids, f.ChunkID)
	}
	chunks, err := s.Store.GetChunksByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	chunkByID := make(map[string]api.Chunk, len(chunks))
	for _, c := range chunks {
		if strings.TrimSpace(spaceID) != "" && c.SpaceID != strings.TrimSpace(spaceID) {
			continue
		}
		if !isSpaceAllowed(cfg, c.SpaceID) {
			continue
		}
		chunkByID[c.ChunkID] = c
	}

	// Refresh live existence and ancestor chains from metadata reader so soft-deleted
	// subtrees and nodes moved under stricter folders never leak stale chunks.
	targetsBySpace := map[string]map[string]api.ACLNodeTarget{}
	nodeIDsBySpace := map[string][]string{}
	for _, c := range chunkByID {
		if targetsBySpace[c.SpaceID] == nil {
			targetsBySpace[c.SpaceID] = map[string]api.ACLNodeTarget{}
		}
		if _, exists := targetsBySpace[c.SpaceID][c.NodeID]; !exists {
			targetsBySpace[c.SpaceID][c.NodeID] = api.ACLNodeTarget{
				NodeID:      c.NodeID,
				AncestorIDs: c.AncestorIDs,
			}
			nodeIDsBySpace[c.SpaceID] = append(nodeIDsBySpace[c.SpaceID], c.NodeID)
		}
	}
	if s.Metadata != nil {
		if batchMeta, ok := s.Metadata.(interface {
			BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]api.NodeDetail, error)
		}); ok {
			for sid, nids := range nodeIDsBySpace {
				details, dErr := batchMeta.BatchNodeDetails(ctx, sid, nids)
				if dErr != nil {
					delete(targetsBySpace, sid)
					continue
				}
				for _, nid := range nids {
					det, exists := details[nid]
					if !exists || !det.Exists {
						delete(targetsBySpace[sid], nid)
						continue
					}
					targetsBySpace[sid][nid] = api.ACLNodeTarget{
						NodeID:      nid,
						AncestorIDs: det.AncestorIDs,
					}
				}
			}
		}
	}
	allowedNodes := map[string]bool{}
	previewNodes := map[string]bool{}
	for sid, nodeMap := range targetsBySpace {
		if len(nodeMap) == 0 {
			continue
		}
		targets := make([]api.ACLNodeTarget, 0, len(nodeMap))
		for _, t := range nodeMap {
			targets = append(targets, t)
		}
		decisions, aErr := s.ACL.EvaluateBatch(ctx, sid, accountID, superAdmin, targets)
		if aErr != nil {
			// Fail-closed for this space on any ACL error!
			continue
		}
		for nid, dec := range decisions {
			if dec.TraverseOnly {
				continue
			}
			hasPreview := slices.Contains(dec.Capabilities, "preview")
			hasBrowse := slices.Contains(dec.Capabilities, "browse")
			if hasPreview || hasBrowse {
				allowedNodes[sid+":"+nid] = true
				if hasPreview {
					previewNodes[sid+":"+nid] = true
				}
			}
		}
	}

	hits := make([]api.SearchHit, 0, limit)
	seenNode := map[string]bool{}
	for _, f := range fused {
		c, ok := chunkByID[f.ChunkID]
		if !ok {
			continue
		}
		key := c.SpaceID + ":" + c.NodeID
		if !allowedNodes[key] || seenNode[key] {
			continue
		}
		seenNode[key] = true
		snippet := ""
		if previewNodes[key] {
			snippet = c.Content
			if len([]rune(snippet)) > 320 {
				snippet = string([]rune(snippet)[:320]) + "..."
			}
		}
		hits = append(hits, api.SearchHit{
			SpaceID:      c.SpaceID,
			NodeID:       c.NodeID,
			Title:        c.Title,
			Path:         c.Path,
			Snippet:      snippet,
			Score:        f.Score,
			VectorScore:  f.VectorScore,
			KeywordScore: f.KeywordScore,
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func (s *Service) checkQuota(ctx context.Context, cfg cfgpkg.Settings, accountID string) error {
	if s.Store == nil {
		return nil
	}
	usage, err := s.Store.GetUserDailyUsage(ctx, accountID, s.today())
	if err != nil {
		return nil
	}
	if usage.TotalTokens >= cfg.DailyTokenQuotaPerUser {
		return api.ErrQuotaExceeded
	}
	return nil
}

func (s *Service) AskRAG(ctx context.Context, accountID string, superAdmin bool, question, spaceID string) (api.AskResult, error) {
	cfg := s.cfg(ctx)
	if !cfg.Enabled || !cfg.RagEnabled {
		return api.AskResult{}, api.ErrDisabled
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return api.AskResult{}, api.ErrInvalidInput
	}
	if err := s.checkQuota(ctx, cfg, accountID); err != nil {
		return api.AskResult{}, err
	}

	// Strictly retrieve ONLY live-ACL-authorized chunks whose viewer holds preview capability.
	hits, err := s.HybridSearch(ctx, accountID, superAdmin, question, spaceID, cfg.MaxContextChunks)
	if err != nil {
		return api.AskResult{}, err
	}

	var ctxBuilder strings.Builder
	citations := make([]api.Citation, 0, len(hits))
	for _, hit := range hits {
		if strings.TrimSpace(hit.Snippet) == "" {
			continue
		}
		idx := len(citations) + 1
		snippet := hit.Snippet
		if cfg.RedactPIIBeforeLLM {
			snippet = pii.Redact(snippet)
		}
		ctxBuilder.WriteString(fmt.Sprintf("[%d] Title: %s\nContent: %s\n\n", idx, hit.Title, snippet))
		citations = append(citations, api.Citation{
			Index:   idx,
			SpaceID: hit.SpaceID,
			NodeID:  hit.NodeID,
			Title:   hit.Title,
			Snippet: hit.Snippet,
			Score:   hit.Score,
		})
	}

	userPrompt := question
	if cfg.RedactPIIBeforeLLM {
		userPrompt = pii.Redact(userPrompt)
	}
	sysMsg := "You are Kanri's enterprise knowledge base assistant. Answer strictly using the provided numbered context snippets and cite sources inline using [1], [2], etc. If the context does not contain the answer, state that clearly without hallucinating."
	if len(citations) == 0 {
		sysMsg = "You are Kanri's enterprise knowledge base assistant. No accessible knowledge base documents matched the query. Clearly tell the user no matching authorized documents were found."
	}

	resp, err := llm.ChatCompletion(ctx, s.Outbound, cfg, []llm.Message{
		{Role: "system", Content: sysMsg},
		{Role: "user", Content: fmt.Sprintf("Context:\n%s\nQuestion: %s", ctxBuilder.String(), userPrompt)},
	})
	if err != nil {
		return api.AskResult{}, err
	}
	if s.Store != nil {
		_ = s.Store.AddUsage(ctx, accountID, s.today(), int64(resp.PromptTokens), int64(resp.CompletionTokens))
	}
	return api.AskResult{
		Answer:           resp.Content,
		Citations:        citations,
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
		Model:            resp.Model,
	}, nil
}

func (s *Service) EditorAssist(ctx context.Context, accountID, action, content string) (api.AssistResult, error) {
	cfg := s.cfg(ctx)
	if !cfg.Enabled || !cfg.EditorAssistEnabled {
		return api.AssistResult{}, api.ErrDisabled
	}
	action = strings.ToLower(strings.TrimSpace(action))
	content = strings.TrimSpace(content)
	if content == "" || (action != "summarize" && action != "polish" && action != "suggest_tags") {
		return api.AssistResult{}, api.ErrInvalidInput
	}
	if err := s.checkQuota(ctx, cfg, accountID); err != nil {
		return api.AssistResult{}, err
	}
	inputText := content
	if cfg.RedactPIIBeforeLLM {
		inputText = pii.Redact(inputText)
	}

	var sysPrompt string
	switch action {
	case "summarize":
		sysPrompt = "Summarize the following enterprise Markdown document into concise bullet points in the same language as the document."
	case "polish":
		sysPrompt = "Improve clarity, grammar, and structure of the following Markdown document while preserving technical accuracy and original language. Return only the improved Markdown."
	case "suggest_tags":
		sysPrompt = "Extract 3 to 6 short comma-separated knowledge-base tags for the following document. Return ONLY the comma-separated tags with no extra text."
	}
	resp, err := llm.ChatCompletion(ctx, s.Outbound, cfg, []llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: inputText},
	})
	if err != nil {
		return api.AssistResult{}, err
	}
	if s.Store != nil {
		_ = s.Store.AddUsage(ctx, accountID, s.today(), int64(resp.PromptTokens), int64(resp.CompletionTokens))
	}
	var tags []string
	if action == "suggest_tags" {
		for _, part := range strings.Split(resp.Content, ",") {
			if t := strings.TrimSpace(part); t != "" {
				tags = append(tags, t)
			}
		}
	}
	return api.AssistResult{
		Action:           action,
		Result:           resp.Content,
		Tags:             tags,
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
		Model:            resp.Model,
	}, nil
}

func (s *Service) Probe(ctx context.Context) llm.ProbeResult {
	return llm.Probe(ctx, s.Outbound, s.cfg(ctx))
}
