package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

var (
	ErrBlobGroupNotFound      = errors.New("storage: blob group not found")
	ErrBlobGroupInUse         = errors.New("storage: blob group is currently referenced by a role or binding")
	ErrDatastoreGroupNotFound = errors.New("storage: datastore group not found")
	ErrDatastoreGroupInUse    = errors.New("storage: datastore group is currently referenced by a role or binding")
	ErrNoStandbyConfigured    = errors.New("storage: datastore group has no standby store configured")
)

// SetSettingsProviders attaches passive Console-driven storage policy providers.
func (r *Registry) SetSettingsProviders(p *SettingsProviders) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.settingsProviders = p
	r.mu.Unlock()
}

// CurrentRuntimeSettings returns merged storage.telemetry + storage.mobility settings.
func (r *Registry) CurrentRuntimeSettings(ctx context.Context) storage.RuntimeSettings {
	r.mu.RLock()
	prov := r.settingsProviders
	r.mu.RUnlock()
	if prov == nil {
		return storage.DefaultRuntimeSettings()
	}
	return prov.Load(ctx)
}

// SetStoreLifecycle overrides or clears (when state == "") a store's operational lifecycle badge.
func (r *Registry) SetStoreLifecycle(storeID string, state storage.LifecycleState) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return
	}
	r.mu.Lock()
	if state == "" {
		delete(r.lifecycleOverrides, storeID)
	} else {
		r.lifecycleOverrides[storeID] = state
	}
	r.mu.Unlock()
}

// TopologyDocumentCopy returns a safe deep copy of the active TopologyDocument.
func (r *Registry) TopologyDocumentCopy() storage.TopologyDocument {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.doc.Clone()
}

// Descriptors returns a copy of all registered DomainDescriptors.
func (r *Registry) Descriptors() []storage.DomainDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]storage.DomainDescriptor(nil), r.descriptors...)
}

// OpenStoreTransient returns an active handle for storeID (returning the live opened store
// with a no-op release if already open, or opening an isolated handle with a closing release
// func when the store is currently Idle).
func (r *Registry) OpenStoreTransient(ctx context.Context, storeID string) (storage.OpenedStore, func(), error) {
	storeID = strings.TrimSpace(storeID)
	r.mu.RLock()
	if opened, ok := r.opened[storeID]; ok {
		r.mu.RUnlock()
		return opened, func() {}, nil
	}
	if dr, ok := r.drainingStores[storeID]; ok {
		r.mu.RUnlock()
		return dr.opened, func() {}, nil
	}
	spec, exists := r.doc.Stores[storeID]
	secret := r.doc.SigningSecret
	r.mu.RUnlock()
	if !exists {
		return storage.OpenedStore{}, nil, fmt.Errorf("%w: %q", ErrStoreNotFound, storeID)
	}
	opened, err := r.openOne(ctx, storeID, spec, secret)
	if err != nil {
		return storage.OpenedStore{}, nil, err
	}
	return opened, func() {
		if opened.Close != nil {
			// Best-effort teardown of transient store handle after mobility or telemetry use.
			_ = opened.Close(context.Background())
		}
	}, nil
}

