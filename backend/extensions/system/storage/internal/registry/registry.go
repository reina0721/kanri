package registry

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

var (
	ErrUnknownDriver  = errors.New("storage: unknown driver")
	ErrStoreNotFound  = errors.New("storage: store not found")
	ErrStoreInUse     = errors.New("storage: store is currently bound by a role or domain")
	ErrLockedKey      = errors.New("storage: key is locked by localKeys")
	ErrInvalidStoreID = errors.New("storage: invalid store id")
)

// DriverCollection gathers DriverFactory contributions prior to Registry.Init.
type DriverCollection struct {
	mu     sync.Mutex
	frozen bool
	items  map[string]storage.DriverFactory
}

func driverKey(kind storage.StoreKind, driver string) string {
	return string(kind) + ":" + strings.ToLower(strings.TrimSpace(driver))
}

func (c *DriverCollection) Identity(f storage.DriverFactory) string {
	if f == nil {
		return ""
	}
	m := f.Meta()
	if slot := strings.TrimSpace(m.SlotID); slot != "" {
		return slot
	}
	return driverKey(m.Kind, m.Driver)
}

func (c *DriverCollection) AddDriver(f storage.DriverFactory) error {
	return c.Add(f)
}

func (c *DriverCollection) Add(f storage.DriverFactory) error {
	if f == nil {
		return errors.New("nil driver factory")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen {
		return errors.New("driver collection already frozen")
	}
	if c.items == nil {
		c.items = map[string]storage.DriverFactory{}
	}
	m := f.Meta()
	key := driverKey(m.Kind, m.Driver)
	if key == "" || m.Kind == "" || strings.TrimSpace(m.Driver) == "" {
		return errors.New("driver factory returned empty kind/driver")
	}
	c.items[key] = f
	return nil
}

func (c *DriverCollection) Freeze() map[string]storage.DriverFactory {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frozen = true
	out := make(map[string]storage.DriverFactory, len(c.items))
	for k, v := range c.items {
		out[k] = v
	}
	return out
}

// DescriptorCollection gathers DomainDescriptor contributions prior to Registry.Init.
type DescriptorCollection struct {
	mu     sync.Mutex
	frozen bool
	items  map[string]storage.DomainDescriptor
}

func (c *DescriptorCollection) Add(d storage.DomainDescriptor) error {
	if strings.TrimSpace(d.OwnerID) == "" {
		return errors.New("domain descriptor requires OwnerID")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen {
		return errors.New("descriptor collection already frozen")
	}
	if c.items == nil {
		c.items = map[string]storage.DomainDescriptor{}
	}
	c.items[d.OwnerID] = d
	return nil
}

func (c *DescriptorCollection) Freeze() []storage.DomainDescriptor {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frozen = true
	out := make([]storage.DomainDescriptor, 0, len(c.items))
	for _, d := range c.items {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b storage.DomainDescriptor) int {
		if a.Order != b.Order {
			return cmp.Compare(a.Order, b.Order)
		}
		return cmp.Compare(a.OwnerID, b.OwnerID)
	})
	return out
}

// DriverCatalog implements storage.DriverCatalog over a DriverCollection.
type DriverCatalog struct {
	col *DriverCollection
}

func NewDriverCatalog(col *DriverCollection) *DriverCatalog {
	return &DriverCatalog{col: col}
}

func (c *DriverCatalog) Drivers() []storage.DriverMeta {
	c.col.mu.Lock()
	defer c.col.mu.Unlock()
	out := make([]storage.DriverMeta, 0, len(c.col.items))
	for _, f := range c.col.items {
		out = append(out, f.Meta())
	}
	slices.SortFunc(out, func(a, b storage.DriverMeta) int {
		if a.Kind != b.Kind {
			return cmp.Compare(a.Kind, b.Kind)
		}
		return cmp.Compare(a.Driver, b.Driver)
	})
	return out
}

func (c *DriverCatalog) Lookup(kind storage.StoreKind, driver string) (storage.DriverFactory, bool) {
	c.col.mu.Lock()
	defer c.col.mu.Unlock()
	f, ok := c.col.items[driverKey(kind, driver)]
	return f, ok
}

func (c *DriverCatalog) Probe(ctx context.Context, spec storage.StoreSpec, opts storage.OpenOptions) storage.ProbeResult {
	f, ok := c.Lookup(spec.Kind, spec.Driver)
	if !ok {
		return storage.ProbeResult{OK: false, Code: "storage.unknown_driver", Message: fmt.Sprintf("unknown driver %s/%s", spec.Kind, spec.Driver)}
	}
	return f.Probe(ctx, spec, opts)
}

type drainingStoreEntry struct {
	opened storage.OpenedStore
	timer  *time.Timer
	until  time.Time
}

type drainingCacheRef struct {
	storeID string
	store   cache.RemoteStore
}

// Registry is the runtime multi-store coordinator implementing TopologyManager and providing
// atomic routers for datastores, caches, blobs, and pub/sub brokers.
type Registry struct {
	topoStore storage.TopologyStore
	http      *http.Client
	drvCol    *DriverCollection
	catalog   storage.DriverCatalog
	descCol   *DescriptorCollection
	observer  telemetry.Observer

	mutMu              sync.Mutex
	mu                 sync.RWMutex
	settingsProviders  *SettingsProviders
	drivers            map[string]storage.DriverFactory
	descriptors        []storage.DomainDescriptor
	descByOwner        map[string]storage.DomainDescriptor
	doc                storage.TopologyDocument
	dataDir            string
	configPath         string
	opened             map[string]storage.OpenedStore
	drainingStores     map[string]*drainingStoreEntry
	health             map[string]storage.StoreHealth
	lifecycleOverrides map[string]storage.LifecycleState
	dsHandles          map[string]*dsHandle
	blobHandles        map[string]*blobHandle
	cacheHandles       map[string]*cacheHandle
	quiescing          bool
	instanceID         string
	activePubSub       string
	brokerFacade       *defaultBrokerFacade
}

var (
	_ storage.TopologyManager       = (*Registry)(nil)
	_ storage.BlobGroupManager      = (*Registry)(nil)
	_ storage.DatastoreGroupManager = (*Registry)(nil)
	_ storage.MobilityCoordinator   = (*Registry)(nil)
)

func New(topoStore storage.TopologyStore, httpClient *http.Client, drivers *DriverCollection, descriptors *DescriptorCollection) *Registry {
	return NewWithCatalog(topoStore, httpClient, NewDriverCatalog(drivers), descriptors)
}

// SetObserver attaches an optional telemetry.Observer to record datastore RTT samples.
func (r *Registry) SetObserver(obs telemetry.Observer) {
	if r != nil {
		r.observer = obs
	}
}

func NewWithCatalog(topoStore storage.TopologyStore, httpClient *http.Client, catalog storage.DriverCatalog, descriptors *DescriptorCollection) *Registry {
	var idBuf [8]byte
	// Best-effort random instance ID for cluster broadcast self-filtering.
	_, _ = rand.Read(idBuf[:])
	reg := &Registry{
		topoStore:          topoStore,
		http:               httpClient,
		catalog:            catalog,
		descCol:            descriptors,
		descByOwner:        map[string]storage.DomainDescriptor{},
		opened:             map[string]storage.OpenedStore{},
		drainingStores:     map[string]*drainingStoreEntry{},
		health:             map[string]storage.StoreHealth{},
		lifecycleOverrides: map[string]storage.LifecycleState{},
		dsHandles:          map[string]*dsHandle{},
		blobHandles:        map[string]*blobHandle{},
		cacheHandles:       map[string]*cacheHandle{},
		instanceID:         hex.EncodeToString(idBuf[:]),
	}
	reg.brokerFacade = newDefaultBrokerFacade(reg)
	return reg
}

func (r *Registry) Init(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
	drivers := map[string]storage.DriverFactory{}
	if r.catalog != nil {
		for _, meta := range r.catalog.Drivers() {
			if f, ok := r.catalog.Lookup(meta.Kind, meta.Driver); ok {
				drivers[driverKey(meta.Kind, meta.Driver)] = f
			}
		}
	} else if r.drvCol != nil {
		drivers = r.drvCol.Freeze()
	}
	descs := r.descCol.Freeze()

	dataDir, err := r.topoStore.DataDir(ctx)
	if err != nil {
		return err
	}
	configPath, err := r.topoStore.ConfigPath(ctx)
	if err != nil {
		return err
	}
	docPtr, err := r.topoStore.Load(ctx)
	if err != nil {
		return err
	}
	var doc storage.TopologyDocument
	if docPtr == nil {
		doc, err = r.topoStore.DefaultTopology(ctx)
		if err != nil {
			return err
		}
	} else {
		doc = docPtr.Clone()
	}
	if err := doc.Validate(); err != nil {
		return fmt.Errorf("invalid storage topology: %w", err)
	}

	r.mu.Lock()
	r.drivers = drivers
	r.descriptors = descs
	r.descByOwner = make(map[string]storage.DomainDescriptor, len(descs))
	for _, d := range descs {
		r.descByOwner[d.OwnerID] = d
		if _, exists := r.dsHandles[d.OwnerID]; !exists {
			r.dsHandles[d.OwnerID] = newDSHandle(d.OwnerID)
		}
	}
	r.dataDir = dataDir
	r.configPath = configPath
	r.doc = doc
	r.activePubSub = doc.Roles.Get(storage.RolePubSub)
	r.mu.Unlock()

	// Open all referenced stores whose kind is active in this profile (either at least
	// one driver of that kind is registered, or a selected domain descriptor needs it).
	activeKinds := map[storage.StoreKind]bool{}
	for _, f := range drivers {
		activeKinds[f.Meta().Kind] = true
	}
	for _, d := range descs {
		for _, k := range d.Needs {
			activeKinds[k] = true
		}
	}

	referenced := r.referencedStoreIDs(doc, descs)
	toOpen := make([]string, 0, len(referenced))
	for _, storeID := range referenced {
		spec := doc.Stores[storeID]
		if !activeKinds[spec.Kind] {
			continue
		}
		toOpen = append(toOpen, storeID)
	}
	type openOutcome struct {
		storeID string
		spec    storage.StoreSpec
		opened  storage.OpenedStore
		err     error
	}
	outcomes := make([]openOutcome, len(toOpen))
	var openWG sync.WaitGroup
	for i, storeID := range toOpen {
		spec := doc.Stores[storeID]
		openWG.Add(1)
		go func(idx int, id string, sp storage.StoreSpec) {
			defer openWG.Done()
			opened, err := r.openOne(ctx, id, sp, doc.SigningSecret)
			outcomes[idx] = openOutcome{storeID: id, spec: sp, opened: opened, err: err}
		}(i, storeID, spec)
	}
	openWG.Wait()

	var firstOpenErr error
	openedOrder := make([]string, 0, len(outcomes))
	nowStr := time.Now().UTC().Format(time.RFC3339)
	for _, out := range outcomes {
		if out.err != nil {
			if firstOpenErr == nil {
				firstOpenErr = fmt.Errorf("open store %q (%s/%s): %w", out.storeID, out.spec.Kind, out.spec.Driver, out.err)
			}
			continue
		}
		r.mu.Lock()
		r.opened[out.storeID] = out.opened
		r.health[out.storeID] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: out.opened.EngineVersion,
			CheckedAt:     nowStr,
		}
		r.mu.Unlock()
		openedOrder = append(openedOrder, out.storeID)
	}
	if firstOpenErr != nil {
		r.closeMany(context.Background(), openedOrder)
		return firstOpenErr
	}

	// Register lifecycle cleanup before preparing schemas so partial init failures also drain cleanly.
	if err := res.Defer("storage registry", func(closeCtx context.Context) error {
		return r.closeAll(closeCtx)
	}); err != nil {
		return errors.Join(err, r.closeAll(context.Background()))
	}

	// Converge with a newer shared topology snapshot mirrored in the config datastore, if present.
	if sharedDoc, ok := r.loadSharedTopologyFromConfigStore(ctx); ok {
		isNewer := sharedDoc.Revision > doc.Revision ||
			(sharedDoc.Revision == doc.Revision && sharedDoc.ConfiguredAt > doc.ConfiguredAt)
		if isNewer {
			doc = sharedDoc.Clone()
			// Best-effort mirror to local topology.json so restarts stay consistent.
			_ = r.topoStore.Save(ctx, doc)
			r.mu.Lock()
			r.doc = doc
			r.activePubSub = doc.Roles.Get(storage.RolePubSub)
			r.mu.Unlock()
			for _, id := range r.referencedStoreIDs(doc, descs) {
				spec := doc.Stores[id]
				if !activeKinds[spec.Kind] {
					continue
				}
				r.mu.RLock()
				_, alreadyOpen := r.opened[id]
				r.mu.RUnlock()
				if alreadyOpen {
					continue
				}
				if opened, oErr := r.openOne(ctx, id, spec, doc.SigningSecret); oErr == nil {
					r.mu.Lock()
					r.opened[id] = opened
					r.health[id] = storage.StoreHealth{
						State:         "ready",
						Message:       "connected",
						EngineVersion: opened.EngineVersion,
						CheckedAt:     time.Now().UTC().Format(time.RFC3339),
					}
					r.mu.Unlock()
				}
			}
		}
	}

	var bindings []boundDescriptor
	for _, desc := range descs {
		if !slices.Contains(desc.Needs, storage.KindDatastore) {
			continue
		}
		storeRef, _, _ := doc.ResolveStoreID(desc.OwnerID, desc.DefaultRole, storage.KindDatastore)
		primaryID := doc.ResolvePrimaryDatastoreStoreID(storeRef)
		r.mu.RLock()
		opened, ok := r.opened[primaryID]
		r.mu.RUnlock()
		if !ok || opened.Datastore == nil {
			return fmt.Errorf("owner %q resolved to missing datastore %q", desc.OwnerID, storeRef)
		}
		bindings = append(bindings, boundDescriptor{desc, primaryID, opened.Datastore})
	}
	if err := prepareBindings(ctx, bindings); err != nil {
		return err
	}
	r.mu.Lock()
	initSwitchCBs := r.refreshDSHandlesLocked()
	// Also populate any handles requested via Router.For(ownerID) before Init that weren't in descriptors.
	for ownerID, h := range r.dsHandles {
		if h.StoreID() != "" {
			continue
		}
		if slot := r.buildDatastoreSlotLocked(ownerID); slot != nil {
			initSwitchCBs = append(initSwitchCBs, h.swapSlot(slot)...)
		}
	}
	r.refreshBlobHandlesLocked()
	r.refreshCacheHandlesLocked(nil, 0)
	r.mu.Unlock()
	runSwitchCallbacks(initSwitchCBs)
	return nil
}

