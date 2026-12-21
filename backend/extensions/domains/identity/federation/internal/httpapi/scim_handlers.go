package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/store"
)

const scimContentType = "application/scim+json; charset=utf-8"

func writeSCIM(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", scimContentType)
	w.WriteHeader(status)
	if payload != nil {
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func writeSCIMError(w http.ResponseWriter, status int, detail string) {
	writeSCIM(w, status, map[string]any{
		"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
		"status":  status,
		"detail":  detail,
	})
}

func (h Handlers) authenticateSCIM(w http.ResponseWriter, r *http.Request) (api.SCIMToken, bool) {
	cfg := h.cfg(r.Context())
	if !cfg.SCIMEnabled {
		writeSCIMError(w, http.StatusForbidden, "SCIM 2.0 provisioning is disabled")
		return api.SCIMToken{}, false
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authz, "Bearer ") {
		writeSCIMError(w, http.StatusUnauthorized, "Missing SCIM bearer token")
		return api.SCIMToken{}, false
	}
	rawToken := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
	if !strings.HasPrefix(rawToken, api.SCIMTokenPrefix) {
		writeSCIMError(w, http.StatusUnauthorized, "Invalid SCIM bearer token")
		return api.SCIMToken{}, false
	}
	tok, found, err := h.Store.FindSCIMTokenByHash(r.Context(), store.HashToken(rawToken))
	if err != nil || !found {
		writeSCIMError(w, http.StatusUnauthorized, "Invalid or revoked SCIM bearer token")
		return api.SCIMToken{}, false
	}
	_ = h.Store.TouchSCIMToken(r.Context(), tok.TokenID, h.now().UnixMilli())
	return tok, true
}

func (h Handlers) scimServiceProviderConfig(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authenticateSCIM(w, r); !ok {
		return
	}
	writeSCIM(w, http.StatusOK, map[string]any{
		"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
		"patch":   map[string]any{"supported": true},
		"bulk":    map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":  map[string]any{"supported": true, "maxResults": 200},
		"changePassword": map[string]any{"supported": false},
		"sort":    map[string]any{"supported": false},
		"etag":    map[string]any{"supported": false},
		"authenticationSchemes": []map[string]any{
			{"name": "OAuth Bearer Token", "type": "oauthbearertoken", "primary": true},
		},
	})
}

type scimEnterpriseUserExt struct {
	Department string `json:"department"`
	Manager    *struct {
		Value string `json:"value"`
	} `json:"manager"`
}

type scimUserPayload struct {
	UserName       string                 `json:"userName"`
	DisplayName    string                 `json:"displayName"`
	Active         *bool                  `json:"active"`
	EnterpriseUser *scimEnterpriseUserExt `json:"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"`
	Emails         []struct {
		Value   string `json:"value"`
		Primary bool   `json:"primary"`
	} `json:"emails"`
	Name struct {
		Formatted string `json:"formatted"`
	} `json:"name"`
}

func (h Handlers) syncSCIMManager(ctx context.Context, accountID, managerRef, actorID string, now int64) {
	if h.Teams == nil || strings.TrimSpace(accountID) == "" {
		return
	}
	mgrID := strings.TrimSpace(managerRef)
	if mgrID != "" && strings.Contains(mgrID, "@") && h.Accounts != nil {
		if mgrAcc, found, err := h.Accounts.LookupAccountByEmail(ctx, strings.ToLower(mgrID)); err == nil && found {
			mgrID = mgrAcc.AccountID
		} else {
			return
		}
	}
	// Best-effort reporting manager synchronization from SCIM enterprise user extension.
	_ = h.Teams.SyncReportingManager(ctx, accountID, mgrID, actorID, now)
}

func (p scimUserPayload) resolveEmail() string {
	for _, e := range p.Emails {
		if e.Primary && strings.TrimSpace(e.Value) != "" {
			return strings.ToLower(strings.TrimSpace(e.Value))
		}
	}
	for _, e := range p.Emails {
		if strings.TrimSpace(e.Value) != "" {
			return strings.ToLower(strings.TrimSpace(e.Value))
		}
	}
	if strings.Contains(p.UserName, "@") {
		return strings.ToLower(strings.TrimSpace(p.UserName))
	}
	return ""
}

func scimUserResource(acc api.FederatedAccount) map[string]any {
	return map[string]any{
		"schemas":  []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"id":       acc.AccountID,
		"userName": acc.Email,
		"active":   !acc.Banned,
		"emails": []map[string]any{
			{"value": acc.Email, "primary": true},
		},
	}
}

func parseSCIMPagination(r *http.Request) (startIndex, count int) {
	startIndex = 1
	count = 100
	if raw := strings.TrimSpace(r.URL.Query().Get("startIndex")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 {
			startIndex = v
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("count")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 {
			count = v
		}
	}
	if count > 200 {
		count = 200
	}
	return startIndex, count
}

func (h Handlers) scimListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authenticateSCIM(w, r); !ok {
		return
	}
	startIndex, count := parseSCIMPagination(r)
	resources := []map[string]any{}
	totalResults := int64(0)
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	if filter != "" && h.Accounts != nil {
		// Support standard Okta/Entra filter: userName eq "alice@corp.com"
		if idx := strings.Index(strings.ToLower(filter), "eq "); idx >= 0 {
			val := strings.Trim(strings.TrimSpace(filter[idx+3:]), `"'`)
			if acc, found, err := h.Accounts.LookupAccountByEmail(r.Context(), val); err == nil && found {
				resources = append(resources, scimUserResource(acc))
				totalResults = 1
			}
		}
	} else if h.Accounts != nil {
		if lister, ok := h.Accounts.(api.FederatedAccountLister); ok {
			rows, total, err := lister.ListFederatedAccounts(r.Context(), startIndex, count)
			if err != nil {
				writeSCIMError(w, http.StatusInternalServerError, err.Error())
				return
			}
			totalResults = total
			for _, acc := range rows {
				resources = append(resources, scimUserResource(acc))
			}
		}
	}
	writeSCIM(w, http.StatusOK, map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": totalResults,
		"startIndex":   startIndex,
		"itemsPerPage": len(resources),
		"Resources":    resources,
	})
}

func (h Handlers) scimCreateUser(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	var payload scimUserPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeSCIMError(w, http.StatusBadRequest, "Invalid SCIM User JSON")
		return
	}
	email := payload.resolveEmail()
	if email == "" || h.Accounts == nil {
		writeSCIMError(w, http.StatusBadRequest, "userName or email is required")
		return
	}
	name := strings.TrimSpace(payload.DisplayName)
	if name == "" {
		name = strings.TrimSpace(payload.Name.Formatted)
	}
	cfg := h.cfg(r.Context())
	acc, err := h.Accounts.EnsureFederatedAccount(r.Context(), api.FederatedProvisionInput{
		Email:       email,
		Nickname:    name,
		Roles:       []string{cfg.DefaultSSORole},
		ActorID:     "scim:" + tok.TokenID,
		AllowCreate: true,
	})
	if err != nil {
		writeSCIMError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if payload.Active != nil && !*payload.Active {
		_ = h.offboardAccountAtomic(r.Context(), acc.AccountID, "scim_created_inactive", "scim:"+tok.TokenID)
		acc.Banned = true
	}
	if payload.EnterpriseUser != nil && payload.EnterpriseUser.Manager != nil {
		h.syncSCIMManager(r.Context(), acc.AccountID, payload.EnterpriseUser.Manager.Value, "scim:"+tok.TokenID, h.now().UnixMilli())
	}
	_ = h.Store.AppendSyncLog(r.Context(), api.SyncLog{
		Source: "scim", Action: "user.provision", Target: email, Status: "ok", Message: "provisioned account " + acc.AccountID, CreatedAt: h.now().UnixMilli(),
	})
	writeSCIM(w, http.StatusCreated, scimUserResource(acc))
}

func (h Handlers) scimGetUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authenticateSCIM(w, r); !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if h.Accounts == nil {
		writeSCIMError(w, http.StatusInternalServerError, "accounts provisioning unavailable")
		return
	}
	acc, found, err := h.Accounts.LookupAccountByID(r.Context(), id)
	if err != nil || !found {
		writeSCIMError(w, http.StatusNotFound, "User not found")
		return
	}
	writeSCIM(w, http.StatusOK, scimUserResource(acc))
}

