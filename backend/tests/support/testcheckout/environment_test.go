package testcheckout

import (
	"slices"
	"strings"
	"testing"
)

func TestBuildAndRuntimeEnvironmentsIsolatePrivateConfiguration(t *testing.T) {
	t.Setenv("MAIL_DELIVERY_PASSWORD", "private.fixture")
	t.Setenv("GOPROXY", "https://actor:private.fixture@localhost/mod")
	t.Setenv("HTTPS_PROXY", "https://localhost/proxy?key=private.fixture")
	build, run := BuildEnv(), RuntimeEnv()
	if !slices.Contains(build, "GOPROXY=off") {
		t.Fatal("credentialed module proxy should disable public fallback")
	}
	for _, env := range [][]string{build, run} {
		for _, item := range env {
			if strings.Contains(item, "private.fixture") {
				t.Fatal("private input inherited")
			}
		}
	}
	if slices.Contains(run, "GOPROXY=off") {
		t.Fatal("build network policy leaked into runtime")
	}
}