func (r *Registry) Start(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
	if r.brokerFacade == nil || !r.brokerFacade.Active() {
		return nil
	}
	unsub, err := r.brokerFacade.Subscribe(ctx, "storage:topology-changed", func(_ context.Context, payload []byte) {
		var msg struct {
			InstanceID string `json:"instanceId"`
		}
		if json.Unmarshal(payload, &msg) == nil && msg.InstanceID != "" && msg.InstanceID == r.instanceID {
			return
		}
		reloadCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		// Best-effort hot reload on peer cluster replicas after topology broadcast.
		_ = r.ReloadFromTopologyStore(reloadCtx)
	})
	if err != nil {
		return nil // Non-fatal if pubsub is not configured in this profile.
	}
	return res.Defer("storage topology cluster sync", func(context.Context) error {
		unsub()
		return nil
	})
}

func (r *Registry) Quiesce(_ context.Context) error {
	r.mu.Lock()
	r.quiescing = true
	r.mu.Unlock()
	return nil
}

func (r *Registry) closeAll(ctx context.Context) error {
	if r.brokerFacade != nil {
		r.brokerFacade.endBridgeNow()
	}
	r.mu.Lock()
	ids := make([]string, 0, len(r.opened))
	for id := range r.opened {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// Clear handles first so callers get ErrUnavailable rather than racing with closing pools.
	for _, h := range r.dsHandles {
		h.slot.Store(nil)
	}
	for _, h := range r.blobHandles {
		h.slot.Store(nil)
	}
	for _, h := range r.cacheHandles {
		h.slot.Store(nil)
	}
	toClose := make([]storage.OpenedStore, 0, len(ids)+len(r.drainingStores))
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		toClose = append(toClose, r.opened[id])
		delete(r.opened, id)
	}
	for id, dr := range r.drainingStores {
		if dr.timer != nil {
			dr.timer.Stop()
		}
		toClose = append(toClose, dr.opened)
		delete(r.drainingStores, id)
	}
	r.mu.Unlock()

	var joined error
	for _, st := range toClose {
		if st.Close != nil {
			joined = errors.Join(joined, st.Close(ctx))
		}
	}
	return joined
}

func (r *Registry) closeMany(ctx context.Context, ids []string) {
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		r.mu.Lock()
		st, ok := r.opened[id]
		delete(r.opened, id)
		r.mu.Unlock()
		if ok && st.Close != nil {
			// Best-effort rollback teardown of partially opened stores; primary open error is returned.
			_ = st.Close(ctx)
		}
	}
}

func (r *Registry) openOptions(signingSecret string) storage.OpenOptions {
	r.mu.RLock()
	dir := r.dataDir
	client := r.http
	r.mu.RUnlock()
	return storage.OpenOptions{
		DataDir:       dir,
		SigningSecret: signingSecret,
		HTTPClient:    client,
	}
}

func (r *Registry) lookupDriver(kind storage.StoreKind, driver string) (storage.DriverFactory, error) {
	r.mu.RLock()
	f, ok := r.drivers[driverKey(kind, driver)]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s/%s", ErrUnknownDriver, kind, driver)
	}
	return f, nil
}

