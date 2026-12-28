package httpapi

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/locales"
)

var (
	auditSpaceCreate    = audit.Define("spaces.create")
	auditSpaceArchive   = audit.Define("spaces.archive")
	auditSpaceUnarchive = audit.Define("spaces.unarchive")
	auditNodeDelete     = audit.Define("spaces.node.delete")
	auditNodePurge      = audit.Define("spaces.node.purge")
	auditShareCreate         = audit.Define("spaces.share.create")
	auditShareRevoke         = audit.Define("spaces.share.revoke")
	auditAdminShareRevoke    = audit.Define("spaces.admin.share.revoke")
	auditAdminShareRevokeBulk = audit.Define("spaces.admin.share.revoke_bulk")
	auditImportCreate        = audit.Define("spaces.import.create")
	auditImportCancel        = audit.Define("spaces.import.cancel")
)

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type AccountSummary = spaces.AccountSummary
type AccountDirectory = spaces.AccountDirectory
type ProfileCard = spaces.ProfileCard
type ProfileCards = spaces.ProfileCards

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type AccountOrgContext = struct {
	DirectTeams      []TeamMembershipEntry
	EffectiveTeamIDs []string
	ManagedTeamIDs   []string
	OrgCeilings      []OrgCeilingEntry
	ManagerAccountID string
	AncestorManagers []string
	PrimaryTeamID    string
	SubordinateIDs   []string
}

type TeamsMembership interface {
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
}

type teamsOrgContextReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
}

type teamsAllSummariesReader interface {
	ListAllTeamSummaries(ctx context.Context) ([]TeamSummary, error)
}

type adminGovernanceStore interface {
	AdminListSpacesByFilter(ctx context.Context, filter api.AdminSpaceFilter, page, pageSize int) ([]api.Space, int64, error)
	AdminSpaceGovernanceSummary(ctx context.Context) (api.SpaceGovernanceSummaryStats, error)
}

