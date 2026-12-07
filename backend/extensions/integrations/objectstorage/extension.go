// Package objectstorage provides a vendor-neutral pluggable object storage adapter.
package objectstorage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/factory"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage/internal/probe"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Settings = config.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return config.Load(ctx, s)
}

type LocalTokenClaims = struct {
	Action      string
	Key         string
	UploadID    string
	ContentType string
	Disposition string
	PartNumber  int32
	MaxBytes    int64
	ExpiresAt   int64
}

type LocalTokenHandler interface {
	VerifyToken(token string, now time.Time) (LocalTokenClaims, error)
	VerifyAndWriteUpload(ctx context.Context, token string, r io.Reader, size int64) (etag string, written int64, err error)
	VerifyDownload(token string) (key, contentType, disposition string, err error)
	PutMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, r io.Reader) (etag string, err error)
}

type Inputs struct {
	Units    spi.UnitSink
	Settings Settings
	HTTP     *http.Client
	Gates    dependency.Factory
	Clock    clock.Source
	Random   io.Reader
}

type Outputs struct {
	Store       objectstore.Store
	LocalTokens LocalTokenHandler
}

func Bind(in Inputs) (ports Outputs, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "storage.objects"}, in.Settings.Budget)
	if err != nil {
		return Outputs{}, err
	}
	bundle := factory.Build(in.Settings, in.HTTP, gate, in.Clock, in.Random)
	if in.Units != nil {
		unit := host.Unit{
			ID: "integrations.objectstorage.store",
			Init: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
				if err := bundle.Open(ctx); err != nil {
					return err
				}
				if err := res.Defer("object storage root", func(context.Context) error {
					return bundle.Close()
				}); err != nil {
					return errors.Join(err, bundle.Close())
				}
				return nil
			},
		}
		if err := in.Units.Add(unit); err != nil {
			return Outputs{}, err
		}
	}
	return Outputs{
		Store:       bundle.Store,
		LocalTokens: bundle.LocalTokens,
	}, nil
}

type ProbeInputs struct {
	HTTP *http.Client
}

// RegisterSetupProbe provides the object storage connectivity tester used during Setup Mode.
func RegisterSetupProbe(in ProbeInputs) (tester setup.StorageTester, err error) {
	return probe.New(in.HTTP), nil
}
