package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"time"

	setupport "github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/setup/internal/locales"
)

var errInvalidTopology = errors.New("invalid setup topology")

func (in applyRequest) budget(policy setupport.TimeoutPolicy, storeCount int) (time.Duration, error) {
	if in.TimeoutSeconds == nil {
		return policy.Budget(storeCount, nil)
	}
	var seconds int64
	if err := json.Unmarshal(in.TimeoutSeconds, &seconds); err != nil {
		return 0, err
	}
	return policy.Budget(storeCount, &seconds)
}

func (h *Handler) prepareConfig(r *http.Request, in applyRequest) (setupport.ConfigDocument, error) {
	secret, err := setupport.GenerateSigningSecret()
	if err != nil {
		return setupport.ConfigDocument{}, err
	}
	doc := setupport.ConfigDocument{
		Version:       1,
		ConfiguredAt:  time.Now().UTC().Format(time.RFC3339),
		Database:      h.fillDatabaseDefaults(r, in.Database),
		Cache:         normalizeCache(in.Cache),
		ObjectStorage: h.fillStorageDefaults(r, in.ObjectStorage),
		SigningSecret: secret,
	}
	if h.deps.TopologyStore == nil {
		return doc, nil
	}
	var td storage.TopologyDocument
	if in.Topology == nil {
		td, err = buildTopologyFromSimpleConfigs(r.Context(), h.deps.TopologyStore, doc.Database, doc.Cache, doc.ObjectStorage)
		if err != nil {
			return setupport.ConfigDocument{}, err
		}
	} else {
		td = in.Topology.Clone()
	}
	td.Version = storage.TopologyVersion
	td.ConfiguredAt = doc.ConfiguredAt
	td.SigningSecret = doc.SigningSecret
	if td.Validate() != nil {
		return setupport.ConfigDocument{}, errInvalidTopology
	}
	doc.Topology = &td
	return doc, nil
}

func (h *Handler) probeApplyStores(w http.ResponseWriter, r *http.Request, doc setupport.ConfigDocument, budget time.Duration) bool {
	ctx := r.Context()
	check := func(target string, probe func() (bool, string)) bool {
		if err := ctx.Err(); err != nil {
			h.writeApplyError(w, r, "probe", target, budget, err)
			return false
		}
		ok, code := probe()
		if err := ctx.Err(); err != nil {
			h.writeApplyError(w, r, "probe", target, budget, err)
			return false
		}
		if !ok {
			params := map[string]any{"target": target, "code": code, "stage": "probe", "timeoutSeconds": budget.Seconds()}
			h.logApplyError(r, "probe", budget, "setup.probe_failed")
			transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "setup.probe_failed", params)
		}
		return ok
	}
	if doc.Topology != nil {
		if h.deps.DriverCatalog == nil {
			return true
		}
		dir, err := h.deps.TopologyStore.DataDir(ctx)
		if err != nil {
			h.writeApplyError(w, r, "probe", "", budget, err)
			return false
		}
		opts := storage.OpenOptions{DataDir: dir, SigningSecret: doc.SigningSecret}
		for _, id := range slices.Sorted(maps.Keys(doc.Topology.Stores)) {
			if !check(id, func() (bool, string) {
				res := h.deps.DriverCatalog.Probe(ctx, doc.Topology.Stores[id], opts)
				return res.OK, res.Code
			}) {
				return false
			}
		}
		return true
	}
	return check("database", func() (bool, string) {
		res := probeDatabase(ctx, h.deps.DatabaseTester, h.deps.DriverCatalog, h.deps.TopologyStore, doc.Database)
		return res.OK, res.Code
	}) && check("cache", func() (bool, string) {
		res := probeCache(ctx, h.deps.CacheTester, h.deps.DriverCatalog, h.deps.TopologyStore, doc.Cache)
		return res.OK, res.Code
	}) && check("objectStorage", func() (bool, string) {
		res := probeObjectStorage(ctx, h.deps.StorageTester, h.deps.DriverCatalog, h.deps.TopologyStore, doc.ObjectStorage)
		return res.OK, res.Code
	})
}

func (h *Handler) saveConfig(ctx context.Context, doc setupport.ConfigDocument) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if doc.Topology != nil {
		return h.deps.TopologyStore.Save(ctx, *doc.Topology)
	}
	return h.deps.ConfigStore.Save(ctx, doc)
}

func (h *Handler) writeApplyError(w http.ResponseWriter, r *http.Request, stage, target string, budget time.Duration, err error) {
	status, code := http.StatusInternalServerError, "setup.apply_failed"
	switch {
	case errors.Is(err, setupport.ErrRollback):
		code = "setup.rollback_failed"
	case errors.Is(err, context.DeadlineExceeded):
		status, code = http.StatusGatewayTimeout, "setup.timeout"
		transport.ReportResult(r.Context(), transport.TimedOut)
	case errors.Is(err, context.Canceled):
		status, code = http.StatusRequestTimeout, "setup.canceled"
		transport.ReportResult(r.Context(), transport.Canceled)
	}
	params := map[string]any{"stage": stage}
	if budget > 0 || code == "setup.timeout" {
		params["timeoutSeconds"] = budget.Seconds()
	}
	if target != "" {
		params["target"] = target
	}
	reason := code
	if code == "setup.apply_failed" && errors.Is(err, fs.ErrPermission) {
		reason = "permission_denied"
	}
	h.logApplyError(r, stage, budget, reason)
	transport.WriteError(h.deps.Responder, w, r, locales.Catalog(), status, code, params)
}

func (h *Handler) logApplyError(r *http.Request, stage string, budget time.Duration, reason string) {
	if h.deps.Logger != nil {
		h.deps.Logger.ErrorContext(r.Context(), "setup activation failed", "stage", stage, "timeoutSeconds", budget.Seconds(), "reason", reason)
	}
}
