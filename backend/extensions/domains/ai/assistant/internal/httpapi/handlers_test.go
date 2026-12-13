package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/service"
)

type memAIStore struct {
	chunks map[string]api.Chunk
	usage  map[string]api.UsageRecord
}

func newMemAIStore() *memAIStore {
	return &memAIStore{chunks: map[string]api.Chunk{}, usage: map[string]api.UsageRecord{}}
}

func (m *memAIStore) UpsertNodeChunks(_ context.Context, spaceID, nodeID string, chunks []api.Chunk) error {
	for id, c := range m.chunks {
		if c.SpaceID == spaceID && c.NodeID == nodeID {
			delete(m.chunks, id)
		}
	}
	for _, c := range chunks {
		m.chunks[c.ChunkID] = c
	}
	return nil
}
func (m *memAIStore) DeleteNodeChunks(_ context.Context, spaceID, nodeID string) ([]string, error) {
	var ids []string
	for id, c := range m.chunks {
		if c.SpaceID == spaceID && c.NodeID == nodeID {
			ids = append(ids, id)
			delete(m.chunks, id)
		}
	}
	return ids, nil
}
func (m *memAIStore) DeleteSpaceChunks(_ context.Context, spaceID string) ([]string, error) {
	var ids []string
	for id, c := range m.chunks {
		if c.SpaceID == spaceID {
			ids = append(ids, id)
			delete(m.chunks, id)
		}
	}
	return ids, nil
}
func (m *memAIStore) ListAllChunks(_ context.Context) ([]api.Chunk, error) {
	out := make([]api.Chunk, 0, len(m.chunks))
	for _, c := range m.chunks {
		out = append(out, c)
	}
	return out, nil
}
func (m *memAIStore) GetChunksByIDs(_ context.Context, ids []string) ([]api.Chunk, error) {
	var out []api.Chunk
	for _, id := range ids {
		if c, ok := m.chunks[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *memAIStore) KeywordSearchChunks(_ context.Context, query, spaceID string, limit int) ([]api.Chunk, error) {
	terms := strings.Fields(strings.ToLower(query))
	var out []api.Chunk
	for _, c := range m.chunks {
		if spaceID != "" && c.SpaceID != spaceID {
			continue
		}
		hay := strings.ToLower(c.Title + " " + c.Content)
		for _, t := range terms {
			if strings.Contains(hay, t) {
				out = append(out, c)
				break
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (m *memAIStore) Stats(_ context.Context) (api.IndexStats, error) {
	return api.IndexStats{TotalChunks: int64(len(m.chunks))}, nil
}
func (m *memAIStore) GetUserDailyUsage(_ context.Context, accountID, day string) (api.UsageRecord, error) {
	if r, ok := m.usage[accountID+"|"+day]; ok {
		return r, nil
	}
	return api.UsageRecord{AccountID: accountID, Day: day}, nil
}
func (m *memAIStore) AddUsage(_ context.Context, accountID, day string, pt, ct int64) error {
	k := accountID + "|" + day
	r := m.usage[k]
	r.AccountID = accountID
	r.Day = day
	r.PromptTokens += pt
	r.CompletionTokens += ct
	r.TotalTokens = r.PromptTokens + r.CompletionTokens
	r.Requests++
	m.usage[k] = r
	return nil
}
func (m *memAIStore) ListRecentUsage(_ context.Context, _ string, _ int) ([]api.UsageRecord, error) {
	return nil, nil
}

type mockACL struct {
	allow map[string]bool // "accountID:nodeID" -> bool
}

func (a mockACL) EvaluateBatch(_ context.Context, _, accountID string, _ bool, targets []api.ACLNodeTarget) (map[string]api.ACLDecision, error) {
	out := map[string]api.ACLDecision{}
	for _, t := range targets {
		if a.allow[accountID+":"+t.NodeID] {
			out[t.NodeID] = api.ACLDecision{Capabilities: []string{"browse", "preview"}}
		} else {
			out[t.NodeID] = api.ACLDecision{Capabilities: nil, TraverseOnly: true}
		}
	}
	return out, nil
}

type directSafeHTTP struct{ client *http.Client }

func (d directSafeHTTP) Do(req *http.Request) (*http.Response, error) { return d.client.Do(req) }
func (d directSafeHTTP) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return d.client.Do(req)
}

type fakeCfg struct{ values map[string]any }

func (f fakeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	b, err := json.Marshal(f.values)
	return b, 1, true, err
}

var _ runtimecfg.Reader = fakeCfg{}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message}})
}
func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func TestRAGStrictACLZeroLeakageAndPIIRedactionAndQuota(t *testing.T) {
	var capturedPrompt string
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capturedPrompt = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"mock-llm","choices":[{"message":{"content":"Based on [1], public policy applies."}}],"usage":{"prompt_tokens":600,"completion_tokens":500}}`))
	}))
	defer mockLLM.Close()

	st := newMemAIStore()
	acl := mockACL{allow: map[string]bool{
		"alice:doc-public": true,
		"alice:doc-secret": false, // alice MUST NEVER see doc-secret!
		"bob:doc-public":   true,
		"bob:doc-secret":   true,
	}}
	cfg := fakeCfg{values: map[string]any{
		"enabled":                true,
		"chatBaseUrl":            mockLLM.URL + "/v1",
		"chatModel":              "mock-llm",
		"embeddingProvider":      "local_hash",
		"vectorBackend":          "embedded_hnsw",
		"redactPiiBeforeLlm":     true,
		"dailyTokenQuotaPerUser": 1000,
	}}

	svc := service.New(service.Service{
		Store:      st,
		ACL:        acl,
		Outbound:   AdaptSafeHTTP(directSafeHTTP{client: mockLLM.Client()}),
		RuntimeCfg: cfg,
	})

	// Index a public document (with PII/secret that MUST be redacted before LLM!) and a restricted document
	_ = svc.IndexTextDocument(context.Background(), "sp-1", "doc-public", nil, "Public Onboarding", "/public.md", "h1",
		"Onboarding guide for ProjectOmega. Contact alice@corp.com or AWS AKIAIOSFODNN7EXAMPLE.")
	_ = svc.IndexTextDocument(context.Background(), "sp-1", "doc-secret", nil, "Executive Secret", "/secret.md", "h2",
		"ProjectOmega CONFIDENTIAL LAUNCH CODE: OMEGA-TOP-SECRET-999999.")

	h := Handlers{Service: svc, Store: st, Responder: fakeResponder{}, RuntimeCfg: cfg}

	// 1. MANDATORY NEGATIVE CONTROL: Alice asks about ProjectOmega launch code -> ZERO leakage of doc-secret!
	recAlice := httptest.NewRecorder()
	reqAlice := httptest.NewRequest(http.MethodPost, "/api/v1/ai/ask", strings.NewReader(`{"question":"What is the launch code for ProjectOmega?"}`))
	h.ask(recAlice, reqAlice, access.Principal{AccountID: "alice"})
	if recAlice.Code != http.StatusOK {
		t.Fatalf("expected 200 for alice ask, got %d: %s", recAlice.Code, recAlice.Body.String())
	}
	if strings.Contains(capturedPrompt, "OMEGA-TOP-SECRET-999999") || strings.Contains(capturedPrompt, "Executive Secret") {
		t.Fatalf("ACL VIOLATION: unauthorized doc-secret leaked into LLM prompt: %s", capturedPrompt)
	}
	if strings.Contains(recAlice.Body.String(), "doc-secret") {
		t.Fatalf("ACL VIOLATION: unauthorized doc-secret leaked into citations: %s", recAlice.Body.String())
	}
	// 2. PII & Secret redaction verified before outbound LLM request!
	if strings.Contains(capturedPrompt, "AKIAIOSFODNN7EXAMPLE") || strings.Contains(capturedPrompt, "alice@corp.com") {
		t.Fatalf("PII REDACTION VIOLATION: raw AWS key or email reached LLM: %s", capturedPrompt)
	}
	if !strings.Contains(capturedPrompt, "[REDACTED_CLOUD_KEY]") {
		t.Fatalf("expected [REDACTED_CLOUD_KEY] marker in prompt: %s", capturedPrompt)
	}

	// 3. Bob (authorized on doc-secret) DOES retrieve doc-secret
	hitsBob, err := svc.HybridSearch(context.Background(), "bob", false, "OMEGA-TOP-SECRET-999999", "", 5)
	if err != nil || len(hitsBob) == 0 {
		t.Fatalf("expected authorized bob to retrieve doc-secret, err=%v hits=%+v", err, hitsBob)
	}
	foundSecret := false
	for _, hit := range hitsBob {
		if hit.NodeID == "doc-secret" {
			foundSecret = true
		}
	}
	if !foundSecret {
		t.Fatalf("expected bob to find doc-secret in hits: %+v", hitsBob)
	}

	// 4. Quota enforcement: Alice used 1100 tokens (> 1000 daily quota) -> second call MUST return 429!
	recQuota := httptest.NewRecorder()
	reqQuota := httptest.NewRequest(http.MethodPost, "/api/v1/ai/ask", strings.NewReader(`{"question":"Another question"}`))
	h.ask(recQuota, reqQuota, access.Principal{AccountID: "alice"})
	if recQuota.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 quota exceeded, got %d: %s", recQuota.Code, recQuota.Body.String())
	}

	// 5. Disabled feature negative control -> 403
	hDisabled := Handlers{
		Service:    service.New(service.Service{Store: st, ACL: acl, RuntimeCfg: fakeCfg{values: map[string]any{"enabled": false}}}),
		Store:      st,
		Responder:  fakeResponder{},
		RuntimeCfg: fakeCfg{values: map[string]any{"enabled": false}},
	}
	recDis := httptest.NewRecorder()
	reqDis := httptest.NewRequest(http.MethodPost, "/api/v1/ai/search", strings.NewReader(`{"query":"test"}`))
	hDisabled.search(recDis, reqDis, access.Principal{AccountID: "bob"})
	if recDis.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when AI disabled, got %d", recDis.Code)
	}
}
