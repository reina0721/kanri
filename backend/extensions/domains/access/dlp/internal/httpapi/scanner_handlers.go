package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/scanner"
)

var (
	auditQuarantineRelease = audit.Define("dlp.quarantine.release")
	auditQuarantinePurge   = audit.Define("dlp.quarantine.purge")
)

type scanFindingDTO struct {
	Rule     string `json:"rule"`
	Category string `json:"category"`
	Severity string `json:"severity"`
	Snippet  string `json:"snippet,omitempty"`
}

type scanEventDTO struct {
	EventID   string           `json:"eventId"`
	Scanner   string           `json:"scanner"`
	SHA256    string           `json:"sha256"`
	Filename  string           `json:"filename,omitempty"`
	MIMEType  string           `json:"mimeType,omitempty"`
	SizeBytes int64            `json:"sizeBytes"`
	ActorID   string           `json:"actorId,omitempty"`
	Action    string           `json:"action"`
	Summary   string           `json:"summary"`
	Findings  []scanFindingDTO `json:"findings,omitempty"`
	CreatedAt int64            `json:"createdAt"`
}

func (h Handlers) listScanEvents(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	scannerFilter := strings.TrimSpace(r.URL.Query().Get("scanner"))
	actionFilter := strings.TrimSpace(r.URL.Query().Get("action"))
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	rows, err := h.Store.ListScanEvents(r.Context(), scannerFilter, actionFilter, limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	items := make([]scanEventDTO, 0, len(rows))
	for _, ev := range rows {
		findings := make([]scanFindingDTO, len(ev.Findings))
		for i, f := range ev.Findings {
			findings[i] = scanFindingDTO(f)
		}
		items = append(items, scanEventDTO{
			EventID:   ev.EventID,
			Scanner:   ev.Scanner,
			SHA256:    ev.SHA256,
			Filename:  ev.Filename,
			MIMEType:  ev.MIMEType,
			SizeBytes: ev.SizeBytes,
			ActorID:   ev.ActorID,
			Action:    ev.Action,
			Summary:   ev.Summary,
			Findings:  findings,
			CreatedAt: ev.CreatedAt,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) probeAntivirus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	cfg := policy.Load(r.Context(), h.RuntimeCfg)
	var override struct {
		Provider string `json:"provider"`
		Endpoint string `json:"endpoint"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &override) {
			return
		}
	}
	if strings.TrimSpace(override.Provider) != "" {
		cfg.AVProvider = strings.ToLower(strings.TrimSpace(override.Provider))
	}
	if strings.TrimSpace(override.Endpoint) != "" {
		cfg.AVEndpoint = strings.TrimSpace(override.Endpoint)
	}
	res := scanner.ProbeAntivirus(r.Context(), cfg)
	h.Responder.OK(w, r, map[string]any{
		"ok":        res.OK,
		"provider":  res.Provider,
		"endpoint":  res.Endpoint,
		"version":   res.Version,
		"latencyMs": res.LatencyMs,
		"error":     res.ErrorCode,
	})
}

func (h Handlers) listQuarantine(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	if h.Quarantine == nil {
		h.Responder.OK(w, r, map[string]any{"items": []any{}})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	blobs, err := h.Quarantine.ListQuarantinedBlobs(r.Context(), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(blobs))
	for _, b := range blobs {
		items = append(items, map[string]any{
			"sha256":    b.SHA256,
			"sizeBytes": b.SizeBytes,
			"mimeType":  b.MIMEType,
			"reason":    b.Reason,
			"createdBy": b.CreatedBy,
			"createdAt": b.CreatedAt,
			"updatedAt": b.UpdatedAt,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) releaseQuarantinedBlob(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if h.Quarantine == nil {
		h.mapErr(w, r, api.ErrUnavailable)
		return
	}
	sha := strings.TrimSpace(r.PathValue("sha256"))
	if err := h.Quarantine.ReleaseQuarantinedBlob(r.Context(), sha, clock.Now(h.Clock).UnixMilli()); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.mapErr(w, r, api.ErrNotFound)
			return
		}
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditQuarantineRelease,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("blob", sha),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{"sha256": sha, "status": "ready"})
}

func (h Handlers) purgeQuarantinedBlob(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if h.Quarantine == nil {
		h.mapErr(w, r, api.ErrUnavailable)
		return
	}
	sha := strings.TrimSpace(r.PathValue("sha256"))
	if err := h.Quarantine.PurgeQuarantinedBlob(r.Context(), sha); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditQuarantinePurge,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("blob", sha),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}