// InspectStoreTelemetry collects non-blocking health, capacity, engine footprint, and live
// atomic traffic telemetry for a single storage node without running synchronous full scans.
func (r *Registry) InspectStoreTelemetry(ctx context.Context, storeID string) (storage.StoreTelemetry, error) {
	storeID = strings.TrimSpace(storeID)
	r.mu.RLock()
	doc := r.doc.Clone()
	spec, exists := doc.Stores[storeID]
	if !exists {
		r.mu.RUnlock()
		return storage.StoreTelemetry{}, fmt.Errorf("%w: %q", ErrStoreNotFound, storeID)
	}
	opened, isOpen := r.opened[storeID]
	if !isOpen {
		if dr, ok := r.drainingStores[storeID]; ok {
			opened = dr.opened
			isOpen = true
		}
	}
	savedHealth := r.health[storeID]
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	lifecycle := r.deriveLifecycleLocked(doc, descs, storeID)
	r.mu.RUnlock()

	settings := r.CurrentRuntimeSettings(ctx)
	budget, warnPct, critPct := extractStoreBudget(spec, settings.Telemetry)

	out := storage.StoreTelemetry{
		StoreID:       storeID,
		Kind:          spec.Kind,
		Driver:        spec.Driver,
		Lifecycle:     lifecycle,
		Health:        savedHealth,
		BudgetBytes:   budget,
		WarnThreshold: warnPct,
		CritThreshold: critPct,
		CollectedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if !isOpen {
		if out.Health.State == "" {
			out.Health = storage.StoreHealth{State: "idle", Message: "not bound to any active role or domain"}
		}
		return out, nil
	}

	// Lightweight ping check with bounded timeout.
	pingStart := time.Now()
	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	var pingErr error
	if opened.Ping != nil {
		pingErr = opened.Ping(pCtx)
	}
	cancel()
	latencyMs := time.Since(pingStart).Milliseconds()
	out.Health = storage.StoreHealth{
		State:         "ready",
		Message:       "connected",
		LatencyMs:     latencyMs,
		EngineVersion: opened.EngineVersion,
		CheckedAt:     out.CollectedAt,
	}
	if pingErr != nil {
		out.Health.State = "error"
		out.Health.Message = pingErr.Error()
	}

	switch spec.Kind {
	case storage.KindBlob:
		if rep, ok := opened.Blob.(blobTrafficReporter); ok {
			out.Traffic = rep.LiveTrafficStats()
			if out.Traffic.CircuitState == "open" && out.Health.State == "ready" {
				out.Health.State = "degraded"
				out.Health.Message = "circuit breaker open after repeated I/O errors"
			}
		}
		isLocalFS := strings.EqualFold(spec.Driver, "local")
		if vs, ok := objectstore.AsVolumeStatser(opened.Blob); ok {
			vCtx, vCancel := context.WithTimeout(ctx, 2*time.Second)
			if stats, err := vs.VolumeStats(vCtx); err == nil && stats.Supported {
				s := stats
				out.Volume = &s
				if !isLocalFS || out.BudgetBytes <= 0 {
					out.UsedBytes = s.UsedBytes
				}
				if out.BudgetBytes <= 0 && s.TotalBytes > 0 {
					out.UtilizationPct = pctOf(s.UsedBytes, s.TotalBytes)
				}
			}
			vCancel()
		}
		if !isLocalFS && out.BudgetBytes > 0 && out.UsedBytes > 0 {
			out.UtilizationPct = pctOf(out.UsedBytes, out.BudgetBytes)
		}

	case storage.KindDatastore:
		if rep, ok := opened.Datastore.(dsTrafficReporter); ok {
			out.Traffic = rep.LiveTrafficStats()
			if out.Traffic.EWMALatencyMs > out.Health.LatencyMs {
				out.Health.LatencyMs = out.Traffic.EWMALatencyMs
			}
		}
		if es, ok := datastore.AsEngineStatser(opened.Datastore); ok {
			eCtx, eCancel := context.WithTimeout(ctx, 3*time.Second)
			if stats, err := es.EngineStats(eCtx); err == nil && stats.Supported {
				s := stats
				out.Engine = &s
				out.UsedBytes = s.TotalBytes
				if out.BudgetBytes > 0 {
					out.UtilizationPct = pctOf(s.TotalBytes, out.BudgetBytes)
				}
			}
			eCancel()
		}

	case storage.KindCache:
		if rep, ok := opened.Cache.(cacheTrafficReporter); ok {
			out.Traffic = rep.LiveTrafficStats()
		}
		if sp, ok := opened.Cache.(cache.StatsProvider); ok {
			cCtx, cCancel := context.WithTimeout(ctx, 2*time.Second)
			if stats, err := sp.Stats(cCtx); err == nil && stats.Supported {
				s := stats
				out.CacheStats = &s
				out.UsedBytes = s.UsedMemoryBytes
				if s.MaxMemoryBytes > 0 {
					out.UtilizationPct = pctOf(s.UsedMemoryBytes, s.MaxMemoryBytes)
				} else if out.BudgetBytes > 0 {
					out.UtilizationPct = pctOf(s.UsedMemoryBytes, out.BudgetBytes)
				}
			}
			cCancel()
		}

	case storage.KindPubSub:
		if sp, ok := opened.PubSub.(realtime.StatsProvider); ok {
			bCtx, bCancel := context.WithTimeout(ctx, 2*time.Second)
			if stats, err := sp.Stats(bCtx); err == nil && stats.Supported {
				s := stats
				out.BrokerStats = &s
				out.Traffic.WriteOpsTotal = s.PublishedTotal
				out.Traffic.ReadOpsTotal = s.DeliveredTotal
			}
			bCancel()
		}
	}

	return out, nil
}

func pctOf(used, total int64) float64 {
	if total <= 0 || used <= 0 {
		return 0
	}
	pct := (float64(used) * 100.0) / float64(total)
	if pct > 100 {
		return 100
	}
	return pct
}

func extractStoreBudget(spec storage.StoreSpec, def storage.TelemetrySettings) (int64, int, int) {
	budget := def.DefaultSoftBudgetBytes
	warnPct := def.WarnThresholdPct
	critPct := def.CritThresholdPct
	if spec.Config != nil {
		if v := asInt64(spec.Config["budgetBytes"]); v > 0 {
			budget = v
		}
		if v := int(asInt64(spec.Config["warnThresholdPct"])); v > 0 && v <= 100 {
			warnPct = v
		}
		if v := int(asInt64(spec.Config["critThresholdPct"])); v > 0 && v <= 100 {
			critPct = v
		}
	}
	if spec.BudgetBytes > 0 {
		budget = spec.BudgetBytes
	}
	if spec.WarnThresholdPct > 0 && spec.WarnThresholdPct <= 100 {
		warnPct = spec.WarnThresholdPct
	}
	if spec.CritThresholdPct > 0 && spec.CritThresholdPct <= 100 {
		critPct = spec.CritThresholdPct
	}
	return budget, warnPct, critPct
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case int32:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		if parsed, err := n.Int64(); err == nil {
			return parsed
		}
	}
	return 0
}

