//go:build console_e2e

package compat_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

// TestConsoleUpdateRole starts a disposable serverfull instance for the built Console.
func TestConsoleUpdateRole(t *testing.T) {
	if os.Getenv("KANRI_TEST_MONGODB_URI") == "" {
		t.Fatal("the browser test requires KANRI_TEST_MONGODB_URI pointing to a dedicated test replica")
	}
	_, db := mongotest.MongoDatabase(t, 0)
	site := fixtures.Start(t, "dev", db)
	admin := newAPIClient(t, site)
	admin.mustJSON(201, "POST", "/api/v1/auth/bootstrap", map[string]any{
		"email": "admin@example.test", "username": "administrator", "password": "TestAdminPassword#72",
	}, nil)
	role := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/admin/rbac/roles", map[string]any{
		"name": "update_operator",
	}, nil))
	admin.mustJSON(200, "PUT", fmt.Sprintf("/api/v1/admin/rbac/roles/%s/permissions", role["roleId"]), map[string]any{
		"permissions": []string{"admin.system_update.read"},
	}, nil)
	user := mustDataMap(t, admin.mustJSON(201, "POST", "/api/v1/admin/users", map[string]any{
		"email": "operator@example.test", "username": "operator", "password": "TestOperatorPassword#72",
	}, nil))
	admin.mustJSON(200, "PUT", fmt.Sprintf("/api/v1/admin/users/%.0f/roles", user["uid"]), map[string]any{
		"roles": []string{"update_operator"},
	}, nil)

	cmd := exec.CommandContext(t.Context(), "node", "--test", "e2e/update-role.browser.ts")
	cmd.Dir = filepath.Join("..", "..", "..", "console")
	cmd.Env = append(os.Environ(), "KANRI_E2E_SITE="+site.URL)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Console role assignment: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