type Handlers struct {
	Store           api.Store
	PermCheck       PlatformPermCheck
	Guard           Guard
	Responder       transport.Responder
	Audit           audit.Recorder
	Admission       admission.Policy
	Clock           clock.Source
	PeerExtractor   geoip.PeerExtractor
	CookieTransport transport.CookieTransport
	Accounts        AccountDirectory
	ProfileCards    ProfileCards
	Teams           TeamsMembership
	RuntimeCfg      runtimecfg.Reader
	Logger          *slog.Logger
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces", Handle: h.Guard.RequireSession(h.listSpaces)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/personal", Handle: h.Guard.RequireActiveSession(h.getPersonalSpace)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/create-policy", Handle: h.Guard.RequireSession(h.getCreatePolicy)},
		{Method: http.MethodPost, Path: "/api/v1/spaces", Permission: "spaces.create", Handle: h.Guard.RequireActiveSession(h.createSpaceFromWorkspace)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}", Handle: h.Guard.RequireSession(h.getSpace)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}", Handle: h.Guard.RequireActiveSession(h.updateSpace)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}", Handle: h.Guard.RequireActiveSession(h.archiveSpace)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/unarchive", Handle: h.Guard.RequireActiveSession(h.unarchiveSpace)},
		{Method: http.MethodPost, Path: "/api/v1/admin/spaces/watermark-preview", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.previewWatermark)},
		{Method: http.MethodGet, Path: "/api/v1/admin/spaces/governance-summary", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminSpaceGovernanceSummary)},
		{Method: http.MethodGet, Path: "/api/v1/admin/spaces", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminListSpaces)},
		{Method: http.MethodPost, Path: "/api/v1/admin/spaces", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.createSpaceAdmin)},
		{Method: http.MethodPost, Path: "/api/v1/admin/spaces/{spaceId}/transfer-owner", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminTransferSpaceOwner)},
		{Method: http.MethodPost, Path: "/api/v1/admin/users/{accountId}/transfer-assets", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminTransferUserAssets)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/usage", Handle: h.Guard.RequireSession(h.getSpaceUsage)},
		{Method: http.MethodGet, Path: "/api/v1/admin/storage/usage", Permission: "admin.storage.read", Handle: h.Guard.RequirePermission("admin.storage.read", h.adminGlobalStorageUsage)},
		{Method: http.MethodGet, Path: "/api/v1/admin/storage/usage/history", Permission: "admin.storage.read", Handle: h.Guard.RequirePermission("admin.storage.read", h.adminStorageUsageHistory)},
		{Method: http.MethodGet, Path: "/api/v1/admin/storage/usage/departments", Permission: "admin.storage.read", Handle: h.Guard.RequirePermission("admin.storage.read", h.adminDepartmentStorageUsage)},
		{Method: http.MethodPost, Path: "/api/v1/admin/storage/usage/reconcile", Permission: "admin.storage.write", Handle: h.Guard.RequirePermission("admin.storage.write", h.adminReconcileStorageUsage)},
		{Method: http.MethodGet, Path: "/api/v1/admin/analytics/spaces/top", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminTopSpaceAnalytics)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/tree", Handle: h.Guard.RequireSession(h.listTree)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}", Handle: h.Guard.RequireSession(h.getNode)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/breadcrumbs", Handle: h.Guard.RequireSession(h.getBreadcrumbs)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview-session", Handle: h.Guard.RequireSession(h.createPreviewSession)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/content", Handle: h.Guard.RequireSession(h.readTextContent)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/download-session", Handle: h.Guard.RequireSession(h.createDownloadSession)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/export-pdf-session", Handle: h.Guard.RequireSession(h.createPDFExportSession)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/folders", Handle: h.Guard.RequireActiveSession(h.createFolder)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/files", Handle: h.Guard.RequireActiveSession(h.createFile)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/content", Handle: h.Guard.RequireActiveSession(h.updateFileContent)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}", Handle: h.Guard.RequireActiveSession(h.updateNode)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/copy", Handle: h.Guard.RequireActiveSession(h.copyNode)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}", Handle: h.Guard.RequireActiveSession(h.deleteNode)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/versions", Handle: h.Guard.RequireSession(h.listNodeVersions)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/versions/diff", Handle: h.Guard.RequireSession(h.diffNodeVersions)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/versions/{versionNo}/restore", Handle: h.Guard.RequireActiveSession(h.restoreNodeVersion)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/revisions", Handle: h.Guard.RequireSession(h.listRevisions)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/trash", Handle: h.Guard.RequireSession(h.listTrash)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/trash/{nodeId}/restore", Handle: h.Guard.RequireActiveSession(h.restoreTrashNode)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/trash/{nodeId}", Handle: h.Guard.RequireActiveSession(h.purgeTrashNode)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/share-attachments", Handle: h.Guard.RequireSession(h.attachmentCandidates)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/shares/{shareId}/attachments", Handle: h.Guard.RequireActiveSession(h.setAttachments)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/shares", Handle: h.Guard.RequireActiveSession(h.createShare)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/shares", Handle: h.Guard.RequireSession(h.listShares)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/shares/{shareId}", Handle: h.Guard.RequireActiveSession(h.revokeShare)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}", Handle: h.Guard.Optional(h.peekShare)},
		{Method: http.MethodPost, Path: "/api/v1/shares/{token}/access", Handle: h.Guard.Optional(h.accessShare)},
		{Method: http.MethodPost, Path: "/api/v1/shares/{token}/tree", Handle: h.Guard.Optional(h.listShareTree)},
		{Method: http.MethodPost, Path: "/api/v1/shares/{token}/nodes/{nodeId}/access", Handle: h.Guard.Optional(h.accessShareNode)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/status", Handle: h.Guard.Optional(h.sharePreviewStatus)},
		{Method: http.MethodPost, Path: "/api/v1/shares/{token}/preview/render", Handle: h.Guard.Optional(h.sharePreviewRender)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/document", Streaming: true, Handle: h.Guard.Optional(h.sharePreviewDocument)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/pages/{page}", Streaming: true, Handle: h.Guard.Optional(h.sharePreviewPage)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/spreadsheet/meta", Handle: h.Guard.Optional(h.shareSpreadsheetMeta)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/spreadsheet/sheets/{sheetIndex}/rows", Handle: h.Guard.Optional(h.shareSpreadsheetRows)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/preview/slides/meta", Handle: h.Guard.Optional(h.shareSlidesMeta)},
		{Method: http.MethodGet, Path: "/api/v1/search", Handle: h.Guard.RequireSession(h.searchNodes)},
		{Method: http.MethodGet, Path: "/api/v1/me/activity", Handle: h.Guard.RequireSession(h.listMyActivity)},
		{Method: http.MethodGet, Path: "/api/v1/me/bookmarks", Handle: h.Guard.RequireSession(h.listBookmarks)},
		{Method: http.MethodPut, Path: "/api/v1/me/bookmarks/{spaceId}/{nodeId}", Handle: h.Guard.RequireActiveSession(h.addBookmark)},
		{Method: http.MethodDelete, Path: "/api/v1/me/bookmarks/{spaceId}/{nodeId}", Handle: h.Guard.RequireActiveSession(h.removeBookmark)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/batch/move", Handle: h.Guard.RequireActiveSession(h.batchMoveNodes)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/batch/copy", Handle: h.Guard.RequireActiveSession(h.batchCopyNodes)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/batch/delete", Handle: h.Guard.RequireActiveSession(h.batchDeleteNodes)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/batch/tags", Handle: h.Guard.RequireActiveSession(h.batchUpdateTags)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/trash/batch/restore", Handle: h.Guard.RequireActiveSession(h.batchRestoreTrash)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/trash/batch/purge", Handle: h.Guard.RequireActiveSession(h.batchPurgeTrash)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/archives/zip", Handle: h.Guard.RequireSession(h.createZipArchiveSession)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/archives/zip/{token}", Streaming: true, Handle: http.HandlerFunc(h.streamZipArchive)},
		{Method: http.MethodGet, Path: "/api/v1/shares/{token}/archive.zip", Streaming: true, Handle: h.Guard.Optional(h.streamShareZipArchive)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/backlinks", Handle: h.Guard.RequireSession(h.listNodeBacklinks)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/links", Handle: h.Guard.RequireSession(h.listNodeLinks)},
		{Method: http.MethodGet, Path: "/api/v1/links/suggest", Handle: h.Guard.RequireSession(h.suggestLinks)},
		{Method: http.MethodGet, Path: "/api/v1/templates", Handle: h.Guard.RequireSession(h.listGlobalTemplates)},
		{Method: http.MethodPost, Path: "/api/v1/templates", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.createGlobalTemplate)},
		{Method: http.MethodPatch, Path: "/api/v1/templates/{templateId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.updateGlobalTemplate)},
		{Method: http.MethodDelete, Path: "/api/v1/templates/{templateId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.deleteGlobalTemplate)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/templates", Handle: h.Guard.RequireSession(h.listSpaceTemplates)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/templates", Handle: h.Guard.RequireActiveSession(h.createSpaceTemplate)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/templates/{templateId}", Handle: h.Guard.RequireActiveSession(h.updateSpaceTemplate)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/templates/{templateId}", Handle: h.Guard.RequireActiveSession(h.deleteSpaceTemplate)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/from-template", Handle: h.Guard.RequireActiveSession(h.createNodeFromTemplate)},
		{Method: http.MethodGet, Path: "/api/v1/space-blueprints", Handle: h.Guard.RequireSession(h.listBlueprints)},
		{Method: http.MethodGet, Path: "/api/v1/admin/space-blueprints", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.listBlueprints)},
		{Method: http.MethodPost, Path: "/api/v1/admin/space-blueprints", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.createBlueprint)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/space-blueprints/{blueprintId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.updateBlueprint)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/space-blueprints/{blueprintId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.deleteBlueprint)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/property-schema", Handle: h.Guard.RequireSession(h.getPropertySchema)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/property-schema", Handle: h.Guard.RequireActiveSession(h.putPropertySchema)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/review", Handle: h.Guard.RequireActiveSession(h.markNodeReviewed)},
		{Method: http.MethodGet, Path: "/api/v1/me/reviews-due", Handle: h.Guard.RequireSession(h.listMyDueReviews)},
		{Method: http.MethodGet, Path: "/api/v1/admin/shares", Permission: "admin.spaces.read", Handle: h.Guard.RequirePermission("admin.spaces.read", h.adminListShares)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/shares/{shareId}", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminRevokeShare)},
		{Method: http.MethodPost, Path: "/api/v1/admin/shares/revoke-bulk", Permission: "admin.spaces.write", Handle: h.Guard.RequirePermission("admin.spaces.write", h.adminRevokeSharesBulk)},
		{Method: http.MethodGet, Path: "/api/v1/me/shares", Handle: h.Guard.RequireSession(h.listMyShares)},
		{Method: http.MethodGet, Path: "/api/v1/me/shared-with-me", Handle: h.Guard.RequireSession(h.listSharedWithMe)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/tags", Handle: h.Guard.RequireSession(h.listSpaceTags)},
		{Method: http.MethodGet, Path: "/api/v1/tags", Handle: h.Guard.RequireSession(h.listAllTags)},
		{Method: http.MethodGet, Path: "/api/v1/me/recent", Handle: h.Guard.RequireSession(h.listMyRecent)},
		{Method: http.MethodPost, Path: "/api/v1/me/recent", Handle: h.Guard.RequireSession(h.recordMyRecent)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/imports", Handle: h.Guard.RequireActiveSession(h.createSpaceImport)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/imports", Handle: h.Guard.RequireSession(h.listSpaceImports)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/imports/{importId}", Handle: h.Guard.RequireSession(h.getSpaceImport)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/imports/{importId}/cancel", Handle: h.Guard.RequireActiveSession(h.cancelSpaceImport)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/shortcuts", Handle: h.Guard.RequireActiveSession(h.createShortcut)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/transfer", Handle: h.Guard.RequireActiveSession(h.transferNode)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/reorder", Handle: h.Guard.RequireActiveSession(h.reorderNode)},
		{Method: http.MethodPut, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/pin", Handle: h.Guard.RequireActiveSession(h.pinNode)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/pin", Handle: h.Guard.RequireActiveSession(h.unpinNode)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/offline-mutations/reconcile", Handle: h.Guard.RequireActiveSession(h.reconcileOfflineMutations)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "spaces"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if h.PeerExtractor != nil {
		if addr, ok := h.PeerExtractor.ClientIP(r); ok && addr.IsValid() {
			return addr.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (h Handlers) actorFor(ctx context.Context, p access.Principal) api.Actor {
	return h.actorForReq(ctx, nil, p)
}

func (h Handlers) actorForReq(ctx context.Context, r *http.Request, p access.Principal) api.Actor {
	super := false
	if h.PermCheck != nil && p.AccountID != "" && !p.IsScopedToken() {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl"); err == nil && ok {
			super = true
		}
	}
	return api.Actor{
		AccountID:  p.AccountID,
		UID:        p.UID,
		SessionID:  p.SessionID,
		ClientIP:   h.clientIP(r),
		SuperAdmin: super,
		HasScope:   p.HasScope,
	}
}

// actorForWatermarkReq hydrates DisplayName/Email/Watermark only on routes that render watermarks
// or share creator cards, avoiding redundant account/profile lookups on list/tree/edit hot paths.
func (h Handlers) actorForWatermarkReq(ctx context.Context, r *http.Request, p access.Principal) api.Actor {
	actor := h.actorForReq(ctx, r, p)
	viewer := (spaces.WatermarkDirectory{Accounts: h.Accounts, Profiles: h.ProfileCards}).Viewer(ctx, p.AccountID, p.UID)
	actor.DisplayName = viewer.UserName
	actor.Email = viewer.Email
	actor.Watermark = viewer.UserName
	return actor
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func fmtOptTime(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := fmtTime(*ms)
	return &s
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params)
}

func storageErrorParams(err error) map[string]any {
	var se *objectstore.StorageError
	if !errors.As(err, &se) {
		return nil
	}
	params := map[string]any{}
	if se.UpstreamCode != "" {
		params["upstreamCode"] = se.UpstreamCode
	}
	if se.UpstreamMessage != "" {
		msg := se.UpstreamMessage
		if len(msg) > 240 {
			msg = msg[:240]
		}
		params["detail"] = msg
	}
	if len(params) == 0 {
		return nil
	}
	return params
}

func (h Handlers) logFailure(r *http.Request, category string, err error) {
	logger := h.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if logger == nil || err == nil {
		return
	}
	attrs := []any{
		"category", category,
		"method", r.Method,
		"path", r.URL.Path,
		"spaceId", strings.TrimSpace(r.PathValue("spaceId")),
		"nodeId", strings.TrimSpace(r.PathValue("nodeId")),
		"err", err.Error(),
	}
	var se *objectstore.StorageError
	if errors.As(err, &se) {
		attrs = append(attrs,
			"storageDriver", se.Driver,
			"storageOp", se.Operation,
			"upstreamStatus", se.HTTPStatus,
			"upstreamCode", se.UpstreamCode,
			"upstreamMessage", se.UpstreamMessage,
		)
	}
	logger.WarnContext(r.Context(), "spaces request failed", attrs...)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce api.ConflictError
	if errors.As(err, &ce) {
		params := map[string]any{"reason": ce.Reason}
		if ce.ExpectedVersionNo > 0 {
			params["expectedVersionNo"] = ce.ExpectedVersionNo
		}
		if ce.CurrentVersionNo > 0 {
			params["currentVersionNo"] = ce.CurrentVersionNo
		}
		if ce.CurrentBlobHash != "" {
			params["currentBlobHash"] = ce.CurrentBlobHash
		}
		if ce.CurrentPath != "" {
			params["currentPath"] = ce.CurrentPath
		}
		if ce.CurrentUpdatedBy != "" {
			params["currentUpdatedBy"] = ce.CurrentUpdatedBy
		}
		if !ce.CurrentUpdatedAt.IsZero() {
			params["currentUpdatedAt"] = ce.CurrentUpdatedAt.UTC().Format(time.RFC3339)
		}
		if ce.CurrentSource != "" {
			params["currentSource"] = ce.CurrentSource
		}
		if ce.Reason == "version_mismatch" {
			params["sameActor"] = ce.SameActor
		}
		if ce.CurrentContent != "" {
			params["currentContent"] = ce.CurrentContent
		}
		code := "spaces.conflict"
		switch ce.Reason {
		case "version_mismatch":
			code = "spaces.version_conflict"
		case "name_exists":
			code = "spaces.name_conflict"
		case "sync_conflicts_detected":
			code = "spaces.sync_conflict"
		}
		h.writeErr(w, r, http.StatusConflict, code, params)
		return
	}
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
	case errors.Is(err, api.ErrInvalidName):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_name", nil)
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "spaces.not_found", nil)
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "spaces.forbidden", nil)
	case errors.Is(err, api.ErrSlugTaken):
		h.writeErr(w, r, http.StatusConflict, "spaces.slug_taken", nil)
	case errors.Is(err, api.ErrConflict):
		h.writeErr(w, r, http.StatusConflict, "spaces.conflict", nil)
	case errors.Is(err, api.ErrNotAFolder):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.not_a_folder", nil)
	case errors.Is(err, api.ErrNotAFile):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.not_a_file", nil)
	case errors.Is(err, api.ErrMoveIntoSelf):
		h.writeErr(w, r, http.StatusConflict, "spaces.move_into_self", nil)
	case errors.Is(err, api.ErrContentTooLarge):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "spaces.content_too_large", nil)
	case errors.Is(err, api.ErrBlobMissing):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.blob_missing", nil)
	case errors.Is(err, api.ErrShareUnauthorized):
		h.writeErr(w, r, http.StatusForbidden, "spaces.share_unauthorized", nil)
	case errors.Is(err, api.ErrShareExpired):
		h.writeErr(w, r, http.StatusGone, "spaces.share_expired", nil)
	case errors.Is(err, api.ErrQuotaExceeded):
		h.writeErr(w, r, http.StatusInsufficientStorage, "spaces.quota_exceeded", nil)
	case errors.Is(err, api.ErrApprovalRequired):
		h.writeErr(w, r, http.StatusForbidden, "spaces.approval_required", nil)
	case errors.Is(err, api.ErrStepUpRequired):
		h.writeErr(w, r, http.StatusForbidden, "spaces.step_up_required", nil)
	case errors.Is(err, api.ErrDownloadIPDenied):
		h.writeErr(w, r, http.StatusForbidden, "spaces.download_ip_denied", nil)
	case errors.Is(err, api.ErrNodeLocked):
		h.writeErr(w, r, http.StatusLocked, "spaces.node_locked", nil)
	case errors.Is(err, api.ErrPublicSharesDisabled):
		h.writeErr(w, r, http.StatusForbidden, "spaces.public_shares_disabled", nil)
	case errors.Is(err, api.ErrLegalHoldActive):
		h.writeErr(w, r, http.StatusLocked, "spaces.legal_hold_active", nil)
	case errors.Is(err, api.ErrWORMProtected):
		h.writeErr(w, r, http.StatusLocked, "spaces.worm_protected", nil)
	case errors.Is(err, api.ErrBatchLimitExceeded):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.batch_limit_exceeded", nil)
	case errors.Is(err, api.ErrZipLimitExceeded):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "spaces.zip_limit_exceeded", nil)
	case errors.Is(err, api.ErrInvalidZipToken):
		h.writeErr(w, r, http.StatusForbidden, "spaces.invalid_zip_token", nil)
	case errors.Is(err, api.ErrSensitivityShareForbidden):
		h.writeErr(w, r, http.StatusForbidden, "spaces.sensitivity_share_forbidden", nil)
	case errors.Is(err, api.ErrSensitivityPublicShareForbidden):
		h.writeErr(w, r, http.StatusForbidden, "spaces.sensitivity_public_share_forbidden", nil)
	case errors.Is(err, api.ErrSensitivityDownloadDisabled):
		h.writeErr(w, r, http.StatusForbidden, "spaces.sensitivity_download_disabled", nil)
	case errors.Is(err, api.ErrImportDisabled):
		h.writeErr(w, r, http.StatusForbidden, "spaces.import_disabled", nil)
	case errors.Is(err, api.ErrUserSpaceQuotaExceeded):
		h.writeErr(w, r, http.StatusForbidden, "spaces.user_quota_exceeded", nil)
	case errors.Is(err, api.ErrInvalidTeam):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_team", nil)
	case errors.Is(err, api.ErrTargetAccountInactive):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.target_account_inactive", nil)
	case errors.Is(err, api.ErrIngestionBlocked):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.ingestion_blocked", nil)
	case errors.Is(err, api.ErrQuarantined):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.quarantined", nil)
	case errors.Is(err, api.ErrIdempotencyMismatch):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.idempotency_mismatch", nil)
	case errors.Is(err, objectstore.ErrEntityTooLarge):
		h.logFailure(r, "storage.policy", err)
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "spaces.storage_policy_size_limit", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrAccessDenied):
		h.logFailure(r, "storage.access", err)
		h.writeErr(w, r, http.StatusForbidden, "spaces.storage_access_denied", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrStorageFull):
		h.logFailure(r, "storage.capacity", err)
		h.writeErr(w, r, http.StatusInsufficientStorage, "spaces.storage_full", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		h.logFailure(r, "storage.timeout", err)
		h.writeErr(w, r, http.StatusGatewayTimeout, "spaces.storage_timeout", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrThrottled):
		h.logFailure(r, "storage.throttled", err)
		h.writeErr(w, r, http.StatusTooManyRequests, "spaces.storage_throttled", storageErrorParams(err))
	default:
		h.logFailure(r, "spaces.unavailable", err)
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", storageErrorParams(err))
	}
}

