//go:build !windows

package mongotest

import (
	"os"
	"testing"
)

func PrivateDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal("could not isolate fixture directory")
	}
	return dir
}