func (r *Registry) openOne(ctx context.Context, id string, spec storage.StoreSpec, signingSecret string) (storage.OpenedStore, error) {
	f, err := r.lookupDriver(spec.Kind, spec.Driver)
	if err != nil {
		return storage.OpenedStore{}, err
	}
	opened, err := f.Open(ctx, id, spec, r.openOptions(signingSecret))
	if err != nil {
		return storage.OpenedStore{}, err
	}
	if opened.Datastore != nil {
		opened.Datastore = wrapObservedStore(opened.Datastore, r.observer)
	}
	if opened.Blob != nil {
		opened.Blob = wrapObservedBlobStore(opened.Blob)
	}
	if opened.Cache != nil {
		opened.Cache = wrapObservedCacheStore(opened.Cache)
	}
	return opened, nil
}

func (r *Registry) referencedStoreIDs(doc storage.TopologyDocument, descs []storage.DomainDescriptor) []string {
	seen := map[string]bool{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if grp, isGroup := doc.ResolveBlobGroup(id); isGroup {
			for _, mid := range blobGroupMemberIDs(grp) {
				seen[mid] = true
			}
			return
		}
		if grp, isGroup := doc.ResolveDatastoreGroup(id); isGroup {
			for _, mid := range datastoreGroupMemberIDs(grp) {
				seen[mid] = true
			}
			return
		}
		seen[id] = true
	}
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub} {
		add(doc.Roles.Get(role))
	}
	for _, b := range doc.Bindings {
		add(b.Datastore)
		add(b.Cache)
		add(b.Blob)
		add(b.PubSub)
	}
	// Protect members of ALL declared BlobGroups and DatastoreGroups (even unbound ones)
	// so DeleteStore can never leave dangling group references.
	for _, grp := range doc.BlobGroups {
		for _, mid := range blobGroupMemberIDs(grp) {
			seen[mid] = true
		}
	}
	for _, grp := range doc.DatastoreGroups {
		for _, mid := range datastoreGroupMemberIDs(grp) {
			seen[mid] = true
		}
	}
	for _, d := range descs {
		for _, k := range d.Needs {
			id, _, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, k)
			add(id)
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func runSwitchCallbacks(cbs []func()) {
	for _, fn := range cbs {
		if fn != nil {
			fn()
		}
	}
}

func (r *Registry) handleFor(ownerID string) *dsHandle {
	r.mu.Lock()
	h, ok := r.dsHandles[ownerID]
	var switchCBs []func()
	if !ok {
		h = newDSHandle(ownerID)
		r.dsHandles[ownerID] = h
		// If already initialized, populate immediately.
		if len(r.opened) > 0 {
			if slot := r.buildDatastoreSlotLocked(ownerID); slot != nil {
				switchCBs = h.swapSlot(slot)
			}
		}
	}
	r.mu.Unlock()
	runSwitchCallbacks(switchCBs)
	return h
}

// CheckReadiness verifies every active datastore is responsive for /readyz.
func (r *Registry) CheckReadiness(ctx context.Context) error {
	r.mu.RLock()
	quiescing := r.quiescing
	stores := make([]storage.OpenedStore, 0, len(r.opened))
	for _, st := range r.opened {
		if st.Kind == storage.KindDatastore && st.Ping != nil {
			stores = append(stores, st)
		}
	}
	r.mu.RUnlock()
	if quiescing {
		return errors.New("storage registry quiescing")
	}
	if len(stores) == 0 {
		return datastore.ErrUnavailable
	}
	slices.SortFunc(stores, func(a, b storage.OpenedStore) int { return cmp.Compare(a.ID, b.ID) })
	errs := make([]error, len(stores))
	var probes sync.WaitGroup
	for i, st := range stores {
		probes.Go(func() {
			if err := st.Ping(ctx); err != nil {
				errs[i] = fmt.Errorf("store %q: %w", st.ID, err)
			}
		})
	}
	probes.Wait()
	return errors.Join(errs...)
}

// --- TopologyManager Implementation ---

func (r *Registry) Drivers() []storage.DriverMeta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]storage.DriverMeta, 0, len(r.drivers))
	for _, f := range r.drivers {
		out = append(out, f.Meta())
	}
	slices.SortFunc(out, func(a, b storage.DriverMeta) int {
		if a.Kind != b.Kind {
			return cmp.Compare(a.Kind, b.Kind)
		}
		return cmp.Compare(a.Driver, b.Driver)
	})
	return out
}

func (r *Registry) Snapshot(ctx context.Context) (storage.TopologySnapshot, error) {
	r.mu.RLock()
	doc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	configPath := r.configPath
	openedCopy := make(map[string]storage.OpenedStore, len(r.opened))
	for k, v := range r.opened {
		openedCopy[k] = v
	}
	r.mu.RUnlock()

	envOverrides := r.topoStore.EnvOverrides(ctx)

	// Refresh lightweight health snapshot for all opened stores concurrently.
	healthMap := make(map[string]storage.StoreHealth, len(doc.Stores))
	var healthMu sync.Mutex
	var pingWG sync.WaitGroup
	for id := range doc.Stores {
		st, isOpen := openedCopy[id]
		if !isOpen {
			healthMu.Lock()
			healthMap[id] = storage.StoreHealth{State: "idle", Message: "not bound to any active role or domain"}
			healthMu.Unlock()
			continue
		}
		pingWG.Add(1)
		go func(storeID string, opened storage.OpenedStore) {
			defer pingWG.Done()
			start := time.Now()
			pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			var err error
			if opened.Ping != nil {
				err = opened.Ping(pCtx)
			}
			cancel()
			latencyMs := time.Since(start).Milliseconds()
			if err == nil {
				if obs, ok := opened.Datastore.(latencyReporter); ok {
					if ewma := obs.EWMALatencyMs(); ewma > latencyMs {
						latencyMs = ewma
					}
				}
			}
			h := storage.StoreHealth{
				State:         "ready",
				Message:       "connected",
				LatencyMs:     latencyMs,
				EngineVersion: opened.EngineVersion,
				CheckedAt:     time.Now().UTC().Format(time.RFC3339),
			}
			if err != nil {
				h.State = "error"
				h.Message = err.Error()
			}
			healthMu.Lock()
			healthMap[storeID] = h
			healthMu.Unlock()
		}(id, st)
	}
	pingWG.Wait()

	roleUsage := map[string][]storage.Role{}
	allRoles := []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub}
	roleLocks := make(map[storage.Role]bool, len(allRoles))
	for _, role := range allRoles {
		roleLocks[role] = storage.IsKeyLocked(doc.LocalKeys, "roles."+string(role))
		if id := doc.Roles.Get(role); id != "" {
			if role == storage.RoleBlob {
				if grp, ok := doc.ResolveBlobGroup(id); ok {
					roleUsage[grp.PrimaryStoreID] = append(roleUsage[grp.PrimaryStoreID], role)
					continue
				}
			}
			if role == storage.RoleData || role == storage.RoleAudit || role == storage.RoleJobs {
				if grp, ok := doc.ResolveDatastoreGroup(id); ok {
					roleUsage[grp.PrimaryStoreID] = append(roleUsage[grp.PrimaryStoreID], role)
					continue
				}
			}
			roleUsage[id] = append(roleUsage[id], role)
		}
	}

	ownerUsage := map[string][]string{}
	domains := make([]storage.ResolvedDomainView, 0, len(descs))
	for _, d := range descs {
		eff := make(map[storage.StoreKind]string, len(d.Needs))
		ovr := make(map[storage.StoreKind]bool, len(d.Needs))
		for _, k := range d.Needs {
			sid, isOvr, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, k)
			eff[k] = sid
			ovr[k] = isOvr
			usageTarget := sid
			if k == storage.KindBlob {
				usageTarget = doc.ResolvePrimaryBlobStoreID(sid)
			} else if k == storage.KindDatastore {
				usageTarget = doc.ResolvePrimaryDatastoreStoreID(sid)
			}
			if usageTarget != "" && !slices.Contains(ownerUsage[usageTarget], d.OwnerID) {
				ownerUsage[usageTarget] = append(ownerUsage[usageTarget], d.OwnerID)
			}
		}
		mode, splitPartners := r.computeConsistency(doc, d)
		domains = append(domains, storage.ResolvedDomainView{
			OwnerID:         d.OwnerID,
			Group:           d.Group,
			DefaultRole:     d.DefaultRole,
			Needs:           append([]storage.StoreKind(nil), d.Needs...),
			Collections:     append([]string(nil), d.Collections...),
			TxPartners:      append([]string(nil), d.TxPartners...),
			Effective:       eff,
			Overridden:      ovr,
			Locked:          storage.IsKeyLocked(doc.LocalKeys, "bindings."+d.OwnerID),
			ConsistencyMode: mode,
			SplitPartners:   splitPartners,
		})
	}

	settings := r.CurrentRuntimeSettings(ctx)
	storeIDs := make([]string, 0, len(doc.Stores))
	for id := range doc.Stores {
		storeIDs = append(storeIDs, id)
	}
	sort.Strings(storeIDs)
	stores := make([]storage.RedactedStoreSpec, 0, len(storeIDs))
	r.mu.RLock()
	lifecycles := make(map[string]storage.LifecycleState, len(storeIDs))
	for _, id := range storeIDs {
		lifecycles[id] = r.deriveLifecycleLocked(doc, descs, id)
	}
	r.mu.RUnlock()
	for _, id := range storeIDs {
		spec := doc.Stores[id]
		stores = append(stores, r.redactStore(id, spec, doc.LocalKeys, roleUsage[id], ownerUsage[id], lifecycles[id], settings.Telemetry, healthMap[id]))
	}

	return storage.TopologySnapshot{
		Version:         doc.Version,
		ConfiguredAt:    doc.ConfiguredAt,
		ConfigPath:      configPath,
		LocalKeys:       append([]string{}, doc.LocalKeys...),
		EnvOverrides:    envOverrides,
		Roles:           doc.Roles,
		RoleLocks:       roleLocks,
		Stores:          stores,
		BlobGroups:      doc.BlobGroups,
		DatastoreGroups: doc.DatastoreGroups,
		Domains:         domains,
		Drivers:         r.Drivers(),
	}, nil
}