func (h Handlers) admitWrite(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(accountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "spaces.rate_limited", nil)
		return nil, false
	}
	return release, true
}

// --- DTOs ---

type spaceGovernanceHealthDTO struct {
	Status string   `json:"status"`
	Issues []string `json:"issues"`
}

type spaceDTO struct {
	SpaceID                   string                    `json:"spaceId"`
	Slug                      string                    `json:"slug"`
	Name                      string                    `json:"name"`
	Description               string                    `json:"description,omitempty"`
	Icon                      string                    `json:"icon,omitempty"`
	SpaceKind                 string                    `json:"spaceKind,omitempty"`
	Cover                     string                    `json:"cover,omitempty"`
	HomeAnnouncement          string                    `json:"homeAnnouncement,omitempty"`
	DefaultSortMode           string                    `json:"defaultSortMode,omitempty"`
	HeadRevision              int64                     `json:"headRevision"`
	ACLEpoch                  int64                     `json:"aclEpoch"`
	TrashRetentionDays        int                       `json:"trashRetentionDays"`
	MaxFileSizeBytes          int64                     `json:"maxFileSizeBytes,omitempty"`
	WatermarkEnabled          bool                      `json:"watermarkEnabled"`
	WatermarkOnDownload       bool                      `json:"watermarkOnDownload"`
	WatermarkTemplate         string                    `json:"watermarkTemplate,omitempty"`
	DefaultSensitivityLabelID string                    `json:"defaultSensitivityLabelId,omitempty"`
	UploadIgnorePatterns      string                    `json:"uploadIgnorePatterns,omitempty"`
	UploadIgnorePresets       []string                  `json:"uploadIgnorePresets,omitempty"`
	UploadIgnoreEnforced      bool                      `json:"uploadIgnoreEnforced,omitempty"`
	OwnerAccountID            string                    `json:"ownerAccountId"`
	OwnerAccountName          string                    `json:"ownerAccountName,omitempty"`
	OwnerAccountUsername      string                    `json:"ownerAccountUsername,omitempty"`
	OwnerAccountStatus        string                    `json:"ownerAccountStatus,omitempty"`
	OwnerTeamID               string                    `json:"ownerTeamId,omitempty"`
	OwnerTeamName             string                    `json:"ownerTeamName,omitempty"`
	CoOwnerTeamIDs            []string                  `json:"coOwnerTeamIds,omitempty"`
	CoOwnerTeamNames          []string                  `json:"coOwnerTeamNames,omitempty"`
	PublicAccessLevel         string                    `json:"publicAccessLevel,omitempty"`
	GovernanceHealth          *spaceGovernanceHealthDTO `json:"governanceHealth,omitempty"`
	QuotaBytes                int64                     `json:"quotaBytes,omitempty"`
	QuotaWarningPercent       int                       `json:"quotaWarningPercent,omitempty"`
	LogicalUsedBytes          int64                     `json:"logicalUsedBytes"`
	TrashUsedBytes            int64                     `json:"trashUsedBytes"`
	HistoryUsedBytes          int64                     `json:"historyUsedBytes"`
	UniquePhysicalBytes       int64                     `json:"uniquePhysicalBytes"`
	FileCount                 int64                     `json:"fileCount"`
	FolderCount               int64                     `json:"folderCount"`
	ArchivedAt                *string                   `json:"archivedAt,omitempty"`
	CreatedAt                 string                    `json:"createdAt"`
	UpdatedAt                 string                    `json:"updatedAt"`
	EffectiveCaps             []string                  `json:"effectiveCapabilities"`
}

