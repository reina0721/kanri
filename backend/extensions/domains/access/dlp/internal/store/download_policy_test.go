package store

import (
	"context"
	"errors"
	"testing"
)

type unavailablePolicy struct{}

func (unavailablePolicy) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return nil, 0, false, errors.New("policy unavailable")
}

func TestDownloadDeniedWhenPolicyUnavailable(t *testing.T) {
	s := Store{runtimeCfg: unavailablePolicy{}}
	decision := s.CheckDownloadIP(t.Context(), "127.0.0.1", nil)
	if decision.Allowed || decision.Reason != "download_policy_unavailable" {
		t.Fatal(decision)
	}
}
