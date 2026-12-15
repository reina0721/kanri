package compat_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
)

// TestAdminUserProvisioningEmbedded verifies the full serverfull POST /api/v1/admin/users
// flow against the real embedded SQLite engine (real RBAC ValidateRoles + AssignInitialRoles,
// real Teams ValidateTeamsExist + AssignAccountTeams, real Profiles SeedWithMeta).
func TestAdminUserProvisioningEmbedded(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kanri-provisioning.db")
	srv := fixtures.StartEmbedded(t, "dev", dbPath, nil)
	admin := newAPIClient(t, srv)

	// 1. Bootstrap initial super_admin.
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/auth/bootstrap", map[string]any{
		"email":    "admin@example.test",
		"username": "adminroot",
		"password": "ChangeMe123!",
	}, nil)

	// 2. Create departments matching CSV team slugs.
	bus1 := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/teams", map[string]any{
		"slug": "bus1",
		"name": "1部",
		"kind": "department",
	}, nil))
	bus1ID, _ := bus1["teamId"].(string)
	if bus1ID == "" {
		t.Fatalf("expected teamId from POST /api/v1/teams, got %+v", bus1)
	}

	// 3. Provision employee with default role (empty roles), teamId, Chinese department & jobTitle.
	created := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":      "rachel@example.com",
		"username":   "rachel",
		"password":   "ChangeMe123!",
		"nickname":   "Rachel",
		"teamIds":    []string{bus1ID},
		"department": "一部",
		"jobTitle":   "部长",
	}, nil))
	if created["username"] != "rachel" || created["email"] != "rachel@example.com" {
		t.Fatalf("unexpected created payload: %+v", created)
	}
	if created["createdAt"] == "" {
		t.Fatalf("expected non-empty createdAt, got %+v", created)
	}

	// 4. Duplicate email returns 409 Conflict (not 503).
	status, raw, _ := admin.doJSON(http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":    "rachel@example.com",
		"username": "rachel2",
		"password": "ChangeMe123!",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate email, got %d: %s", status, string(raw))
	}

	// 5. Duplicate username (case-insensitive) returns 409 Conflict (not 503).
	status, raw, _ = admin.doJSON(http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":    "rachel-dup@example.com",
		"username": "Rachel",
		"password": "ChangeMe123!",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate username, got %d: %s", status, string(raw))
	}

	// 6. Unknown role returns 422 Unprocessable Entity (not 503).
	status, raw, _ = admin.doJSON(http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":    "badrole@example.com",
		"username": "badrole",
		"password": "ChangeMe123!",
		"roles":    []string{"no_such_role"},
	}, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unknown role, got %d: %s", status, string(raw))
	}

	// 7. Unknown team returns 422 Unprocessable Entity (not 503).
	status, raw, _ = admin.doJSON(http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":    "badteam@example.com",
		"username": "badteam",
		"password": "ChangeMe123!",
		"teamIds":  []string{"nonexistent-team-id"},
	}, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unknown team, got %d: %s", status, string(raw))
	}
}