type nodeDTO struct {
	NodeID           string   `json:"nodeId"`
	SpaceID          string   `json:"spaceId"`
	ParentID         string   `json:"parentId,omitempty"`
	AncestorIDs      []string `json:"ancestorIds"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	CurrentVersionNo int64    `json:"currentVersionNo,omitempty"`
	BlobHash         string   `json:"blobHash,omitempty"`
	SizeBytes        int64    `json:"sizeBytes,omitempty"`
	MIMEType         string   `json:"mimeType,omitempty"`
	PreviewKind      string   `json:"previewKind,omitempty"`
	Tags               []string       `json:"tags"`
	SensitivityLabelID string         `json:"sensitivityLabelId,omitempty"`
	OwnerAccountID     string         `json:"ownerAccountId,omitempty"`
	LifecycleStatus  string         `json:"lifecycleStatus,omitempty"`
	EffectiveAt      *string        `json:"effectiveAt,omitempty"`
	ReviewCycleDays  int            `json:"reviewCycleDays,omitempty"`
	NextReviewAt     *string        `json:"nextReviewAt,omitempty"`
	LastReviewedAt   *string        `json:"lastReviewedAt,omitempty"`
	LastReviewedBy   string         `json:"lastReviewedBy,omitempty"`
	CustomProperties map[string]any `json:"customProperties,omitempty"`
	CreatedBy        string         `json:"createdBy,omitempty"`
	CreatedAt        string   `json:"createdAt"`
	UpdatedBy        string   `json:"updatedBy,omitempty"`
	UpdatedAt        string   `json:"updatedAt"`
	DeletedAt        *string  `json:"deletedAt,omitempty"`
	DeletedBy        string   `json:"deletedBy,omitempty"`
	OriginalPath     string   `json:"originalPath,omitempty"`
	Path             string   `json:"path,omitempty"`
	Snippet          string   `json:"snippet,omitempty"`
	Score            float64  `json:"score,omitempty"`
	TraverseOnly      bool     `json:"traverseOnly"`
	EffectiveCaps     []string `json:"effectiveCapabilities"`
	TargetSpaceID     string   `json:"targetSpaceId,omitempty"`
	TargetNodeID      string   `json:"targetNodeId,omitempty"`
	TargetMissing     bool     `json:"targetMissing,omitempty"`
	TargetName        string   `json:"targetName,omitempty"`
	TargetKind        string   `json:"targetKind,omitempty"`
	TargetPreviewKind string   `json:"targetPreviewKind,omitempty"`
	SortRank          string   `json:"sortRank,omitempty"`
	PinnedAt          *string  `json:"pinnedAt,omitempty"`
	Icon              string   `json:"icon,omitempty"`
	Cover             string   `json:"cover,omitempty"`
	HasChildren       bool     `json:"hasChildren,omitempty"`
}

func toSpaceDTO(s api.Space) spaceDTO {
	caps := s.EffectiveCaps
	if caps == nil {
		caps = []string{}
	}
	var gh *spaceGovernanceHealthDTO
	if s.GovernanceHealth != nil {
		issues := s.GovernanceHealth.Issues
		if issues == nil {
			issues = []string{}
		}
		gh = &spaceGovernanceHealthDTO{
			Status: s.GovernanceHealth.Status,
			Issues: issues,
		}
	}
	return spaceDTO{
		SpaceID:                   s.SpaceID,
		Slug:                      s.Slug,
		Name:                      s.Name,
		Description:               s.Description,
		Icon:                      s.Icon,
		SpaceKind:                 s.SpaceKind,
		Cover:                     s.Cover,
		HomeAnnouncement:          s.HomeAnnouncement,
		DefaultSortMode:           s.DefaultSortMode,
		HeadRevision:              s.HeadRevision,
		ACLEpoch:                  s.ACLEpoch,
		TrashRetentionDays:        s.TrashRetentionDays,
		MaxFileSizeBytes:          s.MaxFileSizeBytes,
		WatermarkEnabled:          s.WatermarkEnabled,
		WatermarkOnDownload:       s.WatermarkOnDownload,
		WatermarkTemplate:         s.WatermarkTemplate,
		DefaultSensitivityLabelID: s.DefaultSensitivityLabelID,
		UploadIgnorePatterns:      s.UploadIgnorePatterns,
		UploadIgnorePresets:       slices.Clone(s.UploadIgnorePresets),
		UploadIgnoreEnforced:      s.UploadIgnoreEnforced,
		OwnerAccountID:            s.OwnerAccountID,
		OwnerAccountStatus:        s.OwnerAccountStatus,
		OwnerTeamID:               s.OwnerTeamID,
		CoOwnerTeamIDs:            slices.Clone(s.CoOwnerTeamIDs),
		PublicAccessLevel:         s.PublicAccessLevel,
		GovernanceHealth:          gh,
		QuotaBytes:                s.QuotaBytes,
		QuotaWarningPercent:       s.QuotaWarningPercent,
		LogicalUsedBytes:          s.LogicalUsedBytes,
		TrashUsedBytes:            s.TrashUsedBytes,
		HistoryUsedBytes:          s.HistoryUsedBytes,
		UniquePhysicalBytes:       s.UniquePhysicalBytes,
		FileCount:                 s.FileCount,
		FolderCount:               s.FolderCount,
		ArchivedAt:                fmtOptTime(s.ArchivedAt),
		CreatedAt:                 fmtTime(s.CreatedAt),
		UpdatedAt:                 fmtTime(s.UpdatedAt),
		EffectiveCaps:             caps,
	}
}

func toNodeDTO(n api.Node) nodeDTO {
	anc := n.AncestorIDs
	if anc == nil {
		anc = []string{}
	}
	tags := n.Tags
	if tags == nil {
		tags = []string{}
	}
	caps := n.EffectiveCaps
	if caps == nil {
		caps = []string{}
	}
	dto := nodeDTO{
		NodeID:        n.NodeID,
		SpaceID:       n.SpaceID,
		ParentID:      n.ParentID,
		AncestorIDs:   anc,
		Name:          n.Name,
		Kind:          n.Kind,
		Tags:          tags,
		CreatedAt:     fmtTime(n.CreatedAt),
		UpdatedAt:     fmtTime(n.UpdatedAt),
		DeletedAt:     fmtOptTime(n.DeletedAt),
		OriginalPath:  n.OriginalPath,
		Path:          n.Path,
		Snippet:       n.Snippet,
		Score:         n.Score,
		TraverseOnly:  n.TraverseOnly,
		EffectiveCaps: caps,
		SortRank:      n.SortRank,
		PinnedAt:      fmtOptTime(n.PinnedAt),
		Icon:          n.Icon,
		Cover:         n.Cover,
		HasChildren:   n.HasChildren,
	}
	if !n.TraverseOnly {
		dto.TargetSpaceID = n.TargetSpaceID
		dto.TargetNodeID = n.TargetNodeID
		dto.TargetMissing = n.TargetMissing
		dto.TargetName = n.TargetName
		dto.TargetKind = n.TargetKind
		dto.TargetPreviewKind = n.TargetPreviewKind
		dto.CurrentVersionNo = n.CurrentVersionNo
		dto.BlobHash = n.BlobHash
		dto.SizeBytes = n.SizeBytes
		dto.MIMEType = n.MIMEType
		dto.PreviewKind = n.PreviewKind
		dto.SensitivityLabelID = n.SensitivityLabelID
		dto.OwnerAccountID = n.OwnerAccountID
		dto.LifecycleStatus = n.LifecycleStatus
		dto.EffectiveAt = fmtOptTime(n.EffectiveAt)
		dto.ReviewCycleDays = n.ReviewCycleDays
		dto.NextReviewAt = fmtOptTime(n.NextReviewAt)
		dto.LastReviewedAt = fmtOptTime(n.LastReviewedAt)
		dto.LastReviewedBy = n.LastReviewedBy
		dto.CustomProperties = n.CustomProperties
		dto.CreatedBy = n.CreatedBy
		dto.UpdatedBy = n.UpdatedBy
		dto.DeletedBy = n.DeletedBy
	}
	return dto
}

// --- Handlers ---

func (h Handlers) listSpaces(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"name"}, "name", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	incArch := r.URL.Query().Get("includeArchived") == "true"
	kindFilter := strings.TrimSpace(r.URL.Query().Get("kind"))
	var (
		items []api.Space
		total int64
		err   error
	)
	if kindFilter != "" && kindFilter != "all" {
		if fs, ok := h.feishuStore(); ok {
			items, total, err = fs.ListSpacesByKind(r.Context(), h.actorFor(r.Context(), p), kindFilter, incArch, pq.Page, pq.PageSize)
		} else {
			items, total, err = h.Store.ListSpaces(r.Context(), h.actorFor(r.Context(), p), incArch, pq.Page, pq.PageSize)
		}
	} else {
		items, total, err = h.Store.ListSpaces(r.Context(), h.actorFor(r.Context(), p), incArch, pq.Page, pq.PageSize)
	}
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := h.hydrateSpaceDTOs(r.Context(), items)
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) adminSpaceGovernanceSummary(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	gs, ok := h.Store.(adminGovernanceStore)
	if !ok {
		h.Responder.OK(w, r, map[string]any{
			"totalActive":     0,
			"departmentOwned": 0,
			"coGoverned":      0,
			"independent":     0,
			"publicOpen":      0,
			"orphanCount":     0,
			"warningCount":    0,
			"needsAttention":  0,
		})
		return
	}
	stats, err := gs.AdminSpaceGovernanceSummary(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"totalActive":     stats.TotalActive,
		"departmentOwned": stats.DepartmentOwned,
		"coGoverned":      stats.CoGoverned,
		"independent":     stats.Independent,
		"publicOpen":      stats.PublicOpen,
		"orphanCount":     stats.OrphanCount,
		"warningCount":    stats.WarningCount,
		"needsAttention":  stats.NeedsAttention,
	})
}

func (h Handlers) adminListSpaces(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	incArch := r.URL.Query().Get("includeArchived") == "true"
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		if incArch {
			status = "all"
		} else {
			status = "active"
		}
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	ownership := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("ownership")))
	health := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("health")))
	ownerTeamID := strings.TrimSpace(r.URL.Query().Get("ownerTeamId"))
	var (
		items []api.Space
		total int64
		err   error
	)
	if gs, ok := h.Store.(adminGovernanceStore); ok {
		items, total, err = gs.AdminListSpacesByFilter(r.Context(), api.AdminSpaceFilter{
			Query:       q,
			Status:      status,
			Ownership:   ownership,
			Health:      health,
			OwnerTeamID: ownerTeamID,
		}, pq.Page, pq.PageSize)
	} else if adv, ok := h.adv(); ok {
		items, total, err = adv.AdminListSpacesFiltered(r.Context(), q, status != "active", pq.Page, pq.PageSize)
	} else {
		items, total, err = h.Store.AdminListSpaces(r.Context(), status != "active", pq.Page, pq.PageSize)
	}
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := h.hydrateSpaceDTOs(r.Context(), items)
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) hydrateSpaceDTOs(ctx context.Context, items []api.Space) []spaceDTO {
	out := make([]spaceDTO, 0, len(items))
	if len(items) == 0 {
		return out
	}
	accIDs := make([]string, 0, len(items))
	seenAcc := make(map[string]struct{}, len(items))
	teamIDs := make([]string, 0, len(items))
	seenTeam := make(map[string]struct{}, len(items))
	for _, it := range items {
		out = append(out, toSpaceDTO(it))
		if it.OwnerAccountID != "" {
			if _, ok := seenAcc[it.OwnerAccountID]; !ok {
				seenAcc[it.OwnerAccountID] = struct{}{}
				accIDs = append(accIDs, it.OwnerAccountID)
			}
		}
		if it.OwnerTeamID != "" {
			if _, ok := seenTeam[it.OwnerTeamID]; !ok {
				seenTeam[it.OwnerTeamID] = struct{}{}
				teamIDs = append(teamIDs, it.OwnerTeamID)
			}
		}
		for _, coID := range it.CoOwnerTeamIDs {
			if coID != "" {
				if _, ok := seenTeam[coID]; !ok {
					seenTeam[coID] = struct{}{}
					teamIDs = append(teamIDs, coID)
				}
			}
		}
	}
	var cards map[string]ProfileCard
	if h.ProfileCards != nil && len(accIDs) > 0 {
		cards, _ = h.ProfileCards.BatchByAccountIDs(ctx, accIDs)
	}
	var accs map[string]AccountSummary
	if h.Accounts != nil && len(accIDs) > 0 {
		type batchAccountDir interface {
			BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountSummary, error)
		}
		if batchDir, ok := h.Accounts.(batchAccountDir); ok {
			accs, _ = batchDir.BatchByAccountIDs(ctx, accIDs)
		} else {
			accs = make(map[string]AccountSummary, len(accIDs))
			for _, aid := range accIDs {
				if sum, found, err := h.Accounts.ByAccountID(ctx, aid); err == nil && found {
					accs[aid] = sum
				}
			}
		}
	}
	var teamMap map[string]TeamSummary
	if h.Teams != nil && len(teamIDs) > 0 {
		teamMap, _ = h.Teams.BatchTeamSummaries(ctx, teamIDs)
	}
	for i := range out {
		if out[i].OwnerTeamID != "" {
			if tm, ok := teamMap[out[i].OwnerTeamID]; ok && tm.Name != "" {
				out[i].OwnerTeamName = tm.Name
			}
		}
		if len(out[i].CoOwnerTeamIDs) > 0 {
			names := make([]string, 0, len(out[i].CoOwnerTeamIDs))
			for _, coID := range out[i].CoOwnerTeamIDs {
				if tm, ok := teamMap[coID]; ok && tm.Name != "" {
					names = append(names, tm.Name)
				} else {
					names = append(names, coID)
				}
			}
			out[i].CoOwnerTeamNames = names
		}
		if out[i].OwnerAccountID != "" {
			card, hasCard := cards[out[i].OwnerAccountID]
			acc, hasAcc := accs[out[i].OwnerAccountID]
			if hasCard {
				if card.Nickname != "" {
					out[i].OwnerAccountName = card.Nickname
				} else if card.Username != "" {
					out[i].OwnerAccountName = card.Username
				}
				out[i].OwnerAccountUsername = card.Username
			}
			if out[i].OwnerAccountName == "" && hasAcc && acc.Email != "" {
				out[i].OwnerAccountName = acc.Email
			}
		}
	}
	return out
}

func (h Handlers) hydrateSingleSpaceDTO(ctx context.Context, item api.Space) spaceDTO {
	res := h.hydrateSpaceDTOs(ctx, []api.Space{item})
	if len(res) == 0 {
		return toSpaceDTO(item)
	}
	return res[0]
}

type managedTeamOptionDTO struct {
	TeamID       string `json:"teamId"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	ParentTeamID string `json:"parentTeamId,omitempty"`
}

type spaceCreatePolicyDTO struct {
	CanCreateSpace                    bool                   `json:"canCreateSpace"`
	IsAdminWriter                     bool                   `json:"isAdminWriter"`
	AllowTeamOwnersCreateSpaces       bool                   `json:"allowTeamOwnersCreateSpaces"`
	AllowCrossDepartmentSpaces        bool                   `json:"allowCrossDepartmentSpaces"`
	AutoProvisionDepartmentSpaceRules bool                   `json:"autoProvisionDepartmentSpaceRules"`
	DefaultDepartmentMemberPreset     string                 `json:"defaultDepartmentMemberPreset"`
	DefaultPublicAccessPreset         string                 `json:"defaultPublicAccessPreset"`
	ManagedTeams                      []managedTeamOptionDTO `json:"managedTeams"`
}

func (h Handlers) getCreatePolicy(w http.ResponseWriter, r *http.Request, p access.Principal) {
	ctx := r.Context()
	allowed, isAdminWriter, err := h.checkSpaceCreatePermission(ctx, p)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	spaceCfg := cfgpkg.Load(ctx, h.RuntimeCfg)
	aclCfg := struct {
		AutoProvisionDepartmentSpaceRules bool   `json:"autoProvisionDepartmentSpaceRules"`
		DefaultDepartmentMemberPreset     string `json:"defaultDepartmentMemberPreset"`
	}{
		AutoProvisionDepartmentSpaceRules: true,
		DefaultDepartmentMemberPreset:     "editor",
	}
	if h.RuntimeCfg != nil {
		if loaded, _, lErr := runtimecfg.Load(ctx, h.RuntimeCfg, "access.acl", aclCfg); lErr == nil {
			aclCfg = loaded
		}
	}
	managed := []managedTeamOptionDTO{}
	if h.Teams != nil && p.AccountID != "" {
		if isAdminWriter {
			if allReader, ok := h.Teams.(teamsAllSummariesReader); ok {
				if sums, sErr := allReader.ListAllTeamSummaries(ctx); sErr == nil {
					for _, sm := range sums {
						if sm.TeamID != "" && sm.Name != "" {
							managed = append(managed, managedTeamOptionDTO{
								TeamID:       sm.TeamID,
								Name:         sm.Name,
								Kind:         sm.Kind,
								ParentTeamID: sm.ParentTeamID,
							})
						}
					}
				}
			}
		}
		if len(managed) == 0 {
			if orgReader, ok := h.Teams.(teamsOrgContextReader); ok {
				if orgCtx, oErr := orgReader.ResolveAccountOrgContext(ctx, p.AccountID); oErr == nil && len(orgCtx.ManagedTeamIDs) > 0 {
					if sums, sErr := h.Teams.BatchTeamSummaries(ctx, orgCtx.ManagedTeamIDs); sErr == nil {
						for _, tid := range orgCtx.ManagedTeamIDs {
							if sm, ok := sums[tid]; ok && sm.Name != "" {
								managed = append(managed, managedTeamOptionDTO{
									TeamID:       sm.TeamID,
									Name:         sm.Name,
									Kind:         sm.Kind,
									ParentTeamID: sm.ParentTeamID,
								})
							}
						}
					}
				}
			}
		}
	}
	h.Responder.OK(w, r, spaceCreatePolicyDTO{
		CanCreateSpace:                    allowed,
		IsAdminWriter:                     isAdminWriter,
		AllowTeamOwnersCreateSpaces:       spaceCfg.AllowTeamOwnersCreateSpaces,
		AllowCrossDepartmentSpaces:        spaceCfg.AllowCrossDepartmentSpaces,
		AutoProvisionDepartmentSpaceRules: aclCfg.AutoProvisionDepartmentSpaceRules,
		DefaultDepartmentMemberPreset:     aclCfg.DefaultDepartmentMemberPreset,
		DefaultPublicAccessPreset:         spaceCfg.DefaultPublicAccessPreset,
		ManagedTeams:                      managed,
	})
}

