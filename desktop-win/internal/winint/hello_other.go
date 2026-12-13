//go:build !windows

package winint

func IsWindowsHelloAvailable() bool { return false }

func PromptWindowsHello(_, _ string) (bool, error) { return false, ErrHelloUnavailable }
