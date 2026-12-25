package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/internal/unfurl"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store     api.Store
	Guard     Guard
	PermCheck PlatformPermCheck
	Responder transport.Responder
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/reactions", Handle: h.Guard.RequireSession(h.listReactions)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/reactions/toggle", Handle: h.Guard.RequireActiveSession(h.toggleReaction)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/suggestions", Handle: h.Guard.RequireSession(h.listSuggestions)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/suggestions", Handle: h.Guard.RequireActiveSession(h.createSuggestion)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/suggestions/{suggestionId}/accept", Handle: h.Guard.RequireActiveSession(h.acceptSuggestion)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/suggestions/{suggestionId}/reject", Handle: h.Guard.RequireActiveSession(h.rejectSuggestion)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/suggestions/{suggestionId}/withdraw", Handle: h.Guard.RequireActiveSession(h.withdrawSuggestion)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/polls/{pollId}", Handle: h.Guard.RequireSession(h.getPoll)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/polls/{pollId}", Handle: h.Guard.RequireActiveSession(h.upsertPoll)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/polls/{pollId}/vote", Handle: h.Guard.RequireActiveSession(h.votePoll)},
		{Method: http.MethodPost, Path: "/api/v1/unfurl", Handle: h.Guard.RequireActiveSession(h.unfurlLink)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "interactions"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) actor(ctx context.Context, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && !p.IsScopedToken() {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			super = true
		}
	}
	return api.Actor{AccountID: p.AccountID, SuperAdmin: super}
}

