package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/internal/locales"
)

var (
	auditAIReindex = audit.Define("ai.index.reindex")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Service    api.Service
	Store      api.Store
	Guard      Guard
	Responder  transport.Responder
	PermCheck  PlatformPermCheck
	Enqueuer   jobs.Enqueuer
	Audit      audit.Recorder
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/ai/search", Handle: h.Guard.RequireSession(h.search)},
		{Method: http.MethodPost, Path: "/api/v1/ai/ask", Handle: h.Guard.RequireActiveSession(h.ask)},
		{Method: http.MethodPost, Path: "/api/v1/ai/assist", Handle: h.Guard.RequireActiveSession(h.assist)},
		{Method: http.MethodGet, Path: "/api/v1/ai/usage/me", Handle: h.Guard.RequireSession(h.myUsage)},
		{Method: http.MethodGet, Path: "/api/v1/admin/ai/status", Permission: "admin.ai.read", Handle: h.Guard.RequirePermission("admin.ai.read", h.adminStatus)},
		{Method: http.MethodPost, Path: "/api/v1/admin/ai/probe", Permission: "admin.ai.write", Handle: h.Guard.RequirePermission("admin.ai.write", h.adminProbe)},
		{Method: http.MethodPost, Path: "/api/v1/admin/ai/reindex", Permission: "admin.ai.write", Handle: h.Guard.RequirePermission("admin.ai.write", h.adminReindex)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "ai"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if p.IsScopedToken() || h.PermCheck == nil {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrDisabled):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "assistant.disabled", nil)
	case errors.Is(err, api.ErrQuotaExceeded):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, "assistant.quota_exceeded", nil)
	case errors.Is(err, api.ErrInvalidInput):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusBadRequest, "assistant.invalid_input", nil)
	case errors.Is(err, api.ErrLLMFailed):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusBadGateway, "assistant.llm_failed", nil)
	default:
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "assistant.internal_error", nil)
	}
}

type searchHitDTO struct {
	SpaceID      string  `json:"spaceId"`
	NodeID       string  `json:"nodeId"`
	Title        string  `json:"title"`
	Path         string  `json:"path,omitempty"`
	Snippet      string  `json:"snippet"`
	Score        float64 `json:"score"`
	VectorScore  float64 `json:"vectorScore,omitempty"`
	KeywordScore float64 `json:"keywordScore,omitempty"`
}

type citationDTO struct {
	Index   int     `json:"index"`
	SpaceID string  `json:"spaceId"`
	NodeID  string  `json:"nodeId"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
}

func (h Handlers) enforcePAT(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string) bool {
	if !p.IsScopedToken() {
		return true
	}
	if !p.HasScope("ai:query") && !p.HasScope("mcp:tools") {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "assistant.disabled", nil)
		return false
	}
	if spaceID != "" && !p.SpaceAllowed(spaceID) {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "assistant.disabled", nil)
		return false
	}
	return true
}

func (h Handlers) search(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req struct {
		Query   string `json:"query"`
		SpaceID string `json:"spaceId"`
		Limit   int    `json:"limit"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.enforcePAT(w, r, p, req.SpaceID) {
		return
	}
	hits, err := h.Service.HybridSearch(r.Context(), p.AccountID, h.isSuperAdmin(r.Context(), p), req.Query, req.SpaceID, req.Limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	items := make([]searchHitDTO, len(hits))
	for i, hit := range hits {
		items[i] = searchHitDTO(hit)
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) ask(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req struct {
		Question string `json:"question"`
		SpaceID  string `json:"spaceId"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.enforcePAT(w, r, p, req.SpaceID) {
		return
	}
	res, err := h.Service.AskRAG(r.Context(), p.AccountID, h.isSuperAdmin(r.Context(), p), req.Question, req.SpaceID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	cites := make([]citationDTO, len(res.Citations))
	for i, c := range res.Citations {
		cites[i] = citationDTO(c)
	}
	h.Responder.OK(w, r, map[string]any{
		"answer":           res.Answer,
		"citations":        cites,
		"promptTokens":     res.PromptTokens,
		"completionTokens": res.CompletionTokens,
		"model":            res.Model,
	})
}

func (h Handlers) assist(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.enforcePAT(w, r, p, "") {
		return
	}
	var req struct {
		Action  string `json:"action"`
		Content string `json:"content"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := h.Service.EditorAssist(r.Context(), p.AccountID, req.Action, req.Content)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"action":           res.Action,
		"result":           res.Result,
		"tags":             res.Tags,
		"promptTokens":     res.PromptTokens,
		"completionTokens": res.CompletionTokens,
		"model":            res.Model,
	})
}

func (h Handlers) myUsage(w http.ResponseWriter, r *http.Request, p access.Principal) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	day := clock.Now(h.Clock).UTC().Format("2006-01-02")
	rec, _ := h.Store.GetUserDailyUsage(r.Context(), p.AccountID, day)
	h.Responder.OK(w, r, map[string]any{
		"day":              day,
		"promptTokens":     rec.PromptTokens,
		"completionTokens": rec.CompletionTokens,
		"totalTokens":      rec.TotalTokens,
		"requests":         rec.Requests,
		"dailyQuota":       cfg.DailyTokenQuotaPerUser,
	})
}

