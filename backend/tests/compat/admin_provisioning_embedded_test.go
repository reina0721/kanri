package compat_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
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

	// 8. Full User Governance Lifecycle E2E:
	//    mustChangePassword -> forced password change -> admin email change -> bulk teams ->
	//    space ownership handover -> bulk soft delete -> recycle-bin summary -> bulk restore ->
	//    delete impact preview -> bulk purge (Sudo + PURGE N).
	mustChange := true
	emp2 := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":              "emp2@example.com",
		"username":           "emp2",
		"password":           "TempPass123!",
		"mustChangePassword": mustChange,
	}, nil))
	emp3 := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":    "emp3@example.com",
		"username": "emp3",
		"password": "ChangeMe123!",
	}, nil))
	emp2UID := int64(emp2["uid"].(float64))
	emp3UID := int64(emp3["uid"].(float64))
	emp2ID := emp2["accountId"].(string)
	emp3ID := emp3["accountId"].(string)
	rachelID := created["accountId"].(string)

	// 8a. Forced password change on first login (403 accounts.password_change_required -> rotate -> 200 login).
	emp2Client := newAPIClient(t, srv)
	status, raw, _ = emp2Client.doJSON(http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    "emp2@example.com",
		"password": "TempPass123!",
	}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 password_change_required, got %d: %s", status, string(raw))
	}
	var errEnv struct {
		Error struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &errEnv); err != nil {
		t.Fatalf("decode password_change_required error: %v", err)
	}
	if errEnv.Error.Code != "accounts.password_change_required" {
		t.Fatalf("expected accounts.password_change_required, got %q", errEnv.Error.Code)
	}
	changeToken, _ := errEnv.Error.Params["changeToken"].(string)
	if changeToken == "" {
		t.Fatalf("expected non-empty changeToken in error.params, got %+v", errEnv.Error.Params)
	}
	// Same password must be rejected (422 accounts.password_unchanged).
	status, _, _ = emp2Client.doJSON(http.MethodPost, "/api/v1/auth/password-change-required", map[string]any{
		"changeToken": changeToken,
		"newPassword": "TempPass123!",
	}, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for reusing current password, got %d", status)
	}
	emp2Client.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/auth/password-change-required", map[string]any{
		"changeToken": changeToken,
		"newPassword": "NewStrongPass456!",
	}, nil)
	emp2Client.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email":    "emp2@example.com",
		"password": "NewStrongPass456!",
	}, nil)

	// 8b. Mint elevated Sudo bearer token for Sudo-protected governance actions.
	sudoData := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/auth/elevated-bearer", map[string]any{
		"password": "ChangeMe123!",
	}, nil))
	sudoToken := sudoData["token"].(string)
	sudoClient := newPATClient(t, srv, sudoToken)

	// 8c. Admin Change Email (Sudo).
	emailChanged := mustDataMap(t, sudoClient.mustJSON(http.StatusOK, http.MethodPatch, "/api/v1/admin/users/"+strconv.FormatInt(emp2UID, 10)+"/email", map[string]any{
		"email": "emp2.new@example.com",
	}, nil))
	if emailChanged["email"] != "emp2.new@example.com" {
		t.Fatalf("unexpected email change payload: %+v", emailChanged)
	}

	// 8d. Bulk Assign Teams (user-centric M users x K teams) + Directory filter by teamId.
	bulkTeams := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/teams/users/bulk", map[string]any{
		"accountIds": []string{emp2ID, emp3ID},
		"teamIds":    []string{bus1ID},
		"mode":       "add",
		"role":       "member",
	}, nil))
	if len(bulkTeams["succeededAccountIds"].([]any)) != 2 {
		t.Fatalf("expected 2 succeeded bulk team assignments, got %+v", bulkTeams)
	}
	teamUsersEnv := admin.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/admin/users?teamId="+bus1ID, nil, nil)
	if len(teamUsersEnv["data"].([]any)) != 3 {
		t.Fatalf("expected 3 users in bus1 (rachel, emp2, emp3), got %d", len(teamUsersEnv["data"].([]any)))
	}

	// 8e. Create space, transfer ownership to emp2, inspect delete-impact (sees ownedSpaces=1 & teamCount=1), then transfer assets to rachel.
	sp := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/spaces", map[string]any{
		"name": "Emp2 Workspace",
		"slug": "emp2-ws",
	}, nil))
	spID := sp["spaceId"].(string)
	admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/spaces/"+spID+"/transfer-owner", map[string]any{
		"targetAccountId": emp2ID,
		"keepPreviousAs":  "editor",
	}, nil)
	impact := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/admin/users/"+strconv.FormatInt(emp2UID, 10)+"/delete-impact", nil, nil))
	domainCounts := impact["domainCounts"].(map[string]any)
	teamsImpact := domainCounts["teams"].(map[string]any)
	spacesImpact := domainCounts["spaces"].(map[string]any)
	if int64(teamsImpact["teamCount"].(float64)) != 1 || int64(spacesImpact["ownedSpaces"].(float64)) != 1 {
		t.Fatalf("expected teamCount=1 and ownedSpaces=1 in delete-impact, got %+v", impact)
	}
	handover := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/users/"+emp2ID+"/transfer-assets", map[string]any{
		"targetAccountId": rachelID,
		"keepPreviousAs":  "none",
		"includeNodes":    true,
	}, nil))
	if handover["targetAccountId"] != rachelID || int64(handover["transferredSpaces"].(float64)) != 1 {
		t.Fatalf("unexpected asset handover response: %+v", handover)
	}

	// 8f. Bulk Soft Delete -> Recycle Bin Summary -> Bulk Restore -> Bulk Soft Delete -> Bulk Purge (Sudo + PURGE 2).
	bsd := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/users/bulk-soft-delete", map[string]any{
		"uids":   []int64{emp2UID, emp3UID},
		"reason": "e2e recycle bin test",
	}, nil))
	if len(bsd["succeededUids"].([]any)) != 2 {
		t.Fatalf("expected 2 bulk soft-deleted, got %+v", bsd)
	}
	rbSum := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/admin/users/recycle-bin/summary", nil, nil))
	if int64(rbSum["totalSoftDeleted"].(float64)) != 2 {
		t.Fatalf("expected totalSoftDeleted=2, got %+v", rbSum)
	}
	br := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/users/bulk-restore", map[string]any{
		"uids": []int64{emp2UID, emp3UID},
	}, nil))
	if len(br["succeededUids"].([]any)) != 2 {
		t.Fatalf("expected 2 bulk restored, got %+v", br)
	}
	// Soft-delete again, then bulk purge: wrong phrase rejected (422), exact "PURGE 2" succeeds.
	admin.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/users/bulk-soft-delete", map[string]any{
		"uids":   []int64{emp2UID, emp3UID},
		"reason": "ready for purge",
	}, nil)
	status, _, _ = sudoClient.doJSON(http.MethodPost, "/api/v1/admin/users/bulk-purge", map[string]any{
		"uids":          []int64{emp2UID, emp3UID},
		"reason":        "e2e purge",
		"confirmPhrase": "WRONG",
	}, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for wrong confirmPhrase, got %d", status)
	}
	bp := mustDataMap(t, sudoClient.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/admin/users/bulk-purge", map[string]any{
		"uids":          []int64{emp2UID, emp3UID},
		"reason":        "e2e purge",
		"confirmPhrase": "PURGE 2",
	}, nil))
	if len(bp["succeededUids"].([]any)) != 2 {
		t.Fatalf("expected 2 bulk purged, got %+v", bp)
	}
	rbSumAfter := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/admin/users/recycle-bin/summary", nil, nil))
	if int64(rbSumAfter["totalSoftDeleted"].(float64)) != 0 {
		t.Fatalf("expected totalSoftDeleted=0 after bulk purge, got %+v", rbSumAfter)
	}
}
