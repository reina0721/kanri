package rbac

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type TeamCleanupInputs struct {
	Router datastore.Router
	Cache  store.CacheInvalidator
	Out    content.TeamCleanupSink
}

func RegisterTeamCleanup(in TeamCleanupInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.rbac.team-cleanup requires datastore router and team cleanup sink")
	}
	rb := &store.RBAC{
		Router: in.Router,
		Handle: in.Router.For(store.OwnerID),
		Cache:  in.Cache,
	}
	return in.Out.AddTeamCleanupHook(content.TeamCleanupHook{
		ID: "rbac",
		InspectImpact: func(ctx context.Context, teamID string) (content.TeamImpact, error) {
			cnt, err := rb.CountTeamBindings(ctx, teamID)
			if err != nil {
				return content.TeamImpact{}, err
			}
			return content.TeamImpact{
				Domain: "rbac",
				Counts: map[string]int64{
					"teamRoleBindings": cnt,
				},
			}, nil
		},
		PurgeTeam: func(ctx context.Context, teamID string, _ int64) error {
			return rb.PurgeTeamBindings(ctx, teamID)
		},
	})
}
