package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/control"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/locales"
)

const (
	PermRead   = "admin.system_update.read"
	PermManage = "admin.system_update.manage"
)

type Guard interface {
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Controller interface {
	GetStatus(ctx context.Context) control.Result[release.HostStatus]
	GetSource(ctx context.Context) control.Result[control.SourceView]
	SaveSource(ctx context.Context, actorAccountID string, in control.SaveSourceInput) control.Result[control.SourceView]
	VerifySource(ctx context.Context, actorAccountID string, in control.SaveSourceInput) control.Result[control.VerifySourceResult]
	CheckUpdates(ctx context.Context, preferredLocales []string) control.Result[control.CheckResult]
	StageRelease(ctx context.Context, actorAccountID, targetVersion string) control.Result[release.ReleaseManifest]
	ApplyRelease(ctx context.Context, actorAccountID, requestedAction, targetVersion string) control.Result[control.OperationRecord]
	ListOperations(ctx context.Context, page, pageSize int) control.Result[struct {
		Items []control.OperationRecord
		Total int64
	}]
}

type sourcePayload struct {
	Mode           string   `json:"mode"`
	EffectiveURL   string   `json:"effectiveUrl,omitempty"`
	CustomFeedURL  string   `json:"customFeedUrl,omitempty"`
	Channel        string   `json:"channel"`
	AuthMode       string   `json:"authMode"`
	SecretResource string   `json:"secretResource,omitempty"`
	HasCredentials bool     `json:"hasCredentials"`
	TrustedKeyIDs  []string `json:"trustedKeyIds"`
	LastSequence   uint64   `json:"lastSequence"`
	UpdatedAt      string   `json:"updatedAt,omitempty"`
}

type saveSourceRequest struct {
	Mode           string `json:"mode"`
	CustomFeedURL  string `json:"customFeedUrl"`
	Channel        string `json:"channel"`
	AuthMode       string `json:"authMode"`
	BearerToken    string `json:"bearerToken"`
	SecretResource string `json:"secretResource"`
}

type verifySourcePayload struct {
	Channel        string `json:"channel"`
	Sequence       uint64 `json:"sequence"`
	LatestVersion  string `json:"latestVersion"`
	MatchedKeyID   string `json:"matchedKeyId"`
	TargetPlatform string `json:"targetPlatform"`
	TargetPresent  bool   `json:"targetPresent"`
	ReleaseCount   int    `json:"releaseCount"`
}

type candidatePayload struct {
	Version            string `json:"version"`
	PublishedAt        string `json:"publishedAt"`
	Action             string `json:"action"`
	Allowed            bool   `json:"allowed"`
	BlockReason        string `json:"blockReason,omitempty"`
	MinUpgradeFrom     string `json:"minUpgradeFrom,omitempty"`
	MinRollbackVersion string `json:"minRollbackVersion,omitempty"`
	MigrationNotice    string `json:"migrationNotice,omitempty"`
	ReleaseNote        string `json:"releaseNote,omitempty"`
	TargetAvailable    bool   `json:"targetAvailable"`
	LocallyCached      bool   `json:"locallyCached"`
}

type checkPayload struct {
	Channel        string             `json:"channel"`
	Sequence       uint64             `json:"sequence"`
	LatestVersion  string             `json:"latestVersion"`
	ActiveVersion  string             `json:"activeVersion"`
	TargetPlatform string             `json:"targetPlatform"`
	Releases       []candidatePayload `json:"releases"`
}

type stageRequest struct {
	Version string `json:"version"`
}

type stagePayload struct {
	Version        string `json:"version"`
	Channel        string `json:"channel"`
	TargetPlatform string `json:"targetPlatform"`
	ArchiveSHA256  string `json:"archiveSha256"`
	ArchiveBytes   int64  `json:"archiveBytes"`
	BinaryCount    int    `json:"binaryCount"`
}

type applyRequest struct {
	Action  string `json:"action"`
	Version string `json:"version"`
}

type operationPayload struct {
	OperationID    string `json:"operationId"`
	Action         string `json:"action"`
	FromVersion    string `json:"fromVersion"`
	TargetVersion  string `json:"targetVersion"`
	Status         string `json:"status"`
	FailureReason  string `json:"failureReason,omitempty"`
	ActorAccountID string `json:"actorAccountId"`
	CreatedAt      string `json:"createdAt"`
	CompletedAt    string `json:"completedAt,omitempty"`
}

func Register(routes transport.Routes, svc Controller, guard Guard, resp transport.Responder) error {
	defs := []transport.Route{
		{
			ID:             "GET /api/v1/admin/system-update/status",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/system-update/status",
			OperationOwner: "systemupdate",
			OperationName:  "GET /api/v1/admin/system-update/status",
			Permission:     PermRead,
			Handle: guard.RequirePermission(PermRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				res := svc.GetStatus(r.Context())
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				resp.OK(w, r, res.Value)
			}),
		},
		{
			ID:             "GET /api/v1/admin/system-update/source",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/system-update/source",
			OperationOwner: "systemupdate",
			OperationName:  "GET /api/v1/admin/system-update/source",
			Permission:     PermRead,
			Handle: guard.RequirePermission(PermRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				res := svc.GetSource(r.Context())
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				resp.OK(w, r, projectSource(res.Value))
			}),
		},
		{
			ID:             "PUT /api/v1/admin/system-update/source",
			Method:         http.MethodPut,
			Path:           "/api/v1/admin/system-update/source",
			OperationOwner: "systemupdate",
			OperationName:  "PUT /api/v1/admin/system-update/source",
			Permission:     PermManage,
			Handle: guard.RequireBearerOnly(PermManage, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				var body saveSourceRequest
				if !resp.Decode(w, r, &body) {
					return
				}
				res := svc.SaveSource(r.Context(), p.AccountID, control.SaveSourceInput{
					Mode:           body.Mode,
					CustomFeedURL:  body.CustomFeedURL,
					Channel:        body.Channel,
					AuthMode:       body.AuthMode,
					BearerToken:    body.BearerToken,
					SecretResource: body.SecretResource,
				})
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				resp.OK(w, r, projectSource(res.Value))
			}),
		},
		{
			ID:             "POST /api/v1/admin/system-update/source/verify",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/system-update/source/verify",
			OperationOwner: "systemupdate",
			OperationName:  "POST /api/v1/admin/system-update/source/verify",
			Permission:     PermManage,
			Handle: guard.RequireBearerOnly(PermManage, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				var body saveSourceRequest
				if !resp.Decode(w, r, &body) {
					return
				}
				res := svc.VerifySource(r.Context(), p.AccountID, control.SaveSourceInput{
					Mode:           body.Mode,
					CustomFeedURL:  body.CustomFeedURL,
					Channel:        body.Channel,
					AuthMode:       body.AuthMode,
					BearerToken:    body.BearerToken,
					SecretResource: body.SecretResource,
				})
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				v := res.Value
				resp.OK(w, r, verifySourcePayload{
					Channel:        v.Channel,
					Sequence:       v.Sequence,
					LatestVersion:  v.LatestVersion,
					MatchedKeyID:   v.MatchedKeyID,
					TargetPlatform: v.TargetPlatform,
					TargetPresent:  v.TargetPresent,
					ReleaseCount:   v.ReleaseCount,
				})
			}),
		},
		{
			ID:             "POST /api/v1/admin/system-update/check",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/system-update/check",
			OperationOwner: "systemupdate",
			OperationName:  "POST /api/v1/admin/system-update/check",
			Permission:     PermRead,
			Handle: guard.RequirePermission(PermRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				res := svc.CheckUpdates(r.Context(), transport.AcceptedLocales(r.Context()))
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				v := res.Value
				list := make([]candidatePayload, 0, len(v.Releases))
				for _, item := range v.Releases {
					list = append(list, candidatePayload{
						Version:            item.Version,
						PublishedAt:        item.PublishedAt.UTC().Format(time.RFC3339),
						Action:             string(item.Action),
						Allowed:            item.Allowed,
						BlockReason:        item.BlockReason,
						MinUpgradeFrom:     item.MinUpgradeFrom,
						MinRollbackVersion: item.MinRollbackVersion,
						MigrationNotice:    item.MigrationNotice,
						ReleaseNote:        item.ReleaseNote,
						TargetAvailable:    item.TargetAvailable,
						LocallyCached:      item.LocallyCached,
					})
				}
				resp.OK(w, r, checkPayload{
					Channel:        v.Channel,
					Sequence:       v.Sequence,
					LatestVersion:  v.LatestVersion,
					ActiveVersion:  v.ActiveVersion,
					TargetPlatform: v.TargetPlatform,
					Releases:       list,
				})
			}),
		},
		{
			ID:             "POST /api/v1/admin/system-update/stage",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/system-update/stage",
			OperationOwner: "systemupdate",
			OperationName:  "POST /api/v1/admin/system-update/stage",
			Permission:     PermManage,
			Handle: guard.RequireBearerOnly(PermManage, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				var body stageRequest
				if !resp.Decode(w, r, &body) {
					return
				}
				res := svc.StageRelease(r.Context(), p.AccountID, body.Version)
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				m := res.Value
				resp.OK(w, r, stagePayload{
					Version:        m.Version,
					Channel:        m.Channel,
					TargetPlatform: m.Target.Name(),
					ArchiveSHA256:  m.Archive.SHA256,
					ArchiveBytes:   m.Archive.Bytes,
					BinaryCount:    len(m.Binaries),
				})
			}),
		},
		{
			ID:             "POST /api/v1/admin/system-update/apply",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/system-update/apply",
			OperationOwner: "systemupdate",
			OperationName:  "POST /api/v1/admin/system-update/apply",
			Permission:     PermManage,
			Handle: guard.RequireBearerOnly(PermManage, func(w http.ResponseWriter, r *http.Request, p access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				var body applyRequest
				if !resp.Decode(w, r, &body) {
					return
				}
				res := svc.ApplyRelease(r.Context(), p.AccountID, body.Action, body.Version)
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				resp.Created(w, r, projectOperation(res.Value))
			}),
		},
		{
			ID:             "GET /api/v1/admin/system-update/operations",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/system-update/operations",
			OperationOwner: "systemupdate",
			OperationName:  "GET /api/v1/admin/system-update/operations",
			Permission:     PermRead,
			Handle: guard.RequirePermission(PermRead, func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
				w.Header().Set("Cache-Control", "no-store")
				pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
				if len(errs) > 0 {
					transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "systemupdate.invalid_pagination", nil, errs...)
					return
				}
				res := svc.ListOperations(r.Context(), pg.Page, pg.PageSize)
				if res.Outcome != control.OutcomeOK {
					writeOutcomeError(resp, w, r, res)
					return
				}
				transport.ReportResult(r.Context(), transport.Succeeded)
				items := make([]operationPayload, 0, len(res.Value.Items))
				for _, op := range res.Value.Items {
					items = append(items, projectOperation(op))
				}
				hasMore := int64(pg.Page*pg.PageSize) < res.Value.Total
				resp.OK(w, r, items, &transport.Meta{
					Page: &transport.PageMeta{
						Page:     pg.Page,
						PageSize: pg.PageSize,
						Total:    res.Value.Total,
						HasMore:  hasMore,
					},
				})
			}),
		},
	}

	for _, rt := range defs {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func projectSource(v control.SourceView) sourcePayload {
	out := sourcePayload{
		Mode:           v.Mode,
		EffectiveURL:   v.EffectiveURL,
		CustomFeedURL:  v.CustomFeedURL,
		Channel:        v.Channel,
		AuthMode:       v.AuthMode,
		SecretResource: v.SecretResource,
		HasCredentials: v.HasCredentials,
		TrustedKeyIDs:  v.TrustedKeyIDs,
		LastSequence:   v.LastSequence,
	}
	if v.UpdatedAt != nil {
		out.UpdatedAt = v.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func projectOperation(op control.OperationRecord) operationPayload {
	out := operationPayload{
		OperationID:    op.OperationID,
		Action:         op.Action,
		FromVersion:    op.FromVersion,
		TargetVersion:  op.TargetVersion,
		Status:         op.Status,
		FailureReason:  op.FailureReason,
		ActorAccountID: op.ActorAccountID,
		CreatedAt:      op.CreatedAt.UTC().Format(time.RFC3339),
	}
	if op.CompletedAt != nil {
		out.CompletedAt = op.CompletedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func writeOutcomeError[T any](resp transport.Responder, w http.ResponseWriter, r *http.Request, res control.Result[T]) {
	cat := locales.Catalog()
	switch res.Outcome {
	case control.OutcomeInvalidSource:
		transport.WriteError(resp, w, r, cat, http.StatusUnprocessableEntity, "systemupdate.invalid_source", nil)
	case control.OutcomeInvalidVersion:
		transport.WriteError(resp, w, r, cat, http.StatusUnprocessableEntity, "systemupdate.invalid_version", nil)
	case control.OutcomeBlockedAddress:
		transport.WriteError(resp, w, r, cat, http.StatusUnprocessableEntity, "systemupdate.blocked_address", nil)
	case control.OutcomeTargetMissing:
		transport.WriteError(resp, w, r, cat, http.StatusUnprocessableEntity, "systemupdate.target_missing", map[string]any{"target": res.TargetPlatform})
	case control.OutcomeVersionNotFound:
		transport.WriteError(resp, w, r, cat, http.StatusNotFound, "systemupdate.version_not_found", map[string]any{"version": res.Version})
	case control.OutcomeSourceNotConfigured:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.source_not_configured", nil)
	case control.OutcomeHostNotManaged:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.host_not_managed", nil)
	case control.OutcomeOperationBusy:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.operation_busy", nil)
	case control.OutcomeAlreadyOnVersion:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.already_on_version", nil)
	case control.OutcomeActionDirectionMismatch:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.action_direction_mismatch", nil)
	case control.OutcomeUpgradeBaseTooOld:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.upgrade_base_too_old", map[string]any{"minVersion": res.MinUpgradeFrom})
	case control.OutcomeRollbackBlockedBySchema:
		transport.WriteError(resp, w, r, cat, http.StatusConflict, "systemupdate.rollback_blocked_by_schema", map[string]any{"minRollbackVersion": res.MinRollbackVersion})
	case control.OutcomeUntrustedSignature:
		transport.WriteError(resp, w, r, cat, http.StatusBadGateway, "systemupdate.untrusted_signature", nil)
	case control.OutcomeFeedExpired:
		transport.WriteError(resp, w, r, cat, http.StatusBadGateway, "systemupdate.feed_expired", nil)
	case control.OutcomeInvalidContract:
		transport.WriteError(resp, w, r, cat, http.StatusBadGateway, "systemupdate.invalid_contract", nil)
	case control.OutcomeFeedUnavailable:
		if res.Err != nil {
			transport.ReportResult(r.Context(), transport.Failure(res.Err))
		}
		transport.WriteError(resp, w, r, cat, http.StatusServiceUnavailable, "systemupdate.feed_unavailable", nil)
	default:
		if res.Err != nil {
			transport.ReportResult(r.Context(), transport.Failure(res.Err))
		}
		transport.WriteError(resp, w, r, cat, http.StatusServiceUnavailable, "systemupdate.service_unavailable", nil)
	}
}