type initialTeamGrantRequest struct {
	TeamID          string `json:"teamId"`
	PresetKey       string `json:"presetKey"`
	TeamRoleScope   string `json:"teamRoleScope,omitempty"`
	IncludeSubteams *bool  `json:"includeSubteams,omitempty"`
}

type createSpaceRequest struct {
	Slug                      string                    `json:"slug"`
	Name                      string                    `json:"name"`
	Description               string                    `json:"description,omitempty"`
	Icon                      string                    `json:"icon,omitempty"`
	TrashRetentionDays        int                       `json:"trashRetentionDays,omitempty"`
	MaxFileSizeBytes          int64                     `json:"maxFileSizeBytes,omitempty"`
	WatermarkEnabled          bool                      `json:"watermarkEnabled,omitempty"`
	WatermarkOnDownload       bool                      `json:"watermarkOnDownload,omitempty"`
	WatermarkTemplate         *string                   `json:"watermarkTemplate,omitempty"`
	DefaultSensitivityLabelID string                    `json:"defaultSensitivityLabelId,omitempty"`
	UploadIgnorePatterns      string                    `json:"uploadIgnorePatterns,omitempty"`
	UploadIgnorePresets       []string                  `json:"uploadIgnorePresets,omitempty"`
	UploadIgnoreEnforced      bool                      `json:"uploadIgnoreEnforced,omitempty"`
	OwnerTeamID               string                    `json:"ownerTeamId,omitempty"`
	CoOwnerTeamIDs            []string                  `json:"coOwnerTeamIds,omitempty"`
	OwnerTeamMemberPreset     string                    `json:"ownerTeamMemberPreset,omitempty"`
	PublicAccessPreset        string                    `json:"publicAccessPreset,omitempty"`
	SharedTeamGrants          []initialTeamGrantRequest `json:"sharedTeamGrants,omitempty"`
	QuotaBytes                int64                     `json:"quotaBytes,omitempty"`
	QuotaWarningPercent       int                       `json:"quotaWarningPercent,omitempty"`
	BlueprintID               string                    `json:"blueprintId,omitempty"`
}

func (h Handlers) createSpaceFromWorkspace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	allowed, isAdminWriter, err := h.checkSpaceCreatePermission(r.Context(), p)
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	if !allowed {
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceCreate, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
		h.writeErr(w, r, http.StatusForbidden, "spaces.create_forbidden", nil)
		return
	}
	h.createSpaceWithMode(w, r, p, isAdminWriter)
}

func (h Handlers) createSpaceAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.createSpaceWithMode(w, r, p, true)
}

func orgCeilingBlocksSpaceCreate(ceilings []OrgCeilingEntry) bool {
	for _, c := range ceilings {
		for _, pat := range c.DeniedPermissions {
			p := strings.TrimSpace(pat)
			if p == "*" || p == "spaces.create" || p == "spaces.*" {
				return true
			}
		}
	}
	return false
}

func (h Handlers) checkSpaceCreatePermission(ctx context.Context, p access.Principal) (allowed bool, isAdminWriter bool, err error) {
	if h.PermCheck != nil {
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.write"); err != nil {
			return false, false, err
		} else if ok {
			return true, true, nil
		}
		if ok, err := h.PermCheck.AllowedPermission(ctx, p, "spaces.create"); err != nil {
			return false, false, err
		} else if ok {
			return true, false, nil
		}
	}
	// Dynamic runtime policy: allow department owners (role == "owner") to self-create spaces
	// in the workspace without requiring manual RBAC team bindings, while still honoring Org SCP ceilings.
	if h.Teams != nil && p.AccountID != "" && cfgpkg.Load(ctx, h.RuntimeCfg).AllowTeamOwnersCreateSpaces {
		if orgReader, ok := h.Teams.(teamsOrgContextReader); ok {
			if orgCtx, oErr := orgReader.ResolveAccountOrgContext(ctx, p.AccountID); oErr == nil {
				if orgCeilingBlocksSpaceCreate(orgCtx.OrgCeilings) {
					return false, false, nil
				}
				for _, dt := range orgCtx.DirectTeams {
					if strings.EqualFold(strings.TrimSpace(dt.Role), "owner") {
						return true, false, nil
					}
				}
			}
		}
	}
	return false, false, nil
}

func (h Handlers) canAssignOwnerTeam(ctx context.Context, p access.Principal, isAdminWriter bool, ownerTeamID string) bool {
	tid := strings.TrimSpace(ownerTeamID)
	if tid == "" || isAdminWriter {
		return true
	}
	if h.Teams == nil || p.AccountID == "" {
		return false
	}
	orgReader, ok := h.Teams.(teamsOrgContextReader)
	if !ok {
		return false
	}
	orgCtx, err := orgReader.ResolveAccountOrgContext(ctx, p.AccountID)
	if err != nil {
		return false
	}
	return slices.Contains(orgCtx.ManagedTeamIDs, tid)
}

func (h Handlers) createSpaceWithMode(w http.ResponseWriter, r *http.Request, p access.Principal, isAdminWriter bool) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createSpaceRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if !h.canAssignOwnerTeam(r.Context(), p, isAdminWriter, req.OwnerTeamID) {
		_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceCreate, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
		h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
		return
	}
	if len(req.CoOwnerTeamIDs) > 0 {
		if !isAdminWriter && !cfgpkg.Load(r.Context(), h.RuntimeCfg).AllowCrossDepartmentSpaces {
			_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceCreate, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
			h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
			return
		}
		for _, coID := range req.CoOwnerTeamIDs {
			if !h.canAssignOwnerTeam(r.Context(), p, isAdminWriter, coID) {
				_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceCreate, Actor: audit.UUID(p.AccountID), Outcome: audit.Denied})
				h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
				return
			}
		}
	}
	template := ""
	if req.WatermarkTemplate != nil {
		template = *req.WatermarkTemplate
	} else if req.WatermarkEnabled {
		template = spaces.DefaultWatermarkTemplate
	}
	sharedGrants := make([]api.InitialTeamGrant, 0, len(req.SharedTeamGrants))
	for _, g := range req.SharedTeamGrants {
		if strings.TrimSpace(g.TeamID) != "" {
			sharedGrants = append(sharedGrants, api.InitialTeamGrant{
				TeamID:          g.TeamID,
				PresetKey:       g.PresetKey,
				TeamRoleScope:   g.TeamRoleScope,
				IncludeSubteams: g.IncludeSubteams,
			})
		}
	}
	created, err := h.Store.CreateSpace(r.Context(), api.CreateSpaceInput{
		Slug:                      req.Slug,
		Name:                      req.Name,
		Description:               req.Description,
		Icon:                      req.Icon,
		TrashRetentionDays:        req.TrashRetentionDays,
		MaxFileSizeBytes:          req.MaxFileSizeBytes,
		WatermarkEnabled:          req.WatermarkEnabled,
		WatermarkOnDownload:       req.WatermarkOnDownload,
		WatermarkTemplate:         template,
		DefaultSensitivityLabelID: req.DefaultSensitivityLabelID,
		UploadIgnorePatterns:      req.UploadIgnorePatterns,
		UploadIgnorePresets:       req.UploadIgnorePresets,
		UploadIgnoreEnforced:      req.UploadIgnoreEnforced,
		OwnerTeamID:               req.OwnerTeamID,
		CoOwnerTeamIDs:            req.CoOwnerTeamIDs,
		OwnerTeamMemberPreset:     req.OwnerTeamMemberPreset,
		PublicAccessPreset:        req.PublicAccessPreset,
		SharedTeamGrants:          sharedGrants,
		QuotaBytes:                req.QuotaBytes,
		QuotaWarningPercent:       req.QuotaWarningPercent,
		BlueprintID:               req.BlueprintID,
		BypassUserQuota:           isAdminWriter,
		Actor:                     h.actorForWatermarkReq(r.Context(), r, p),
		Now:                       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceCreate, Actor: audit.UUID(p.AccountID), Object: audit.Ref("space", created.SpaceID), Outcome: audit.Succeeded})
	h.Responder.Created(w, r, h.hydrateSingleSpaceDTO(r.Context(), created))
}

func (h Handlers) getSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	sp, err := h.Store.GetSpace(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, h.hydrateSingleSpaceDTO(r.Context(), sp))
}

type updateSpaceRequest struct {
	Name                      *string                    `json:"name,omitempty"`
	Description               *string                    `json:"description,omitempty"`
	Icon                      *string                    `json:"icon,omitempty"`
	Cover                     *string                    `json:"cover,omitempty"`
	HomeAnnouncement          *string                    `json:"homeAnnouncement,omitempty"`
	DefaultSortMode           *string                    `json:"defaultSortMode,omitempty"`
	TrashRetentionDays        *int                       `json:"trashRetentionDays,omitempty"`
	MaxFileSizeBytes          *int64                     `json:"maxFileSizeBytes,omitempty"`
	WatermarkEnabled          *bool                      `json:"watermarkEnabled,omitempty"`
	WatermarkOnDownload       *bool                      `json:"watermarkOnDownload,omitempty"`
	WatermarkTemplate         *string                    `json:"watermarkTemplate,omitempty"`
	DefaultSensitivityLabelID transport.Optional[string] `json:"defaultSensitivityLabelId,omitempty"`
	UploadIgnorePatterns      *string                    `json:"uploadIgnorePatterns,omitempty"`
	UploadIgnorePresets       *[]string                  `json:"uploadIgnorePresets,omitempty"`
	UploadIgnoreEnforced      *bool                      `json:"uploadIgnoreEnforced,omitempty"`
	OwnerTeamID               *string                    `json:"ownerTeamId,omitempty"`
	CoOwnerTeamIDs            *[]string                  `json:"coOwnerTeamIds,omitempty"`
	SyncDepartmentACL         string                     `json:"syncDepartmentAcl,omitempty"`
	OwnerTeamMemberPreset     string                     `json:"ownerTeamMemberPreset,omitempty"`
	QuotaBytes                *int64                     `json:"quotaBytes,omitempty"`
	QuotaWarningPercent       *int                       `json:"quotaWarningPercent,omitempty"`
}