// UpsertBlobGroup creates or updates a multi-pool object storage group and hot-swaps live blob handles.
func (r *Registry) UpsertBlobGroup(ctx context.Context, groupID string, spec storage.BlobGroupSpec) (storage.TopologySnapshot, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	groupID = strings.TrimSpace(groupID)
	if !storage.ValidStoreID(groupID) {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrInvalidStoreID, groupID)
	}
	if spec.Mode == "" {
		spec.Mode = "single_active"
	}
	if spec.ReplicationMode == "" {
		spec.ReplicationMode = "async"
	}

	r.mu.RLock()
	nextDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	if nextDoc.BlobGroups == nil {
		nextDoc.BlobGroups = make(map[string]storage.BlobGroupSpec)
	}
	nextDoc.BlobGroups[groupID] = spec.Clone()
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return storage.TopologySnapshot{}, err
	}

	// Probe all member stores before persisting.
	members := blobGroupMemberIDs(spec)
	for _, mid := range members {
		pr := r.ProbeStore(ctx, mid, nextDoc.Stores[mid])
		if !pr.OK {
			return storage.TopologySnapshot{}, fmt.Errorf("blob group member %q probe failed (%s): %s", mid, pr.Code, pr.Message)
		}
	}

	// Open any newly referenced member stores.
	neededIDs := r.referencedStoreIDs(nextDoc, descs)
	newlyOpened := make([]string, 0)
	for _, id := range neededIDs {
		stSpec := nextDoc.Stores[id]
		if stSpec.Kind != storage.KindBlob {
			continue
		}
		r.mu.RLock()
		_, exists := r.opened[id]
		r.mu.RUnlock()
		if exists {
			continue
		}
		opened, err := r.openOne(ctx, id, stSpec, nextDoc.SigningSecret)
		if err != nil {
			r.closeMany(context.Background(), newlyOpened)
			return storage.TopologySnapshot{}, fmt.Errorf("open blob group member %q: %w", id, err)
		}
		r.mu.Lock()
		r.opened[id] = opened
		r.health[id] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: opened.EngineVersion,
			CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		r.mu.Unlock()
		newlyOpened = append(newlyOpened, id)
	}

	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		r.closeMany(context.Background(), newlyOpened)
		return storage.TopologySnapshot{}, err
	}

	r.mu.Lock()
	r.doc = nextDoc
	r.refreshBlobHandlesLocked()
	var unreferenced []storage.OpenedStore
	for id, st := range r.opened {
		if !slices.Contains(neededIDs, id) {
			unreferenced = append(unreferenced, st)
			delete(r.opened, id)
			r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		}
	}
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort close of unreferenced blob member after group update.
			_ = st.Close(ctx)
		}
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.blob_group.updated",
			"instanceId": r.instanceID,
			"groupId":    groupID,
			"at":         time.Now().UTC().Format(time.RFC3339),
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return r.Snapshot(ctx)
}

