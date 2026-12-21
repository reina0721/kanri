// Package blobs owns SHA-256 content-addressable file storage, upload sessions,
// physically isolated preview vs download streaming gates, and two-phase orphan GC.
package blobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	iblob "github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/gc"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/httpapi"
	bmaint "github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings struct {
	SigningSecret string
	MaxFileBytes  int64
}

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{}
	if v, ok := s.Lookup("STORAGE_SIGNING_SECRET"); ok {
		out.SigningSecret = strings.TrimSpace(v)
	}
	clusterMode := false
	if v, ok := s.Lookup("KANRI_CLUSTER_MODE"); ok {
		lv := strings.ToLower(strings.TrimSpace(v))
		clusterMode = lv == "1" || lv == "true" || lv == "yes" || lv == "multi" || lv == "ha"
	}
	if clusterMode && len(out.SigningSecret) < 16 {
		return Settings{}, errors.New("STORAGE_SIGNING_SECRET is missing or shorter than 16 bytes in cluster mode; refusing to start with an ephemeral per-process key because signed preview/download/upload tokens would fail across replicas — set a shared STORAGE_SIGNING_SECRET (>= 32 random bytes) across all nodes")
	}
	if v, ok := s.Lookup("STORAGE_MAX_FILE_BYTES"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || n <= 0 {
			return Settings{}, errors.New("STORAGE_MAX_FILE_BYTES must be a positive integer byte count")
		}
		out.MaxFileBytes = n
	}
	return out, nil
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.blobs.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.blobs.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(iblob.StorageQuotasSchema())
}

type IngestionGates = store.IngestionGates

func NewIngestionGates() *IngestionGates { return store.NewIngestionGates() }

func IngestionGateID(g ingestion.Gate) string { return store.IngestionGateID(g) }

type StoreInputs struct {
	Units      spi.UnitSink
	Settings   Settings
	Router     datastore.Router
	BlobRouter objectstore.Router
	Clock      clock.Source
	Random     io.Reader
	RuntimeCfg runtimecfg.Reader
	Gates      *IngestionGates
	Logger     *slog.Logger
}

type StoreOutputs struct {
	Store       api.Store
	Grants      api.Grants
	ShareGrants api.ShareGrants
	Inventory   api.InventoryManager
	Quarantine  api.QuarantineManager
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.blobs.store requires datastore router")
	}
	if in.BlobRouter == nil {
		return StoreOutputs{}, errors.New("domains.blobs.store requires objectstore router")
	}
	if len(strings.TrimSpace(in.Settings.SigningSecret)) < 16 && in.Logger != nil && in.Units != nil {
		// Emit during Start rather than assemble so telemetry.logger operation labels are not sealed prematurely.
		if err := in.Units.Add(host.Unit{
			ID: "domains.blobs.store",
			Start: func(context.Context, host.ResourceScope, host.TaskScope) error {
				in.Logger.Warn("STORAGE_SIGNING_SECRET is unset or shorter than 16 bytes; using an ephemeral random signing key (single-node dev only — configure a persistent secret for production/multi-node)")
				return nil
			},
		}); err != nil {
			return StoreOutputs{}, err
		}
	}
	signer, err := iblob.NewTokenSigner(in.Settings.SigningSecret, in.Random)
	if err != nil {
		return StoreOutputs{}, err
	}
	st := store.New(in.Router.For(store.OwnerID), in.BlobRouter, signer, in.Clock, in.Settings.MaxFileBytes)
	st.SetRuntimeCfg(in.RuntimeCfg)
	st.SetIngestionGates(in.Gates)
	st.SetLogger(in.Logger)
	return StoreOutputs{Store: st, Grants: st, ShareGrants: st, Inventory: st, Quarantine: st}, nil
}

type HTTPInputs struct {
	Routes           transport.Routes
	Store            api.Store
	Grants           api.Grants
	BlobRouter       objectstore.Router
	Guard            httpapi.Guard
	Responder        transport.Responder
	Admission        admission.Policy
	Clock            clock.Source
	DLP              httpapi.DLPEvaluator
	PeerExtractor    geoip.PeerExtractor
	CookieTransport  transport.CookieTransport
	ShareGrants      api.ShareGrants
	ShareAuthorizer  httpapi.ShareAuthorizer
	PreviewConverter docpreview.Converter
	Logger           *slog.Logger
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		OwnerID:          store.OwnerID,
		Store:            in.Store,
		Grants:           in.Grants,
		BlobRouter:       in.BlobRouter,
		Guard:            in.Guard,
		Responder:        in.Responder,
		Admission:        in.Admission,
		Clock:            in.Clock,
		DLP:              in.DLP,
		PeerExtractor:    in.PeerExtractor,
		CookieTransport:  in.CookieTransport,
		ShareGrants:      in.ShareGrants,
		ShareAuthorizer:  in.ShareAuthorizer,
		PreviewConverter: in.PreviewConverter,
		Logger:           in.Logger,
	}.Register(in.Routes)
}

type UsageScanners = gc.UsageScanners

func NewUsageScanners() *UsageScanners { return gc.NewUsageScanners() }

type GCWorkerInputs struct {
	Store      api.Store
	Inventory  api.InventoryManager
	BlobRouter objectstore.Router
	Topology   storage.TopologyManager
	Clock      clock.Source
	Scanners   *UsageScanners
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
	RuntimeCfg runtimecfg.Reader
}

func RegisterGCWorker(in GCWorkerInputs) error {
	return gc.RegisterAll(in.Handlers, in.Schedules, in.Store, in.Inventory, in.BlobRouter, in.Topology, in.Scanners, in.Clock, in.RuntimeCfg)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil {
		return errors.New("domains.blobs.index-inspections requires datastore router")
	}
	return in.Out.AddInspection(bmaint.Inspection(in.Router.For(store.OwnerID)))
}