func (r *Registry) deriveLifecycleLocked(doc storage.TopologyDocument, descs []storage.DomainDescriptor, storeID string) storage.LifecycleState {
	if ovr, ok := r.lifecycleOverrides[storeID]; ok && ovr != "" {
		return ovr
	}
	if _, draining := r.drainingStores[storeID]; draining {
		return storage.LifecycleDraining
	}
	// Check active direct bindings & BlobGroup/DatastoreGroup primary references.
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub} {
		ref := doc.Roles.Get(role)
		if ref == storeID {
			return storage.LifecycleActive
		}
		if role == storage.RoleBlob {
			if grp, ok := doc.ResolveBlobGroup(ref); ok && grp.PrimaryStoreID == storeID {
				return storage.LifecycleActive
			}
		}
		if role == storage.RoleData || role == storage.RoleAudit || role == storage.RoleJobs {
			if grp, ok := doc.ResolveDatastoreGroup(ref); ok && grp.PrimaryStoreID == storeID {
				return storage.LifecycleActive
			}
		}
	}
	for _, b := range doc.Bindings {
		if b.Datastore == storeID || b.Cache == storeID || b.Blob == storeID || b.PubSub == storeID {
			return storage.LifecycleActive
		}
		if grp, ok := doc.ResolveBlobGroup(b.Blob); ok && grp.PrimaryStoreID == storeID {
			return storage.LifecycleActive
		}
		if grp, ok := doc.ResolveDatastoreGroup(b.Datastore); ok && grp.PrimaryStoreID == storeID {
			return storage.LifecycleActive
		}
	}
	for _, d := range descs {
		for _, k := range d.Needs {
			ref, _, _ := doc.ResolveStoreID(d.OwnerID, d.DefaultRole, k)
			if ref == storeID {
				return storage.LifecycleActive
			}
			if k == storage.KindBlob {
				if grp, ok := doc.ResolveBlobGroup(ref); ok && grp.PrimaryStoreID == storeID {
					return storage.LifecycleActive
				}
			}
			if k == storage.KindDatastore {
				if grp, ok := doc.ResolveDatastoreGroup(ref); ok && grp.PrimaryStoreID == storeID {
					return storage.LifecycleActive
				}
			}
		}
	}
	// Check active BlobGroup replica/fallback membership.
	referencedGroups := map[string]bool{}
	if ref := doc.Roles.Get(storage.RoleBlob); ref != "" {
		if _, ok := doc.ResolveBlobGroup(ref); ok {
			referencedGroups[ref] = true
		}
	}
	for _, b := range doc.Bindings {
		if b.Blob != "" {
			if _, ok := doc.ResolveBlobGroup(b.Blob); ok {
				referencedGroups[b.Blob] = true
			}
		}
	}
	for gid := range referencedGroups {
		grp := doc.BlobGroups[gid]
		if slices.Contains(grp.ReplicaStoreIDs, storeID) || slices.Contains(grp.FallbackStoreIDs, storeID) {
			return storage.LifecycleReplica
		}
	}
	// Check active DatastoreGroup readReplica/standby membership.
	referencedDSGroups := map[string]bool{}
	for _, role := range []storage.Role{storage.RoleData, storage.RoleAudit, storage.RoleJobs} {
		if ref := doc.Roles.Get(role); ref != "" {
			if _, ok := doc.ResolveDatastoreGroup(ref); ok {
				referencedDSGroups[ref] = true
			}
		}
	}
	for _, b := range doc.Bindings {
		if b.Datastore != "" {
			if _, ok := doc.ResolveDatastoreGroup(b.Datastore); ok {
				referencedDSGroups[b.Datastore] = true
			}
		}
	}
	for gid := range referencedDSGroups {
		grp := doc.DatastoreGroups[gid]
		if slices.Contains(grp.ReadReplicaStoreIDs, storeID) || strings.TrimSpace(grp.StandbyStoreID) == storeID {
			return storage.LifecycleReplica
		}
	}
	return storage.LifecycleIdle
}

func (r *Registry) redactStore(id string, spec storage.StoreSpec, localKeys []string, roles []storage.Role, owners []string, lifecycle storage.LifecycleState, telemetryDefaults storage.TelemetrySettings, health storage.StoreHealth) storage.RedactedStoreSpec {
	secretFields := r.secretFieldsFor(spec.Kind, spec.Driver)
	cleanCfg := make(map[string]any, len(spec.Config))
	hasSecrets := make(map[string]bool)
	for k, v := range spec.Config {
		if slices.Contains(secretFields, k) {
			if s, ok := v.(string); ok && s != "" {
				hasSecrets[k] = true
			}
			continue
		}
		cleanCfg[k] = v
	}
	locked := storage.IsKeyLocked(localKeys, "stores."+id)
	lockReason := ""
	if locked {
		lockReason = "locked by localKeys"
	}
	if lifecycle == "" {
		lifecycle = storage.LifecycleIdle
	}
	budget, warnPct, critPct := extractStoreBudget(spec, telemetryDefaults)
	return storage.RedactedStoreSpec{
		ID:               id,
		Kind:             spec.Kind,
		Driver:           spec.Driver,
		Label:            spec.Label,
		Config:           cleanCfg,
		HasSecrets:       hasSecrets,
		Locked:           locked,
		LockReason:       lockReason,
		UsedByRoles:      roles,
		UsedByOwners:     owners,
		Lifecycle:        lifecycle,
		BudgetBytes:      budget,
		WarnThresholdPct: warnPct,
		CritThresholdPct: critPct,
		Health:           health,
	}
}

func (r *Registry) secretFieldsFor(kind storage.StoreKind, driver string) []string {
	f, err := r.lookupDriver(kind, driver)
	if err != nil {
		return nil
	}
	return f.Meta().SecretFields
}

func (r *Registry) mergeStoreSecrets(storeID string, incoming storage.StoreSpec) storage.StoreSpec {
	merged := incoming.Clone()
	r.mu.RLock()
	existing, ok := r.doc.Stores[storeID]
	r.mu.RUnlock()
	if !ok || existing.Kind != incoming.Kind || existing.Driver != incoming.Driver {
		return merged
	}
	if merged.Config == nil {
		merged.Config = map[string]any{}
	}
	for _, sf := range r.secretFieldsFor(incoming.Kind, incoming.Driver) {
		val, _ := merged.Config[sf].(string)
		if val == "" {
			if prev, exists := existing.Config[sf]; exists {
				merged.Config[sf] = prev
			}
		}
	}
	return merged
}

func (r *Registry) ProbeStore(ctx context.Context, storeID string, spec storage.StoreSpec) storage.ProbeResult {
	f, err := r.lookupDriver(spec.Kind, spec.Driver)
	if err != nil {
		return storage.ProbeResult{OK: false, Code: "storage.unknown_driver", Message: err.Error()}
	}
	effective := spec
	if storeID != "" {
		effective = r.mergeStoreSecrets(storeID, spec)
	}
	r.mu.RLock()
	secret := r.doc.SigningSecret
	r.mu.RUnlock()
	return f.Probe(ctx, effective, r.openOptions(secret))
}

