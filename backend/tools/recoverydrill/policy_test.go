package recoverydrill

import (
	"strings"
	"testing"
	"time"
)

func TestPolicyRequiresThreeIndependentDurationsAndIsolatedScope(t *testing.T) {
	const valid = `{"scope":"fresh-loopback-replicas","backupInterval":"2s","rto":"3m","rpo":"5s"}`
	p, err := readPolicy(strings.NewReader(valid))
	if err != nil || p.RPO != 5*time.Second || p.RTO != 3*time.Minute || p.BackupInterval != 2*time.Second {
		t.Fatal("independent drill configuration", p, err)
	}
	for _, bad := range []string{"", valid + " true", strings.Replace(valid, "fresh-loopback-replicas", "production", 1), strings.Replace(valid, `"rpo":"5s"`, `"rpo":"0"`, 1), strings.Replace(valid, `,"rpo":"5s"`, "", 1), strings.Replace(valid, `"rto":"3m"`, `"rto":"-1s"`, 1), strings.Replace(valid, `"backupInterval":"2s"`, `"backupInterval":2`, 1), strings.Replace(valid, `"backupInterval":"2s"`, `"rpo":"2s"`, 1), strings.Replace(valid, "scope", "uri", 1)} {
		if _, err := readPolicy(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid policy")
		}
	}
}

func TestPolicyThresholdsIncludeEquality(t *testing.T) {
	p := policy{RPO: 7 * time.Second, RTO: 9 * time.Second}
	for _, tc := range []struct {
		rpo, rto      time.Duration
		loss, service bool
	}{
		{p.RPO, p.RTO, true, true}, {p.RPO + 1, p.RTO, false, true}, {p.RPO, p.RTO + 1, true, false}, {-1, -1, false, false},
	} {
		loss, service := p.meets(tc.rpo, tc.rto)
		if loss != tc.loss || service != tc.service {
			t.Fatal("goal classification", tc)
		}
	}
}
