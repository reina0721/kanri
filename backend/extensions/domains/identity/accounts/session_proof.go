package accounts

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

type SessionProofInputs struct {
	Source interface {
		ResolveSession(context.Context, string) (access.Principal, bool, error)
		ResolveSessionDirect(context.Context, string) (access.Principal, bool, error)
	}
	Resolvers interface {
		AddResolver(access.SessionResolver) error
	}
	DirectResolvers interface {
		AddDirectResolver(access.DirectSessionResolver) error
	}
}

func ContributeSession(in SessionProofInputs) error {
	if err := in.Resolvers.AddResolver(in.Source.ResolveSession); err != nil {
		return err
	}
	if in.DirectResolvers != nil {
		if err := in.DirectResolvers.AddDirectResolver(in.Source.ResolveSessionDirect); err != nil {
			return err
		}
	}
	return nil
}