func (r *Registry) UpsertStore(ctx context.Context, storeID string, spec storage.StoreSpec) (storage.RedactedStoreSpec, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	storeID = strings.TrimSpace(storeID)
	if !storage.ValidStoreID(storeID) {
		return storage.RedactedStoreSpec{}, fmt.Errorf("%w: %q", ErrInvalidStoreID, storeID)
	}
	if !spec.Kind.Valid() {
		return storage.RedactedStoreSpec{}, fmt.Errorf("invalid store kind %q", spec.Kind)
	}
	f, err := r.lookupDriver(spec.Kind, spec.Driver)
	if err != nil {
		return storage.RedactedStoreSpec{}, err
	}

	r.mu.RLock()
	if storage.IsKeyLocked(r.doc.LocalKeys, "stores."+storeID) {
		r.mu.RUnlock()
		return storage.RedactedStoreSpec{}, fmt.Errorf("%w: stores.%s", ErrLockedKey, storeID)
	}
	nextDoc := r.doc.Clone()
	r.mu.RUnlock()

	effective := r.mergeStoreSecrets(storeID, spec)
	probe := f.Probe(ctx, effective, r.openOptions(nextDoc.SigningSecret))
	if !probe.OK {
		return storage.RedactedStoreSpec{}, fmt.Errorf("store probe failed (%s): %s", probe.Code, probe.Message)
	}

	nextDoc.Stores[storeID] = effective
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return storage.RedactedStoreSpec{}, err
	}

	// If this store is already actively referenced, open the replacement handle before saving.
	r.mu.RLock()
	_, wasOpen := r.opened[storeID]
	r.mu.RUnlock()
	var replacement *storage.OpenedStore
	if wasOpen {
		opened, err := r.openOne(ctx, storeID, effective, nextDoc.SigningSecret)
		if err != nil {
			return storage.RedactedStoreSpec{}, fmt.Errorf("re-open store %q: %w", storeID, err)
		}
		replacement = &opened
	}

	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		if replacement != nil && replacement.Close != nil {
			// Best-effort close of unused replacement store after topology save failed.
			_ = replacement.Close(context.Background())
		}
		return storage.RedactedStoreSpec{}, err
	}

	var (
		oldToClose    *storage.OpenedStore
		switchCBs     []func()
		pubsubSwapped bool
	)
	r.mu.Lock()
	r.doc = nextDoc
	if replacement != nil {
		if prev, ok := r.opened[storeID]; ok {
			p := prev
			oldToClose = &p
		}
		r.opened[storeID] = *replacement
		// Refresh any handles currently pointing to storeID.
		if replacement.Datastore != nil {
			for _, h := range r.dsHandles {
				if h.StoreID() == storeID {
					switchCBs = append(switchCBs, h.swap(storeID, replacement.Datastore)...)
				}
			}
		}
		if replacement.Kind == storage.KindBlob {
			r.refreshBlobHandlesLocked()
		}
		if replacement.Kind == storage.KindCache {
			r.refreshCacheHandlesLocked(nil, 0)
		}
		if replacement.Kind == storage.KindPubSub && (r.activePubSub == storeID || r.doc.Roles.Get(storage.RolePubSub) == storeID) {
			pubsubSwapped = true
			// Also collect all OnSwitch callbacks so domain L1 caches purge across the broker reconnection gap.
			for _, h := range r.dsHandles {
				h.mu.Lock()
				for _, fn := range h.callbacks {
					switchCBs = append(switchCBs, fn)
				}
				h.mu.Unlock()
			}
		}
	}
	health := storage.StoreHealth{
		State:         "idle",
		Message:       "verified; not yet bound",
		LatencyMs:     probe.LatencyMs,
		EngineVersion: probe.EngineVersion,
		CheckedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	if replacement != nil {
		health.State = "ready"
		health.Message = "connected"
	}
	r.health[storeID] = health
	localKeys := append([]string(nil), r.doc.LocalKeys...)
	lifecycle := r.deriveLifecycleLocked(r.doc, r.descriptors, storeID)
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	if pubsubSwapped {
		r.brokerFacade.ResubscribeAll(ctx)
	}
	runSwitchCallbacks(switchCBs)

	if oldToClose != nil && oldToClose.Close != nil {
		// Best-effort close of superseded store instance after live handles were swapped.
		_ = oldToClose.Close(context.Background())
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.store.updated",
			"instanceId": r.instanceID,
			"storeId":    storeID,
			"revision":   nextDoc.Revision,
			"at":         nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}

	return r.redactStore(storeID, effective, localKeys, nil, nil, lifecycle, r.CurrentRuntimeSettings(ctx).Telemetry, health), nil
}

func (r *Registry) DeleteStore(ctx context.Context, storeID string) error {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	storeID = strings.TrimSpace(storeID)
	r.mu.RLock()
	if _, ok := r.doc.Stores[storeID]; !ok {
		r.mu.RUnlock()
		return fmt.Errorf("%w: %q", ErrStoreNotFound, storeID)
	}
	if storage.IsKeyLocked(r.doc.LocalKeys, "stores."+storeID) {
		r.mu.RUnlock()
		return fmt.Errorf("%w: stores.%s", ErrLockedKey, storeID)
	}
	nextDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	if slices.Contains(r.referencedStoreIDs(nextDoc, descs), storeID) {
		return fmt.Errorf("%w: %q", ErrStoreInUse, storeID)
	}
	delete(nextDoc.Stores, storeID)
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
	if err := nextDoc.Validate(); err != nil {
		return err
	}
	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		return err
	}
	var toClose *storage.OpenedStore
	r.mu.Lock()
	r.doc = nextDoc
	if st, ok := r.opened[storeID]; ok {
		s := st
		toClose = &s
		delete(r.opened, storeID)
	}
	delete(r.health, storeID)
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()
	if toClose != nil && toClose.Close != nil {
		// Best-effort close of deleted store after topology save succeeded.
		_ = toClose.Close(ctx)
	}
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.store.deleted",
			"instanceId": r.instanceID,
			"storeId":    storeID,
			"revision":   nextDoc.Revision,
			"at":         nextDoc.ConfiguredAt,
		})
		// Best-effort cluster topology notice; local topology.json save already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}
	return nil
}

