// Package bootstrap provides the process-local setup coordinator capability.
package bootstrap

import "github.com/reina0721/kanri/backend/contracts/infra/setup"

// Register provides the default Running Mode coordinator when the host starts directly.
// Two-phase Setup Mode startups override this binding via assemble.BuildWithCoordinator.
func Register() (coordinator *setup.Coordinator, err error) {
	return setup.NewRunningCoordinator(), nil
}
