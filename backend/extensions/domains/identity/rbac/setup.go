package rbac

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
)

type PermissionSpec = store.PermissionSpec
type PermissionRegistry = store.PermissionRegistry

func NewPermissionRegistry() *PermissionRegistry {
	return store.NewPermissionRegistry()
}

func PermissionSpecCode(spec PermissionSpec) string {
	return spec.Code
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
	Permissions *PermissionRegistry
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.rbac.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.DescriptorWithPermissions(in.Permissions))
}
