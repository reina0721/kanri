package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	mcpproto "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/internal/locales"
)

var auditMCPToolCall = audit.Define("mcp.tool.call")

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	ListSpaceFileNodes(ctx context.Context, spaceID, cursor string, limit int) ([]NodeDetail, string, error)
	ListActiveSpaceIDs(ctx context.Context) ([]string, error)
}

type CommitFileInput = struct {
	SpaceID        string
	NodeID         string
	ParentID       string
	Name           string
	BaseVersionNo  int64
	BlobHash       string
	MIMEType       string
	ChangeNote     string
	Source         string
	ActorAccountID string
	Now            int64
}

type CommitFileResult = struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

type VersionWriter interface {
	CommitFileVersion(ctx context.Context, in CommitFileInput) (CommitFileResult, error)
}

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
}

type principalCtxKey struct{}

type Handlers struct {
	Store     api.Store
	Guard     Guard
	Responder transport.Responder
	ACL       ACLEvaluator
	Metadata  MetadataReader
	Writer    VersionWriter
	Blobs     BlobStore
	PermCheck PlatformPermCheck
	Audit     audit.Recorder
	Clock     clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	mcpSrv := h.buildMCPServer()
	streamHandler := mcpserver.NewStreamableHTTPServer(mcpSrv, mcpserver.WithStateLess(true))

	for _, rt := range []transport.Route{
		{
			Method: http.MethodPost,
			Path:   "/api/v1/mcp",
			Handle: h.Guard.RequireActiveSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
				if p.IsScopedToken() && !p.HasScope("mcp:tools") {
					transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "mcp.forbidden", nil)
					return
				}
				ctx := context.WithValue(r.Context(), principalCtxKey{}, p)
				streamHandler.ServeHTTP(w, r.WithContext(ctx))
			}),
		},
		{
			Method: http.MethodGet,
			Path:   "/api/v1/mcp/logs",
			Handle: h.Guard.RequireSession(h.listLogs),
		},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "mcp"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func principalFromCtx(ctx context.Context) (access.Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(access.Principal)
	return p, ok
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if p.IsScopedToken() || h.PermCheck == nil {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) checkSpaceACL(ctx context.Context, p access.Principal, spaceID, nodeID string, ancestors []string, requiredCap string) bool {
	if spaceID == "" {
		return false
	}
	if p.IsScopedToken() && !p.SpaceAllowed(spaceID) {
		return false
	}
	if h.isSuperAdmin(ctx, p) {
		return true
	}
	if h.ACL == nil {
		return false
	}
	dec, err := h.ACL.Evaluate(ctx, EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   p.AccountID,
		SuperAdmin:  false,
	})
	if err != nil {
		return false
	}
	return slices.Contains(dec.Capabilities, requiredCap)
}

func (h Handlers) recordToolCall(ctx context.Context, p access.Principal, tool, spaceID, nodeID, status, summary string, started time.Time) {
	dur := time.Since(started).Milliseconds()
	if h.Store != nil {
		_ = h.Store.RecordCall(ctx, api.CallLog{
			AccountID:  p.AccountID,
			TokenID:    p.TokenID,
			ToolName:   tool,
			SpaceID:    spaceID,
			NodeID:     nodeID,
			Status:     status,
			DurationMs: dur,
			Summary:    summary,
			CreatedAt:  clock.Now(h.Clock).UTC().UnixMilli(),
		})
	}
	if h.Audit != nil {
		outcome := audit.Succeeded
		if status != "ok" {
			outcome = audit.Denied
		}
		_ = audit.Emit(ctx, h.Audit, audit.Event{
			Action:  auditMCPToolCall,
			Actor:   audit.UUID(p.AccountID),
			Object:  audit.Ref("mcp_tool", tool),
			Outcome: outcome,
		})
	}
}