func (h Handlers) scimPutUser(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	if h.Accounts == nil {
		writeSCIMError(w, http.StatusInternalServerError, "accounts provisioning unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var payload scimUserPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeSCIMError(w, http.StatusBadRequest, "Invalid SCIM User JSON")
		return
	}
	acc, found, err := h.Accounts.LookupAccountByID(r.Context(), id)
	if err != nil || !found {
		writeSCIMError(w, http.StatusNotFound, "User not found")
		return
	}
	if payload.Active != nil {
		if !*payload.Active {
			if err := h.offboardAccountAtomic(r.Context(), acc.AccountID, "scim_deactivated", "scim:"+tok.TokenID); err != nil {
				writeSCIMError(w, http.StatusInternalServerError, err.Error())
				return
			}
			acc.Banned = true
		} else if acc.Banned {
			if err := h.Accounts.ReactivateAccount(r.Context(), acc.AccountID, "scim:"+tok.TokenID); err != nil {
				writeSCIMError(w, http.StatusInternalServerError, err.Error())
				return
			}
			acc.Banned = false
		}
	}
	if payload.EnterpriseUser != nil && payload.EnterpriseUser.Manager != nil {
		h.syncSCIMManager(r.Context(), acc.AccountID, payload.EnterpriseUser.Manager.Value, "scim:"+tok.TokenID, h.now().UnixMilli())
	}
	writeSCIM(w, http.StatusOK, scimUserResource(acc))
}

func (h Handlers) scimPatchUser(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	if h.Accounts == nil {
		writeSCIMError(w, http.StatusInternalServerError, "accounts provisioning unavailable")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var patch struct {
		Operations []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		} `json:"Operations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeSCIMError(w, http.StatusBadRequest, "Invalid SCIM PatchOp JSON")
		return
	}
	acc, found, err := h.Accounts.LookupAccountByID(r.Context(), id)
	if err != nil || !found {
		writeSCIMError(w, http.StatusNotFound, "User not found")
		return
	}
	for _, op := range patch.Operations {
		path := strings.ToLower(strings.TrimSpace(op.Path))
		var activeVal *bool
		if path == "active" {
			if b, ok := op.Value.(bool); ok {
				activeVal = &b
			}
		} else if path == "" {
			if m, ok := op.Value.(map[string]any); ok {
				if b, ok := m["active"].(bool); ok {
					activeVal = &b
				}
				if ext, ok := m["urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"].(map[string]any); ok {
					if mgr, ok := ext["manager"].(map[string]any); ok {
						if val, ok := mgr["value"].(string); ok {
							h.syncSCIMManager(r.Context(), acc.AccountID, val, "scim:"+tok.TokenID, h.now().UnixMilli())
						}
					}
				}
			}
		} else if strings.HasSuffix(path, "manager") || strings.HasSuffix(path, "manager.value") {
			if strings.EqualFold(strings.TrimSpace(op.Op), "remove") {
				h.syncSCIMManager(r.Context(), acc.AccountID, "", "scim:"+tok.TokenID, h.now().UnixMilli())
			} else if val, ok := op.Value.(string); ok {
				h.syncSCIMManager(r.Context(), acc.AccountID, val, "scim:"+tok.TokenID, h.now().UnixMilli())
			} else if m, ok := op.Value.(map[string]any); ok {
				if val, ok := m["value"].(string); ok {
					h.syncSCIMManager(r.Context(), acc.AccountID, val, "scim:"+tok.TokenID, h.now().UnixMilli())
				}
			}
		}
		if activeVal != nil {
			if !*activeVal {
				if err := h.offboardAccountAtomic(r.Context(), acc.AccountID, "scim_patch_deactivated", "scim:"+tok.TokenID); err != nil {
					writeSCIMError(w, http.StatusInternalServerError, err.Error())
					return
				}
				acc.Banned = true
			} else if acc.Banned {
				if err := h.Accounts.ReactivateAccount(r.Context(), acc.AccountID, "scim:"+tok.TokenID); err != nil {
					writeSCIMError(w, http.StatusInternalServerError, err.Error())
					return
				}
				acc.Banned = false
			}
		}
	}
	writeSCIM(w, http.StatusOK, scimUserResource(acc))
}

func (h Handlers) scimDeleteUser(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := h.offboardAccountAtomic(r.Context(), id, "scim_deleted", "scim:"+tok.TokenID); err != nil {
		writeSCIMError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// offboardAccountAtomic executes enterprise-grade atomic offboarding:
// 1) Ban account + revoke all interactive web sessions
// 2) Revoke all Personal Access Tokens
// 3) Revoke & remotely wipe all desktop/mobile sync clients (configurable via scimOffboardRemoteWipe)
// 4) Remove account from SCIM-synced teams/departments
func (h Handlers) offboardAccountAtomic(ctx context.Context, accountID, reason, actorID string) error {
	now := h.now().UnixMilli()
	cfg := h.cfg(ctx)
	if h.Accounts != nil {
		if err := h.Accounts.OffboardAccount(ctx, accountID, reason, actorID); err != nil {
			return err
		}
	}
	if h.PATRevoker != nil {
		_ = h.PATRevoker.RevokeAllForAccount(ctx, accountID)
	}
	if h.SyncWiper != nil {
		_ = h.SyncWiper.WipeAllClientsForAccount(ctx, accountID, cfg.SCIMOffboardRemoteWipe, now)
	}
	if h.Teams != nil {
		if allRemover, ok := h.Teams.(interface {
			RemoveAllMembershipsForAccount(ctx context.Context, accountID string, now int64) (int64, error)
		}); ok {
			_, _ = allRemover.RemoveAllMembershipsForAccount(ctx, accountID, now)
		} else {
			_ = h.Teams.RemoveAccountFromSource(ctx, accountID, "scim", now)
		}
	}
	_ = h.Store.AppendSyncLog(ctx, api.SyncLog{
		Source:    "scim",
		Action:    "user.offboard",
		Target:    accountID,
		Status:    "ok",
		Message:   reason,
		CreatedAt: now,
	})
	_ = audit.Emit(ctx, h.Audit, audit.Event{
		Action:  auditSCIMOffboard,
		Actor:   audit.Ref("actor", actorID),
		Object:  audit.UUID(accountID),
		Outcome: audit.Succeeded,
	})
	return nil
}

type scimGroupPayload struct {
	ExternalID  string `json:"externalId"`
	DisplayName string `json:"displayName"`
	Members     []struct {
		Value string `json:"value"`
	} `json:"members"`
}

func (h Handlers) scimListGroups(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authenticateSCIM(w, r); !ok {
		return
	}
	startIndex, count := parseSCIMPagination(r)
	resources := []map[string]any{}
	totalResults := int64(0)
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	var matchName string
	if filter != "" {
		if idx := strings.Index(strings.ToLower(filter), "eq "); idx >= 0 {
			matchName = strings.Trim(strings.TrimSpace(filter[idx+3:]), `"'`)
		}
	}
	if h.Teams != nil {
		if lister, ok := h.Teams.(api.ExternalTeamLister); ok {
			rows, total, err := lister.ListExternalTeams(r.Context(), "", startIndex, count)
			if err != nil {
				writeSCIMError(w, http.StatusInternalServerError, err.Error())
				return
			}
			totalResults = total
			for _, g := range rows {
				if matchName != "" && !strings.EqualFold(g.Name, matchName) && !strings.EqualFold(g.ExternalID, matchName) {
					continue
				}
				res := map[string]any{
					"schemas":     []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
					"id":          g.TeamID,
					"displayName": g.Name,
				}
				if g.ExternalID != "" {
					res["externalId"] = g.ExternalID
				}
				resources = append(resources, res)
			}
			if matchName != "" {
				totalResults = int64(len(resources))
			}
		}
	}
	writeSCIM(w, http.StatusOK, map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": totalResults,
		"startIndex":   startIndex,
		"itemsPerPage": len(resources),
		"Resources":    resources,
	})
}

