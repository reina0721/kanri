//go:build !windows

package winint

import "errors"

func (noopRegistrar) SupportsOnDemand() bool { return false }

func (noopRegistrar) RegisterRootWithHydration(_, _, _ string, _ bool) error { return nil }

func (noopRegistrar) ConnectSyncRoot(_ string, _ FetchDataCallback) error { return nil }

func (noopRegistrar) DisconnectSyncRoot(_ string) error { return nil }

func (noopRegistrar) CreatePlaceholder(_, _, _ string, _, _ int64) error {
	return errors.New("cfapi on-demand unavailable on non-Windows platform")
}

func (noopRegistrar) HydrateFile(_ string) error { return nil }

func (noopRegistrar) DehydrateFile(_ string) error { return nil }
