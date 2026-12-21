package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/api"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/locales"
)

const (
	PermFeedbackRead  = "admin.feedback.read"
	PermFeedbackWrite = "admin.feedback.write"
)

var (
	auditFeedbackSubmit = audit.Define("user.feedback.submit")
	auditFeedbackUpdate = audit.Define("admin.feedback.update")
	auditFeedbackReply  = audit.Define("admin.feedback.reply")
	auditFeedbackBulk   = audit.Define("admin.feedback.bulk")
	auditFeedbackDelete = audit.Define("admin.feedback.delete")
)

type Guard interface {
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

type Handlers struct {
	Store        api.Store
	Guard        Guard
	Responder    transport.Responder
	Audit        audit.Recorder
	ProfileCards ProfileCards
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/feedback", Handle: h.Guard.RequireActiveSession(h.createMine)},
		{Method: http.MethodGet, Path: "/api/v1/feedback/mine", Handle: h.Guard.RequireActiveSession(h.listMine)},
		{Method: http.MethodGet, Path: "/api/v1/feedback/mine/{feedbackId}", Handle: h.Guard.RequireActiveSession(h.getMine)},
		{Method: http.MethodPost, Path: "/api/v1/feedback/mine/{feedbackId}/replies", Handle: h.Guard.RequireActiveSession(h.replyMine)},
		{Method: http.MethodPost, Path: "/api/v1/feedback/mine/{feedbackId}/attachments/{blobHash}/preview-session", Handle: h.Guard.RequireActiveSession(h.userPreviewAttachment)},
		{Method: http.MethodPost, Path: "/api/v1/feedback/mine/{feedbackId}/attachments/{blobHash}/download-session", Handle: h.Guard.RequireActiveSession(h.userDownloadAttachment)},
		{Method: http.MethodGet, Path: "/api/v1/admin/feedback", Permission: PermFeedbackRead, Handle: h.Guard.RequirePermission(PermFeedbackRead, h.adminList)},
		{Method: http.MethodGet, Path: "/api/v1/admin/feedback/summary", Permission: PermFeedbackRead, Handle: h.Guard.RequirePermission(PermFeedbackRead, h.adminSummary)},
		{Method: http.MethodGet, Path: "/api/v1/admin/feedback/{feedbackId}", Permission: PermFeedbackRead, Handle: h.Guard.RequirePermission(PermFeedbackRead, h.adminGet)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/feedback/{feedbackId}", Permission: PermFeedbackWrite, Handle: h.Guard.RequirePermission(PermFeedbackWrite, h.adminUpdate)},
		{Method: http.MethodPost, Path: "/api/v1/admin/feedback/{feedbackId}/replies", Permission: PermFeedbackWrite, Handle: h.Guard.RequirePermission(PermFeedbackWrite, h.adminReply)},
		{Method: http.MethodPost, Path: "/api/v1/admin/feedback/bulk", Permission: PermFeedbackWrite, Handle: h.Guard.RequirePermission(PermFeedbackWrite, h.adminBulk)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/feedback/{feedbackId}", Permission: PermFeedbackWrite, Handle: h.Guard.RequirePermission(PermFeedbackWrite, h.adminDelete)},
		{Method: http.MethodPost, Path: "/api/v1/admin/feedback/{feedbackId}/attachments/{blobHash}/preview-session", Permission: PermFeedbackRead, Handle: h.Guard.RequirePermission(PermFeedbackRead, h.adminPreviewAttachment)},
		{Method: http.MethodPost, Path: "/api/v1/admin/feedback/{feedbackId}/attachments/{blobHash}/download-session", Permission: PermFeedbackRead, Handle: h.Guard.RequirePermission(PermFeedbackRead, h.adminDownloadAttachment)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "feedback"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type actorSummaryDTO struct {
	AccountID string `json:"accountId"`
	UID       int64  `json:"uid,omitempty"`
	Username  string `json:"username,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	Avatar    string `json:"avatar,omitempty"`
}

type attachmentInputDTO struct {
	BlobHash string `json:"blobHash"`
	Filename string `json:"filename"`
}

type attachmentDTO struct {
	BlobHash  string `json:"blobHash"`
	Filename  string `json:"filename"`
	MIMEType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
}

type clientContextDTO struct {
	App        string `json:"app,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
	PageURL    string `json:"pageUrl,omitempty"`
	SpaceID    string `json:"spaceId,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	Locale     string `json:"locale,omitempty"`
	Viewport   string `json:"viewport,omitempty"`
	UserAgent  string `json:"userAgent,omitempty"`
}

type feedbackItemDTO struct {
	FeedbackID        string            `json:"feedbackId"`
	TicketNo          int64             `json:"ticketNo"`
	TicketCode        string            `json:"ticketCode"`
	ReporterAccountID string            `json:"reporterAccountId"`
	Reporter          *actorSummaryDTO  `json:"reporter,omitempty"`
	Category          string            `json:"category"`
	Priority          string            `json:"priority"`
	Status            string            `json:"status"`
	Title             string            `json:"title"`
	Description       string            `json:"description"`
	Attachments       []attachmentDTO   `json:"attachments"`
	Tags              []string          `json:"tags"`
	AssigneeAccountID string            `json:"assigneeAccountId,omitempty"`
	Assignee          *actorSummaryDTO  `json:"assignee,omitempty"`
	ResolutionNote    string            `json:"resolutionNote,omitempty"`
	ClientContext     *clientContextDTO `json:"clientContext,omitempty"`
	ReplyCount        int64             `json:"replyCount"`
	LastReplyAt       *string           `json:"lastReplyAt,omitempty"`
	ResolvedAt        *string           `json:"resolvedAt,omitempty"`
	ClosedAt          *string           `json:"closedAt,omitempty"`
	CreatedAt         string            `json:"createdAt"`
	UpdatedAt         string            `json:"updatedAt"`
}

type feedbackReplyDTO struct {
	ReplyID         string           `json:"replyId"`
	FeedbackID      string           `json:"feedbackId"`
	AuthorAccountID string           `json:"authorAccountId"`
	Author          *actorSummaryDTO `json:"author,omitempty"`
	AuthorRole      string           `json:"authorRole"`
	IsInternal      bool             `json:"isInternal"`
	Body            string           `json:"body"`
	Attachments     []attachmentDTO  `json:"attachments"`
	CreatedAt       string           `json:"createdAt"`
	UpdatedAt       string           `json:"updatedAt"`
}

type feedbackDetailDTO struct {
	Item    feedbackItemDTO    `json:"item"`
	Replies []feedbackReplyDTO `json:"replies"`
}

type feedbackSummaryDTO struct {
	Total      int64 `json:"total"`
	Open       int64 `json:"open"`
	Triaging   int64 `json:"triaging"`
	InProgress int64 `json:"inProgress"`
	Resolved   int64 `json:"resolved"`
	Closed     int64 `json:"closed"`
	WontFix    int64 `json:"wontFix"`
	Unassigned int64 `json:"unassigned"`
}

type feedbackListDTO struct {
	Items   []feedbackItemDTO   `json:"items"`
	Summary *feedbackSummaryDTO `json:"summary,omitempty"`
}

type streamGrantDTO struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt string            `json:"expiresAt"`
}

type createFeedbackRequest struct {
	Category      string               `json:"category"`
	Priority      string               `json:"priority"`
	Title         string               `json:"title"`
	Description   string               `json:"description"`
	Attachments   []attachmentInputDTO `json:"attachments"`
	ClientContext *clientContextDTO    `json:"clientContext"`
}

type addReplyRequest struct {
	Body        string               `json:"body"`
	IsInternal  bool                 `json:"isInternal"`
	Attachments []attachmentInputDTO `json:"attachments"`
}

type adminUpdateRequest struct {
	Status            *string   `json:"status"`
	Priority          *string   `json:"priority"`
	Category          *string   `json:"category"`
	AssigneeAccountID *string   `json:"assigneeAccountId"`
	Tags              *[]string `json:"tags"`
	ResolutionNote    *string   `json:"resolutionNote"`
}

type adminBulkRequest struct {
	FeedbackIDs       []string `json:"feedbackIds"`
	Action            string   `json:"action"`
	Status            *string  `json:"status"`
	Priority          *string  `json:"priority"`
	AssigneeAccountID *string  `json:"assigneeAccountId"`
}

type adminBulkResponse struct {
	Affected int64 `json:"affected"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func fmtOptTime(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := fmtTime(*ms)
	return &s
}

func parsePage(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func toAttachmentInputs(in []attachmentInputDTO) []api.AttachmentInput {
	if len(in) == 0 {
		return nil
	}
	out := make([]api.AttachmentInput, 0, len(in))
	for _, a := range in {
		out = append(out, api.AttachmentInput{
			BlobHash: a.BlobHash,
			Filename: a.Filename,
		})
	}
	return out
}

func toAttachmentDTOs(in []api.AttachmentRef) []attachmentDTO {
	if len(in) == 0 {
		return []attachmentDTO{}
	}
	out := make([]attachmentDTO, 0, len(in))
	for _, a := range in {
		out = append(out, attachmentDTO{
			BlobHash:  a.BlobHash,
			Filename:  a.Filename,
			MIMEType:  a.MIMEType,
			SizeBytes: a.SizeBytes,
		})
	}
	return out
}

func (h Handlers) resolveActors(ctx context.Context, ids []string) map[string]actorSummaryDTO {
	if h.ProfileCards == nil || len(ids) == 0 {
		return nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return nil
	}
	cards, err := h.ProfileCards.BatchByAccountIDs(ctx, unique)
	if err != nil {
		return nil
	}
	out := make(map[string]actorSummaryDTO, len(cards))
	for id, c := range cards {
		out[id] = actorSummaryDTO{
			AccountID: c.AccountID,
			UID:       c.UID,
			Username:  c.Username,
			Nickname:  c.Nickname,
			Avatar:    c.Avatar,
		}
	}
	return out
}

func lookupActor(actors map[string]actorSummaryDTO, accountID string) *actorSummaryDTO {
	if accountID == "" || actors == nil {
		return nil
	}
	if a, ok := actors[accountID]; ok {
		cp := a
		return &cp
	}
	return nil
}

func toItemDTO(item api.FeedbackItem, actors map[string]actorSummaryDTO) feedbackItemDTO {
	var ctxDTO *clientContextDTO
	if item.ClientContext != nil {
		ctxDTO = &clientContextDTO{
			App:        item.ClientContext.App,
			AppVersion: item.ClientContext.AppVersion,
			PageURL:    item.ClientContext.PageURL,
			SpaceID:    item.ClientContext.SpaceID,
			NodeID:     item.ClientContext.NodeID,
			Locale:     item.ClientContext.Locale,
			Viewport:   item.ClientContext.Viewport,
			UserAgent:  item.ClientContext.UserAgent,
		}
	}
	tags := item.Tags
	if tags == nil {
		tags = []string{}
	}
	return feedbackItemDTO{
		FeedbackID:        item.FeedbackID,
		TicketNo:          item.TicketNo,
		TicketCode:        item.TicketCode,
		ReporterAccountID: item.ReporterAccountID,
		Reporter:          lookupActor(actors, item.ReporterAccountID),
		Category:          item.Category,
		Priority:          item.Priority,
		Status:            item.Status,
		Title:             item.Title,
		Description:       item.Description,
		Attachments:       toAttachmentDTOs(item.Attachments),
		Tags:              tags,
		AssigneeAccountID: item.AssigneeAccountID,
		Assignee:          lookupActor(actors, item.AssigneeAccountID),
		ResolutionNote:    item.ResolutionNote,
		ClientContext:     ctxDTO,
		ReplyCount:        item.ReplyCount,
		LastReplyAt:       fmtOptTime(item.LastReplyAt),
		ResolvedAt:        fmtOptTime(item.ResolvedAt),
		ClosedAt:          fmtOptTime(item.ClosedAt),
		CreatedAt:         fmtTime(item.CreatedAt),
		UpdatedAt:         fmtTime(item.UpdatedAt),
	}
}

func toReplyDTO(r api.FeedbackMessage, actors map[string]actorSummaryDTO) feedbackReplyDTO {
	return feedbackReplyDTO{
		ReplyID:         r.ReplyID,
		FeedbackID:      r.FeedbackID,
		AuthorAccountID: r.AuthorAccountID,
		Author:          lookupActor(actors, r.AuthorAccountID),
		AuthorRole:      r.AuthorRole,
		IsInternal:      r.IsInternal,
		Body:            r.Body,
		Attachments:     toAttachmentDTOs(r.Attachments),
		CreatedAt:       fmtTime(r.CreatedAt),
		UpdatedAt:       fmtTime(r.UpdatedAt),
	}
}

func toSummaryDTO(s api.FeedbackSummary) feedbackSummaryDTO {
	return feedbackSummaryDTO{
		Total:      s.Total,
		Open:       s.Open,
		Triaging:   s.Triaging,
		InProgress: s.InProgress,
		Resolved:   s.Resolved,
		Closed:     s.Closed,
		WontFix:    s.WontFix,
		Unassigned: s.Unassigned,
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusServiceUnavailable
	code := "feedback.service_unavailable"
	switch {
	case errors.Is(err, api.ErrNotFound):
		status = http.StatusNotFound
		code = "feedback.not_found"
	case errors.Is(err, api.ErrDisabled):
		status = http.StatusForbidden
		code = "feedback.disabled"
	case errors.Is(err, api.ErrForbidden):
		status = http.StatusForbidden
		code = "feedback.forbidden"
	case errors.Is(err, api.ErrInvalidInput):
		status = http.StatusUnprocessableEntity
		code = "feedback.invalid_input"
	case errors.Is(err, api.ErrRateLimited):
		status = http.StatusTooManyRequests
		code = "feedback.rate_limited"
	case errors.Is(err, api.ErrAttachmentInvalid):
		status = http.StatusUnprocessableEntity
		code = "feedback.attachment_invalid"
	case errors.Is(err, api.ErrAttachmentQuarantined):
		status = http.StatusForbidden
		code = "feedback.attachment_quarantined"
	case errors.Is(err, api.ErrAttachmentNotFound):
		status = http.StatusNotFound
		code = "feedback.attachment_not_found"
	case errors.Is(err, api.ErrClosed):
		status = http.StatusConflict
		code = "feedback.closed"
	}
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) createMine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body createFeedbackRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	var ctxIn *api.ClientContext
	if body.ClientContext != nil {
		ctxIn = &api.ClientContext{
			App:        body.ClientContext.App,
			AppVersion: body.ClientContext.AppVersion,
			PageURL:    body.ClientContext.PageURL,
			SpaceID:    body.ClientContext.SpaceID,
			NodeID:     body.ClientContext.NodeID,
			Locale:     body.ClientContext.Locale,
			Viewport:   body.ClientContext.Viewport,
			UserAgent:  body.ClientContext.UserAgent,
		}
	}
	item, err := h.Store.CreateFeedback(r.Context(), api.CreateFeedbackInput{
		ReporterAccountID: p.AccountID,
		Category:          body.Category,
		Priority:          body.Priority,
		Title:             body.Title,
		Description:       body.Description,
		Attachments:       toAttachmentInputs(body.Attachments),
		ClientContext:     ctxIn,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditFeedbackSubmit,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feedback", item.FeedbackID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), []string{item.ReporterAccountID})
	h.Responder.Created(w, r, toItemDTO(item, actors))
}

func (h Handlers) listMine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	page, pageSize := parsePage(r)
	q := r.URL.Query()
	items, total, err := h.Store.ListMine(r.Context(), p.AccountID, api.ListFeedbackFilter{
		Status:    q.Get("status"),
		Category:  q.Get("category"),
		Query:     q.Get("q"),
		SortBy:    q.Get("sortBy"),
		SortOrder: q.Get("sortOrder"),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	ids := make([]string, 0, len(items)*2)
	for _, it := range items {
		ids = append(ids, it.ReporterAccountID, it.AssigneeAccountID)
	}
	actors := h.resolveActors(r.Context(), ids)
	out := make([]feedbackItemDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toItemDTO(it, actors))
	}
	h.Responder.OK(w, r, feedbackListDTO{Items: out}, &transport.Meta{
		Page: &transport.PageMeta{Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total},
	})
}

func (h Handlers) getMine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	feedbackID := r.PathValue("feedbackId")
	detail, err := h.Store.GetMine(r.Context(), p.AccountID, feedbackID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.writeDetail(w, r, detail)
}

func (h Handlers) replyMine(w http.ResponseWriter, r *http.Request, p access.Principal) {
	feedbackID := r.PathValue("feedbackId")
	var body addReplyRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	reply, err := h.Store.AddUserReply(r.Context(), p.AccountID, api.AddReplyInput{
		FeedbackID:  feedbackID,
		Body:        body.Body,
		Attachments: toAttachmentInputs(body.Attachments),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	actors := h.resolveActors(r.Context(), []string{reply.AuthorAccountID})
	h.Responder.Created(w, r, toReplyDTO(reply, actors))
}

func (h Handlers) userPreviewAttachment(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueUserAttachment(w, r, p, "preview")
}

func (h Handlers) userDownloadAttachment(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueUserAttachment(w, r, p, "download")
}

func (h Handlers) issueUserAttachment(w http.ResponseWriter, r *http.Request, p access.Principal, action string) {
	grant, err := h.Store.IssueUserAttachmentGrant(r.Context(), p.AccountID, r.PathValue("feedbackId"), r.PathValue("blobHash"), action)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, streamGrantDTO{
		URL:       grant.URL,
		Method:    grant.Method,
		Headers:   grant.Headers,
		ExpiresAt: fmtTime(grant.ExpiresAt),
	})
}

func (h Handlers) adminList(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	page, pageSize := parsePage(r)
	q := r.URL.Query()
	items, total, sum, err := h.Store.AdminList(r.Context(), api.ListFeedbackFilter{
		ReporterAccountID: q.Get("reporterAccountId"),
		AssigneeAccountID: q.Get("assigneeAccountId"),
		Status:            q.Get("status"),
		Category:          q.Get("category"),
		Priority:          q.Get("priority"),
		Query:             q.Get("q"),
		SortBy:            q.Get("sortBy"),
		SortOrder:         q.Get("sortOrder"),
		Page:              page,
		PageSize:          pageSize,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	ids := make([]string, 0, len(items)*2)
	for _, it := range items {
		ids = append(ids, it.ReporterAccountID, it.AssigneeAccountID)
	}
	actors := h.resolveActors(r.Context(), ids)
	out := make([]feedbackItemDTO, 0, len(items))
	for _, it := range items {
		out = append(out, toItemDTO(it, actors))
	}
	sumDTO := toSummaryDTO(sum)
	h.Responder.OK(w, r, feedbackListDTO{Items: out, Summary: &sumDTO}, &transport.Meta{
		Page: &transport.PageMeta{Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total},
	})
}

func (h Handlers) adminSummary(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	sum, err := h.Store.AdminSummary(r.Context())
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSummaryDTO(sum))
}

func (h Handlers) adminGet(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	detail, err := h.Store.AdminGet(r.Context(), r.PathValue("feedbackId"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.writeDetail(w, r, detail)
}

func (h Handlers) writeDetail(w http.ResponseWriter, r *http.Request, detail api.FeedbackDetail) {
	ids := make([]string, 0, 2+len(detail.Replies))
	ids = append(ids, detail.Item.ReporterAccountID, detail.Item.AssigneeAccountID)
	for _, rep := range detail.Replies {
		ids = append(ids, rep.AuthorAccountID)
	}
	actors := h.resolveActors(r.Context(), ids)
	replies := make([]feedbackReplyDTO, 0, len(detail.Replies))
	for _, rep := range detail.Replies {
		replies = append(replies, toReplyDTO(rep, actors))
	}
	h.Responder.OK(w, r, feedbackDetailDTO{
		Item:    toItemDTO(detail.Item, actors),
		Replies: replies,
	})
}

func (h Handlers) adminUpdate(w http.ResponseWriter, r *http.Request, p access.Principal) {
	feedbackID := r.PathValue("feedbackId")
	var body adminUpdateRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	item, err := h.Store.AdminUpdate(r.Context(), api.AdminUpdateInput{
		FeedbackID:        feedbackID,
		ActorAccountID:    p.AccountID,
		Status:            body.Status,
		Priority:          body.Priority,
		Category:          body.Category,
		AssigneeAccountID: body.AssigneeAccountID,
		Tags:              body.Tags,
		ResolutionNote:    body.ResolutionNote,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditFeedbackUpdate,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feedback", item.FeedbackID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), []string{item.ReporterAccountID, item.AssigneeAccountID})
	h.Responder.OK(w, r, toItemDTO(item, actors))
}

func (h Handlers) adminReply(w http.ResponseWriter, r *http.Request, p access.Principal) {
	feedbackID := r.PathValue("feedbackId")
	var body addReplyRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	reply, err := h.Store.AdminAddReply(r.Context(), api.AddReplyInput{
		FeedbackID:      feedbackID,
		AuthorAccountID: p.AccountID,
		IsInternal:      body.IsInternal,
		Body:            body.Body,
		Attachments:     toAttachmentInputs(body.Attachments),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditFeedbackReply,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feedback", feedbackID),
		Outcome: audit.Succeeded,
	})
	actors := h.resolveActors(r.Context(), []string{reply.AuthorAccountID})
	h.Responder.Created(w, r, toReplyDTO(reply, actors))
}

func (h Handlers) adminBulk(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var body adminBulkRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	res, err := h.Store.AdminBulk(r.Context(), api.BulkFeedbackInput{
		ActorAccountID:    p.AccountID,
		FeedbackIDs:       body.FeedbackIDs,
		Action:            body.Action,
		Status:            body.Status,
		Priority:          body.Priority,
		AssigneeAccountID: body.AssigneeAccountID,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditFeedbackBulk,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feedback_bulk", body.Action),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, adminBulkResponse{Affected: res.Affected})
}

func (h Handlers) adminDelete(w http.ResponseWriter, r *http.Request, p access.Principal) {
	feedbackID := r.PathValue("feedbackId")
	if err := h.Store.AdminDelete(r.Context(), feedbackID); err != nil {
		h.writeErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditFeedbackDelete,
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feedback", feedbackID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) adminPreviewAttachment(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueAdminAttachment(w, r, p, "preview")
}

func (h Handlers) adminDownloadAttachment(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.issueAdminAttachment(w, r, p, "download")
}

func (h Handlers) issueAdminAttachment(w http.ResponseWriter, r *http.Request, p access.Principal, action string) {
	grant, err := h.Store.IssueAdminAttachmentGrant(r.Context(), p.AccountID, r.PathValue("feedbackId"), r.PathValue("blobHash"), action)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, streamGrantDTO{
		URL:       grant.URL,
		Method:    grant.Method,
		Headers:   grant.Headers,
		ExpiresAt: fmtTime(grant.ExpiresAt),
	})
}