func (h Handlers) scimCreateGroup(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	var payload scimGroupPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || strings.TrimSpace(payload.DisplayName) == "" {
		writeSCIMError(w, http.StatusBadRequest, "displayName is required")
		return
	}
	if h.Teams == nil {
		writeSCIMError(w, http.StatusInternalServerError, "teams directory sync unavailable")
		return
	}
	extID := strings.TrimSpace(payload.ExternalID)
	if extID == "" {
		extID = "scim:" + strings.ToLower(strings.TrimSpace(payload.DisplayName))
	}
	now := h.now().UnixMilli()
	teamID, err := h.Teams.UpsertExternalTeam(r.Context(), api.ExternalTeamInput{
		ExternalID: extID,
		Source:     "scim",
		Name:       payload.DisplayName,
		Kind:       "department",
		ActorID:    "scim:" + tok.TokenID,
		Now:        now,
	})
	if err != nil {
		writeSCIMError(w, http.StatusInternalServerError, err.Error())
		return
	}
	members := make([]string, 0, len(payload.Members))
	for _, m := range payload.Members {
		if v := strings.TrimSpace(m.Value); v != "" {
			members = append(members, v)
		}
	}
	_ = h.Teams.SyncExternalMembers(r.Context(), teamID, members, "scim:"+tok.TokenID, now)
	_ = h.Store.AppendSyncLog(r.Context(), api.SyncLog{
		Source: "scim", Action: "group.sync", Target: payload.DisplayName, Status: "ok", Message: "synced team " + teamID, CreatedAt: now,
	})
	writeSCIM(w, http.StatusCreated, map[string]any{
		"schemas":     []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
		"id":          teamID,
		"externalId":  extID,
		"displayName": payload.DisplayName,
	})
}

