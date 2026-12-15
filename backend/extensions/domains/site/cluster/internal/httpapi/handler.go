// Package httpapi implements cluster node registry and health inspection admin endpoints.
package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/cluster/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/cluster/internal/store"
)

const PermClusterRead = "admin.cluster.read"

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type UserCounter interface {
	CountUsers(ctx context.Context) (int64, error)
}

type TeamCounter interface {
	CountTeams(ctx context.Context) (int64, error)
}

type SyncClientCounter interface {
	CountClients(ctx context.Context) (int64, error)
}

type SpaceStorageSummary = struct {
	TotalSpaces         int64
	UniquePhysicalBytes int64
	LogicalUsedBytes    int64
	TrashUsedBytes      int64
	HistoryUsedBytes    int64
	BlobCount           int64
	DeduplicationRatio  float64
	GlobalQuotaBytes    int64
	UsagePercent        float64
	WarningPercent      int
	WarningTriggered    bool
}

type SpaceSummaryProvider interface {
	DashboardStorageSummary(ctx context.Context) (SpaceStorageSummary, error)
}

type publicShareCounter interface {
	CountActivePublicShares(ctx context.Context) (int64, error)
}

type SecurityDashboardSummary = struct {
	MFACoveragePercent   float64
	ActiveSessionsCount  int64
	CurrentlyLockedCount int64
}

type SecuritySummaryProvider interface {
	DashboardSecuritySummary(ctx context.Context) (SecurityDashboardSummary, error)
}

type FeedbackSummaryProvider interface {
	OpenFeedbackCount(ctx context.Context) (int64, error)
}

type ProbeResult = struct {
	ID        string
	Owner     string
	OK        bool
	LatencyMs int64
	Error     string
}

type ProbeInspector interface {
	Inspect(ctx context.Context) []ProbeResult
}