func (h Handlers) updateSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req updateSpaceRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	var defSens *string
	if req.DefaultSensitivityLabelID.Set {
		val := ""
		if !req.DefaultSensitivityLabelID.Null {
			val = strings.TrimSpace(req.DefaultSensitivityLabelID.Value)
		}
		defSens = &val
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	actor := h.actorForReq(r.Context(), r, p)
	if req.OwnerTeamID != nil || req.CoOwnerTeamIDs != nil {
		isAdminWriter := false
		if h.PermCheck != nil {
			if ok, permErr := h.PermCheck.AllowedPermission(r.Context(), p, "admin.spaces.write"); permErr == nil && ok {
				isAdminWriter = true
			}
		}
		if !isAdminWriter {
			// Verify authority over BOTH newly assigned teams AND existing teams being detached/removed.
			curSpace, gErr := h.Store.GetSpace(r.Context(), spaceID, actor)
			if gErr != nil {
				h.mapErr(w, r, gErr)
				return
			}
			if req.OwnerTeamID != nil {
				nextOwner := strings.TrimSpace(*req.OwnerTeamID)
				if nextOwner != curSpace.OwnerTeamID {
					if curSpace.OwnerTeamID != "" && !h.canAssignOwnerTeam(r.Context(), p, false, curSpace.OwnerTeamID) {
						h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
						return
					}
					if nextOwner != "" && !h.canAssignOwnerTeam(r.Context(), p, false, nextOwner) {
						h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
						return
					}
				}
			}
			if req.CoOwnerTeamIDs != nil {
				nextCo := *req.CoOwnerTeamIDs
				if len(nextCo) > 0 && !cfgpkg.Load(r.Context(), h.RuntimeCfg).AllowCrossDepartmentSpaces {
					h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
					return
				}
				for _, tid := range curSpace.CoOwnerTeamIDs {
					if !slices.Contains(nextCo, tid) && !h.canAssignOwnerTeam(r.Context(), p, false, tid) {
						h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
						return
					}
				}
				for _, tid := range nextCo {
					if !slices.Contains(curSpace.CoOwnerTeamIDs, tid) && !h.canAssignOwnerTeam(r.Context(), p, false, tid) {
						h.writeErr(w, r, http.StatusForbidden, "spaces.owner_team_forbidden", nil)
						return
					}
				}
			}
		}
	}
	var coIDs []string
	hasCo := req.CoOwnerTeamIDs != nil
	if hasCo {
		coIDs = *req.CoOwnerTeamIDs
	}
	var ignorePresets []string
	hasIgnorePresets := req.UploadIgnorePresets != nil
	if hasIgnorePresets {
		ignorePresets = *req.UploadIgnorePresets
	}
	updated, err := h.Store.UpdateSpace(r.Context(), api.UpdateSpaceInput{
		SpaceID:                   spaceID,
		Name:                      req.Name,
		Description:               req.Description,
		Icon:                      req.Icon,
		Cover:                     req.Cover,
		HomeAnnouncement:          req.HomeAnnouncement,
		DefaultSortMode:           req.DefaultSortMode,
		TrashRetentionDays:        req.TrashRetentionDays,
		MaxFileSizeBytes:          req.MaxFileSizeBytes,
		WatermarkEnabled:          req.WatermarkEnabled,
		WatermarkOnDownload:       req.WatermarkOnDownload,
		WatermarkTemplate:         req.WatermarkTemplate,
		DefaultSensitivityLabelID: defSens,
		UploadIgnorePatterns:      req.UploadIgnorePatterns,
		UploadIgnorePresets:       ignorePresets,
		HasUploadIgnorePresets:    hasIgnorePresets,
		UploadIgnoreEnforced:      req.UploadIgnoreEnforced,
		OwnerTeamID:               req.OwnerTeamID,
		CoOwnerTeamIDs:            coIDs,
		HasCoOwnerTeamIDs:         hasCo,
		SyncDepartmentACL:         req.SyncDepartmentACL,
		OwnerTeamMemberPreset:     req.OwnerTeamMemberPreset,
		QuotaBytes:                req.QuotaBytes,
		QuotaWarningPercent:       req.QuotaWarningPercent,
		Actor:                     actor,
		Now:                       clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, h.hydrateSingleSpaceDTO(r.Context(), updated))
}

func (h Handlers) archiveSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	if err := h.Store.ArchiveSpace(r.Context(), spaceID, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceArchive, Actor: audit.UUID(p.AccountID), Object: audit.Ref("space", spaceID), Outcome: audit.Succeeded})
	h.Responder.NoContent(w, r)
}

func (h Handlers) unarchiveSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	sp, err := h.Store.UnarchiveSpace(r.Context(), spaceID, h.actorForReq(r.Context(), r, p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditSpaceUnarchive, Actor: audit.UUID(p.AccountID), Object: audit.Ref("space", spaceID), Outcome: audit.Succeeded})
	h.Responder.OK(w, r, toSpaceDTO(sp))
}

func (h Handlers) listTree(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 100, 100, []string{"name"}, "name", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	parentID := strings.TrimSpace(r.URL.Query().Get("parentId"))
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	items, total, err := h.Store.ListTree(r.Context(), spaceID, parentID, relPath, h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]nodeDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toNodeDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) getNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	n, err := h.Store.GetNode(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

func (h Handlers) getBreadcrumbs(w http.ResponseWriter, r *http.Request, p access.Principal) {
	crumbs, err := h.Store.GetBreadcrumbs(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(crumbs))
	for _, c := range crumbs {
		out = append(out, map[string]any{"nodeId": c.NodeID, "name": c.Name, "traverseOnly": c.TraverseOnly})
	}
	h.Responder.OK(w, r, out)
}

func parseOptVersion(r *http.Request) (*int64, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("versionNo"))
	if raw == "" {
		return nil, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return nil, false
	}
	return &v, true
}

func (h Handlers) createPreviewSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ver, ok := parseOptVersion(r)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	purpose := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("purpose")))
	if purpose != "" && purpose != "view" && purpose != "embed" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	actor := h.actorForWatermarkReq(r.Context(), r, p)
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	var (
		ps  api.PreviewSession
		err error
	)
	if sp, hasPurpose := h.Store.(interface {
		CreatePreviewSessionWithPurpose(ctx context.Context, spaceID, nodeID string, versionNo *int64, purpose string, actor api.Actor) (api.PreviewSession, error)
	}); hasPurpose && purpose != "" {
		ps, err = sp.CreatePreviewSessionWithPurpose(r.Context(), spaceID, nodeID, ver, purpose, actor)
	} else {
		ps, err = h.Store.CreatePreviewSession(r.Context(), spaceID, nodeID, ver, actor)
	}
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	resp := map[string]any{
		"nodeId":           ps.NodeID,
		"versionNo":        ps.VersionNo,
		"filename":         ps.Filename,
		"mimeType":         ps.MIMEType,
		"previewKind":      ps.PreviewKind,
		"sizeBytes":        ps.SizeBytes,
		"streamUrl":        ps.StreamURL,
		"expiresAt":        fmtTime(ps.ExpiresAt),
		"watermarkEnabled": ps.WatermarkEnabled,
		"watermarkText":    ps.WatermarkText,
		"canDownload":      ps.CanDownload,
	}
	if ps.RawStreamURL != "" {
		resp["rawStreamUrl"] = ps.RawStreamURL
	}
	h.Responder.Created(w, r, resp)
}

func (h Handlers) readTextContent(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "private, no-store")
	ver, ok := parseOptVersion(r)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	tc, err := h.Store.ReadTextContent(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), ver, h.actorForWatermarkReq(r.Context(), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"nodeId":           tc.NodeID,
		"versionNo":        tc.VersionNo,
		"name":             tc.Name,
		"mimeType":         tc.MIMEType,
		"previewKind":      tc.PreviewKind,
		"sizeBytes":        tc.SizeBytes,
		"content":          tc.Content,
		"watermarkEnabled": tc.WatermarkEnabled,
		"watermarkText":    tc.WatermarkText,
		"canEdit":          tc.CanEdit,
		"canDownload":      tc.CanDownload,
	})
}

func (h Handlers) createDownloadSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ver, ok := parseOptVersion(r)
	if !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	ds, err := h.Store.CreateDownloadSession(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), ver, h.actorForReq(r.Context(), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"nodeId":      ds.NodeID,
		"versionNo":   ds.VersionNo,
		"filename":    ds.Filename,
		"mimeType":    ds.MIMEType,
		"sha256":      ds.SHA256,
		"sizeBytes":   ds.SizeBytes,
		"downloadUrl": ds.DownloadURL,
		"expiresAt":   fmtTime(ds.ExpiresAt),
	})
}

type createFolderRequest struct {
	ParentID           string `json:"parentId,omitempty"`
	Name               string `json:"name"`
	SensitivityLabelID string `json:"sensitivityLabelId,omitempty"`
}

