package accounts

import (
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

type StoreInputs struct {
	Router   datastore.Router
	Cache    hotcache.Factory
	Clock    clock.Source
	IDPolicy interface{ NextEligible(int64) int64 }
}

type StoreOutputs struct {
	Credentials      api.CredentialStore
	Directory        api.Directory
	StatusDirectory  api.StatusDirectory
	Lifecycle        api.Lifecycle
	Restrictions     api.Restrictions
	Factors          api.Factors
	Roles            api.Roles
	SessionLock      api.SessionLock
	InvitationIssuer api.InvitationIssuer
	VanityUID        api.VanityUID
}

func BindStore(in StoreInputs) (result StoreOutputs, err error) {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	s, err := store.NewWithCache(handle, in.Cache, in.Clock)
	if err != nil {
		return StoreOutputs{}, err
	}
	if handle != nil {
		handle.OnSwitch(s.PurgeCaches)
	}
	if in.IDPolicy != nil {
		s.WithJumpPolicy(in.IDPolicy)
	}
	return StoreOutputs{
		Credentials:      s,
		Directory:        s.Directory(),
		StatusDirectory:  s.StatusDirectory(),
		Lifecycle:        s.Lifecycle(),
		Restrictions:     s,
		Factors:          s,
		Roles:            s,
		SessionLock:      s,
		InvitationIssuer: s,
		VanityUID:        s,
	}, nil
}
