// Package mcp exposes a native Model Context Protocol (MCP) Streamable HTTP server
// backed by github.com/mark3labs/mcp-go (MIT), enforcing PAT mcp:tools scope,
// AllowedSpaceIDs allowlists, live 3-plane ACL evaluation, and call audit logs.
package mcp

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/internal/httpapi"
	mmaint "github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.mcp.setup requires storage descriptor sink")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Router datastore.Router
	Clock  clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.mcp.store requires datastore router")
	}
	return store.New(in.Router.For(store.OwnerID), in.Clock), nil
}

type HTTPInputs struct {
	Routes    transport.Routes
	Store     api.Store
	Guard     httpapi.Guard
	Responder transport.Responder
	ACL       httpapi.ACLEvaluator
	Metadata  httpapi.MetadataReader
	Writer    httpapi.VersionWriter
	Blobs     httpapi.BlobStore
	PermCheck httpapi.PlatformPermCheck
	Audit     audit.Recorder
	Clock     clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		Guard:     in.Guard,
		Responder: in.Responder,
		ACL:       in.ACL,
		Metadata:  in.Metadata,
		Writer:    in.Writer,
		Blobs:     in.Blobs,
		PermCheck: in.PermCheck,
		Audit:     in.Audit,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.mcp.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(mmaint.Inspection(in.Router.For(store.OwnerID)))
}
