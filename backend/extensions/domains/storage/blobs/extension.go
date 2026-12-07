// Package blobs owns SHA-256 content-addressable file storage, upload sessions,
// physically isolated preview vs download streaming gates, and two-phase orphan GC.
package blobs

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	iblob "github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/gc"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/httpapi"
	bmaint "github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type Settings struct {
	SigningSecret string
	MaxFileBytes  int64
	PublicBaseURL string
}

func LoadSettings(_ context.Context, s configport.Section) (Settings, error) {
	out := Settings{}
	if v, ok := s.Lookup("STORAGE_SIGNING_SECRET"); ok {
		out.SigningSecret = strings.TrimSpace(v)
	}
	if v, ok := s.Lookup("STORAGE_MAX_FILE_BYTES"); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || n <= 0 {
			return Settings{}, errors.New("STORAGE_MAX_FILE_BYTES must be a positive integer byte count")
		}
		out.MaxFileBytes = n
	}
	if v, ok := s.Lookup("SERVER_ROOT_URL"); ok {
		out.PublicBaseURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	return out, nil
}

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetup(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}

type StoreInputs struct {
	Settings Settings
	Database dbconn.Connection
	Objects  objectstore.Store
	Clock    clock.Source
	Random   io.Reader
}

type StoreOutputs struct {
	Store  api.Store
	Grants api.Grants
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	signer, err := iblob.NewTokenSigner(in.Settings.SigningSecret, in.Settings.PublicBaseURL, in.Random)
	if err != nil {
		return StoreOutputs{}, err
	}
	st := store.New(in.Database, in.Objects, signer, in.Clock, in.Settings.MaxFileBytes)
	return StoreOutputs{Store: st, Grants: st}, nil
}

type HTTPInputs struct {
	Routes      transport.Routes
	Store       api.Store
	Grants      api.Grants
	Objects     objectstore.Store
	LocalTokens httpapi.LocalTokenHandler
	Guard       httpapi.Guard
	Responder   transport.Responder
	Admission   admission.Policy
	Clock       clock.Source
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:       in.Store,
		Grants:      in.Grants,
		Objects:     in.Objects,
		LocalTokens: in.LocalTokens,
		Guard:       in.Guard,
		Responder:   in.Responder,
		Admission:   in.Admission,
		Clock:       in.Clock,
	}.Register(in.Routes)
}

type UsageScanners = gc.UsageScanners

func NewUsageScanners() *UsageScanners { return gc.NewUsageScanners() }

type GCWorkerInputs struct {
	Store     api.Store
	Clock     clock.Source
	Scanners  *UsageScanners
	Handlers  jobs.HandlerSink
	Schedules jobs.ScheduleSink
}

func RegisterGCWorker(in GCWorkerInputs) error {
	return gc.Register(in.Handlers, in.Schedules, in.Store, in.Scanners, in.Clock)
}

type IndexInspectionInputs struct {
	Connection dbconn.Connection
	Out        maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	return in.Out.AddInspection(bmaint.Inspection(in.Connection))
}