func (h Handlers) adminStatus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	cfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	stats, _ := h.Store.Stats(r.Context())
	day := clock.Now(h.Clock).UTC().Format("2006-01-02")
	usage, _ := h.Store.ListRecentUsage(r.Context(), day, 50)
	usageDTOs := make([]map[string]any, 0, len(usage))
	for _, u := range usage {
		usageDTOs = append(usageDTOs, map[string]any{
			"accountId":        u.AccountID,
			"day":              u.Day,
			"promptTokens":     u.PromptTokens,
			"completionTokens": u.CompletionTokens,
			"totalTokens":      u.TotalTokens,
			"requests":         u.Requests,
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"enabled":                cfg.Enabled,
		"chatProvider":           cfg.ChatProvider,
		"chatModel":              cfg.ChatModel,
		"embeddingProvider":      cfg.EmbeddingProvider,
		"embeddingModel":         cfg.EmbeddingModel,
		"vectorBackend":          cfg.VectorBackend,
		"redactPiiBeforeLlm":     cfg.RedactPIIBeforeLLM,
		"dailyTokenQuotaPerUser": cfg.DailyTokenQuotaPerUser,
		"stats": map[string]any{
			"totalChunks":      stats.TotalChunks,
			"indexedDocuments": stats.IndexedDocuments,
			"indexedSpaces":    stats.IndexedSpaces,
		},
		"todayUsage": usageDTOs,
	})
}

func (h Handlers) adminProbe(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	res := h.Service.Probe(r.Context())
	h.Responder.OK(w, r, map[string]any{
		"chatOk":         res.ChatOK,
		"chatError":      res.ChatError,
		"embeddingOk":    res.EmbeddingOK,
		"embeddingError": res.EmbeddingError,
		"vectorOk":       res.VectorOK,
		"vectorError":    res.VectorError,
		"latencyMs":      res.LatencyMs,
	})
}

func (h Handlers) adminReindex(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req struct {
		SpaceID string `json:"spaceId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditAIReindex,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("space", spaceID),
		Outcome: audit.Succeeded,
	})
	if h.Enqueuer != nil {
		payload, _ := json.Marshal(map[string]string{"spaceId": spaceID})
		jobID, err := h.Enqueuer.Enqueue(r.Context(), jobs.Request{
			Queue:     jobs.QueueHeavy,
			Kind:      "ai.reindex",
			DedupeKey: "ai:reindex:" + spaceID,
			Payload:   payload,
		})
		if err == nil {
			h.Responder.OK(w, r, map[string]any{"queued": true, "jobId": jobID})
			return
		}
	}
	indexed, err := h.Service.ReindexAll(r.Context(), spaceID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"queued": false, "indexedDocuments": indexed})
}
