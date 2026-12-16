package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type ownershipTransferStore interface {
	TransferSpaceOwnership(ctx context.Context, spaceID, targetAccountID, keepPreviousAs, actorID string, now int64) (api.Space, string, error)
	TransferAccountOwnedAssets(ctx context.Context, fromAccountID, targetAccountID, keepPreviousAs string, includeNodes bool, actorID string, now int64) (transferredSpaces, transferredNodes int64, spaceIDs []string, err error)
}

type scopedOwnershipTransferStore interface {
	TransferAccountOwnedAssetsWithScope(ctx context.Context, fromAccountID, targetAccountID, keepPreviousAs, scope string, includeNodes bool, actorID string, now int64) (transferredSpaces, transferredNodes int64, spaceIDs []string, err error)
}

func (h Handlers) adminTransferSpaceOwner(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if spaceID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	var req struct {
		TargetAccountID string `json:"targetAccountId"`
		KeepPreviousAs  string `json:"keepPreviousAs,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	targetID := strings.TrimSpace(req.TargetAccountID)
	if targetID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	if h.Accounts != nil {
		if _, found, err := h.Accounts.ByAccountID(r.Context(), targetID); err != nil || !found {
			h.writeErr(w, r, http.StatusNotFound, "spaces.not_found", nil)
			return
		}
	}
	ts, ok := h.Store.(ownershipTransferStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	keepAs := strings.ToLower(strings.TrimSpace(req.KeepPreviousAs))
	if keepAs == "" {
		keepAs = "editor"
	}
	sp, prevOwner, err := ts.TransferSpaceOwnership(r.Context(), spaceID, targetID, keepAs, p.AccountID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  audit.Define("spaces.admin.transfer_owner"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("space", spaceID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"spaceId":              sp.SpaceID,
		"previousOwnerId":      prevOwner,
		"newOwnerId":           sp.OwnerAccountID,
		"keepPreviousAs":       keepAs,
		"transferredSpaceName": sp.Name,
	})
}

func (h Handlers) adminTransferUserAssets(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fromID := strings.TrimSpace(r.PathValue("accountId"))
	if fromID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	var req struct {
		TargetAccountID string `json:"targetAccountId"`
		KeepPreviousAs  string `json:"keepPreviousAs,omitempty"`
		IncludeNodes    *bool  `json:"includeNodes,omitempty"`
		Scope           string `json:"scope,omitempty"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	targetID := strings.TrimSpace(req.TargetAccountID)
	if targetID == "" || targetID == fromID {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	if h.Accounts != nil {
		if _, found, err := h.Accounts.ByAccountID(r.Context(), targetID); err != nil || !found {
			h.writeErr(w, r, http.StatusNotFound, "spaces.not_found", nil)
			return
		}
	}
	ts, ok := h.Store.(ownershipTransferStore)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	keepAs := strings.ToLower(strings.TrimSpace(req.KeepPreviousAs))
	if keepAs == "" {
		keepAs = "none"
	}
	includeNodes := true
	if req.IncludeNodes != nil {
		includeNodes = *req.IncludeNodes
	}
	var (
		spCount, ndCount int64
		spIDs            []string
		err              error
	)
	now := clock.Now(h.Clock).UnixMilli()
	if scoped, okScoped := h.Store.(scopedOwnershipTransferStore); okScoped {
		spCount, ndCount, spIDs, err = scoped.TransferAccountOwnedAssetsWithScope(r.Context(), fromID, targetID, keepAs, req.Scope, includeNodes, p.AccountID, now)
	} else {
		spCount, ndCount, spIDs, err = ts.TransferAccountOwnedAssets(r.Context(), fromID, targetID, keepAs, includeNodes, p.AccountID, now)
	}
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  audit.Define("spaces.admin.transfer_assets"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("account", fromID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, map[string]any{
		"fromAccountId":     fromID,
		"targetAccountId":   targetID,
		"transferredSpaces": spCount,
		"transferredNodes":  ndCount,
		"spaceIds":          spIDs,
	})
}
