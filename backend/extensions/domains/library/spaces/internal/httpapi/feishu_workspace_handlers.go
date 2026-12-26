package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type feishuWorkspaceStore interface {
	ListSpacesByKind(ctx context.Context, actor api.Actor, kind string, includeArchived bool, page, pageSize int) ([]api.Space, int64, error)
	GetOrCreatePersonalSpace(ctx context.Context, actor api.Actor, now int64) (api.Space, error)
	CreateShortcut(ctx context.Context, in api.CreateShortcutInput) (api.Node, error)
	TransferNodeToSpace(ctx context.Context, in api.TransferNodeInput) (api.Node, error)
	ReorderNode(ctx context.Context, in api.ReorderNodeInput) (api.Node, error)
	SetNodePinned(ctx context.Context, spaceID, nodeID string, pinned bool, actor api.Actor, now int64) (api.Node, error)
	ReconcileOfflineMutations(ctx context.Context, in api.OfflineReconcileInput) (api.OfflineReconcileResult, error)
}

func (h Handlers) feishuStore() (feishuWorkspaceStore, bool) {
	st, ok := h.Store.(feishuWorkspaceStore)
	return st, ok
}

func (h Handlers) getPersonalSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	actor := h.actorForWatermarkReq(r.Context(), r, p)
	sp, err := fs.GetOrCreatePersonalSpace(r.Context(), actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, h.hydrateSingleSpaceDTO(r.Context(), sp))
}

type createShortcutRequest struct {
	ParentID      string `json:"parentId,omitempty"`
	Name          string `json:"name,omitempty"`
	TargetSpaceID string `json:"targetSpaceId"`
	TargetNodeID  string `json:"targetNodeId"`
}

func (h Handlers) createShortcut(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createShortcutRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	node, err := fs.CreateShortcut(r.Context(), api.CreateShortcutInput{
		SpaceID:       strings.TrimSpace(r.PathValue("spaceId")),
		ParentID:      req.ParentID,
		Name:          req.Name,
		TargetSpaceID: req.TargetSpaceID,
		TargetNodeID:  req.TargetNodeID,
		Actor:         h.actorFor(r.Context(), p),
		Now:           clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(node))
}

type transferNodeRequest struct {
	TargetSpaceID  string `json:"targetSpaceId"`
	TargetParentID string `json:"targetParentId,omitempty"`
	NewName        string `json:"newName,omitempty"`
}

func (h Handlers) transferNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req transferNodeRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	node, err := fs.TransferNodeToSpace(r.Context(), api.TransferNodeInput{
		SourceSpaceID:  strings.TrimSpace(r.PathValue("spaceId")),
		SourceNodeID:   strings.TrimSpace(r.PathValue("nodeId")),
		TargetSpaceID:  req.TargetSpaceID,
		TargetParentID: req.TargetParentID,
		NewName:        req.NewName,
		Actor:          h.actorFor(r.Context(), p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(node))
}

type reorderNodeRequest struct {
	NodeID         string                     `json:"nodeId"`
	TargetParentID transport.Optional[string] `json:"parentId,omitempty"`
	SortRank       string                     `json:"sortRank"`
}

func (h Handlers) reorderNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req reorderNodeRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	in := api.ReorderNodeInput{
		SpaceID:  strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:   strings.TrimSpace(req.NodeID),
		SortRank: req.SortRank,
		Actor:    h.actorFor(r.Context(), p),
		Now:      clock.Now(h.Clock).UnixMilli(),
	}
	if req.TargetParentID.Set {
		if req.TargetParentID.Null || strings.TrimSpace(req.TargetParentID.Value) == "" {
			in.MoveToRoot = true
		} else {
			v := strings.TrimSpace(req.TargetParentID.Value)
			in.TargetParentID = &v
		}
	}
	node, err := fs.ReorderNode(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(node))
}

func (h Handlers) pinNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.setPinNode(w, r, p, true)
}

func (h Handlers) unpinNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.setPinNode(w, r, p, false)
}

func (h Handlers) setPinNode(w http.ResponseWriter, r *http.Request, p access.Principal, pinned bool) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	node, err := fs.SetNodePinned(
		r.Context(),
		strings.TrimSpace(r.PathValue("spaceId")),
		strings.TrimSpace(r.PathValue("nodeId")),
		pinned,
		h.actorFor(r.Context(), p),
		clock.Now(h.Clock).UnixMilli(),
	)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(node))
}

type reconcileOfflineMutationsRequest struct {
	Mutations []api.OfflineMutationOp `json:"mutations"`
}

func (h Handlers) reconcileOfflineMutations(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fs, ok := h.feishuStore()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req reconcileOfflineMutationsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	res, err := fs.ReconcileOfflineMutations(r.Context(), api.OfflineReconcileInput{
		SpaceID:   strings.TrimSpace(r.PathValue("spaceId")),
		Mutations: req.Mutations,
		Actor:     h.actorFor(r.Context(), p),
		Now:       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, res)
}