// DeleteBlobGroup removes an unreferenced BlobGroup from topology.
func (r *Registry) DeleteBlobGroup(ctx context.Context, groupID string) (storage.TopologySnapshot, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	groupID = strings.TrimSpace(groupID)
	r.mu.RLock()
	nextDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	if _, ok := nextDoc.BlobGroups[groupID]; !ok {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrBlobGroupNotFound, groupID)
	}
	if nextDoc.Roles.Get(storage.RoleBlob) == groupID {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrBlobGroupInUse, groupID)
	}
	for _, b := range nextDoc.Bindings {
		if strings.TrimSpace(b.Blob) == groupID {
			return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrBlobGroupInUse, groupID)
		}
	}

	delete(nextDoc.BlobGroups, groupID)
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		return storage.TopologySnapshot{}, err
	}

	neededIDs := r.referencedStoreIDs(nextDoc, descs)
	r.mu.Lock()
	r.doc = nextDoc
	r.refreshBlobHandlesLocked()
	var unreferenced []storage.OpenedStore
	for id, st := range r.opened {
		if !slices.Contains(neededIDs, id) {
			unreferenced = append(unreferenced, st)
			delete(r.opened, id)
			r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		}
	}
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort close of unreferenced blob store after blob group deletion.
			_ = st.Close(ctx)
		}
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.blob_group.deleted",
			"instanceId": r.instanceID,
			"groupId":    groupID,
			"revision":   nextDoc.Revision,
			"at":         nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return r.Snapshot(ctx)
}

const clusterTopologyCollection = "system_topology_snapshots"

type clusterTopologyDoc struct {
	Singleton    string                   `json:"singleton"`
	ConfiguredAt string                   `json:"configuredAt"`
	Document     storage.TopologyDocument `json:"document"`
}

func (r *Registry) mirrorTopologyToConfigStore(ctx context.Context, doc storage.TopologyDocument) {
	r.mu.RLock()
	cfgID := r.doc.Roles.Get(storage.RoleConfig)
	opened, ok := r.opened[cfgID]
	r.mu.RUnlock()
	if !ok || opened.Datastore == nil {
		return
	}
	saveCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// Best-effort mirror to shared config store for stateless cluster replicas without shared volume.
	_, _ = opened.Datastore.Collection(clusterTopologyCollection).Replace(
		saveCtx,
		datastore.Eq("singleton", "active"),
		clusterTopologyDoc{Singleton: "active", ConfiguredAt: doc.ConfiguredAt, Document: doc.Clone()},
		datastore.WithUpsert(true),
	)
}