func (h Handlers) scimPutGroup(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	teamID := strings.TrimSpace(r.PathValue("id"))
	var payload scimGroupPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeSCIMError(w, http.StatusBadRequest, "Invalid SCIM Group JSON")
		return
	}
	if h.Teams != nil {
		members := make([]string, 0, len(payload.Members))
		for _, m := range payload.Members {
			if v := strings.TrimSpace(m.Value); v != "" {
				members = append(members, v)
			}
		}
		_ = h.Teams.SyncExternalMembers(r.Context(), teamID, members, "scim:"+tok.TokenID, h.now().UnixMilli())
	}
	writeSCIM(w, http.StatusOK, map[string]any{
		"schemas":     []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
		"id":          teamID,
		"displayName": payload.DisplayName,
	})
}

func (h Handlers) scimPatchGroup(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	teamID := strings.TrimSpace(r.PathValue("id"))
	var patch struct {
		Operations []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		} `json:"Operations"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeSCIMError(w, http.StatusBadRequest, "Invalid SCIM PatchOp JSON")
		return
	}
	if h.Teams != nil {
		for _, op := range patch.Operations {
			if strings.EqualFold(op.Path, "members") {
				if arr, ok := op.Value.([]any); ok {
					var ids []string
					for _, raw := range arr {
						if m, ok := raw.(map[string]any); ok {
							if v, ok := m["value"].(string); ok && strings.TrimSpace(v) != "" {
								ids = append(ids, strings.TrimSpace(v))
							}
						}
					}
					_ = h.Teams.SyncExternalMembers(r.Context(), teamID, ids, "scim:"+tok.TokenID, h.now().UnixMilli())
				}
			}
		}
	}
	writeSCIM(w, http.StatusOK, map[string]any{
		"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
		"id":      teamID,
	})
}

func (h Handlers) scimDeleteGroup(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.authenticateSCIM(w, r)
	if !ok {
		return
	}
	teamID := strings.TrimSpace(r.PathValue("id"))
	if h.Teams != nil {
		_ = h.Teams.SyncExternalMembers(r.Context(), teamID, nil, "scim:"+tok.TokenID, h.now().UnixMilli())
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Admin SCIM Token Endpoints ---

func (h Handlers) adminListSCIMTokens(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	tokens, err := h.Store.ListSCIMTokens(r.Context())
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	items := make([]map[string]any, 0, len(tokens))
	for _, t := range tokens {
		items = append(items, map[string]any{
			"tokenId":     t.TokenID,
			"name":        t.Name,
			"tokenPrefix": t.TokenPrefix,
			"enabled":     t.Enabled,
			"lastUsedAt":  t.LastUsedAt,
			"createdBy":   t.CreatedBy,
			"createdAt":   t.CreatedAt,
			"revokedAt":   t.RevokedAt,
		})
	}
	h.Responder.OK(w, r, map[string]any{"items": items})
}

func (h Handlers) adminCreateSCIMToken(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	var req struct {
		Name string `json:"name"`
	}
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		h.writeErr(w, r, http.StatusBadRequest, "federation.invalid_input")
		return
	}
	rawToken := api.SCIMTokenPrefix + h.randHex(24)
	prefix := rawToken[:14]
	created, err := h.Store.CreateSCIMToken(r.Context(), api.SCIMToken{
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   store.HashToken(rawToken),
		Enabled:     true,
		CreatedBy:   principal.AccountID,
		CreatedAt:   h.now().UnixMilli(),
	})
	if err != nil {
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSCIMTokenCreate,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("scim_token", created.TokenID),
		Outcome: audit.Succeeded,
	})
	h.Responder.Created(w, r, map[string]any{
		"tokenId":     created.TokenID,
		"name":        created.Name,
		"tokenPrefix": created.TokenPrefix,
		"token":       rawToken, // returned once
		"createdAt":   created.CreatedAt,
	})
}

func (h Handlers) adminRevokeSCIMToken(w http.ResponseWriter, r *http.Request, principal access.Principal) {
	tokenID := strings.TrimSpace(r.PathValue("tokenId"))
	if err := h.Store.RevokeSCIMToken(r.Context(), tokenID, h.now().UnixMilli()); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "federation.invalid_input")
			return
		}
		h.writeErr(w, r, http.StatusInternalServerError, "federation.internal_error")
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditSCIMTokenRevoke,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("scim_token", tokenID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}