func (r *Registry) PreviewBindings(ctx context.Context, roles storage.RoleBindings, bindings map[string]storage.DomainBinding) (storage.BindingPreviewResult, error) {
	r.mu.RLock()
	curDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	nextDoc := curDoc.Clone()
	nextDoc.Roles = roles
	nextDoc.Bindings = cleanBindings(bindings)

	res := storage.BindingPreviewResult{Allowed: true}
	if err := nextDoc.Validate(); err != nil {
		res.Allowed = false
		res.BlockedReasons = append(res.BlockedReasons, err.Error())
		return res, nil
	}

	// Check role locks & restart requirements (only bootstrap RoleConfig requires restart;
	// RolePubSub switches live via bounded dual-publish + dedup bridge).
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub} {
		if curDoc.Roles.Get(role) != nextDoc.Roles.Get(role) {
			if storage.IsKeyLocked(curDoc.LocalKeys, "roles."+string(role)) {
				res.Allowed = false
				res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("roles.%s is locked by localKeys", role))
			}
			if role == storage.RoleConfig {
				res.RequiresRestart = true
			}
		}
	}

	// Collect all unique target stores and deduplicated collections across changed bindings
	// so each target store is probed and queried at most once (and concurrently across stores).
	type bindingDiff struct {
		desc       storage.DomainDescriptor
		kind       storage.StoreKind
		fromID     string
		toID       string
		beforeCons storage.ConsistencyMode
		afterCons  storage.ConsistencyMode
		afterSplit []string
		locked     bool
		lockReason string
	}
	var diffs []bindingDiff
	uniqueTargets := map[string]bool{}
	targetCollections := map[string]map[string]bool{}
	for _, d := range descs {
		beforeCons, _ := r.computeConsistency(curDoc, d)
		afterCons, afterSplit := r.computeConsistency(nextDoc, d)
		for _, k := range d.Needs {
			fromID, _, _ := curDoc.ResolveStoreID(d.OwnerID, d.DefaultRole, k)
			toID, _, _ := nextDoc.ResolveStoreID(d.OwnerID, d.DefaultRole, k)
			if fromID == toID {
				continue
			}
			locked := storage.IsKeyLocked(curDoc.LocalKeys, "bindings."+d.OwnerID)
			lockReason := ""
			if locked {
				lockReason = "locked by localKeys"
				res.Allowed = false
				res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("bindings.%s is locked by localKeys", d.OwnerID))
			}
			if k == storage.KindBlob {
				if grp, ok := nextDoc.ResolveBlobGroup(toID); ok {
					for _, mid := range blobGroupMemberIDs(grp) {
						uniqueTargets[mid] = true
					}
				} else {
					uniqueTargets[toID] = true
				}
			} else {
				uniqueTargets[toID] = true
			}
			if k == storage.KindDatastore && len(d.Collections) > 0 {
				if targetCollections[toID] == nil {
					targetCollections[toID] = map[string]bool{}
				}
				for _, col := range d.Collections {
					targetCollections[toID][col] = true
				}
			}
			diffs = append(diffs, bindingDiff{
				desc:       d,
				kind:       k,
				fromID:     fromID,
				toID:       toID,
				beforeCons: beforeCons,
				afterCons:  afterCons,
				afterSplit: afterSplit,
				locked:     locked,
				lockReason: lockReason,
			})
		}
	}

	// Probe each unique target store concurrently, then fetch collection stats once per reachable datastore.
	probed := make(map[string]storage.ProbeResult, len(uniqueTargets))
	statsByStore := make(map[string]map[string]datastore.CollectionStat, len(targetCollections))
	var probeMu sync.Mutex
	var probeWG sync.WaitGroup
	for toID := range uniqueTargets {
		probeWG.Add(1)
		go func(id string) {
			defer probeWG.Done()
			spec := nextDoc.Stores[id]
			pr := r.ProbeStore(ctx, id, spec)
			var colMap map[string]datastore.CollectionStat
			if pr.OK && len(targetCollections[id]) > 0 {
				cols := make([]string, 0, len(targetCollections[id]))
				for c := range targetCollections[id] {
					cols = append(cols, c)
				}
				sort.Strings(cols)
				if stats, err := r.inspectTargetStats(ctx, id, spec, nextDoc.SigningSecret, cols); err == nil {
					colMap = make(map[string]datastore.CollectionStat, len(stats))
					for _, st := range stats {
						colMap[st.Name] = st
					}
				}
			}
			probeMu.Lock()
			probed[id] = pr
			if colMap != nil {
				statsByStore[id] = colMap
			}
			probeMu.Unlock()
		}(toID)
	}
	probeWG.Wait()

	for _, diff := range diffs {
		probeTarget := diff.toID
		if diff.kind == storage.KindBlob {
			probeTarget = nextDoc.ResolvePrimaryBlobStoreID(diff.toID)
		}
		pr := probed[probeTarget]
		if !pr.OK {
			res.Allowed = false
			res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("target store %q probe failed: %s", probeTarget, pr.Message))
		}
		if diff.kind == storage.KindBlob {
			if grp, ok := nextDoc.ResolveBlobGroup(diff.toID); ok {
				for _, mid := range blobGroupMemberIDs(grp) {
					if mpr := probed[mid]; !mpr.OK {
						res.Allowed = false
						res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("blob group %q member %q probe failed: %s", diff.toID, mid, mpr.Message))
					}
				}
			}
		}
		impact := storage.BindingChangeImpact{
			OwnerID:           diff.desc.OwnerID,
			Kind:              diff.kind,
			FromStoreID:       diff.fromID,
			ToStoreID:         diff.toID,
			TargetProbe:       pr,
			ConsistencyBefore: diff.beforeCons,
			ConsistencyAfter:  diff.afterCons,
			SplitPartners:     diff.afterSplit,
			RequiresRestart:   diff.desc.DefaultRole == storage.RoleConfig,
			Locked:            diff.locked,
			LockReason:        diff.lockReason,
		}
		if impact.RequiresRestart {
			res.RequiresRestart = true
		}
		if diff.kind == storage.KindDatastore && pr.OK && len(diff.desc.Collections) > 0 {
			if colMap, ok := statsByStore[diff.toID]; ok {
				stats := make([]datastore.CollectionStat, 0, len(diff.desc.Collections))
				for _, colName := range diff.desc.Collections {
					if st, found := colMap[colName]; found {
						stats = append(stats, st)
						if st.EstimatedCount > 0 {
							impact.TargetHasData = true
						}
					}
				}
				impact.TargetCollections = stats
			}
		}
		res.Impacts = append(res.Impacts, impact)
	}
	return res, nil
}

func (r *Registry) inspectTargetStats(ctx context.Context, storeID string, spec storage.StoreSpec, secret string, collections []string) ([]datastore.CollectionStat, error) {
	r.mu.RLock()
	opened, isOpen := r.opened[storeID]
	r.mu.RUnlock()
	if isOpen && opened.Datastore != nil {
		return opened.Datastore.CollectionStats(ctx, collections)
	}
	tmp, err := r.openOne(ctx, storeID, spec, secret)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tmp.Close != nil {
			// Best-effort teardown of ephemeral preview store after collection stats were read.
			_ = tmp.Close(context.Background())
		}
	}()
	if tmp.Datastore == nil {
		return nil, nil
	}
	return tmp.Datastore.CollectionStats(ctx, collections)
}

func (r *Registry) ApplyBindings(ctx context.Context, roles storage.RoleBindings, bindings map[string]storage.DomainBinding) (storage.BindingApplyResult, error) {
	r.mutMu.Lock()
	defer r.mutMu.Unlock()

	preview, err := r.PreviewBindings(ctx, roles, bindings)
	if err != nil {
		return storage.BindingApplyResult{}, err
	}
	if !preview.Allowed {
		return storage.BindingApplyResult{}, fmt.Errorf("binding change blocked: %s", strings.Join(preview.BlockedReasons, "; "))
	}

	r.mu.RLock()
	curDoc := r.doc.Clone()
	descs := append([]storage.DomainDescriptor(nil), r.descriptors...)
	r.mu.RUnlock()

	nextDoc := curDoc.Clone()
	nextDoc.Roles = roles
	nextDoc.Bindings = cleanBindings(bindings)
	nextDoc.Revision++
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)

	// Bootstrap-critical roles (config control plane or pubsub bus) persist safely and require restart.
	if preview.RequiresRestart {
		if err := r.topoStore.Save(ctx, nextDoc); err != nil {
			return storage.BindingApplyResult{}, err
		}
		r.mu.Lock()
		r.doc = nextDoc
		r.mu.Unlock()
		snap, err := r.Snapshot(ctx)
		if err != nil {
			return storage.BindingApplyResult{}, err
		}
		return storage.BindingApplyResult{
			Applied:         true,
			HotSwapped:      false,
			RequiresRestart: true,
			Topology:        snap,
		}, nil
	}

	// Open any newly referenced physical stores whose kind is active in this profile.
	r.mu.RLock()
	activeKinds := map[storage.StoreKind]bool{}
	for _, f := range r.drivers {
		activeKinds[f.Meta().Kind] = true
	}
	for _, d := range descs {
		for _, k := range d.Needs {
			activeKinds[k] = true
		}
	}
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
		opened, err := r.openOne(ctx, id, spec, nextDoc.SigningSecret)
		if err != nil {
			r.closeMany(context.Background(), newlyOpened)
			return storage.BindingApplyResult{}, fmt.Errorf("open target store %q: %w", id, err)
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

	// Prepare target schemas BEFORE flipping any live handles.
	var preparation []boundDescriptor
	for _, imp := range preview.Impacts {
		if imp.Kind != storage.KindDatastore {
			continue
		}
		r.mu.RLock()
		desc, okDesc := r.descByOwner[imp.OwnerID]
		target, okStore := r.opened[imp.ToStoreID]
		r.mu.RUnlock()
		if okDesc && okStore && target.Datastore != nil {
			preparation = append(preparation, boundDescriptor{desc, imp.ToStoreID, target.Datastore})
		}
	}
	if err := prepareBindings(ctx, preparation); err != nil {
		r.closeMany(context.Background(), newlyOpened)
		return storage.BindingApplyResult{}, err
	}

	// Atomically persist topology.json.
	if err := r.topoStore.Save(ctx, nextDoc); err != nil {
		r.closeMany(context.Background(), newlyOpened)
		return storage.BindingApplyResult{}, err
	}

	// Atomically swap live domain datastore, blob, cache, and pubsub handles and collect
	// OnSwitch callbacks to invoke strictly after releasing r.mu (avoiding re-entrant RLock
	// deadlocks when callbacks publish invalidations through defaultBrokerFacade).
	settings := r.CurrentRuntimeSettings(ctx)
	cacheGrace := time.Duration(settings.Mobility.CacheDrainGraceSeconds) * time.Second
	pubsubGrace := time.Duration(settings.Mobility.PubSubBridgeSeconds) * time.Second

	switched := make([]string, 0, len(preview.Impacts))
	var switchCBs []func()
	var oldBroker, newBroker realtime.Broker
	var oldPubSubStore *storage.OpenedStore
	pubsubChanged := false

	r.mu.Lock()
	prevDoc := r.doc
	prevPubSubID := r.activePubSub
	nextPubSubID := nextDoc.Roles.Get(storage.RolePubSub)
	r.doc = nextDoc

	// Refresh datastore handles (including DatastoreGroup read replicas) atomically.
	for _, imp := range preview.Impacts {
		if !slices.Contains(switched, imp.OwnerID) {
			switched = append(switched, imp.OwnerID)
		}
	}
	for ownerID, h := range r.dsHandles {
		if slot := r.buildDatastoreSlotLocked(ownerID); slot != nil {
			if cbs := h.swapSlot(slot); len(cbs) > 0 {
				switchCBs = append(switchCBs, cbs...)
				if !slices.Contains(switched, ownerID) {
					switched = append(switched, ownerID)
				}
			}
		}
	}

	// Refresh blob handles atomically.
	r.refreshBlobHandlesLocked()

	// Refresh cache handles with optional dual-read drain window for superseded cache stores.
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

	// Detect live PubSub role switch for bounded dual-publish + dedup bridge.
	if prevPubSubID != nextPubSubID {
		pubsubChanged = true
		if prev, ok := r.opened[prevPubSubID]; ok {
			oldBroker = prev.PubSub
			if !slices.Contains(neededIDs, prevPubSubID) {
				cp := prev
				oldPubSubStore = &cp
			}
		}
		if next, ok := r.opened[nextPubSubID]; ok {
			newBroker = next.PubSub
		}
		r.activePubSub = nextPubSubID
		for _, h := range r.dsHandles {
			h.mu.Lock()
			for _, fn := range h.callbacks {
				switchCBs = append(switchCBs, fn)
			}
			h.mu.Unlock()
		}
	}

	// Close or drain any stores no longer referenced by any role or binding.
	unreferenced := make([]storage.OpenedStore, 0)
	for id, st := range r.opened {
		if slices.Contains(neededIDs, id) {
			continue
		}
		delete(r.opened, id)
		if keepDrainingCache[id] {
			r.scheduleDrainingCloseLocked(id, st, cacheGrace)
			continue
		}
		if pubsubChanged && id == prevPubSubID && oldPubSubStore != nil {
			r.drainingStores[id] = &drainingStoreEntry{
				opened: *oldPubSubStore,
				until:  time.Now().Add(pubsubGrace),
			}
			r.health[id] = storage.StoreHealth{State: "idle", Message: "draining pubsub bridge"}
			continue
		}
		r.health[id] = storage.StoreHealth{State: "idle", Message: "not bound"}
		unreferenced = append(unreferenced, st)
	}
	broker := r.resolvePubSubLocked("")
	r.mu.Unlock()

	if pubsubChanged {
		r.brokerFacade.BeginBridge(ctx, oldBroker, newBroker, pubsubGrace, func() {
			r.mu.Lock()
			delete(r.drainingStores, prevPubSubID)
			if _, stillOpen := r.opened[prevPubSubID]; !stillOpen {
				r.health[prevPubSubID] = storage.StoreHealth{State: "idle", Message: "not bound"}
			}
			r.mu.Unlock()
			if oldPubSubStore != nil && oldPubSubStore.Close != nil {
				// Best-effort close of bridged pubsub store after overlap grace period elapsed.
				_ = oldPubSubStore.Close(context.Background())
			}
		})
	}

	runSwitchCallbacks(switchCBs)

	for _, st := range unreferenced {
		if st.Close != nil {
			// Best-effort drain of unreferenced stores after atomic handle swap completed.
			_ = st.Close(ctx)
		}
	}

	// Broadcast topology change notice across nodes (best-effort) and mirror to shared config datastore.
	r.mirrorTopologyToConfigStore(ctx, nextDoc)
	if broker != nil && (len(switched) > 0 || pubsubChanged) {
		payload, _ := json.Marshal(map[string]any{
			"event":      "storage.topology.switched",
			"instanceId": r.instanceID,
			"owners":     switched,
			"at":         time.Now().UTC().Format(time.RFC3339),
		})
		// Best-effort cluster broadcast; local topology persistence already succeeded.
		_ = broker.Publish(ctx, "storage:topology-changed", payload)
	}

	snap, err := r.Snapshot(ctx)
	if err != nil {
		return storage.BindingApplyResult{}, err
	}
	return storage.BindingApplyResult{
		Applied:         true,
		HotSwapped:      true,
		RequiresRestart: false,
		SwitchedOwners:  switched,
		Topology:        snap,
	}, nil
}