func (r *Registry) loadSharedTopologyFromConfigStore(ctx context.Context) (*storage.TopologyDocument, bool) {
	r.mu.RLock()
	cfgID := r.doc.Roles.Get(storage.RoleConfig)
	opened, ok := r.opened[cfgID]
	r.mu.RUnlock()
	if !ok || opened.Datastore == nil {
		return nil, false
	}
	var snap clusterTopologyDoc
	found, err := opened.Datastore.Collection(clusterTopologyCollection).FindOne(ctx, datastore.Eq("singleton", "active"), &snap, datastore.WithOnePrimaryRead())
	if err != nil || !found || snap.Document.Validate() != nil {
		return nil, false
	}
	c := snap.Document.Clone()
	return &c, true
}

// ReloadFromTopologyStore reloads the persisted topology document (or a newer mirrored snapshot
// from the shared config datastore) and hot-swaps live handles on peer cluster instances.
func (r *Registry) ReloadFromTopologyStore(ctx context.Context) error {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	docPtr, err := r.topoStore.Load(ctx)
	if err != nil {
		return err
	}
	if sharedDoc, ok := r.loadSharedTopologyFromConfigStore(ctx); ok {
		isNewer := docPtr == nil ||
			sharedDoc.Revision > docPtr.Revision ||
			(sharedDoc.Revision == docPtr.Revision && sharedDoc.ConfiguredAt > docPtr.ConfiguredAt)
		if isNewer {
			docPtr = sharedDoc
			// Best-effort mirror to local topology.json so restarts stay consistent too.
			_ = r.topoStore.Save(ctx, *sharedDoc)
		}
	}
	if docPtr == nil {
		return nil
	}
	nextDoc := docPtr.Clone()
	if err := nextDoc.Validate(); err != nil {
		return err
	}

	r.mu.RLock()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	activeKinds := map[storage.StoreKind]bool{}
	for _, f := range r.drivers {
		activeKinds[f.Meta().Kind] = true
	}
	for _, d := range descs {
		for _, k := range d.Needs {
			activeKinds[k] = true
		}
	}
	prevPubSubID := r.activePubSub
	r.mu.RUnlock()

	neededIDs := r.referencedStoreIDs(nextDoc, descs)
	newlyOpened := make([]string, 0)
	for _, id := range neededIDs {
		spec := nextDoc.Stores[id]
		if !activeKinds[spec.Kind] {
			continue
		}
		r.mu.RLock()
		_, exists := r.opened[id]
		r.mu.RUnlock()
		if exists {
			continue
		}
		opened, openErr := r.openOne(ctx, id, spec, nextDoc.SigningSecret)
		if openErr != nil {
			r.closeMany(context.Background(), newlyOpened)
			return fmt.Errorf("reload open store %q: %w", id, openErr)
		}
		r.mu.Lock()
		r.opened[id] = opened
		r.health[id] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: opened.EngineVersion,
			CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		r.mu.Unlock()
		newlyOpened = append(newlyOpened, id)
	}

	// Ensure newly bound target datastores have schemas ready before swapping peer handles.
	var reloadPrep []boundDescriptor
	for _, desc := range descs {
		if !slices.Contains(desc.Needs, storage.KindDatastore) {
			continue
		}
		targetID, _, _ := nextDoc.ResolveStoreID(desc.OwnerID, desc.DefaultRole, storage.KindDatastore)
		if !slices.Contains(newlyOpened, targetID) {
			continue
		}
		r.mu.RLock()
		target, okStore := r.opened[targetID]
		r.mu.RUnlock()
		if okStore && target.Datastore != nil {
			reloadPrep = append(reloadPrep, boundDescriptor{desc, targetID, target.Datastore})
		}
	}
	if len(reloadPrep) > 0 {
		if err := prepareBindings(ctx, reloadPrep); err != nil {
			r.closeMany(context.Background(), newlyOpened)
			return fmt.Errorf("reload prepare bindings: %w", err)
		}
	}

	settings := r.CurrentRuntimeSettings(ctx)
	cacheGrace := time.Duration(settings.Mobility.CacheDrainGraceSeconds) * time.Second

	var switchCBs []func()
	var oldBroker, newBroker realtime.Broker
	var oldPubSubStore *storage.OpenedStore
	nextPubSubID := nextDoc.Roles.Get(storage.RolePubSub)

	r.mu.Lock()
	prevDoc := r.doc
	r.doc = nextDoc
	switchCBs = append(switchCBs, r.refreshDSHandlesLocked()...)
	r.refreshBlobHandlesLocked()
	drainingByOwner := map[string]drainingCacheRef{}
	keepDrainingCache := map[string]bool{}
	var drainUntilNano int64
	if cacheGrace > 0 {
		drainUntilNano = time.Now().Add(cacheGrace).UnixNano()
		cacheOwners := make([]string, 0, len(r.cacheHandles)+1)
		cacheOwners = append(cacheOwners, "")
		for ownerID := range r.cacheHandles {
			if ownerID != "" {
				cacheOwners = append(cacheOwners, ownerID)
			}
		}
		for _, ownerID := range cacheOwners {
			oldID, _, _ := prevDoc.ResolveStoreID(ownerID, storage.RoleCache, storage.KindCache)
			newID, _, _ := nextDoc.ResolveStoreID(ownerID, storage.RoleCache, storage.KindCache)
			if oldID != "" && oldID != newID {
				if oldOpened, ok := r.opened[oldID]; ok && oldOpened.Cache != nil {
					drainingByOwner[ownerID] = drainingCacheRef{storeID: oldID, store: oldOpened.Cache}
					keepDrainingCache[oldID] = true
				}
			}
		}
	}
	r.refreshCacheHandlesLocked(drainingByOwner, drainUntilNano)

	if prevPubSubID != nextPubSubID {
		if prev, ok := r.opened[prevPubSubID]; ok {
			oldBroker = prev.PubSub
			if !slices.Contains(neededIDs, prevPubSubID) {
				cp := prev
				oldPubSubStore = &cp
				delete(r.opened, prevPubSubID)
				r.health[prevPubSubID] = storage.StoreHealth{State: "idle", Message: "not bound"}
			}
		}
		if next, ok := r.opened[nextPubSubID]; ok {
			newBroker = next.PubSub
		}
		r.activePubSub = nextPubSubID
	}

	var unreferenced []storage.OpenedStore
	for id, st := range r.opened {
		if !slices.Contains(neededIDs, id) {
			delete(r.opened, id)
			if keepDrainingCache[id] {
				r.scheduleDrainingCloseLocked(id, st, cacheGrace)
				continue
			}
			unreferenced = append(unreferenced, st)
			r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		}
	}
	r.mu.Unlock()

	if prevPubSubID != nextPubSubID {
		grace := time.Duration(r.CurrentRuntimeSettings(ctx).Mobility.PubSubBridgeSeconds) * time.Second
		if oldPubSubStore != nil && grace > 0 {
			r.mu.Lock()
			r.drainingStores[prevPubSubID] = &drainingStoreEntry{
				opened: *oldPubSubStore,
				until:  time.Now().Add(grace),
			}
			r.mu.Unlock()
		}
		r.brokerFacade.BeginBridge(ctx, oldBroker, newBroker, grace, func() {
			r.mu.Lock()
			delete(r.drainingStores, prevPubSubID)
			if _, stillOpen := r.opened[prevPubSubID]; !stillOpen {
				r.health[prevPubSubID] = storage.StoreHealth{State: "idle", Message: "not bound"}
			}
			r.mu.Unlock()
			if oldPubSubStore != nil && oldPubSubStore.Close != nil {
				// Best-effort close of bridged pubsub store after reload grace period.
				_ = oldPubSubStore.Close(context.Background())
			}
		})
	}
	runSwitchCallbacks(switchCBs)
	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort close of unreferenced store after cluster topology reload.
			_ = st.Close(ctx)
		}
	}
	return nil
}