func (h Handlers) createFolder(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createFolderRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	n, err := h.Store.CreateFolder(r.Context(), api.CreateFolderInput{
		SpaceID:            strings.TrimSpace(r.PathValue("spaceId")),
		ParentID:           req.ParentID,
		Name:               req.Name,
		SensitivityLabelID: req.SensitivityLabelID,
		Actor:              h.actorFor(r.Context(), p),
		Now:                clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(n))
}

type createFileRequest struct {
	ParentID           string         `json:"parentId,omitempty"`
	Name               string         `json:"name"`
	BlobHash           string         `json:"blobHash,omitempty"`
	Content            *string        `json:"content,omitempty"`
	MIMEType           string         `json:"mimeType,omitempty"`
	ChangeNote         string         `json:"changeNote,omitempty"`
	Tags               []string       `json:"tags,omitempty"`
	SensitivityLabelID string         `json:"sensitivityLabelId,omitempty"`
	OwnerAccountID     string         `json:"ownerAccountId,omitempty"`
	LifecycleStatus    string         `json:"lifecycleStatus,omitempty"`
	EffectiveAt        string         `json:"effectiveAt,omitempty"`
	ReviewCycleDays    int            `json:"reviewCycleDays,omitempty"`
	CustomProperties   map[string]any `json:"customProperties,omitempty"`
}

func (h Handlers) createFile(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createFileRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	var effPtr *int64
	if strings.TrimSpace(req.EffectiveAt) != "" {
		v, ok := parseOptionalTimestampMS(req.EffectiveAt)
		if !ok {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		effPtr = &v
	}
	n, err := h.Store.CreateFile(r.Context(), api.CreateFileInput{
		SpaceID:            strings.TrimSpace(r.PathValue("spaceId")),
		ParentID:           req.ParentID,
		Name:               req.Name,
		BlobHash:           req.BlobHash,
		InlineText:         req.Content,
		MIMEType:           req.MIMEType,
		ChangeNote:         req.ChangeNote,
		Tags:               req.Tags,
		SensitivityLabelID: req.SensitivityLabelID,
		OwnerAccountID:     req.OwnerAccountID,
		LifecycleStatus:    req.LifecycleStatus,
		EffectiveAt:        effPtr,
		ReviewCycleDays:    req.ReviewCycleDays,
		CustomProperties:   req.CustomProperties,
		Actor:              h.actorFor(r.Context(), p),
		Now:                clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(n))
}

type updateFileContentRequest struct {
	BaseVersionNo  int64   `json:"baseVersionNo,omitempty"`
	BlobHash       string  `json:"blobHash,omitempty"`
	Content        *string `json:"content,omitempty"`
	MIMEType       string  `json:"mimeType,omitempty"`
	ChangeNote     string  `json:"changeNote,omitempty"`
	IdempotencyKey string  `json:"idempotencyKey,omitempty"`
}

func (h Handlers) updateFileContent(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req updateFileContentRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	idempKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idempKey == "" {
		idempKey = strings.TrimSpace(req.IdempotencyKey)
	}
	n, err := h.Store.UpdateFileContent(r.Context(), api.UpdateFileContentInput{
		SpaceID:        strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:         strings.TrimSpace(r.PathValue("nodeId")),
		BaseVersionNo:  req.BaseVersionNo,
		BlobHash:       req.BlobHash,
		InlineText:     req.Content,
		MIMEType:       req.MIMEType,
		ChangeNote:     req.ChangeNote,
		IdempotencyKey: idempKey,
		Actor:          h.actorFor(r.Context(), p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

type updateNodeRequest struct {
	Name               *string                    `json:"name,omitempty"`
	TargetParentID     transport.Optional[string] `json:"parentId,omitempty"`
	Tags               []string                   `json:"tags,omitempty"`
	Icon               *string                    `json:"icon,omitempty"`
	Cover              *string                    `json:"cover,omitempty"`
	SortRank           *string                    `json:"sortRank,omitempty"`
	SensitivityLabelID transport.Optional[string] `json:"sensitivityLabelId,omitempty"`
	OwnerAccountID     *string                    `json:"ownerAccountId,omitempty"`
	LifecycleStatus    *string                    `json:"lifecycleStatus,omitempty"`
	EffectiveAt        transport.Optional[string] `json:"effectiveAt,omitempty"`
	ReviewCycleDays    *int                       `json:"reviewCycleDays,omitempty"`
	CustomProperties   map[string]any             `json:"customProperties,omitempty"`
}

func (h Handlers) updateNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req updateNodeRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	in := api.UpdateNodeInput{
		SpaceID:             strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:              strings.TrimSpace(r.PathValue("nodeId")),
		Name:                req.Name,
		Tags:                req.Tags,
		HasTags:             req.Tags != nil,
		Icon:                req.Icon,
		Cover:               req.Cover,
		SortRank:            req.SortRank,
		OwnerAccountID:      req.OwnerAccountID,
		LifecycleStatus:     req.LifecycleStatus,
		ReviewCycleDays:     req.ReviewCycleDays,
		CustomProperties:    req.CustomProperties,
		HasCustomProperties: req.CustomProperties != nil,
		Actor:               h.actorFor(r.Context(), p),
		Now:                 clock.Now(h.Clock).UnixMilli(),
	}
	if req.SensitivityLabelID.Set {
		val := ""
		if !req.SensitivityLabelID.Null {
			val = strings.TrimSpace(req.SensitivityLabelID.Value)
		}
		in.SensitivityLabelID = &val
	}
	if req.EffectiveAt.Set {
		if req.EffectiveAt.Null || strings.TrimSpace(req.EffectiveAt.Value) == "" {
			in.ClearEffectiveAt = true
		} else {
			v, ok := parseOptionalTimestampMS(req.EffectiveAt.Value)
			if !ok {
				h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
				return
			}
			in.EffectiveAt = &v
		}
	}
	if req.TargetParentID.Set {
		if req.TargetParentID.Null || strings.TrimSpace(req.TargetParentID.Value) == "" {
			in.MoveToRoot = true
		} else {
			v := strings.TrimSpace(req.TargetParentID.Value)
			in.TargetParentID = &v
		}
	}
	n, err := h.Store.UpdateNode(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

type copyNodeRequest struct {
	TargetParentID string `json:"targetParentId,omitempty"`
	Name           string `json:"name,omitempty"`
}

func (h Handlers) copyNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req copyNodeRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	n, err := h.Store.CopyNode(r.Context(), api.CopyNodeInput{
		SpaceID:        strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:         strings.TrimSpace(r.PathValue("nodeId")),
		TargetParentID: req.TargetParentID,
		NewName:        req.Name,
		Actor:          h.actorFor(r.Context(), p),
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toNodeDTO(n))
}

func (h Handlers) deleteNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if err := h.Store.DeleteNode(r.Context(), spaceID, nodeID, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditNodeDelete, Actor: audit.UUID(p.AccountID), Object: audit.Ref("node", nodeID), Outcome: audit.Succeeded})
	h.Responder.NoContent(w, r)
}

func (h Handlers) listNodeVersions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 30, 100, []string{"versionNo"}, "versionNo", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	list, total, err := h.Store.ListNodeVersions(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		out = append(out, map[string]any{
			"versionId":      v.VersionID,
			"versionNo":      v.VersionNo,
			"revisionNo":     v.RevisionNo,
			"blobHash":       v.BlobHash,
			"sizeBytes":      v.SizeBytes,
			"mimeType":       v.MIMEType,
			"actorAccountId": v.ActorAccountID,
			"source":         v.Source,
			"changeNote":     v.ChangeNote,
			"createdAt":      fmtTime(v.CreatedAt),
		})
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) diffNodeVersions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	fromV, err1 := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("from")), 10, 64)
	toV, err2 := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("to")), 10, 64)
	if err1 != nil || err2 != nil || fromV <= 0 || toV <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	diff, err := h.Store.DiffNodeVersions(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), fromV, toV, h.actorFor(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	lines := make([]map[string]any, 0, len(diff.Lines))
	for _, l := range diff.Lines {
		lines = append(lines, map[string]any{"op": l.Op, "text": l.Text, "oldLine": l.OldLine, "newLine": l.NewLine})
	}
	h.Responder.OK(w, r, map[string]any{
		"nodeId":      diff.NodeID,
		"fromVersion": diff.FromVersion,
		"toVersion":   diff.ToVersion,
		"lines":       lines,
	})
}

func (h Handlers) restoreNodeVersion(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	verNo, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("versionNo")), 10, 64)
	if err != nil || verNo <= 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	n, err := h.Store.RestoreNodeVersion(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), verNo, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

func (h Handlers) listRevisions(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 30, 100, []string{"revisionNo"}, "revisionNo", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	list, total, err := h.Store.ListRevisions(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, rev := range list {
		out = append(out, map[string]any{
			"spaceId":        rev.SpaceID,
			"revisionNo":     rev.RevisionNo,
			"actorAccountId": rev.ActorAccountID,
			"source":         rev.Source,
			"clientId":       rev.ClientID,
			"summary":        rev.Summary,
			"changes":        rev.Changes,
			"createdAt":      fmtTime(rev.CreatedAt),
		})
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) listTrash(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"deletedAt"}, "deletedAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	items, total, err := h.Store.ListTrash(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorFor(r.Context(), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]nodeDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toNodeDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

type restoreTrashRequest struct {
	TargetParentID string `json:"targetParentId,omitempty"`
	NewName        string `json:"name,omitempty"`
}

func (h Handlers) restoreTrashNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req restoreTrashRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	n, err := h.Store.RestoreTrashNode(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), req.TargetParentID, req.NewName, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toNodeDTO(n))
}

func (h Handlers) purgeTrashNode(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if err := h.Store.PurgeTrashNode(r.Context(), spaceID, nodeID, h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditNodePurge, Actor: audit.UUID(p.AccountID), Object: audit.Ref("node", nodeID), Outcome: audit.Succeeded})
	h.Responder.NoContent(w, r)
}

type createShareRequest struct {
	AttachmentNodeIDs []string `json:"attachmentNodeIds,omitempty"`
	DocumentVersionNo int64    `json:"documentVersionNo,omitempty"`
	NodeID            string   `json:"nodeId"`
	Mode              string   `json:"mode,omitempty"`
	AccessScope       string   `json:"accessScope,omitempty"`
	Password          string   `json:"password,omitempty"`
	ExpiresAt         *string  `json:"expiresAt,omitempty"`
	MaxViews          int64    `json:"maxViews,omitempty"`
}

func (h Handlers) createShare(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitWrite(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createShareRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	var expPtr *int64
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
		if err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		ms := t.UTC().UnixMilli()
		expPtr = &ms
	}
	sh, rawToken, err := h.Store.CreateShare(r.Context(), api.CreateShareInput{
		AttachmentNodeIDs: req.AttachmentNodeIDs, DocumentVersionNo: req.DocumentVersionNo,
		SpaceID:     strings.TrimSpace(r.PathValue("spaceId")),
		NodeID:      strings.TrimSpace(req.NodeID),
		Mode:        req.Mode,
		AccessScope: req.AccessScope,
		Password:    req.Password,
		ExpiresAt:   expPtr,
		MaxViews:    req.MaxViews,
		Actor:       h.actorForWatermarkReq(hotcache.WithFreshReads(r.Context()), r, p),
		Now:         clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditShareCreate, Actor: audit.UUID(p.AccountID), Object: audit.Ref("share", sh.ShareID), Outcome: audit.Succeeded})
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.Created(w, r, map[string]any{
		"shareId":           sh.ShareID,
		"token":             rawToken,
		"spaceId":           sh.SpaceID,
		"nodeId":            sh.NodeID,
		"mode":              sh.Mode,
		"accessScope":       sh.AccessScope,
		"hasPassword":       sh.HasPassword,
		"attachmentNodeIds": sh.AttachmentNodeIDs, "revision": sh.Revision,
		"expiresAt": fmtOptTime(sh.ExpiresAt),
		"maxViews":  sh.MaxViews,
		"createdAt": fmtTime(sh.CreatedAt),
	})
}

func (h Handlers) listShares(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pq, fields := transport.ParseOffsetPage(r.URL.Query(), 100, 100, []string{"createdAt"}, "createdAt", "desc")
	if len(fields) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fields...)
		return
	}
	list, total, err := h.Store.ListNodeShares(r.Context(), r.PathValue("spaceId"), r.URL.Query().Get("nodeId"), h.actorFor(hotcache.WithFreshReads(r.Context()), p), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, sh := range list {
		row := map[string]any{
			"shareId":           sh.ShareID,
			"spaceId":           sh.SpaceID,
			"nodeId":            sh.NodeID,
			"mode":              sh.Mode,
			"accessScope":       sh.AccessScope,
			"hasPassword":       sh.HasPassword,
			"attachmentNodeIds": sh.AttachmentNodeIDs, "revision": sh.Revision,
			"expiresAt": fmtOptTime(sh.ExpiresAt),
			"maxViews":  sh.MaxViews,
			"viewCount": sh.ViewCount,
			"createdBy": sh.CreatedBy,
			"createdAt": fmtTime(sh.CreatedAt),
		}
		if sh.Token != "" {
			row["token"] = sh.Token
		}
		out = append(out, row)
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) revokeShare(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	shareID := strings.TrimSpace(r.PathValue("shareId"))
	if err := h.Store.RevokeShare(r.Context(), spaceID, shareID, h.actorFor(hotcache.WithFreshReads(r.Context()), p), clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{Action: auditShareRevoke, Actor: audit.UUID(p.AccountID), Object: audit.Ref("share", shareID), Outcome: audit.Succeeded})
	h.Responder.NoContent(w, r)
}

type accessShareRequest struct {
	ViewToken string `json:"viewToken,omitempty"`
	OpeningID string `json:"openingId,omitempty"`
	Password  string `json:"password,omitempty"`
}

type shareTreeRequest struct {
	ViewToken string `json:"viewToken,omitempty"`
	Password  string `json:"password,omitempty"`
	ParentID  string `json:"parentId,omitempty"`
}

func (h Handlers) shareActorFor(ctx context.Context, r *http.Request, p *access.Principal, hydrateWatermark bool) api.Actor {
	if p == nil {
		return api.Actor{ClientIP: h.clientIP(r)}
	}
	if hydrateWatermark {
		return h.actorForWatermarkReq(ctx, r, *p)
	}
	return h.actorForReq(ctx, r, *p)
}

func toShareAccessDTO(res api.ShareAccessResult) map[string]any {
	var linkExp *int64
	if res.ExpiresAt > 0 {
		v := res.ExpiresAt
		linkExp = &v
	}
	dto := map[string]any{
		"shareId":          res.ShareID,
		"spaceId":          res.SpaceID,
		"nodeId":           res.NodeID,
		"name":             res.Name,
		"kind":             res.Kind,
		"mode":             res.Mode,
		"mimeType":         res.MIMEType,
		"previewKind":      res.PreviewKind,
		"sizeBytes":        res.SizeBytes,
		"previewUrl":       res.PreviewURL,
		"downloadUrl":      res.DownloadURL,
		"expiresAt":        fmtOptTime(linkExp),
		"watermarkEnabled": res.WatermarkEnabled,
		"watermarkText":    res.WatermarkText,
	}
	if res.RawStreamURL != "" {
		dto["rawStreamUrl"] = res.RawStreamURL
	}
	if res.StreamExpiresAt > 0 {
		dto["streamExpiresAt"] = fmtTime(res.StreamExpiresAt)
	}
	if res.ViewToken != "" {
		dto["viewToken"] = res.ViewToken
		dto["viewExpiresAt"] = fmtTime(res.ViewExpiresAt)
	}
	return dto
}

func (h Handlers) peekShare(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	if _, err := h.visitorToken(w, r); err != nil {
		h.mapErr(w, r, err)
		return
	}
	if p != nil && !p.HasScope("files:preview") {
		h.mapErr(w, r, api.ErrForbidden)
		return
	}
	var acctID string
	if p != nil {
		acctID = p.AccountID
	}
	info, err := h.Store.PeekShare(r.Context(), strings.TrimSpace(r.PathValue("token")), acctID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"shareId":          info.ShareID,
		"accessScope":      info.AccessScope,
		"mode":             info.Mode,
		"requiresAuth":     info.RequiresAuth,
		"requiresPassword": info.RequiresPassword,
		"hasPassword":      info.RequiresPassword,
		"expired":          info.Expired,
		"kind":             info.Kind,
		"name":             info.Name,
		"expiresAt":        fmtOptTime(info.ExpiresAt),
		"maxViews":         info.MaxViews,
		"viewCount":        info.ViewCount,
	})
}