func (r *Registry) computeConsistency(doc storage.TopologyDocument, desc storage.DomainDescriptor) (storage.ConsistencyMode, []string) {
	if len(desc.TxPartners) == 0 || !slices.Contains(desc.Needs, storage.KindDatastore) {
		return storage.ConsistencyStandalone, nil
	}
	myStore, _, _ := doc.ResolveStoreID(desc.OwnerID, desc.DefaultRole, storage.KindDatastore)
	var split []string
	for _, partnerID := range desc.TxPartners {
		partnerRole := storage.RoleData
		if pd, ok := r.descByOwner[partnerID]; ok && pd.DefaultRole != "" {
			partnerRole = pd.DefaultRole
		}
		partnerStore, _, _ := doc.ResolveStoreID(partnerID, partnerRole, storage.KindDatastore)
		if partnerStore != myStore {
			split = append(split, partnerID)
		}
	}
	if len(split) == 0 {
		return storage.ConsistencyNativeACID, nil
	}
	return storage.ConsistencySplitSaga, split
}

func cleanBindings(in map[string]storage.DomainBinding) map[string]storage.DomainBinding {
	out := make(map[string]storage.DomainBinding)
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" || v.IsEmpty() {
			continue
		}
		out[k] = storage.DomainBinding{
			Datastore: strings.TrimSpace(v.Datastore),
			Cache:     strings.TrimSpace(v.Cache),
			Blob:      strings.TrimSpace(v.Blob),
			PubSub:    strings.TrimSpace(v.PubSub),
		}
	}
	return out
}

// --- Routers ---

func (r *Registry) DatastoreRouter() datastore.Router { return &dsRouter{reg: r} }
func (r *Registry) CacheRouter() cache.Router         { return &cacheRouter{reg: r} }
func (r *Registry) BlobRouter() objectstore.Router    { return &blobRouter{reg: r} }
func (r *Registry) PubSubRouter() realtime.Router     { return &pubsubRouter{reg: r} }

type dsRouter struct{ reg *Registry }

func (d *dsRouter) For(ownerID string) datastore.Handle { return d.reg.handleFor(ownerID) }

func (d *dsRouter) StoreByID(storeID string) (datastore.Store, bool) {
	d.reg.mu.RLock()
	st, ok := d.reg.opened[storeID]
	d.reg.mu.RUnlock()
	if !ok || st.Datastore == nil {
		return nil, false
	}
	return st.Datastore, true
}

func (d *dsRouter) SameStore(ownerIDs ...string) bool {
	if len(ownerIDs) <= 1 {
		return true
	}
	first := d.For(ownerIDs[0]).StoreID()
	if first == "" {
		return false
	}
	for _, id := range ownerIDs[1:] {
		if d.For(id).StoreID() != first {
			return false
		}
	}
	return true
}

func (d *dsRouter) WithinCoLocatedTx(ctx context.Context, owners []string, fn func(ctx context.Context) error) error {
	if len(owners) == 0 {
		return datastore.ErrInvalidQuery
	}
	firstHandle := d.For(owners[0])
	firstID := firstHandle.StoreID()
	st, err := firstHandle.Store()
	if err != nil {
		return err
	}
	for _, owner := range owners[1:] {
		if d.For(owner).StoreID() != firstID {
			return datastore.ErrCrossStoreTx
		}
	}
	return st.WithinTx(ctx, fn)
}

func (r *Registry) scheduleDrainingCloseLocked(storeID string, st storage.OpenedStore, grace time.Duration) {
	if prev, ok := r.drainingStores[storeID]; ok {
		if prev.timer != nil {
			prev.timer.Stop()
		}
	}
	entry := &drainingStoreEntry{
		opened: st,
		until:  time.Now().Add(grace),
	}
	entry.timer = time.AfterFunc(grace, func() {
		var toClose *storage.OpenedStore
		r.mu.Lock()
		if cur, ok := r.drainingStores[storeID]; ok && cur == entry {
			delete(r.drainingStores, storeID)
			cp := cur.opened
			toClose = &cp
			if _, reOpened := r.opened[storeID]; !reOpened {
				r.health[storeID] = storage.StoreHealth{State: "idle", Message: "not bound"}
			}
			r.refreshCacheHandlesLocked(nil, 0)
		}
		r.mu.Unlock()
		if toClose != nil && toClose.Close != nil {
			// Best-effort close of draining cache store once dual-read grace period elapsed.
			_ = toClose.Close(context.Background())
		}
	})
	r.drainingStores[storeID] = entry
}

func (r *Registry) buildDatastoreSlotLocked(ownerID string) *activeDatastoreSlot {
	role := storage.RoleData
	if desc, ok := r.descByOwner[ownerID]; ok && desc.DefaultRole != "" {
		role = desc.DefaultRole
	}
	ref, _, _ := r.doc.ResolveStoreID(ownerID, role, storage.KindDatastore)
	if ref == "" {
		return nil
	}
	if grp, isGroup := r.doc.ResolveDatastoreGroup(ref); isGroup {
		primaryID := strings.TrimSpace(grp.PrimaryStoreID)
		primaryOpened, ok := r.opened[primaryID]
		if !ok || primaryOpened.Datastore == nil {
			return nil
		}
		slot := &activeDatastoreSlot{
			storeID:  primaryID,
			primary:  primaryOpened.Datastore,
			readPref: grp.ReadPreference,
		}
		for _, rid := range grp.ReadReplicaStoreIDs {
			rid = strings.TrimSpace(rid)
			if rep, ok := r.opened[rid]; ok && rep.Datastore != nil {
				slot.readReplicas = append(slot.readReplicas, replicaSlot{storeID: rid, store: rep.Datastore})
			}
		}
		return slot
	}
	st, ok := r.opened[ref]
	if !ok || st.Datastore == nil {
		return nil
	}
	return &activeDatastoreSlot{
		storeID: ref,
		primary: st.Datastore,
	}
}

