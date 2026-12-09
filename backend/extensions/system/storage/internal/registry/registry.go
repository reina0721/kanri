package registry

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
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

type activeDatastoreSlot struct {
	storeID string
	store   datastore.Store
}

type dsHandle struct {
	ownerID string
	slot    atomic.Pointer[activeDatastoreSlot]

	mu        sync.Mutex
	nextCBID  uint64
	callbacks map[uint64]func()
}

func newDSHandle(ownerID string) *dsHandle {
	return &dsHandle{ownerID: ownerID, callbacks: map[uint64]func(){}}
}

func (h *dsHandle) OwnerID() string { return h.ownerID }

func (h *dsHandle) StoreID() string {
	if s := h.slot.Load(); s != nil {
		return s.storeID
	}
	return ""
}

func (h *dsHandle) Store() (datastore.Store, error) {
	if s := h.slot.Load(); s != nil && s.store != nil {
		return s.store, nil
	}
	return nil, datastore.ErrUnavailable
}

func (h *dsHandle) OnSwitch(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	h.mu.Lock()
	h.nextCBID++
	id := h.nextCBID
	h.callbacks[id] = fn
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.callbacks, id)
		h.mu.Unlock()
	}
}

func (h *dsHandle) swap(storeID string, st datastore.Store) bool {
	prev := h.slot.Swap(&activeDatastoreSlot{storeID: storeID, store: st})
	changed := prev != nil && prev.storeID != storeID
	if changed {
		h.mu.Lock()
		cbs := make([]func(), 0, len(h.callbacks))
		for _, fn := range h.callbacks {
			cbs = append(cbs, fn)
		}
		h.mu.Unlock()
		for _, fn := range cbs {
			fn()
		}
	}
	return changed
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

// Registry is the runtime multi-store coordinator implementing TopologyManager and providing
// atomic routers for datastores, caches, blobs, and pub/sub brokers.
type Registry struct {
	topoStore storage.TopologyStore
	http      *http.Client
	drvCol    *DriverCollection
	catalog   storage.DriverCatalog
	descCol   *DescriptorCollection

	mu          sync.RWMutex
	drivers     map[string]storage.DriverFactory
	descriptors []storage.DomainDescriptor
	descByOwner map[string]storage.DomainDescriptor
	doc         storage.TopologyDocument
	dataDir     string
	configPath  string
	opened      map[string]storage.OpenedStore
	health      map[string]storage.StoreHealth
	dsHandles   map[string]*dsHandle
	quiescing   bool
}

var _ storage.TopologyManager = (*Registry)(nil)

func New(topoStore storage.TopologyStore, httpClient *http.Client, drivers *DriverCollection, descriptors *DescriptorCollection) *Registry {
	return NewWithCatalog(topoStore, httpClient, NewDriverCatalog(drivers), descriptors)
}

func NewWithCatalog(topoStore storage.TopologyStore, httpClient *http.Client, catalog storage.DriverCatalog, descriptors *DescriptorCollection) *Registry {
	return &Registry{
		topoStore:   topoStore,
		http:        httpClient,
		catalog:     catalog,
		descCol:     descriptors,
		descByOwner: map[string]storage.DomainDescriptor{},
		opened:      map[string]storage.OpenedStore{},
		health:      map[string]storage.StoreHealth{},
		dsHandles:   map[string]*dsHandle{},
	}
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
	openedOrder := make([]string, 0, len(referenced))
	for _, storeID := range referenced {
		spec := doc.Stores[storeID]
		if !activeKinds[spec.Kind] {
			continue
		}
		opened, err := r.openOne(ctx, storeID, spec, doc.SigningSecret)
		if err != nil {
			r.closeMany(context.Background(), openedOrder)
			return fmt.Errorf("open store %q (%s/%s): %w", storeID, spec.Kind, spec.Driver, err)
		}
		r.mu.Lock()
		r.opened[storeID] = opened
		r.health[storeID] = storage.StoreHealth{
			State:         "ready",
			Message:       "connected",
			EngineVersion: opened.EngineVersion,
			CheckedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		r.mu.Unlock()
		openedOrder = append(openedOrder, storeID)
	}

	// Register lifecycle cleanup before preparing schemas so partial init failures also drain cleanly.
	if err := res.Defer("storage registry", func(closeCtx context.Context) error {
		return r.closeAll(closeCtx)
	}); err != nil {
		return errors.Join(err, r.closeAll(context.Background()))
	}

	var bindings []boundDescriptor
	for _, desc := range descs {
		if !slices.Contains(desc.Needs, storage.KindDatastore) {
			continue
		}
		storeID, _, _ := doc.ResolveStoreID(desc.OwnerID, desc.DefaultRole, storage.KindDatastore)
		r.mu.RLock()
		opened, ok := r.opened[storeID]
		r.mu.RUnlock()
		if !ok || opened.Datastore == nil {
			return fmt.Errorf("owner %q resolved to missing datastore %q", desc.OwnerID, storeID)
		}
		bindings = append(bindings, boundDescriptor{desc, storeID, opened.Datastore})
	}
	if err := prepareBindings(ctx, bindings); err != nil {
		return err
	}
	for _, binding := range bindings {
		r.handleFor(binding.descriptor.OwnerID).swap(binding.storeID, binding.store)
	}

	// Also populate handles requested via Router.For(ownerID) before Init that weren't in descriptors.
	r.mu.Lock()
	for ownerID, h := range r.dsHandles {
		if h.StoreID() != "" {
			continue
		}
		role := storage.RoleData
		if desc, ok := r.descByOwner[ownerID]; ok && desc.DefaultRole != "" {
			role = desc.DefaultRole
		}
		storeID, _, _ := doc.ResolveStoreID(ownerID, role, storage.KindDatastore)
		if opened, ok := r.opened[storeID]; ok && opened.Datastore != nil {
			h.swap(storeID, opened.Datastore)
		}
	}
	r.mu.Unlock()
	return nil
}

func (r *Registry) Quiesce(_ context.Context) error {
	r.mu.Lock()
	r.quiescing = true
	r.mu.Unlock()
	return nil
}

func (r *Registry) closeAll(ctx context.Context) error {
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
	toClose := make([]storage.OpenedStore, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		id := ids[i]
		toClose = append(toClose, r.opened[id])
		delete(r.opened, id)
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
	return f.Open(ctx, id, spec, r.openOptions(signingSecret))
}

func (r *Registry) referencedStoreIDs(doc storage.TopologyDocument, descs []storage.DomainDescriptor) []string {
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" {
			seen[id] = true
		}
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

func (r *Registry) handleFor(ownerID string) *dsHandle {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.dsHandles[ownerID]
	if !ok {
		h = newDSHandle(ownerID)
		r.dsHandles[ownerID] = h
		// If already initialized, populate immediately.
		if len(r.opened) > 0 {
			role := storage.RoleData
			if desc, ok := r.descByOwner[ownerID]; ok && desc.DefaultRole != "" {
				role = desc.DefaultRole
			}
			storeID, _, _ := r.doc.ResolveStoreID(ownerID, role, storage.KindDatastore)
			if opened, ok := r.opened[storeID]; ok && opened.Datastore != nil {
				h.swap(storeID, opened.Datastore)
			}
		}
	}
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

	// Refresh lightweight health snapshot for opened stores.
	healthMap := map[string]storage.StoreHealth{}
	for id := range doc.Stores {
		st, isOpen := openedCopy[id]
		if !isOpen {
			healthMap[id] = storage.StoreHealth{State: "idle", Message: "not bound to any active role or domain"}
			continue
		}
		start := time.Now()
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := error(nil)
		if st.Ping != nil {
			err = st.Ping(pCtx)
		}
		cancel()
		if err != nil {
			healthMap[id] = storage.StoreHealth{
				State:         "error",
				Message:       err.Error(),
				LatencyMs:     time.Since(start).Milliseconds(),
				EngineVersion: st.EngineVersion,
				CheckedAt:     time.Now().UTC().Format(time.RFC3339),
			}
		} else {
			healthMap[id] = storage.StoreHealth{
				State:         "ready",
				Message:       "connected",
				LatencyMs:     time.Since(start).Milliseconds(),
				EngineVersion: st.EngineVersion,
				CheckedAt:     time.Now().UTC().Format(time.RFC3339),
			}
		}
	}

	roleUsage := map[string][]storage.Role{}
	allRoles := []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub}
	roleLocks := make(map[storage.Role]bool, len(allRoles))
	for _, role := range allRoles {
		roleLocks[role] = storage.IsKeyLocked(doc.LocalKeys, "roles."+string(role))
		if id := doc.Roles.Get(role); id != "" {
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
			if sid != "" && !slices.Contains(ownerUsage[sid], d.OwnerID) {
				ownerUsage[sid] = append(ownerUsage[sid], d.OwnerID)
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

	storeIDs := make([]string, 0, len(doc.Stores))
	for id := range doc.Stores {
		storeIDs = append(storeIDs, id)
	}
	sort.Strings(storeIDs)
	stores := make([]storage.RedactedStoreSpec, 0, len(storeIDs))
	for _, id := range storeIDs {
		spec := doc.Stores[id]
		stores = append(stores, r.redactStore(id, spec, doc.LocalKeys, roleUsage[id], ownerUsage[id], healthMap[id]))
	}

	return storage.TopologySnapshot{
		Version:      doc.Version,
		ConfiguredAt: doc.ConfiguredAt,
		ConfigPath:   configPath,
		LocalKeys:    append([]string{}, doc.LocalKeys...),
		EnvOverrides: envOverrides,
		Roles:        doc.Roles,
		RoleLocks:    roleLocks,
		Stores:       stores,
		Domains:      domains,
		Drivers:      r.Drivers(),
	}, nil
}

func (r *Registry) redactStore(id string, spec storage.StoreSpec, localKeys []string, roles []storage.Role, owners []string, health storage.StoreHealth) storage.RedactedStoreSpec {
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
	return storage.RedactedStoreSpec{
		ID:           id,
		Kind:         spec.Kind,
		Driver:       spec.Driver,
		Label:        spec.Label,
		Config:       cleanCfg,
		HasSecrets:   hasSecrets,
		Locked:       locked,
		LockReason:   lockReason,
		UsedByRoles:  roles,
		UsedByOwners: owners,
		Health:       health,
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

	var oldToClose *storage.OpenedStore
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
					h.swap(storeID, replacement.Datastore)
				}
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
	r.mu.Unlock()

	if oldToClose != nil && oldToClose.Close != nil {
		// Best-effort close of superseded store instance after live handles were swapped.
		_ = oldToClose.Close(context.Background())
	}

	return r.redactStore(storeID, effective, localKeys, nil, nil, health), nil
}

func (r *Registry) DeleteStore(ctx context.Context, storeID string) error {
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
	nextDoc.ConfiguredAt = time.Now().UTC().Format(time.RFC3339)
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
	r.mu.Unlock()
	if toClose != nil && toClose.Close != nil {
		// Best-effort close of deleted store after topology save succeeded.
		_ = toClose.Close(ctx)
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

	// Check role locks & restart requirements.
	for _, role := range []storage.Role{storage.RoleConfig, storage.RoleData, storage.RoleAudit, storage.RoleJobs, storage.RoleCache, storage.RoleBlob, storage.RolePubSub} {
		if curDoc.Roles.Get(role) != nextDoc.Roles.Get(role) {
			if storage.IsKeyLocked(curDoc.LocalKeys, "roles."+string(role)) {
				res.Allowed = false
				res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("roles.%s is locked by localKeys", role))
			}
			if role == storage.RoleConfig || role == storage.RolePubSub {
				res.RequiresRestart = true
			}
		}
	}

	// Evaluate every domain whose effective binding changes.
	probed := map[string]storage.ProbeResult{}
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
			pr, ok := probed[toID]
			if !ok {
				pr = r.ProbeStore(ctx, toID, nextDoc.Stores[toID])
				probed[toID] = pr
			}
			if !pr.OK {
				res.Allowed = false
				res.BlockedReasons = append(res.BlockedReasons, fmt.Sprintf("target store %q probe failed: %s", toID, pr.Message))
			}
			impact := storage.BindingChangeImpact{
				OwnerID:           d.OwnerID,
				Kind:              k,
				FromStoreID:       fromID,
				ToStoreID:         toID,
				TargetProbe:       pr,
				ConsistencyBefore: beforeCons,
				ConsistencyAfter:  afterCons,
				SplitPartners:     afterSplit,
				RequiresRestart:   d.DefaultRole == storage.RoleConfig || k == storage.KindPubSub,
				Locked:            locked,
				LockReason:        lockReason,
			}
			if impact.RequiresRestart {
				res.RequiresRestart = true
			}
			// Inspect target collection stats if datastore is reachable.
			if k == storage.KindDatastore && pr.OK && len(d.Collections) > 0 {
				if stats, err := r.inspectTargetStats(ctx, toID, nextDoc.Stores[toID], nextDoc.SigningSecret, d.Collections); err == nil {
					impact.TargetCollections = stats
					for _, st := range stats {
						if st.EstimatedCount > 0 {
							impact.TargetHasData = true
							break
						}
					}
				}
			}
			res.Impacts = append(res.Impacts, impact)
		}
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

	// Atomically swap live domain datastore handles and flush L1 caches.
	switched := make([]string, 0, len(preview.Impacts))
	r.mu.Lock()
	r.doc = nextDoc
	for _, imp := range preview.Impacts {
		if imp.Kind == storage.KindDatastore {
			if target, ok := r.opened[imp.ToStoreID]; ok && target.Datastore != nil {
				if h, ok := r.dsHandles[imp.OwnerID]; ok {
					h.swap(imp.ToStoreID, target.Datastore)
				}
			}
		}
		if !slices.Contains(switched, imp.OwnerID) {
			switched = append(switched, imp.OwnerID)
		}
	}
	// Close any stores no longer referenced by any role or binding.
	unreferenced := make([]storage.OpenedStore, 0)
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
			// Best-effort drain of unreferenced stores after atomic handle swap completed.
			_ = st.Close(ctx)
		}
	}

	// Broadcast topology change notice across nodes (best-effort).
	if broker != nil && len(switched) > 0 {
		payload, _ := json.Marshal(map[string]any{
			"event":  "storage.topology.switched",
			"owners": switched,
			"at":     time.Now().UTC().Format(time.RFC3339),
		})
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

type cacheRouter struct{ reg *Registry }

func (c *cacheRouter) For(ownerID string) cache.RemoteStore {
	c.reg.mu.RLock()
	defer c.reg.mu.RUnlock()
	id, _, _ := c.reg.doc.ResolveStoreID(ownerID, storage.RoleCache, storage.KindCache)
	if st, ok := c.reg.opened[id]; ok && st.Cache != nil {
		return st.Cache
	}
	return nil
}

type blobRouter struct{ reg *Registry }

func (b *blobRouter) For(ownerID string) (objectstore.Store, error) {
	b.reg.mu.RLock()
	defer b.reg.mu.RUnlock()
	id, _, _ := b.reg.doc.ResolveStoreID(ownerID, storage.RoleBlob, storage.KindBlob)
	if st, ok := b.reg.opened[id]; ok && st.Blob != nil {
		return st.Blob, nil
	}
	return nil, objectstore.ErrUnavailable
}

func (b *blobRouter) LocalTokensFor(ownerID string) objectstore.LocalTokenHandler {
	b.reg.mu.RLock()
	defer b.reg.mu.RUnlock()
	id, _, _ := b.reg.doc.ResolveStoreID(ownerID, storage.RoleBlob, storage.KindBlob)
	if st, ok := b.reg.opened[id]; ok && st.LocalTokens != nil {
		return st.LocalTokens
	}
	return nil
}

func (b *blobRouter) StoreByID(storeID string) (objectstore.Store, bool) {
	b.reg.mu.RLock()
	defer b.reg.mu.RUnlock()
	if st, ok := b.reg.opened[storeID]; ok && st.Blob != nil {
		return st.Blob, true
	}
	return nil, false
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
