// Package desktop wires the Windows/desktop folder synchronization domain.
package desktop

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/httpapi"
	syncmaint "github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetup(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}

type StoreInputs struct {
	Database dbconn.Connection
	Clock    clock.Source
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	return store.New(in.Database), nil
}

type HTTPInputs struct {
	Store     api.Store
	Engine    api.SyncEngine
	Blobs     api.BlobUploader
	Guard     httpapi.Guard
	Responder transport.Responder
	PermCheck httpapi.PlatformPermCheck
	Audit     audit.Recorder
	Admission admission.Policy
	Clock     clock.Source
	Routes    transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:     in.Store,
		Engine:    in.Engine,
		Blobs:     in.Blobs,
		Guard:     in.Guard,
		Responder: in.Responder,
		PermCheck: in.PermCheck,
		Audit:     in.Audit,
		Admission: in.Admission,
		Clock:     in.Clock,
	}.Register(in.Routes)
}

type CleanupInputs struct {
	Database dbconn.Connection
	Clock    clock.Source
	Cleanup  content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	st := store.New(in.Database)
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID: "sync",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			return st.RevokeAllClientsForAccount(ctx, accountID, clock.Now(in.Clock).UnixMilli())
		},
	})
}

type IndexInspectionInputs struct {
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(syncmaint.Inspection(in.Connection))
}