type Handlers struct {
	Store       *store.Store
	Guard       Guard
	PermCheck   PlatformPermCheck
	Responder   transport.Responder
	Probes      ProbeInspector
	RuntimeCfg  runtimecfg.Reader
	Clock       clock.Source
	Users       UserCounter
	Teams       TeamCounter
	Spaces      SpaceSummaryProvider
	SyncClients SyncClientCounter
	Security    SecuritySummaryProvider
	Feedback    FeedbackSummaryProvider
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{
			ID:             "GET /api/v1/admin/cluster/nodes",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/cluster/nodes",
			OperationOwner: "cluster",
			OperationName:  "GET /api/v1/admin/cluster/nodes",
			Permission:     PermClusterRead,
			Handle:         h.Guard.RequirePermission(PermClusterRead, h.listNodes),
		},
		{
			ID:             "GET /api/v1/admin/cluster/health",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/cluster/health",
			OperationOwner: "cluster",
			OperationName:  "GET /api/v1/admin/cluster/health",
			Permission:     PermClusterRead,
			Handle:         h.Guard.RequirePermission(PermClusterRead, h.getHealth),
		},
		{
			ID:             "GET /api/v1/admin/dashboard/summary",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/dashboard/summary",
			OperationOwner: "cluster",
			OperationName:  "GET /api/v1/admin/dashboard/summary",
			Handle:         h.Guard.RequireSession(h.getDashboardSummary),
		},
	} {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type nodeDTO struct {
	NodeID          string `json:"nodeId"`
	Role            string `json:"role"`
	Hostname        string `json:"hostname"`
	PID             int    `json:"pid"`
	GoVersion       string `json:"goVersion"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	Status          string `json:"status"`
	StartedAt       string `json:"startedAt"`
	LastHeartbeatAt string `json:"lastHeartbeatAt"`
}

type nodesResponse struct {
	OnlineCount             int       `json:"onlineCount"`
	StaleCount              int       `json:"staleCount"`
	OfflineCount            int       `json:"offlineCount"`
	TotalCount              int       `json:"totalCount"`
	StaleThresholdSeconds   int       `json:"staleThresholdSeconds"`
	HeartbeatIntervalSecond int       `json:"heartbeatIntervalSeconds"`
	Nodes                   []nodeDTO `json:"nodes"`
}

func (h Handlers) listNodes(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	rows, err := h.Store.ListNodes(r.Context())
	if err != nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "cluster.unavailable", nil)
		return
	}
	policy := store.LoadPolicy(r.Context(), h.RuntimeCfg)
	now := clock.Now(h.Clock).UTC()
	staleCutoff := time.Duration(policy.StaleThresholdSeconds) * time.Second

	resp := nodesResponse{
		StaleThresholdSeconds:   policy.StaleThresholdSeconds,
		HeartbeatIntervalSecond: policy.HeartbeatIntervalSeconds,
		Nodes:                   make([]nodeDTO, 0, len(rows)),
	}
	for _, n := range rows {
		status := n.Status
		if status != store.StatusOffline {
			if now.Sub(n.LastHeartbeatAt.UTC()) > staleCutoff {
				status = store.StatusStale
			} else {
				status = store.StatusOnline
			}
		}
		switch status {
		case store.StatusOnline:
			resp.OnlineCount++
		case store.StatusStale:
			resp.StaleCount++
		default:
			resp.OfflineCount++
		}
		resp.Nodes = append(resp.Nodes, nodeDTO{
			NodeID:          n.NodeID,
			Role:            n.Role,
			Hostname:        n.Hostname,
			PID:             n.PID,
			GoVersion:       n.GoVersion,
			OS:              n.OS,
			Arch:            n.Arch,
			Status:          status,
			StartedAt:       n.StartedAt.UTC().Format(time.RFC3339),
			LastHeartbeatAt: n.LastHeartbeatAt.UTC().Format(time.RFC3339),
		})
	}
	resp.TotalCount = len(resp.Nodes)
	h.Responder.OK(w, r, resp)
}

type probeDTO struct {
	ID        string `json:"id"`
	Owner     string `json:"owner"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}

type healthResponse struct {
	Live      bool       `json:"live"`
	Ready     bool       `json:"ready"`
	CheckedAt string     `json:"checkedAt"`
	Probes    []probeDTO `json:"probes"`
}

func (h Handlers) getHealth(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	now := clock.Now(h.Clock).UTC()
	resp := healthResponse{
		Live:      true,
		Ready:     true,
		CheckedAt: now.Format(time.RFC3339),
		Probes:    []probeDTO{},
	}
	if h.Probes != nil {
		results := h.Probes.Inspect(r.Context())
		resp.Probes = make([]probeDTO, 0, len(results))
		for _, pr := range results {
			if !pr.OK {
				resp.Ready = false
			}
			resp.Probes = append(resp.Probes, probeDTO{
				ID:        pr.ID,
				Owner:     pr.Owner,
				OK:        pr.OK,
				LatencyMs: pr.LatencyMs,
				Error:     pr.Error,
			})
		}
	}
	h.Responder.OK(w, r, resp)
}

type dashboardClusterSummaryDTO struct {
	OnlineCount  int `json:"onlineCount"`
	StaleCount   int `json:"staleCount"`
	OfflineCount int `json:"offlineCount"`
	TotalCount   int `json:"totalCount"`
}

type dashboardStorageSummaryDTO struct {
	TotalSpaces         int64   `json:"totalSpaces"`
	UniquePhysicalBytes int64   `json:"uniquePhysicalBytes"`
	LogicalUsedBytes    int64   `json:"logicalUsedBytes"`
	TrashUsedBytes      int64   `json:"trashUsedBytes"`
	HistoryUsedBytes    int64   `json:"historyUsedBytes"`
	BlobCount           int64   `json:"blobCount"`
	DeduplicationRatio  float64 `json:"deduplicationRatio"`
	GlobalQuotaBytes    int64   `json:"globalQuotaBytes"`
	UsagePercent        float64 `json:"usagePercent"`
	WarningPercent      int     `json:"warningPercent"`
	WarningTriggered    bool    `json:"warningTriggered"`
}

type dashboardHealthSummaryDTO struct {
	Live      bool   `json:"live"`
	Ready     bool   `json:"ready"`
	CheckedAt string `json:"checkedAt"`
}

type dashboardSummaryResponse struct {
	UsersCount          *int64                      `json:"usersCount,omitempty"`
	TeamsCount          *int64                      `json:"teamsCount,omitempty"`
	SpacesCount         *int64                      `json:"spacesCount,omitempty"`
	SyncClientsCount    *int64                      `json:"syncClientsCount,omitempty"`
	PublicSharesCount   *int64                      `json:"publicSharesCount,omitempty"`
	MFACoveragePercent  *float64                    `json:"mfaCoveragePercent,omitempty"`
	ActiveSessionsCount *int64                      `json:"activeSessionsCount,omitempty"`
	LockedAccountsCount *int64                      `json:"lockedAccountsCount,omitempty"`
	OpenFeedbackCount   *int64                      `json:"openFeedbackCount,omitempty"`
	Storage             *dashboardStorageSummaryDTO `json:"storage,omitempty"`
	Cluster             *dashboardClusterSummaryDTO `json:"cluster,omitempty"`
	Health              dashboardHealthSummaryDTO   `json:"health"`
}

var consoleSubAdminReadPerms = []string{
	"admin.audit.read",
	"admin.rbac.read",
	"admin.rbac.roles.read",
	"admin.rbac.users.read",
	"admin.rbac.permissions.read",
	"admin.runtimeconfig.read",
	"admin.featureflags.read",
	"admin.invitations.read",
	"admin.secrets.read",
	"admin.maintenance.read",
	"admin.system_update.read",
	"admin.jobs.read",
	"admin.accounts.moderate",
	"admin.acl.presets.write",
	"admin.feedback.read",
	"admin.feedback.write",
}

func (h Handlers) canRead(ctx context.Context, p access.Principal, perm string) bool {
	if h.PermCheck == nil {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, perm)
	return err == nil && ok
}

func (h Handlers) getDashboardSummary(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()

	if h.PermCheck == nil {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "cluster.unavailable", nil)
		return
	}

	allowUsers := h.canRead(ctx, p, "admin.users.read")
	allowTeams := h.canRead(ctx, p, "admin.teams.read")
	allowSpaces := h.canRead(ctx, p, "admin.spaces.read")
	allowStorage := h.canRead(ctx, p, "admin.storage.read")
	allowSync := h.canRead(ctx, p, "admin.sync.clients.read")
	allowCluster := h.canRead(ctx, p, PermClusterRead)
	allowFeedback := h.canRead(ctx, p, "admin.feedback.read")

	hasAnyAdminAccess := allowUsers || allowTeams || allowSpaces || allowStorage || allowSync || allowCluster || allowFeedback
	if !hasAnyAdminAccess {
		for _, perm := range consoleSubAdminReadPerms {
			if h.canRead(ctx, p, perm) {
				hasAnyAdminAccess = true
				break
			}
		}
	}
	if !hasAnyAdminAccess {
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "cluster.forbidden", nil)
		return
	}

	now := clock.Now(h.Clock).UTC()
	resp := dashboardSummaryResponse{
		Health: dashboardHealthSummaryDTO{
			Live:      true,
			Ready:     true,
			CheckedAt: now.Format(time.RFC3339),
		},
	}

	var wg sync.WaitGroup
	if allowUsers && h.Users != nil {
		wg.Go(func() {
			if n, err := h.Users.CountUsers(ctx); err == nil {
				v := n
				resp.UsersCount = &v
			}
		})
	}
	if allowUsers && h.Security != nil {
		wg.Go(func() {
			if sec, err := h.Security.DashboardSecuritySummary(ctx); err == nil {
				pct := sec.MFACoveragePercent
				sess := sec.ActiveSessionsCount
				locked := sec.CurrentlyLockedCount
				resp.MFACoveragePercent = &pct
				resp.ActiveSessionsCount = &sess
				resp.LockedAccountsCount = &locked
			}
		})
	}
	if allowSpaces && h.Spaces != nil {
		if psc, ok := h.Spaces.(publicShareCounter); ok {
			wg.Go(func() {
				if n, err := psc.CountActivePublicShares(ctx); err == nil {
					v := n
					resp.PublicSharesCount = &v
				}
			})
		}
	}
	if allowTeams && h.Teams != nil {
		wg.Go(func() {
			if n, err := h.Teams.CountTeams(ctx); err == nil {
				v := n
				resp.TeamsCount = &v
			}
		})
	}
	if (allowSpaces || allowStorage) && h.Spaces != nil {
		wg.Go(func() {
			if sum, err := h.Spaces.DashboardStorageSummary(ctx); err == nil {
				if allowSpaces {
					v := sum.TotalSpaces
					resp.SpacesCount = &v
				}
				if allowStorage {
					resp.Storage = &dashboardStorageSummaryDTO{
						TotalSpaces:         sum.TotalSpaces,
						UniquePhysicalBytes: sum.UniquePhysicalBytes,
						LogicalUsedBytes:    sum.LogicalUsedBytes,
						TrashUsedBytes:      sum.TrashUsedBytes,
						HistoryUsedBytes:    sum.HistoryUsedBytes,
						BlobCount:           sum.BlobCount,
						DeduplicationRatio:  sum.DeduplicationRatio,
						GlobalQuotaBytes:    sum.GlobalQuotaBytes,
						UsagePercent:        sum.UsagePercent,
						WarningPercent:      sum.WarningPercent,
						WarningTriggered:    sum.WarningTriggered,
					}
				}
			}
		})
	}
	if allowSync && h.SyncClients != nil {
		wg.Go(func() {
			if n, err := h.SyncClients.CountClients(ctx); err == nil {
				v := n
				resp.SyncClientsCount = &v
			}
		})
	}
	if allowFeedback && h.Feedback != nil {
		wg.Go(func() {
			if n, err := h.Feedback.OpenFeedbackCount(ctx); err == nil {
				v := n
				resp.OpenFeedbackCount = &v
			}
		})
	}
	if allowCluster && h.Store != nil {
		wg.Go(func() {
			rows, err := h.Store.ListNodes(ctx)
			if err != nil {
				return
			}
			policy := store.LoadPolicy(ctx, h.RuntimeCfg)
			staleCutoff := time.Duration(policy.StaleThresholdSeconds) * time.Second
			c := &dashboardClusterSummaryDTO{TotalCount: len(rows)}
			for _, n := range rows {
				status := n.Status
				if status != store.StatusOffline {
					if now.Sub(n.LastHeartbeatAt.UTC()) > staleCutoff {
						status = store.StatusStale
					} else {
						status = store.StatusOnline
					}
				}
				switch status {
				case store.StatusOnline:
					c.OnlineCount++
				case store.StatusStale:
					c.StaleCount++
				default:
					c.OfflineCount++
				}
			}
			resp.Cluster = c
		})
	}
	if h.Probes != nil {
		wg.Go(func() {
			for _, pr := range h.Probes.Inspect(ctx) {
				if !pr.OK {
					resp.Health.Ready = false
					break
				}
			}
		})
	}
	wg.Wait()
	h.Responder.OK(w, r, resp)
}
