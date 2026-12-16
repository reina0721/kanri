package acl

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
)

type RoleLifecycleInputs struct {
	Store api.Store
	Out   content.RoleLifecycleSink
}

func RegisterRoleLifecycle(in RoleLifecycleInputs) error {
	if in.Store == nil || in.Out == nil {
		return errors.New("domains.acl.role-lifecycle requires acl store and role lifecycle sink")
	}
	rs, ok := in.Store.(api.RoleRuleStore)
	if !ok {
		return nil
	}
	return in.Out.AddRoleLifecycleHook(content.RoleLifecycleHook{
		ID: "acl",
		InspectImpact: func(ctx context.Context, roleName string) (content.RoleImpact, error) {
			cnt, err := rs.CountRulesForRole(ctx, roleName)
			if err != nil {
				return content.RoleImpact{}, err
			}
			return content.RoleImpact{
				Domain: "acl",
				Counts: map[string]int64{
					"rules": cnt,
				},
			}, nil
		},
		OnRoleRenamed: func(ctx context.Context, oldName, newName string, now int64) error {
			_, err := rs.RenameRoleInRules(ctx, oldName, newName, now)
			return err
		},
		OnRoleDeleted: func(ctx context.Context, roleName string, now int64) error {
			_, err := rs.PurgeRulesForRole(ctx, roleName, now)
			return err
		},
	})
}
