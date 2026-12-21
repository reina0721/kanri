// Package systemupdate exposes RBAC- and Bearer-guarded admin self-update, source customization, and rollback endpoints.
package systemupdate

import (
	"errors"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/api"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/control"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/store"
)

type Guard = httpapi.Guard

type StoreInputs struct {
	Router   datastore.Router
	Cipher   secretport.EnvelopeCipher
	Rotators secretport.EnvelopeRotatorSink
}

func BindStore(in StoreInputs) (out api.Store, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.systemupdate.store requires datastore router")
	}
	repo := store.NewRepository(in.Router.For(store.OwnerID), in.Cipher)
	if in.Rotators != nil {
		if err := in.Rotators.AddRotator(secretport.EnvelopeRotator{
			ID:     "domains.systemupdate",
			Rotate: repo.RotateEnvelopes,
		}); err != nil {
			return nil, err
		}
	}
	return repo, nil
}

type Inputs struct {
	Routes    transport.Routes
	Store     api.Store
	Feed      release.FeedClient
	Host      release.HostAgent
	Secrets   secretport.Reader
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Clock     clock.Source
	Random    io.Reader
}

func Register(in Inputs) error {
	if in.Routes == nil || in.Store == nil || in.Feed == nil || in.Host == nil || in.Guard == nil || in.Responder == nil || in.Audit == nil {
		return errors.New("domains.systemupdate.http requires routes, store, feed client, host agent, guard, responder, and audit recorder")
	}
	svc := &control.Service{
		Store:   in.Store,
		Feed:    in.Feed,
		Host:    in.Host,
		Secrets: in.Secrets,
		Audit:   in.Audit,
		Clock:   in.Clock,
		Random:  in.Random,
	}
	return httpapi.Register(in.Routes, svc, in.Guard, in.Responder)
}
