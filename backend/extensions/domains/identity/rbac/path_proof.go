package rbac

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
)

type PathProofInputs struct {
	Source interface {
		AllowedPermission(context.Context, access.Principal, string) (bool, error)
		AllowedPermissionDirect(context.Context, access.Principal, string) (bool, error)
	}
	PermissionChecks       interface{ AddPermissionCheck(access.PermissionCheck) error }
	DirectPermissionChecks interface{ AddDirectPermissionCheck(access.DirectPermissionCheck) error }
}

func ContributePath(in PathProofInputs) error {
	if err := in.PermissionChecks.AddPermissionCheck(in.Source.AllowedPermission); err != nil {
		return err
	}
	if in.DirectPermissionChecks != nil {
		if err := in.DirectPermissionChecks.AddDirectPermissionCheck(in.Source.AllowedPermissionDirect); err != nil {
			return err
		}
	}
	return nil
}
