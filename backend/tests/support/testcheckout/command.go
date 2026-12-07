package testcheckout

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

// RejectCommandConfig invokes the real entry point in a private child. The
// failing value belongs to the selected owner and must not reach diagnostics.
func RejectCommandConfig(t *testing.T, entry func(), profile, field string) {
	t.Helper()
	const child = "KANRI_TEST_COMMAND_CHILD"
	if os.Getenv(child) == profile {
		entry()
		t.Fatal("command accepted invalid configuration")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^"+t.Name()+"$")
	cmd.Dir = t.TempDir()
	const marker = "private-invalid-setting-for-test"
	cmd.Env = append(RuntimeEnv(), child+"="+profile, "SERVER_ENV=dev", "DATABASE_NAME=command_fixture", "DATABASE_URI=mongodb://127.0.0.1:1", field+"="+marker)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || ctx.Err() != nil {
		t.Fatalf("unexpected command termination: %v", err)
	}
	var diag struct{ Profile, Field, Phase string }
	if json.Unmarshal(bytes.TrimSpace(output), &diag) != nil || diag.Profile != profile || diag.Field != field || diag.Phase != "assemble" || bytes.Contains(output, []byte(marker)) {
		t.Fatal("expected a single sanitized assembly diagnostic identifying the selected profile and owner field")
	}
}