func (h Handlers) enforcePAT(w http.ResponseWriter, r *http.Request, p access.Principal, spaceID string, write bool) bool {
	if !p.IsScopedToken() {
		return true
	}
	if spaceID != "" && !p.SpaceAllowed(spaceID) {
		h.writeErr(w, r, api.ErrForbidden)
		return false
	}
	if write {
		if !p.HasScope("comments:write") && !p.HasScope("nodes:write") {
			h.writeErr(w, r, api.ErrForbidden)
			return false
		}
		return true
	}
	if !p.HasScope("comments:read") && !p.HasScope("comments:write") && !p.HasScope("nodes:read") && !p.HasScope("nodes:write") {
		h.writeErr(w, r, api.ErrForbidden)
		return false
	}
	return true
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "interactions.internal_error"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "interactions.not_found"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "interactions.forbidden"
	case errors.Is(err, api.ErrInvalidInput):
		status = http.StatusUnprocessableEntity
		code = "interactions.invalid_input"
	case errors.Is(err, api.ErrConflict):
		status = http.StatusConflict
		code = "interactions.invalid_input"
	case errors.Is(err, api.ErrUnavailable):
		status = http.StatusServiceUnavailable
		code = "interactions.unavailable"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

type reactionDTO struct {
	Emoji      string   `json:"emoji"`
	Count      int      `json:"count"`
	AccountIDs []string `json:"accountIds"`
	MeReacted  bool     `json:"meReacted"`
}

type suggestionDTO struct {
	SuggestionID    string `json:"suggestionId"`
	SpaceID         string `json:"spaceId"`
	NodeID          string `json:"nodeId"`
	AuthorAccountID string `json:"authorAccountId"`
	Quote           string `json:"quote"`
	ProposedText    string `json:"proposedText"`
	AnchorJSON      string `json:"anchorJson,omitempty"`
	Status          string `json:"status"`
	ReviewedBy      string `json:"reviewedBy,omitempty"`
	ReviewedAt      string `json:"reviewedAt,omitempty"`
	CreatedAt       string `json:"createdAt"`
	UpdatedAt       string `json:"updatedAt"`
}

func toReactionDTOs(items []api.ReactionGroup) []reactionDTO {
	out := make([]reactionDTO, 0, len(items))
	for _, it := range items {
		out = append(out, reactionDTO{
			Emoji:      it.Emoji,
			Count:      it.Count,
			AccountIDs: it.AccountIDs,
			MeReacted:  it.MeReacted,
		})
	}
	return out
}

func toSuggestionDTO(s api.DocSuggestion) suggestionDTO {
	var revAt string
	if s.ReviewedAt != nil {
		revAt = fmtTime(*s.ReviewedAt)
	}
	return suggestionDTO{
		SuggestionID:    s.SuggestionID,
		SpaceID:         s.SpaceID,
		NodeID:          s.NodeID,
		AuthorAccountID: s.AuthorAccountID,
		Quote:           s.Quote,
		ProposedText:    s.ProposedText,
		AnchorJSON:      s.AnchorJSON,
		Status:          s.Status,
		ReviewedBy:      s.ReviewedBy,
		ReviewedAt:      revAt,
		CreatedAt:       fmtTime(s.CreatedAt),
		UpdatedAt:       fmtTime(s.UpdatedAt),
	}
}

func (h Handlers) listReactions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, false) {
		return
	}
	items, err := h.Store.ListReactions(r.Context(), spaceID, r.PathValue("nodeId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toReactionDTOs(items))
}

func (h Handlers) toggleReaction(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	var body struct {
		Emoji string `json:"emoji"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	items, err := h.Store.ToggleReaction(r.Context(), spaceID, r.PathValue("nodeId"), body.Emoji, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toReactionDTOs(items))
}

func (h Handlers) listSuggestions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, false) {
		return
	}
	items, err := h.Store.ListSuggestions(r.Context(), spaceID, r.PathValue("nodeId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	out := make([]suggestionDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toSuggestionDTO(it))
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) createSuggestion(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	var body struct {
		Quote        string `json:"quote"`
		ProposedText string `json:"proposedText"`
		AnchorJSON   string `json:"anchorJson,omitempty"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	item, err := h.Store.CreateSuggestion(r.Context(), spaceID, r.PathValue("nodeId"), body.Quote, body.ProposedText, body.AnchorJSON, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toSuggestionDTO(item))
}

func (h Handlers) acceptSuggestion(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	item, err := h.Store.DecideSuggestion(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("suggestionId"), "accepted", h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSuggestionDTO(item))
}

func (h Handlers) rejectSuggestion(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	item, err := h.Store.DecideSuggestion(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("suggestionId"), "rejected", h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSuggestionDTO(item))
}

func (h Handlers) withdrawSuggestion(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	item, err := h.Store.WithdrawSuggestion(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("suggestionId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSuggestionDTO(item))
}

func pollDTO(sum api.PollSummary) map[string]any {
	return map[string]any{
		"pollId":     sum.PollID,
		"spaceId":    sum.SpaceID,
		"nodeId":     sum.NodeID,
		"title":      sum.Title,
		"options":    sum.Options,
		"counts":     sum.Counts,
		"totalVotes": sum.TotalVotes,
		"myOption":   sum.MyOption,
	}
}

func (h Handlers) getPoll(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, false) {
		return
	}
	sum, err := h.Store.GetPoll(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("pollId"), h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pollDTO(sum))
}

func (h Handlers) upsertPoll(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	var body struct {
		Title   string   `json:"title"`
		Options []string `json:"options"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	sum, err := h.Store.UpsertPoll(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("pollId"), body.Title, body.Options, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pollDTO(sum))
}

func (h Handlers) votePoll(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := r.PathValue("spaceId")
	if !h.enforcePAT(w, r, p, spaceID, true) {
		return
	}
	var body struct {
		OptionKey string `json:"optionKey"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	sum, err := h.Store.VotePoll(r.Context(), spaceID, r.PathValue("nodeId"), r.PathValue("pollId"), body.OptionKey, h.actor(r.Context(), p))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, pollDTO(sum))
}

func (h Handlers) unfurlLink(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	var body struct {
		URL string `json:"url"`
	}
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	preview, err := unfurl.Fetch(r.Context(), body.URL)
	if err != nil {
		if errors.Is(err, unfurl.ErrBlockedIP) {
			h.writeErr(w, r, api.ErrForbidden)
			return
		}
		h.writeErr(w, r, api.ErrInvalidInput)
		return
	}
	h.Responder.OK(w, r, preview)
}