func datastoreGroupMemberIDs(grp storage.DatastoreGroupSpec) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(grp.PrimaryStoreID)
	for _, id := range grp.ReadReplicaStoreIDs {
		add(id)
	}
	add(grp.StandbyStoreID)
	return out
}

// UpsertDatastoreGroup creates or updates a datastore read-replica/standby group and hot-swaps live handles.
func (r *Registry) UpsertDatastoreGroup(ctx context.Context, groupID string, spec storage.DatastoreGroupSpec) (storage.TopologySnapshot, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	groupID = strings.TrimSpace(groupID)
	if !storage.ValidStoreID(groupID) {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrInvalidStoreID, groupID)
	}
	if spec.ReadPreference == "" {
		spec.ReadPreference = "primary"
	}

	r.mu.RLock()
	nextDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	if nextDoc.DatastoreGroups == nil {
		nextDoc.DatastoreGroups = make(map[string]storage.DatastoreGroupSpec)
	}
	nextDoc.DatastoreGroups[groupID] = spec.Clone()
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return storage.TopologySnapshot{}, err
	}

	for _, mid := range datastoreGroupMemberIDs(spec) {
		pr := r.ProbeStore(ctx, mid, nextDoc.Stores[mid])
		if !pr.OK {
			return storage.TopologySnapshot{}, fmt.Errorf("datastore group member %q probe failed (%s): %s", mid, pr.Code, pr.Message)
		}
	}

	neededIDs := r.referencedStoreIDs(nextDoc, descs)
	newlyOpened := make([]string, 0)
	for _, id := range neededIDs {
		stSpec := nextDoc.Stores[id]
		if stSpec.Kind != storage.KindDatastore {
			continue
		}
		r.mu.RLock()
		_, exists := r.opened[id]
		r.mu.RUnlock()
		if exists {
			continue
		}
		opened, err := r.openOne(ctx, id, stSpec, nextDoc.SigningSecret)
		if err != nil {
			r.closeMany(context.Background(), newlyOpened)
			return storage.TopologySnapshot{}, fmt.Errorf("open datastore group member %q: %w", id, err)
		}
		r.mu.Lock()
		r.opened[id] = opened
		r.health[id] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: opened.EngineVersion,
			CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		r.mu.Unlock()
		newlyOpened = append(newlyOpened, id)
	}

	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		r.closeMany(context.Background(), newlyOpened)
		return storage.TopologySnapshot{}, err
	}

	r.mu.Lock()
	r.doc = nextDoc
	switchCBs := r.refreshDSHandlesLocked()
	var unreferenced []storage.OpenedStore
	for id, st := range r.opened {
		if !slices.Contains(neededIDs, id) {
			unreferenced = append(unreferenced, st)
			delete(r.opened, id)
			r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		}
	}
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	runSwitchCallbacks(switchCBs)
	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort close of unreferenced datastore member after group update.
			_ = st.Close(ctx)
		}
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.datastore_group.updated",
			"instanceId": r.instanceID,
			"groupId":    groupID,
			"revision":   nextDoc.Revision,
			"at":         nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return r.Snapshot(ctx)
}