func (h Handlers) buildMCPServer() *mcpserver.MCPServer {
	s := mcpserver.NewMCPServer(
		"Kanri Workspace MCP",
		"1.0.0",
		mcpserver.WithToolCapabilities(true),
	)

	s.AddTool(
		mcpproto.NewTool(
			"list_spaces",
			mcpproto.WithDescription("List active workspace space IDs accessible to the authenticated caller"),
		),
		func(ctx context.Context, req mcpproto.CallToolRequest) (*mcpproto.CallToolResult, error) {
			started := time.Now()
			p, ok := principalFromCtx(ctx)
			if !ok {
				return mcpproto.NewToolResultError("unauthenticated"), nil
			}
			if h.Metadata == nil {
				return mcpproto.NewToolResultText(`{"spaces":[]}`), nil
			}
			allIDs, err := h.Metadata.ListActiveSpaceIDs(ctx)
			if err != nil {
				h.recordToolCall(ctx, p, "list_spaces", "", "", "error", err.Error(), started)
				return mcpproto.NewToolResultError(err.Error()), nil
			}
			allowed := make([]string, 0, len(allIDs))
			for _, sid := range allIDs {
				if h.checkSpaceACL(ctx, p, sid, "", nil, "browse") {
					allowed = append(allowed, sid)
				}
			}
			raw, _ := json.Marshal(map[string]any{"spaceIds": allowed, "count": len(allowed)})
			h.recordToolCall(ctx, p, "list_spaces", "", "", "ok", fmt.Sprintf("%d spaces", len(allowed)), started)
			return mcpproto.NewToolResultText(string(raw)), nil
		},
	)

	s.AddTool(
		mcpproto.NewTool(
			"search_docs",
			mcpproto.WithDescription("Search readable documents inside an authorized Kanri space by filename or tag"),
			mcpproto.WithString("spaceId", mcpproto.Required(), mcpproto.Description("Target space ID")),
			mcpproto.WithString("query", mcpproto.Description("Optional substring query matching filename or tags")),
		),
		func(ctx context.Context, req mcpproto.CallToolRequest) (*mcpproto.CallToolResult, error) {
			started := time.Now()
			p, ok := principalFromCtx(ctx)
			if !ok {
				return mcpproto.NewToolResultError("unauthenticated"), nil
			}
			spaceID := strings.TrimSpace(req.GetString("spaceId", ""))
			query := strings.ToLower(strings.TrimSpace(req.GetString("query", "")))
			if !h.checkSpaceACL(ctx, p, spaceID, "", nil, "browse") {
				h.recordToolCall(ctx, p, "search_docs", spaceID, "", "denied", "space browse denied", started)
				return mcpproto.NewToolResultError("access denied to space"), nil
			}
			if h.Metadata == nil {
				return mcpproto.NewToolResultText(`{"items":[]}`), nil
			}
			nodes, _, err := h.Metadata.ListSpaceFileNodes(ctx, spaceID, "", 200)
			if err != nil {
				h.recordToolCall(ctx, p, "search_docs", spaceID, "", "error", err.Error(), started)
				return mcpproto.NewToolResultError(err.Error()), nil
			}
			hits := make([]map[string]any, 0)
			for _, n := range nodes {
				if !h.checkSpaceACL(ctx, p, spaceID, n.NodeID, n.AncestorIDs, "preview") {
					continue
				}
				if query != "" && !strings.Contains(strings.ToLower(n.Name), query) {
					matchedTag := false
					for _, tg := range n.Tags {
						if strings.Contains(strings.ToLower(tg), query) {
							matchedTag = true
							break
						}
					}
					if !matchedTag {
						continue
					}
				}
				hits = append(hits, map[string]any{
					"spaceId":     n.SpaceID,
					"nodeId":      n.NodeID,
					"name":        n.Name,
					"previewKind": n.PreviewKind,
					"versionNo":   n.CurrentVersionNo,
					"tags":        n.Tags,
				})
				if len(hits) >= 50 {
					break
				}
			}
			raw, _ := json.Marshal(map[string]any{"items": hits, "count": len(hits)})
			h.recordToolCall(ctx, p, "search_docs", spaceID, "", "ok", fmt.Sprintf("%d hits", len(hits)), started)
			return mcpproto.NewToolResultText(string(raw)), nil
		},
	)

	s.AddTool(
		mcpproto.NewTool(
			"read_doc",
			mcpproto.WithDescription("Read text/Markdown content of an authorized Kanri document (bounded to 64 KiB)"),
			mcpproto.WithString("spaceId", mcpproto.Required(), mcpproto.Description("Space ID")),
			mcpproto.WithString("nodeId", mcpproto.Required(), mcpproto.Description("Node ID")),
		),
		func(ctx context.Context, req mcpproto.CallToolRequest) (*mcpproto.CallToolResult, error) {
			started := time.Now()
			p, ok := principalFromCtx(ctx)
			if !ok {
				return mcpproto.NewToolResultError("unauthenticated"), nil
			}
			spaceID := strings.TrimSpace(req.GetString("spaceId", ""))
			nodeID := strings.TrimSpace(req.GetString("nodeId", ""))
			if h.Metadata == nil || h.Blobs == nil {
				return mcpproto.NewToolResultError("document reader unavailable"), nil
			}
			detail, err := h.Metadata.GetNodeDetail(ctx, spaceID, nodeID)
			if err != nil || !detail.Exists {
				h.recordToolCall(ctx, p, "read_doc", spaceID, nodeID, "error", "not found", started)
				return mcpproto.NewToolResultError("document not found"), nil
			}
			if !h.checkSpaceACL(ctx, p, spaceID, nodeID, detail.AncestorIDs, "preview") {
				h.recordToolCall(ctx, p, "read_doc", spaceID, nodeID, "denied", "preview denied", started)
				return mcpproto.NewToolResultError("access denied"), nil
			}
			data, _, err := h.Blobs.ReadBounded(ctx, detail.BlobHash, 64*1024)
			if err != nil {
				h.recordToolCall(ctx, p, "read_doc", spaceID, nodeID, "error", err.Error(), started)
				return mcpproto.NewToolResultError("failed to read blob"), nil
			}
			raw, _ := json.Marshal(map[string]any{
				"spaceId":   detail.SpaceID,
				"nodeId":    detail.NodeID,
				"name":      detail.Name,
				"versionNo": detail.CurrentVersionNo,
				"content":   string(data),
			})
			h.recordToolCall(ctx, p, "read_doc", spaceID, nodeID, "ok", fmt.Sprintf("%d bytes", len(data)), started)
			return mcpproto.NewToolResultText(string(raw)), nil
		},
	)

	s.AddTool(
		mcpproto.NewTool(
			"create_doc",
			mcpproto.WithDescription("Create a new Markdown document inside an authorized Kanri space (requires edit/create permission)"),
			mcpproto.WithString("spaceId", mcpproto.Required(), mcpproto.Description("Target space ID")),
			mcpproto.WithString("name", mcpproto.Required(), mcpproto.Description("Document filename (e.g. RFC-Notes.md)")),
			mcpproto.WithString("content", mcpproto.Required(), mcpproto.Description("Markdown content")),
			mcpproto.WithString("parentId", mcpproto.Description("Optional parent folder node ID")),
		),
		func(ctx context.Context, req mcpproto.CallToolRequest) (*mcpproto.CallToolResult, error) {
			started := time.Now()
			p, ok := principalFromCtx(ctx)
			if !ok {
				return mcpproto.NewToolResultError("unauthenticated"), nil
			}
			spaceID := strings.TrimSpace(req.GetString("spaceId", ""))
			name := strings.TrimSpace(req.GetString("name", ""))
			content := req.GetString("content", "")
			parentID := strings.TrimSpace(req.GetString("parentId", ""))
			if spaceID == "" || name == "" {
				return mcpproto.NewToolResultError("spaceId and name are required"), nil
			}
			if !strings.HasSuffix(strings.ToLower(name), ".md") {
				name += ".md"
			}
			if !h.checkSpaceACL(ctx, p, spaceID, parentID, nil, "create") && !h.checkSpaceACL(ctx, p, spaceID, parentID, nil, "edit") {
				h.recordToolCall(ctx, p, "create_doc", spaceID, "", "denied", "create/edit denied", started)
				return mcpproto.NewToolResultError("access denied: create permission required"), nil
			}
			if h.Writer == nil || h.Blobs == nil {
				return mcpproto.NewToolResultError("document writer unavailable"), nil
			}
			now := clock.Now(h.Clock).UTC().UnixMilli()
			blob, err := h.Blobs.PutBytes(ctx, []byte(content), "text/markdown; charset=utf-8", p.AccountID, now)
			if err != nil {
				h.recordToolCall(ctx, p, "create_doc", spaceID, "", "error", err.Error(), started)
				return mcpproto.NewToolResultError("failed to store content"), nil
			}
			committed, err := h.Writer.CommitFileVersion(ctx, CommitFileInput{
				SpaceID:        spaceID,
				ParentID:       parentID,
				Name:           name,
				BlobHash:       blob.SHA256,
				MIMEType:       "text/markdown; charset=utf-8",
				ChangeNote:     "Created via MCP create_doc",
				Source:         "mcp",
				ActorAccountID: p.AccountID,
				Now:            now,
			})
			if err != nil {
				h.recordToolCall(ctx, p, "create_doc", spaceID, "", "error", err.Error(), started)
				return mcpproto.NewToolResultError(err.Error()), nil
			}
			raw, _ := json.Marshal(map[string]any{
				"spaceId":    committed.SpaceID,
				"nodeId":     committed.NodeID,
				"versionNo":  committed.VersionNo,
				"revisionNo": committed.RevisionNo,
			})
			h.recordToolCall(ctx, p, "create_doc", spaceID, committed.NodeID, "ok", name, started)
			return mcpproto.NewToolResultText(string(raw)), nil
		},
	)

	return s
}

func (h Handlers) listLogs(w http.ResponseWriter, r *http.Request, p access.Principal) {
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	logs, err := h.Store.ListMyCalls(r.Context(), p.AccountID, limit)
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusInternalServerError, "mcp.internal_error", nil)
		return
	}
	items := make([]map[string]any, 0, len(logs))
	for _, l := range logs {
		items = append(items, map[string]any{
			"logId":      l.LogID,
			"accountId":  l.AccountID,
			"tokenId":    l.TokenID,
			"toolName":   l.ToolName,
			"spaceId":    l.SpaceID,
			"nodeId":     l.NodeID,
			"status":     l.Status,
			"durationMs": l.DurationMs,
			"summary":    l.Summary,
			"createdAt":  time.UnixMilli(l.CreatedAt).UTC().Format(time.RFC3339),
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}
