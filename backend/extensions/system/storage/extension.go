// Package storage owns the heterogeneous multi-store registry, atomic per-domain
// routers, schema preparation orchestration, and live topology management.
package storage

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	storageport "github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/storage/internal/registry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// Drivers collects pluggable DriverFactory contributions ("storage.drivers@1").
type Drivers struct{ inner registry.DriverCollection }

func NewDrivers() *Drivers                                      { return &Drivers{} }
func (d *Drivers) AddDriver(f storageport.DriverFactory) error  { return d.inner.Add(f) }
func (d *Drivers) Identity(f storageport.DriverFactory) string  { return d.inner.Identity(f) }

// Descriptors collects domain storage self-declarations ("storage.descriptors@1").
type Descriptors struct{ inner registry.DescriptorCollection }

func NewDescriptors() *Descriptors                                      { return &Descriptors{} }
func (d *Descriptors) AddDescriptor(x storageport.DomainDescriptor) error { return d.inner.Add(x) }
func (d *Descriptors) Identity(x storageport.DomainDescriptor) string    { return x.OwnerID }

// SettingsProviders collects passive dynamic policy loaders ("storage.settings-provider@1").
type SettingsProviders = registry.SettingsProviders

func NewSettingsProviders() *SettingsProviders { return registry.NewSettingsProviders() }
func SettingsProviderID(item storageport.SettingsProvider) string {
	return item.ID
}

type PolicyInputs struct {
	Manager   storageport.TopologyManager
	Providers *SettingsProviders
}

// RegisterPolicy attaches Console-editable dynamic storage.telemetry and storage.mobility
// settings providers onto the storage registry without creating quadrant cycles.
func RegisterPolicy(in PolicyInputs) error {
	reg, ok := in.Manager.(*registry.Registry)
	if !ok || reg == nil {
		return errors.New("system.storage.policy requires *registry.Registry manager")
	}
	reg.SetSettingsProviders(in.Providers)
	return nil
}

type DriverCatalogInputs struct {
	Drivers *Drivers
}

// RegisterDriverCatalog exposes the compiled storage drivers catalog for both Setup Mode and Running Mode.
func RegisterDriverCatalog(in DriverCatalogInputs) (catalog storageport.DriverCatalog, err error) {
	if in.Drivers == nil {
		return nil, errors.New("missing storage drivers collection")
	}
	return registry.NewDriverCatalog(&in.Drivers.inner), nil
}

type Inputs struct {
	Units         spi.UnitSink
	DriverCatalog storageport.DriverCatalog
	TopologyStore storageport.TopologyStore
	HTTP          *http.Client
	Observer      telemetry.Observer
	Descriptors   *Descriptors
}

type Outputs struct {
	DatastoreRouter datastore.Router
	CacheRouter     cache.Router
	BlobRouter      objectstore.Router
	PubSubRouter    realtime.Router
	TopologyManager storageport.TopologyManager
	ReadinessCheck  func(context.Context) error
}

func Register(in Inputs) (out Outputs, err error) {
	if in.Units == nil || in.TopologyStore == nil || in.DriverCatalog == nil || in.Descriptors == nil {
		return out, errors.New("missing system.storage.registry dependencies")
	}
	reg := registry.NewWithCatalog(in.TopologyStore, in.HTTP, in.DriverCatalog, &in.Descriptors.inner)
	reg.SetObserver(in.Observer)
	if err := in.Units.Add(host.Unit{
		ID:         "system.storage.registry",
		InitBudget: 25 * time.Second,
		Init:       reg.Init,
		Start:      reg.Start,
		Quiesce:    reg.Quiesce,
	}); err != nil {
		return out, err
	}
	return Outputs{
		DatastoreRouter: reg.DatastoreRouter(),
		CacheRouter:     reg.CacheRouter(),
		BlobRouter:      reg.BlobRouter(),
		PubSubRouter:    reg.PubSubRouter(),
		TopologyManager: reg,
		ReadinessCheck:  reg.CheckReadiness,
	}, nil
}

type FacadeInputs struct {
	Manager storageport.TopologyManager
}

type FacadeOutputs struct {
	WriteReadiness func(context.Context) error
	Cache          cache.RemoteStore
	RateStore      admission.DistributedStore
	Blob           objectstore.Store
	LocalTokens    objectstore.LocalTokenHandler
	Broker         realtime.Broker
}

// RegisterRoleFacades exposes role-default facades backed by the live multi-store registry
// for platform and probe consumers.
func RegisterRoleFacades(in FacadeInputs) (out FacadeOutputs, err error) {
	reg, ok := in.Manager.(*registry.Registry)
	if !ok || reg == nil {
		return out, errors.New("system.storage.role-facades requires *registry.Registry manager")
	}
	return FacadeOutputs{
		WriteReadiness: reg.CheckReadiness,
		Cache:          reg.DefaultCacheFacade(),
		RateStore:      reg.DefaultRateStoreFacade(),
		Blob:           reg.DefaultBlobFacade(),
		LocalTokens:    reg.DefaultLocalTokensFacade(),
		Broker:         reg.DefaultBrokerFacade(),
	}, nil
}