func (h Handlers) accessShare(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := ""
	if p != nil {
		accountID = p.AccountID
	}
	release, ok := h.admitWrite(w, r, accountID)
	if !ok {
		return
	}
	defer release()
	var req accessShareRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	actor, err := h.viewer(w, r, p, req.ViewToken, req.OpeningID, false, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	res, err := h.Store.AccessShare(r.Context(), strings.TrimSpace(r.PathValue("token")), req.Password, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	if res.ViewToken != "" {
		h.setShareViewCookie(w, r, res.ViewToken, res.ViewExpiresAt)
	}
	h.Responder.OK(w, r, toShareAccessDTO(res))
}

func (h Handlers) listShareTree(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := ""
	if p != nil {
		accountID = p.AccountID
	}
	release, ok := h.admitWrite(w, r, accountID)
	if !ok {
		return
	}
	defer release()
	var req shareTreeRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	pq, fieldErrs := transport.ParseOffsetPage(r.URL.Query(), 50, 100, []string{"name"}, "name", "asc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	actor, err := h.viewer(w, r, p, req.ViewToken, "", true, false)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	items, total, err := h.Store.ListShareTree(r.Context(), strings.TrimSpace(r.PathValue("token")), req.Password, req.ParentID, actor, clock.Now(h.Clock).UnixMilli(), pq.Page, pq.PageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"nodeId":      it.NodeID,
			"parentId":    it.ParentID,
			"name":        it.Name,
			"kind":        it.Kind,
			"sizeBytes":   it.SizeBytes,
			"mimeType":    it.MIMEType,
			"previewKind": it.PreviewKind,
			"updatedAt":   fmtTime(it.UpdatedAt),
		})
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) accessShareNode(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	accountID := ""
	if p != nil {
		accountID = p.AccountID
	}
	release, ok := h.admitWrite(w, r, accountID)
	if !ok {
		return
	}
	defer release()
	var req accessShareRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	actor, err := h.viewer(w, r, p, req.ViewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	res, err := h.Store.AccessShareNode(r.Context(), strings.TrimSpace(r.PathValue("token")), req.Password, strings.TrimSpace(r.PathValue("nodeId")), actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toShareAccessDTO(res))
}

func parseOptionalTimestampMS(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 {
		return ms, true
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts.UTC().UnixMilli(), true
	}
	return 0, false
}

func (h Handlers) searchNodes(w http.ResponseWriter, r *http.Request, p access.Principal) {
	q := r.URL.Query()
	pq, fieldErrs := transport.ParseOffsetPage(q, 30, 100, []string{"updatedAt"}, "updatedAt", "desc")
	if len(fieldErrs) > 0 {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "spaces.invalid_input", nil, fieldErrs...)
		return
	}
	var filters api.SearchFilters
	if rawTags := strings.TrimSpace(q.Get("tags")); rawTags != "" {
		for _, part := range strings.Split(rawTags, ",") {
			if t := strings.TrimSpace(part); t != "" {
				filters.Tags = append(filters.Tags, t)
			}
		}
	}
	filters.MIMEPrefix = strings.TrimSpace(q.Get("mimePrefix"))
	if filters.MIMEPrefix == "" {
		filters.MIMEPrefix = strings.TrimSpace(q.Get("mime"))
	}
	filters.UpdatedBy = strings.TrimSpace(q.Get("updatedBy"))
	filters.OwnerAccountID = strings.TrimSpace(q.Get("ownerAccountId"))
	filters.LifecycleStatus = strings.TrimSpace(q.Get("lifecycleStatus"))
	if v, ok := parseOptionalTimestampMS(q.Get("reviewDueBefore")); !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	} else {
		filters.ReviewDueBefore = v
	}
	for _, rawProp := range q["property"] {
		for _, part := range strings.Split(rawProp, ",") {
			if pTrim := strings.TrimSpace(part); pTrim != "" {
				filters.Properties = append(filters.Properties, pTrim)
			}
		}
	}
	if v, ok := parseOptionalTimestampMS(q.Get("updatedAfter")); !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	} else {
		filters.UpdatedAfter = v
	}
	if v, ok := parseOptionalTimestampMS(q.Get("updatedBefore")); !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	} else {
		filters.UpdatedBefore = v
	}
	if rawMin := strings.TrimSpace(q.Get("minBytes")); rawMin != "" {
		v, err := strconv.ParseInt(rawMin, 10, 64)
		if err != nil || v < 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		filters.MinBytes = v
	}
	if rawMax := strings.TrimSpace(q.Get("maxBytes")); rawMax != "" {
		v, err := strconv.ParseInt(rawMax, 10, 64)
		if err != nil || v < 0 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		filters.MaxBytes = v
	}
	items, total, err := h.Store.SearchNodesFiltered(
		r.Context(),
		strings.TrimSpace(q.Get("spaceId")),
		strings.TrimSpace(q.Get("q")),
		strings.TrimSpace(q.Get("kind")),
		filters,
		h.actorFor(r.Context(), p),
		pq.Page,
		pq.PageSize,
	)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]nodeDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toNodeDTO(it))
	}
	h.Responder.OK(w, r, out, &transport.Meta{Page: &transport.PageMeta{Page: pq.Page, PageSize: pq.PageSize, Total: total, HasMore: int64(pq.Page*pq.PageSize) < total}})
}

func (h Handlers) listMyActivity(w http.ResponseWriter, r *http.Request, p access.Principal) {
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 50 {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
			return
		}
		limit = parsed
	}
	items, err := h.Store.ListRecentActivity(r.Context(), h.actorForReq(r.Context(), r, p), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		row := map[string]any{
			"spaceId":        it.SpaceID,
			"spaceName":      it.SpaceName,
			"revisionNo":     it.RevisionNo,
			"actorAccountId": it.ActorAccountID,
			"source":         it.Source,
			"summary":        it.Summary,
			"createdAt":      fmtTime(it.CreatedAt),
		}
		if it.NodeID != "" {
			row["nodeId"] = it.NodeID
		}
		if it.NodeName != "" {
			row["nodeName"] = it.NodeName
		}
		if it.Op != "" {
			row["op"] = it.Op
		}
		out = append(out, row)
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) listBookmarks(w http.ResponseWriter, r *http.Request, p access.Principal) {
	items, err := h.Store.ListBookmarks(r.Context(), h.actorForReq(r.Context(), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, b := range items {
		out = append(out, map[string]any{
			"spaceId":   b.SpaceID,
			"spaceName": b.SpaceName,
			"nodeId":    b.NodeID,
			"nodeName":  b.NodeName,
			"nodeKind":  b.NodeKind,
			"createdAt": fmtTime(b.CreatedAt),
		})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) addBookmark(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.AddBookmark(r.Context(), p.AccountID, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId")), h.actorFor(r.Context(), p), clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) removeBookmark(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if err := h.Store.RemoveBookmark(r.Context(), p.AccountID, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("nodeId"))); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) getSpaceUsage(w http.ResponseWriter, r *http.Request, p access.Principal) {
	usage, err := h.Store.GetSpaceUsage(r.Context(), strings.TrimSpace(r.PathValue("spaceId")), h.actorForReq(r.Context(), r, p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"spaceId":             usage.SpaceID,
		"slug":                usage.Slug,
		"name":                usage.Name,
		"ownerTeamId":         usage.OwnerTeamID,
		"quotaBytes":          usage.QuotaBytes,
		"effectiveQuotaBytes": usage.EffectiveQuotaBytes,
		"quotaWarningPercent": usage.QuotaWarningPercent,
		"logicalUsedBytes":    usage.LogicalUsedBytes,
		"trashUsedBytes":      usage.TrashUsedBytes,
		"historyUsedBytes":    usage.HistoryUsedBytes,
		"uniquePhysicalBytes": usage.UniquePhysicalBytes,
		"totalLogicalBytes":   usage.TotalLogicalBytes,
		"usagePercent":        usage.UsagePercent,
		"warningTriggered":    usage.WarningTriggered,
		"usageReconciledAt":   fmtTime(usage.UsageReconciledAt),
		"fileCount":           usage.FileCount,
		"folderCount":         usage.FolderCount,
	})
}

func (h Handlers) adminGlobalStorageUsage(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	usage, err := h.Store.GetGlobalStorageUsage(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"totalSpaces":         usage.TotalSpaces,
		"logicalUsedBytes":    usage.LogicalUsedBytes,
		"trashUsedBytes":      usage.TrashUsedBytes,
		"historyUsedBytes":    usage.HistoryUsedBytes,
		"uniquePhysicalBytes": usage.UniquePhysicalBytes,
		"blobCount":           usage.BlobCount,
		"globalQuotaBytes":    usage.GlobalQuotaBytes,
		"warningPercent":      usage.WarningPercent,
		"usagePercent":        usage.UsagePercent,
		"warningTriggered":    usage.WarningTriggered,
		"deduplicationRatio":  usage.DeduplicationRatio,
	})
}

func (h Handlers) adminDepartmentStorageUsage(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	rows, err := h.Store.GetDepartmentStorageUsage(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, d := range rows {
		out = append(out, map[string]any{
			"teamId":                     d.TeamID,
			"slug":                       d.Slug,
			"name":                       d.Name,
			"kind":                       d.Kind,
			"parentTeamId":               d.ParentTeamID,
			"memberCount":                d.MemberCount,
			"spaceCount":                 d.SpaceCount,
			"directLogicalBytes":         d.DirectLogicalBytes,
			"directTrashBytes":           d.DirectTrashBytes,
			"directHistoryBytes":         d.DirectHistoryBytes,
			"directUniquePhysicalBytes":  d.DirectUniquePhysicalBytes,
			"subtreeLogicalBytes":        d.SubtreeLogicalBytes,
			"subtreeTrashBytes":          d.SubtreeTrashBytes,
			"subtreeHistoryBytes":        d.SubtreeHistoryBytes,
			"subtreeUniquePhysicalBytes": d.SubtreeUniquePhysicalBytes,
		})
	}
	h.Responder.OK(w, r, out)
}

func (h Handlers) adminReconcileStorageUsage(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	count, err := h.Store.ReconcileAllUsage(r.Context(), clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"reconciledSpaces": count,
	})
}