// DeleteDatastoreGroup removes an unreferenced DatastoreGroup from topology.
func (r *Registry) DeleteDatastoreGroup(ctx context.Context, groupID string) (storage.TopologySnapshot, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	groupID = strings.TrimSpace(groupID)
	r.mu.RLock()
	nextDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	if _, ok := nextDoc.DatastoreGroups[groupID]; !ok {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrDatastoreGroupNotFound, groupID)
	}
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs} {
		if nextDoc.Roles.Get(role) == groupID {
			return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrDatastoreGroupInUse, groupID)
		}
	}
	for _, b := range nextDoc.Bindings {
		if strings.TrimSpace(b.Datastore) == groupID {
			return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrDatastoreGroupInUse, groupID)
		}
	}

	delete(nextDoc.DatastoreGroups, groupID)
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return storage.TopologySnapshot{}, err
	}
	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		return storage.TopologySnapshot{}, err
	}

	neededIDs := r.referencedStoreIDs(nextDoc, descs)
	r.mu.Lock()
	r.doc = nextDoc
	switchCBs := r.refreshDSHandlesLocked()
	var unreferenced []storage.OpenedStore
	for id, st := range r.opened {
		if !slices.Contains(neededIDs, id) {
			unreferenced = append(unreferenced, st)
			delete(r.opened, id)
			r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		}
	}
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	runSwitchCallbacks(switchCBs)
	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort close of unreferenced datastore store after group deletion.
			_ = st.Close(ctx)
		}
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.datastore_group.deleted",
			"instanceId": r.instanceID,
			"groupId":    groupID,
			"revision":   nextDoc.Revision,
			"at":         nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return r.Snapshot(ctx)
}

