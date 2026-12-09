package store

import (
	"context"
	"testing"
)

type quotaConfig string

func (c quotaConfig) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	return []byte(c), 1, namespace == "storage.quotas", nil
}

func TestSpaceQuotaPolicy(t *testing.T) {
	for _, test := range []struct {
		config quotaConfig
		want   spaceQuotaPolicy
	}{
		{`{"globalQuotaBytes":1300,"globalWarningPercent":65,"defaultSpaceQuotaBytes":250}`, spaceQuotaPolicy{globalLimit: 1300, globalWarning: 65, defaultSpaceLimit: 250}},
		{`{"globalQuotaBytes":-1,"globalWarningPercent":120,"defaultSpaceQuotaBytes":-5}`, spaceQuotaPolicy{globalWarning: 80}},
		{`{"globalQuotaBytes":"invalid"}`, spaceQuotaPolicy{globalWarning: 80}},
	} {
		if got := loadSpaceQuotaPolicy(t.Context(), test.config); got != test.want {
			t.Errorf("policy for %s = %+v, want %+v", test.config, got, test.want)
		}
	}
}