func (r *Registry) refreshDSHandlesLocked() []func() {
	var switchCBs []func()
	for ownerID, h := range r.dsHandles {
		if slot := r.buildDatastoreSlotLocked(ownerID); slot != nil {
			switchCBs = append(switchCBs, h.swapSlot(slot)...)
		}
	}
	return switchCBs
}

func (r *Registry) buildBlobRouteSlotLocked(ownerID string) *blobRouteSlot {
	ref, _, _ := r.doc.ResolveStoreID(ownerID, storage.RoleBlob, storage.KindBlob)
	if ref == "" {
		return nil
	}
	if grp, isGroup := r.doc.ResolveBlobGroup(ref); isGroup {
		primaryID := strings.TrimSpace(grp.PrimaryStoreID)
		primaryOpened, ok := r.opened[primaryID]
		if !ok || primaryOpened.Blob == nil {
			return nil
		}
		mode := grp.Mode
		if mode == "" {
			mode = "single_active"
		}
		slot := &blobRouteSlot{
			mode:         mode,
			primaryID:    primaryID,
			primary:      primaryOpened.Blob,
			primaryLocal: primaryOpened.LocalTokens,
			readFailover: grp.ReadFailover,
			syncTimeout:  time.Duration(grp.WriteFenceTimeoutMs) * time.Millisecond,
		}
		switch mode {
		case "read_fallback":
			for _, fid := range grp.FallbackStoreIDs {
				if fb, ok := r.opened[strings.TrimSpace(fid)]; ok && fb.Blob != nil {
					slot.readFallbacks = append(slot.readFallbacks, blobMember{storeID: fid, store: fb.Blob})
				}
			}
		case "active_standby":
			for _, rid := range grp.ReplicaStoreIDs {
				if rep, ok := r.opened[strings.TrimSpace(rid)]; ok && rep.Blob != nil {
					m := blobMember{storeID: rid, store: rep.Blob}
					if grp.ReadFailover {
						slot.readFallbacks = append(slot.readFallbacks, m)
					}
					if grp.ReplicationMode == "sync" {
						slot.syncReplicas = append(slot.syncReplicas, m)
					}
				}
			}
		}
		return slot
	}
	st, ok := r.opened[ref]
	if !ok || st.Blob == nil {
		return nil
	}
	return &blobRouteSlot{
		mode:         "single_active",
		primaryID:    ref,
		primary:      st.Blob,
		primaryLocal: st.LocalTokens,
	}
}

func (r *Registry) blobHandleFor(ownerID string) *blobHandle {
	r.mu.RLock()
	h, ok := r.blobHandles[ownerID]
	r.mu.RUnlock()
	if ok {
		return h
	}
	r.mu.Lock()
	h, ok = r.blobHandles[ownerID]
	if !ok {
		h = newBlobHandle(ownerID)
		h.swap(r.buildBlobRouteSlotLocked(ownerID))
		r.blobHandles[ownerID] = h
	}
	r.mu.Unlock()
	return h
}

func (r *Registry) refreshBlobHandlesLocked() {
	for ownerID, h := range r.blobHandles {
		h.swap(r.buildBlobRouteSlotLocked(ownerID))
	}
}

func (r *Registry) buildCacheRouteSlotLocked(ownerID string, draining drainingCacheRef, drainUntilNano int64) *cacheRouteSlot {
	id, _, _ := r.doc.ResolveStoreID(ownerID, storage.RoleCache, storage.KindCache)
	if id == "" {
		return nil
	}
	st, ok := r.opened[id]
	if !ok || st.Cache == nil {
		return nil
	}
	slot := &cacheRouteSlot{
		primaryID: id,
		primary:   st.Cache,
	}
	if draining.store != nil && draining.storeID != id && drainUntilNano > 0 {
		slot.drainingID = draining.storeID
		slot.draining = draining.store
		slot.drainUntilNano = drainUntilNano
	}
	return slot
}

func (r *Registry) cacheHandleFor(ownerID string) *cacheHandle {
	r.mu.RLock()
	h, ok := r.cacheHandles[ownerID]
	r.mu.RUnlock()
	if ok {
		return h
	}
	r.mu.Lock()
	h, ok = r.cacheHandles[ownerID]
	if !ok {
		h = newCacheHandle(ownerID)
		h.swap(r.buildCacheRouteSlotLocked(ownerID, drainingCacheRef{}, 0))
		r.cacheHandles[ownerID] = h
	}
	r.mu.Unlock()
	return h
}

func (r *Registry) refreshCacheHandlesLocked(drainingByOwner map[string]drainingCacheRef, drainUntilNano int64) {
	for ownerID, h := range r.cacheHandles {
		var dr drainingCacheRef
		if drainingByOwner != nil {
			dr = drainingByOwner[ownerID]
		}
		h.swap(r.buildCacheRouteSlotLocked(ownerID, dr, drainUntilNano))
	}
}

type cacheRouter struct{ reg *Registry }

func (c *cacheRouter) For(ownerID string) cache.RemoteStore {
	h := c.reg.cacheHandleFor(ownerID)
	if h.slot.Load() == nil {
		return nil
	}
	return h
}

type blobRouter struct{ reg *Registry }

var _ objectstore.MultiPoolRouter = (*blobRouter)(nil)

func (b *blobRouter) For(ownerID string) (objectstore.Store, error) {
	h := b.reg.blobHandleFor(ownerID)
	if h.slot.Load() == nil {
		return nil, objectstore.ErrUnavailable
	}
	return h, nil
}

func (b *blobRouter) LocalTokensFor(ownerID string) objectstore.LocalTokenHandler {
	return b.reg.blobHandleFor(ownerID).LocalTokens()
}

func (b *blobRouter) StoreByID(storeID string) (objectstore.Store, bool) {
	b.reg.mu.RLock()
	defer b.reg.mu.RUnlock()
	if st, ok := b.reg.opened[storeID]; ok && st.Blob != nil {
		return st.Blob, true
	}
	if dr, ok := b.reg.drainingStores[storeID]; ok && dr.opened.Blob != nil {
		return dr.opened.Blob, true
	}
	return nil, false
}

func (b *blobRouter) PrimaryStoreIDFor(ownerID string) string {
	return b.reg.blobHandleFor(ownerID).PrimaryStoreID()
}

func (b *blobRouter) LocalTokensByID(storeID string) objectstore.LocalTokenHandler {
	b.reg.mu.RLock()
	defer b.reg.mu.RUnlock()
	if st, ok := b.reg.opened[storeID]; ok && st.LocalTokens != nil {
		return st.LocalTokens
	}
	return nil
}

// OpenStoreTransient opens an idle cold-tier blob pool on demand and returns a release func
// that closes the transient handle once streaming completes.
func (b *blobRouter) OpenStoreTransient(ctx context.Context, storeID string) (objectstore.Store, func(), error) {
	opened, rel, err := b.reg.OpenStoreTransient(ctx, storeID)
	if err != nil {
		return nil, nil, err
	}
	if opened.Blob == nil {
		rel()
		return nil, nil, objectstore.ErrUnavailable
	}
	return opened.Blob, rel, nil
}

type pubsubRouter struct{ reg *Registry }

func (p *pubsubRouter) For(ownerID string) realtime.Broker {
	p.reg.mu.RLock()
	defer p.reg.mu.RUnlock()
	return p.reg.resolvePubSubLocked(ownerID)
}

func (r *Registry) resolvePubSubLocked(ownerID string) realtime.Broker {
	id, _, _ := r.doc.ResolveStoreID(ownerID, storage.RolePubSub, storage.KindPubSub)
	if st, ok := r.opened[id]; ok && st.PubSub != nil {
		return st.PubSub
	}
	// When a pending RequiresRestart binding changed Roles.PubSub to an unopened store,
	// keep serving the live runtime pubsub store until process restart.
	if r.activePubSub != "" {
		if st, ok := r.opened[r.activePubSub]; ok && st.PubSub != nil {
			return st.PubSub
		}
	}
	return nil
}

func (r *Registry) resolveRateStore() admission.DistributedStore {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id := r.doc.Roles.Get(storage.RoleCache)
	if st, ok := r.opened[id]; ok && st.RateStore != nil {
		return st.RateStore
	}
	return nil
}