// PromoteDatastoreStandby promotes the configured standby store of a DatastoreGroup to primary,
// bumping Revision, mirroring to config store, and broadcasting storage:topology-changed.
func (r *Registry) PromoteDatastoreStandby(ctx context.Context, groupID string) (storage.TopologySnapshot, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	groupID = strings.TrimSpace(groupID)
	r.mu.RLock()
	nextDoc := r.doc.Clone()
	r.mu.RUnlock()

	grp, ok := nextDoc.DatastoreGroups[groupID]
	if !ok {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrDatastoreGroupNotFound, groupID)
	}
	standbyID := strings.TrimSpace(grp.StandbyStoreID)
	if standbyID == "" {
		return storage.TopologySnapshot{}, fmt.Errorf("%w: %q", ErrNoStandbyConfigured, groupID)
	}
	pr := r.ProbeStore(ctx, standbyID, nextDoc.Stores[standbyID])
	if !pr.OK {
		return storage.TopologySnapshot{}, fmt.Errorf("standby store %q probe failed (%s): %s", standbyID, pr.Code, pr.Message)
	}

	oldPrimary := strings.TrimSpace(grp.PrimaryStoreID)
	grp.PrimaryStoreID = standbyID
	grp.StandbyStoreID = oldPrimary
	nextDoc.DatastoreGroups[groupID] = grp
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return storage.TopologySnapshot{}, err
	}

	r.mu.RLock()
	_, alreadyOpen := r.opened[standbyID]
	r.mu.RUnlock()
	if !alreadyOpen {
		opened, err := r.openOne(ctx, standbyID, nextDoc.Stores[standbyID], nextDoc.SigningSecret)
		if err != nil {
			return storage.TopologySnapshot{}, fmt.Errorf("open promoted standby %q: %w", standbyID, err)
		}
		r.mu.Lock()
		r.opened[standbyID] = opened
		r.health[standbyID] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: opened.EngineVersion,
			CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		r.mu.Unlock()
	}

	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		return storage.TopologySnapshot{}, err
	}

	r.mu.Lock()
	r.doc = nextDoc
	switchCBs := r.refreshDSHandlesLocked()
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	runSwitchCallbacks(switchCBs)
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":          "storage.datastore_group.promoted",
			"instanceId":     r.instanceID,
			"groupId":        groupID,
			"newPrimaryId":   standbyID,
			"priorPrimaryId": oldPrimary,
			"revision":       nextDoc.Revision,
			"at":             nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return r.Snapshot(ctx)
}

func blobGroupMemberIDs(grp storage.BlobGroupSpec) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(grp.PrimaryStoreID)
	for _, id := range grp.ReplicaStoreIDs {
		add(id)
	}
	for _, id := range grp.FallbackStoreIDs {
		add(id)
	}
	return out
}
