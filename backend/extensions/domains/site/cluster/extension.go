// Package cluster implements cluster node heartbeat registration and subsystem health inspection.
package cluster

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/cluster/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/cluster/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Guard = httpapi.Guard
type ProbeInspector = httpapi.ProbeInspector
type PlatformPermCheck = httpapi.PlatformPermCheck
type UserCounter = httpapi.UserCounter
type TeamCounter = httpapi.TeamCounter
type SpaceSummaryProvider = httpapi.SpaceSummaryProvider
type SyncClientCounter = httpapi.SyncClientCounter
type SecuritySummaryProvider = httpapi.SecuritySummaryProvider
type FeedbackSummaryProvider = httpapi.FeedbackSummaryProvider

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.cluster.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.cluster.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(store.SchemaSpec())
}

type HeartbeatInputs struct {
	Units      spi.UnitSink
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Logger     *slog.Logger
}

func BindHeartbeat(in HeartbeatInputs) error {
	if in.Units == nil || in.Router == nil {
		return errors.New("domains.cluster.heartbeat requires unit sink and datastore router")
	}
	repo := store.New(in.Router.For(store.OwnerID), in.Clock)
	hb := newHeartbeatRunner(repo, in.RuntimeCfg, in.Clock, in.Logger)
	return in.Units.Add(host.Unit{
		ID:      "domains.cluster.heartbeat",
		Start:   hb.start,
		Quiesce: hb.quiesce,
	})
}

type RouteInputs struct {
	Routes      transport.Routes
	Router      datastore.Router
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

func RegisterRoutes(in RouteInputs) error {
	if in.Routes == nil || in.Router == nil || in.Guard == nil || in.Responder == nil {
		return errors.New("domains.cluster.http requires routes, datastore router, guard, and responder")
	}
	repo := store.New(in.Router.For(store.OwnerID), in.Clock)
	return httpapi.Handlers{
		Store:       repo,
		Guard:       in.Guard,
		PermCheck:   in.PermCheck,
		Responder:   in.Responder,
		Probes:      in.Probes,
		RuntimeCfg:  in.RuntimeCfg,
		Clock:       in.Clock,
		Users:       in.Users,
		Teams:       in.Teams,
		Spaces:      in.Spaces,
		SyncClients: in.SyncClients,
		Security:    in.Security,
		Feedback:    in.Feedback,
	}.Register(in.Routes)
}

type heartbeatRunner struct {
	repo       *store.Store
	runtimeCfg runtimecfg.Reader
	clk        clock.Source
	logger     *slog.Logger
	node       store.NodeRecord

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func newHeartbeatRunner(repo *store.Store, cfg runtimecfg.Reader, clk clock.Source, logger *slog.Logger) *heartbeatRunner {
	hostname, _ := os.Hostname()
	if strings.TrimSpace(hostname) == "" {
		hostname = "unknown"
	}
	role := detectProcessRole()
	var tok [4]byte
	_, _ = rand.Read(tok[:])
	nodeID := role + "-" + hostname + "-" + hex.EncodeToString(tok[:])
	now := clock.Now(clk).UTC()
	return &heartbeatRunner{
		repo:       repo,
		runtimeCfg: cfg,
		clk:        clk,
		logger:     logger,
		node: store.NodeRecord{
			NodeID:          nodeID,
			Role:            role,
			Hostname:        hostname,
			PID:             os.Getpid(),
			GoVersion:       runtime.Version(),
			OS:              runtime.GOOS,
			Arch:            runtime.GOARCH,
			Status:          store.StatusOnline,
			StartedAt:       now,
			LastHeartbeatAt: now,
		},
	}
}

func detectProcessRole() string {
	if len(os.Args) == 0 {
		return "server"
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(os.Args[0]), filepath.Ext(os.Args[0])))
	switch {
	case strings.Contains(base, "worker"):
		return "async-worker"
	case strings.Contains(base, "gateway") || strings.Contains(base, "realtime"):
		return "realtime-gateway"
	default:
		return "server"
	}
}

func (r *heartbeatRunner) start(ctx context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
	now := clock.Now(r.clk).UTC()
	r.node.StartedAt = now
	r.node.LastHeartbeatAt = now
	r.node.Status = store.StatusOnline
	_ = r.repo.UpsertHeartbeat(ctx, r.node)

	r.mu.Lock()
	loopCtx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.done = make(chan struct{})
	r.mu.Unlock()

	return tasks.Go("cluster-heartbeat", false, func(taskCtx context.Context) error {
		defer close(r.done)
		for {
			policy := store.LoadPolicy(taskCtx, r.runtimeCfg)
			interval := time.Duration(policy.HeartbeatIntervalSeconds) * time.Second
			timer := time.NewTimer(interval)
			select {
			case <-loopCtx.Done():
				timer.Stop()
				return nil
			case <-taskCtx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
				rec := r.node
				rec.LastHeartbeatAt = clock.Now(r.clk).UTC()
				rec.Status = store.StatusOnline
				hbCtx, hbCancel := context.WithTimeout(taskCtx, 5*time.Second)
				if err := r.repo.UpsertHeartbeat(hbCtx, rec); err != nil && r.logger != nil {
					r.logger.Warn("cluster node heartbeat update failed", "nodeId", rec.NodeID, "error", err)
				}
				cutoff := rec.LastHeartbeatAt.Add(-time.Duration(policy.OfflineRetentionHours) * time.Hour)
				_ = r.repo.PruneExpiredOffline(hbCtx, cutoff)
				hbCancel()
			}
		}
	})
}

func (r *heartbeatRunner) quiesce(ctx context.Context) error {
	r.mu.Lock()
	cancel := r.cancel
	done := r.done
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	markCtx, markCancel := context.WithTimeout(ctx, 3*time.Second)
	defer markCancel()
	_ = r.repo.MarkOffline(markCtx, r.node.NodeID, clock.Now(r.clk).UTC())
	return nil
}
