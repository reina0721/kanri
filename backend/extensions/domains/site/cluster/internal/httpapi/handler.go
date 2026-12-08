// Package httpapi implements cluster node registry and health inspection admin endpoints.
package httpapi

import (
	"context"
	"net/http"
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
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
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
	Store      *store.Store
	Guard      Guard
	Responder  transport.Responder
	Probes     ProbeInspector
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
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
