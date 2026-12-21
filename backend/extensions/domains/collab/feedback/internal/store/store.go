package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/feedback/internal/config"
)

const (
	OwnerID     = "domains.feedback"
	colItems    = "user_feedback_items"
	colReplies  = "user_feedback_replies"
	colCounters = "user_feedback_counters"

	ticketCounterKey    = "ticket_no"
	maxNotifyRecipients = 50
	maxBulkIDs          = 100
	streamGrantTTL      = 15 * time.Minute
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	GetBlob(ctx context.Context, sha256 string) (BlobInfo, bool, error)
}

type StreamGrantInput = struct {
	SHA256        string
	Filename      string
	MIMEType      string
	AccountID     string
	WatermarkText string
	TTL           time.Duration
}

type PresignedGrant = struct {
	URL       string
	Method    string
	Headers   map[string]string
	Token     string
	ExpiresAt int64
}

type BlobGrants interface {
	IssuePreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueDownloadGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
}

type NotifyInput = struct {
	RecipientAccountID string
	Kind               string
	Title              string
	Body               string
	SpaceID            string
	NodeID             string
	ResourceID         string
	ActorAccountID     string
}

type NotificationDispatcher interface {
	Dispatch(ctx context.Context, in NotifyInput) error
}

type PermissionHolders interface {
	AccountIDsWithPermission(ctx context.Context, permission string, limit int) ([]string, error)
}

type attachmentDoc struct {
	BlobHash  string `ds:"blobHash"`
	Filename  string `ds:"filename"`
	MIMEType  string `ds:"mimeType"`
	SizeBytes int64  `ds:"sizeBytes"`
}

type clientContextDoc struct {
	App        string `ds:"app,omitempty"`
	AppVersion string `ds:"appVersion,omitempty"`
	PageURL    string `ds:"pageUrl,omitempty"`
	SpaceID    string `ds:"spaceId,omitempty"`
	NodeID     string `ds:"nodeId,omitempty"`
	Locale     string `ds:"locale,omitempty"`
	Viewport   string `ds:"viewport,omitempty"`
	UserAgent  string `ds:"userAgent,omitempty"`
}

type feedbackDoc struct {
	FeedbackID        string            `ds:"feedbackId"`
	TicketNo          int64             `ds:"ticketNo"`
	ReporterAccountID string            `ds:"reporterAccountId"`
	Category          string            `ds:"category"`
	Priority          string            `ds:"priority"`
	PriorityRank      int               `ds:"priorityRank"`
	Status            string            `ds:"status"`
	Title             string            `ds:"title"`
	Description       string            `ds:"description"`
	Attachments       []attachmentDoc   `ds:"attachments,omitempty"`
	Tags              []string          `ds:"tags,omitempty"`
	AssigneeAccountID string            `ds:"assigneeAccountId,omitempty"`
	ResolutionNote    string            `ds:"resolutionNote,omitempty"`
	ClientContext     *clientContextDoc `ds:"clientContext,omitempty"`
	ReplyCount        int64             `ds:"replyCount"`
	LastReplyAt       *int64            `ds:"lastReplyAt,omitempty"`
	ResolvedAt        *int64            `ds:"resolvedAt,omitempty"`
	ClosedAt          *int64            `ds:"closedAt,omitempty"`
	CreatedAt         int64             `ds:"createdAt"`
	UpdatedAt         int64             `ds:"updatedAt"`
}

type replyDoc struct {
	ReplyID         string          `ds:"replyId"`
	FeedbackID      string          `ds:"feedbackId"`
	AuthorAccountID string          `ds:"authorAccountId"`
	AuthorRole      string          `ds:"authorRole"`
	IsInternal      bool            `ds:"isInternal"`
	Body            string          `ds:"body"`
	Attachments     []attachmentDoc `ds:"attachments,omitempty"`
	CreatedAt       int64           `ds:"createdAt"`
	UpdatedAt       int64           `ds:"updatedAt"`
}

type counterDoc struct {
	Key string `ds:"key"`
	Seq int64  `ds:"seq"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colItems, colReplies, colCounters},
		Order:       54,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colItems,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_feedback_id", Keys: []datastore.IndexKey{{Field: "feedbackId"}}, Unique: true},
				{Name: "uniq_feedback_ticket_no", Keys: []datastore.IndexKey{{Field: "ticketNo"}}, Unique: true},
				{Name: "idx_feedback_reporter_created", Keys: []datastore.IndexKey{{Field: "reporterAccountId"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_feedback_status_created", Keys: []datastore.IndexKey{{Field: "status"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_feedback_assignee_status", Keys: []datastore.IndexKey{{Field: "assigneeAccountId"}, {Field: "status"}, {Field: "updatedAt", Desc: true}}},
				{Name: "idx_feedback_category_created", Keys: []datastore.IndexKey{{Field: "category"}, {Field: "createdAt", Desc: true}}},
			},
		},
		{
			Collection: colReplies,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_feedback_reply_id", Keys: []datastore.IndexKey{{Field: "replyId"}}, Unique: true},
				{Name: "idx_feedback_replies_item_created", Keys: []datastore.IndexKey{{Field: "feedbackId"}, {Field: "createdAt"}}},
			},
		},
		{
			Collection: colCounters,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_feedback_counter_key", Keys: []datastore.IndexKey{{Field: "key"}}, Unique: true},
			},
		},
	}
}

type Deps struct {
	Handle        datastore.Handle
	Blobs         BlobStore
	BlobGrants    BlobGrants
	Notifications NotificationDispatcher
	PermHolders   PermissionHolders
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

type Store struct {
	handle        datastore.Handle
	blobs         BlobStore
	blobGrants    BlobGrants
	notifications NotificationDispatcher
	permHolders   PermissionHolders
	events        domainevents.Dispatcher
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		blobs:         d.Blobs,
		blobGrants:    d.BlobGrants,
		notifications: d.Notifications,
		permHolders:   d.PermHolders,
		events:        d.Events,
		runtimeCfg:    d.RuntimeCfg,
		clock:         d.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UTC().UnixMilli()
}

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func formatTicketCode(no int64) string {
	if no <= 0 {
		return "FB-0000"
	}
	return fmt.Sprintf("FB-%04d", no)
}

func priorityRank(p string) int {
	switch p {
	case api.PriorityUrgent:
		return 4
	case api.PriorityHigh:
		return 3
	case api.PriorityMedium:
		return 2
	case api.PriorityLow:
		return 1
	default:
		return 2
	}
}

func validStatus(s string) bool {
	switch s {
	case api.StatusOpen, api.StatusTriaging, api.StatusInProgress, api.StatusResolved, api.StatusClosed, api.StatusWontFix:
		return true
	default:
		return false
	}
}

func validPriority(p string) bool {
	switch p {
	case api.PriorityLow, api.PriorityMedium, api.PriorityHigh, api.PriorityUrgent:
		return true
	default:
		return false
	}
}

func sanitizeFilename(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	if utf8.RuneCountInString(name) > 160 {
		runes := []rune(name)
		name = string(runes[:160])
	}
	return name
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// sanitizePageURL strips query parameters and fragments so tokens/codes never persist in feedback records.
func sanitizePageURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil {
		if parsed.Path != "" {
			return truncateRunes(parsed.Path, 256)
		}
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return truncateRunes(trimmed, 256)
}

func sanitizeClientContext(in *api.ClientContext) *clientContextDoc {
	if in == nil {
		return nil
	}
	app := strings.ToLower(strings.TrimSpace(in.App))
	switch app {
	case "web", "console", "desktop", "mobile", "cli":
	default:
		app = ""
	}
	doc := &clientContextDoc{
		App:        app,
		AppVersion: truncateRunes(in.AppVersion, 64),
		PageURL:    sanitizePageURL(in.PageURL),
		SpaceID:    truncateRunes(in.SpaceID, 64),
		NodeID:     truncateRunes(in.NodeID, 64),
		Locale:     truncateRunes(in.Locale, 32),
		Viewport:   truncateRunes(in.Viewport, 32),
		UserAgent:  truncateRunes(in.UserAgent, 256),
	}
	if doc.App == "" && doc.PageURL == "" && doc.SpaceID == "" && doc.NodeID == "" && doc.Locale == "" && doc.Viewport == "" && doc.UserAgent == "" && doc.AppVersion == "" {
		return nil
	}
	return doc
}

func isValidSHA256(h string) bool {
	if len(h) != 64 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func mimeAllowed(actual string, allowlist []string) bool {
	if len(allowlist) == 0 {
		return true
	}
	norm := strings.ToLower(strings.TrimSpace(strings.Split(actual, ";")[0]))
	if norm == "" {
		return false
	}
	for _, pat := range allowlist {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "*" || p == "*/*" || p == norm {
			return true
		}
		if strings.HasSuffix(p, "/*") && strings.HasPrefix(norm, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func (s *Store) validateAttachments(ctx context.Context, inputs []api.AttachmentInput, cfg cfgpkg.Settings, maxCount int) ([]attachmentDoc, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if !cfg.AllowAttachments || maxCount <= 0 || len(inputs) > maxCount {
		return nil, api.ErrAttachmentInvalid
	}
	if s.blobs == nil {
		return nil, api.ErrUnavailable
	}
	maxBytes := int64(cfg.MaxAttachmentSizeMB) * 1024 * 1024
	seen := make(map[string]struct{}, len(inputs))
	out := make([]attachmentDoc, 0, len(inputs))
	for _, item := range inputs {
		hash := strings.ToLower(strings.TrimSpace(item.BlobHash))
		if !isValidSHA256(hash) {
			return nil, api.ErrAttachmentInvalid
		}
		if _, dup := seen[hash]; dup {
			continue
		}
		seen[hash] = struct{}{}
		// rtt-guard:bounded attachment count is capped by maxCount <= 20
		info, found, err := s.blobs.GetBlob(ctx, hash)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "quarantin") {
				return nil, api.ErrAttachmentQuarantined
			}
			return nil, api.ErrUnavailable
		}
		if !found {
			return nil, api.ErrAttachmentInvalid
		}
		if maxBytes > 0 && info.SizeBytes > maxBytes {
			return nil, api.ErrAttachmentInvalid
		}
		if !mimeAllowed(info.MIMEType, cfg.AllowedAttachmentMIMETypes) {
			return nil, api.ErrAttachmentInvalid
		}
		out = append(out, attachmentDoc{
			BlobHash:  hash,
			Filename:  sanitizeFilename(item.Filename),
			MIMEType:  info.MIMEType,
			SizeBytes: info.SizeBytes,
		})
	}
	return out, nil
}

func (s *Store) nextTicketNo(ctx context.Context, st datastore.Store) (int64, error) {
	col := st.Collection(colCounters)
	for range 5 {
		var updated counterDoc
		// rtt-guard:bounded bounded 5-attempt CAS counter initialization retry
		found, err := col.FindOneAndUpdate(
			ctx,
			datastore.Eq("key", ticketCounterKey),
			datastore.NewUpdate().Inc("seq", int64(1)),
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return 0, err
		}
		if found {
			return updated.Seq, nil
		}
		// rtt-guard:bounded bounded 5-attempt CAS counter initialization retry
		if err := col.Insert(ctx, counterDoc{Key: ticketCounterKey, Seq: 1}); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				continue
			}
			return 0, err
		}
		return 1, nil
	}
	return 0, api.ErrUnavailable
}

func normalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		tag := truncateRunes(strings.ToLower(strings.TrimSpace(raw)), 32)
		if tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
			if len(out) >= 10 {
				break
			}
		}
	}
	return out
}

func (s *Store) CreateFeedback(ctx context.Context, in api.CreateFeedbackInput) (api.FeedbackItem, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.FeedbackItem{}, api.ErrDisabled
	}
	reporter := strings.TrimSpace(in.ReporterAccountID)
	title := strings.TrimSpace(in.Title)
	desc := strings.TrimSpace(in.Description)
	if reporter == "" || title == "" || desc == "" {
		return api.FeedbackItem{}, api.ErrInvalidInput
	}
	if utf8.RuneCountInString(title) > cfg.MaxTitleLength || utf8.RuneCountInString(desc) > cfg.MaxDescriptionLength {
		return api.FeedbackItem{}, api.ErrInvalidInput
	}
	cat := strings.ToLower(strings.TrimSpace(in.Category))
	if cat == "" {
		cat = cfg.Categories[0]
	}
	if !slices.Contains(cfg.Categories, cat) {
		return api.FeedbackItem{}, api.ErrInvalidInput
	}
	prio := strings.ToLower(strings.TrimSpace(in.Priority))
	if prio == "" {
		prio = api.PriorityMedium
	}
	if !validPriority(prio) {
		return api.FeedbackItem{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.FeedbackItem{}, err
	}
	now := s.nowMillis()
	hourAgo := now - int64(time.Hour/time.Millisecond)
	recentCount, err := st.Collection(colItems).Count(
		ctx,
		datastore.And(
			datastore.Eq("reporterAccountId", reporter),
			datastore.Gte("createdAt", hourAgo),
		),
	)
	if err != nil {
		return api.FeedbackItem{}, err
	}
	if recentCount >= int64(cfg.MaxSubmissionsPerHour) {
		return api.FeedbackItem{}, api.ErrRateLimited
	}
	attachments, err := s.validateAttachments(ctx, in.Attachments, cfg, cfg.MaxAttachmentsPerSubmission)
	if err != nil {
		return api.FeedbackItem{}, err
	}
	var ctxDoc *clientContextDoc
	if cfg.AllowContextCapture {
		ctxDoc = sanitizeClientContext(in.ClientContext)
	}
	ticketNo, err := s.nextTicketNo(ctx, st)
	if err != nil {
		return api.FeedbackItem{}, err
	}
	doc := feedbackDoc{
		FeedbackID:        newID("fb"),
		TicketNo:          ticketNo,
		ReporterAccountID: reporter,
		Category:          cat,
		Priority:          prio,
		PriorityRank:      priorityRank(prio),
		Status:            api.StatusOpen,
		Title:             title,
		Description:       desc,
		Attachments:       attachments,
		ClientContext:     ctxDoc,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := st.Collection(colItems).Insert(ctx, doc); err != nil {
		return api.FeedbackItem{}, err
	}
	item := toFeedbackItem(doc)
	s.notifyAdminsOnSubmit(ctx, cfg, item)
	s.emitEvent(ctx, "feedback.submitted", item, reporter)
	return item, nil
}

func (s *Store) ListMine(ctx context.Context, reporterAccountID string, filter api.ListFeedbackFilter) ([]api.FeedbackItem, int64, error) {
	if strings.TrimSpace(reporterAccountID) == "" {
		return nil, 0, api.ErrInvalidInput
	}
	filter.ReporterAccountID = strings.TrimSpace(reporterAccountID)
	items, total, _, err := s.listFiltered(ctx, filter, false)
	return items, total, err
}

func (s *Store) AdminList(ctx context.Context, filter api.ListFeedbackFilter) ([]api.FeedbackItem, int64, api.FeedbackSummary, error) {
	return s.listFiltered(ctx, filter, true)
}

func (s *Store) listFiltered(ctx context.Context, filter api.ListFeedbackFilter, includeSummary bool) ([]api.FeedbackItem, int64, api.FeedbackSummary, error) {
	st, err := s.ds()
	if err != nil {
		return nil, 0, api.FeedbackSummary{}, err
	}
	conds := make([]datastore.Filter, 0, 5)
	if filter.ReporterAccountID != "" {
		conds = append(conds, datastore.Eq("reporterAccountId", filter.ReporterAccountID))
	}
	if filter.AssigneeAccountID != "" {
		if filter.AssigneeAccountID == "__unassigned__" {
			conds = append(conds, datastore.Eq("assigneeAccountId", ""))
		} else {
			conds = append(conds, datastore.Eq("assigneeAccountId", filter.AssigneeAccountID))
		}
	}
	if stVal := strings.ToLower(strings.TrimSpace(filter.Status)); stVal != "" && stVal != "all" {
		conds = append(conds, datastore.Eq("status", stVal))
	}
	if cat := strings.ToLower(strings.TrimSpace(filter.Category)); cat != "" && cat != "all" {
		conds = append(conds, datastore.Eq("category", cat))
	}
	if prio := strings.ToLower(strings.TrimSpace(filter.Priority)); prio != "" && prio != "all" {
		conds = append(conds, datastore.Eq("priority", prio))
	}
	dsFilter := datastore.All()
	if len(conds) > 0 {
		dsFilter = datastore.And(conds...)
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	sortField := "createdAt"
	switch filter.SortBy {
	case "updatedAt":
		sortField = "updatedAt"
	case "priority":
		sortField = "priorityRank"
	}
	sortDesc := !strings.EqualFold(filter.SortOrder, "asc")
	sortKeys := []datastore.SortKey{{Field: sortField, Desc: sortDesc}, {Field: "ticketNo", Desc: true}}

	var summary api.FeedbackSummary
	if includeSummary {
		sum, sErr := s.AdminSummary(ctx)
		if sErr != nil {
			return nil, 0, api.FeedbackSummary{}, sErr
		}
		summary = sum
	}

	q := strings.ToLower(strings.TrimSpace(filter.Query))
	col := st.Collection(colItems)
	if q == "" {
		total, err := col.Count(ctx, dsFilter)
		if err != nil {
			return nil, 0, api.FeedbackSummary{}, err
		}
		docs, err := datastore.FindAll[feedbackDoc](
			ctx,
			col,
			dsFilter,
			datastore.WithSort(sortKeys...),
			datastore.WithSkip(int64((page-1)*pageSize)),
			datastore.WithLimit(int64(pageSize)),
		)
		if err != nil {
			return nil, 0, api.FeedbackSummary{}, err
		}
		out := make([]api.FeedbackItem, 0, len(docs))
		for _, d := range docs {
			out = append(out, toFeedbackItem(d))
		}
		return out, total, summary, nil
	}

	// Keyword filtering over matching status/category/reporter subset.
	allDocs, err := datastore.FindAll[feedbackDoc](ctx, col, dsFilter, datastore.WithSort(sortKeys...))
	if err != nil {
		return nil, 0, api.FeedbackSummary{}, err
	}
	matched := make([]api.FeedbackItem, 0, len(allDocs))
	for _, d := range allDocs {
		item := toFeedbackItem(d)
		if strings.Contains(strings.ToLower(item.TicketCode), q) ||
			strings.Contains(strings.ToLower(item.Title), q) ||
			strings.Contains(strings.ToLower(item.Description), q) ||
			slices.ContainsFunc(item.Tags, func(tag string) bool { return strings.Contains(strings.ToLower(tag), q) }) {
			matched = append(matched, item)
		}
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start >= len(matched) {
		return []api.FeedbackItem{}, total, summary, nil
	}
	end := min(start+pageSize, len(matched))
	return matched[start:end], total, summary, nil
}

func (s *Store) AdminSummary(ctx context.Context) (api.FeedbackSummary, error) {
	st, err := s.ds()
	if err != nil {
		return api.FeedbackSummary{}, err
	}
	col := st.Collection(colItems)
	if gc, ok := st.(datastore.GroupCounter); ok {
		buckets, err := gc.GroupCount(ctx, datastore.GroupCountSpec{
			Collection:  colItems,
			Filter:      datastore.All(),
			GroupFields: []string{"status"},
		})
		if err != nil {
			return api.FeedbackSummary{}, err
		}
		var sum api.FeedbackSummary
		for _, b := range buckets {
			sum.Total += b.Count
			switch b.Keys["status"] {
			case api.StatusOpen:
				sum.Open += b.Count
			case api.StatusTriaging:
				sum.Triaging += b.Count
			case api.StatusInProgress:
				sum.InProgress += b.Count
			case api.StatusResolved:
				sum.Resolved += b.Count
			case api.StatusClosed:
				sum.Closed += b.Count
			case api.StatusWontFix:
				sum.WontFix += b.Count
			}
		}
		unassigned, err := col.Count(ctx, datastore.Or(
			datastore.Eq("assigneeAccountId", ""),
			datastore.Exists("assigneeAccountId", false),
		))
		if err != nil {
			return api.FeedbackSummary{}, err
		}
		sum.Unassigned = unassigned
		return sum, nil
	}
	docs, err := datastore.FindAll[feedbackDoc](ctx, col, datastore.All())
	if err != nil {
		return api.FeedbackSummary{}, err
	}
	var sum api.FeedbackSummary
	for _, d := range docs {
		sum.Total++
		if strings.TrimSpace(d.AssigneeAccountID) == "" {
			sum.Unassigned++
		}
		switch d.Status {
		case api.StatusOpen:
			sum.Open++
		case api.StatusTriaging:
			sum.Triaging++
		case api.StatusInProgress:
			sum.InProgress++
		case api.StatusResolved:
			sum.Resolved++
		case api.StatusClosed:
			sum.Closed++
		case api.StatusWontFix:
			sum.WontFix++
		}
	}
	return sum, nil
}

func (s *Store) OpenFeedbackCount(ctx context.Context) (int64, error) {
	st, err := s.ds()
	if err != nil {
		return 0, err
	}
	return st.Collection(colItems).Count(
		ctx,
		datastore.In("status", api.StatusOpen, api.StatusTriaging),
	)
}

func (s *Store) GetMine(ctx context.Context, reporterAccountID, feedbackID string) (api.FeedbackDetail, error) {
	detail, err := s.getDetail(ctx, feedbackID, false)
	if err != nil {
		return api.FeedbackDetail{}, err
	}
	if detail.Item.ReporterAccountID != strings.TrimSpace(reporterAccountID) {
		return api.FeedbackDetail{}, api.ErrNotFound
	}
	return detail, nil
}

func (s *Store) AdminGet(ctx context.Context, feedbackID string) (api.FeedbackDetail, error) {
	return s.getDetail(ctx, feedbackID, true)
}

func (s *Store) getDetail(ctx context.Context, feedbackID string, includeInternal bool) (api.FeedbackDetail, error) {
	id := strings.TrimSpace(feedbackID)
	if id == "" {
		return api.FeedbackDetail{}, api.ErrNotFound
	}
	st, err := s.ds()
	if err != nil {
		return api.FeedbackDetail{}, err
	}
	var doc feedbackDoc
	found, err := st.Collection(colItems).FindOne(ctx, datastore.Eq("feedbackId", id), &doc)
	if err != nil {
		return api.FeedbackDetail{}, err
	}
	if !found {
		return api.FeedbackDetail{}, api.ErrNotFound
	}
	replyFilter := datastore.Eq("feedbackId", id)
	if !includeInternal {
		replyFilter = datastore.And(replyFilter, datastore.Eq("isInternal", false))
	}
	replyDocs, err := datastore.FindAll[replyDoc](
		ctx,
		st.Collection(colReplies),
		replyFilter,
		datastore.WithSort(datastore.Asc("createdAt")),
	)
	if err != nil {
		return api.FeedbackDetail{}, err
	}
	replies := make([]api.FeedbackMessage, 0, len(replyDocs))
	for _, rd := range replyDocs {
		replies = append(replies, toFeedbackMessage(rd))
	}
	return api.FeedbackDetail{
		Item:    toFeedbackItem(doc),
		Replies: replies,
	}, nil
}

func (s *Store) AddUserReply(ctx context.Context, reporterAccountID string, in api.AddReplyInput) (api.FeedbackMessage, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || !cfg.AllowUserReplies {
		return api.FeedbackMessage{}, api.ErrForbidden
	}
	in.AuthorAccountID = strings.TrimSpace(reporterAccountID)
	in.AuthorRole = api.AuthorRoleReporter
	in.IsInternal = false
	return s.addReply(ctx, in, cfg, true)
}

func (s *Store) AdminAddReply(ctx context.Context, in api.AddReplyInput) (api.FeedbackMessage, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	in.AuthorRole = api.AuthorRoleAdmin
	return s.addReply(ctx, in, cfg, false)
}

func (s *Store) addReply(ctx context.Context, in api.AddReplyInput, cfg cfgpkg.Settings, enforceOwnerAndOpen bool) (api.FeedbackMessage, error) {
	id := strings.TrimSpace(in.FeedbackID)
	author := strings.TrimSpace(in.AuthorAccountID)
	body := strings.TrimSpace(in.Body)
	if id == "" || author == "" || (body == "" && len(in.Attachments) == 0) {
		return api.FeedbackMessage{}, api.ErrInvalidInput
	}
	if utf8.RuneCountInString(body) > cfg.MaxDescriptionLength {
		return api.FeedbackMessage{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.FeedbackMessage{}, err
	}
	var itemDoc feedbackDoc
	found, err := st.Collection(colItems).FindOne(ctx, datastore.Eq("feedbackId", id), &itemDoc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.FeedbackMessage{}, err
	}
	if !found {
		return api.FeedbackMessage{}, api.ErrNotFound
	}
	if enforceOwnerAndOpen {
		if itemDoc.ReporterAccountID != author {
			return api.FeedbackMessage{}, api.ErrNotFound
		}
		if itemDoc.Status == api.StatusClosed || itemDoc.Status == api.StatusWontFix {
			return api.FeedbackMessage{}, api.ErrClosed
		}
	}
	attachments, err := s.validateAttachments(ctx, in.Attachments, cfg, cfg.MaxAttachmentsPerReply)
	if err != nil {
		return api.FeedbackMessage{}, err
	}
	now := s.nowMillis()
	rDoc := replyDoc{
		ReplyID:         newID("fbr"),
		FeedbackID:      id,
		AuthorAccountID: author,
		AuthorRole:      in.AuthorRole,
		IsInternal:      in.IsInternal,
		Body:            body,
		Attachments:     attachments,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		upd := datastore.NewUpdate().Set("updatedAt", now)
		if !in.IsInternal {
			upd = upd.Inc("replyCount", int64(1)).Set("lastReplyAt", now)
		}
		matched, uErr := st.Collection(colItems).UpdateOne(tx, datastore.Eq("feedbackId", id), upd)
		if uErr != nil {
			return uErr
		}
		if matched == 0 {
			return api.ErrNotFound
		}
		return st.Collection(colReplies).Insert(tx, rDoc)
	}); err != nil {
		return api.FeedbackMessage{}, err
	}
	reply := toFeedbackMessage(rDoc)
	item := toFeedbackItem(itemDoc)
	if !in.IsInternal {
		if in.AuthorRole == api.AuthorRoleAdmin && cfg.NotifyUserOnReply && item.ReporterAccountID != author {
			s.notifyAccount(ctx, item.ReporterAccountID, "feedback.replied", item.TicketCode+": "+item.Title, truncateRunes(body, 200), item.FeedbackID, author)
		} else if in.AuthorRole == api.AuthorRoleReporter {
			s.notifyAssigneeOrAdmins(ctx, cfg, item, "feedback.replied", truncateRunes(body, 200), author)
		}
		s.emitEvent(ctx, "feedback.replied", item, author)
	}
	return reply, nil
}

func (s *Store) AdminUpdate(ctx context.Context, in api.AdminUpdateInput) (api.FeedbackItem, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	id := strings.TrimSpace(in.FeedbackID)
	if id == "" {
		return api.FeedbackItem{}, api.ErrNotFound
	}
	st, err := s.ds()
	if err != nil {
		return api.FeedbackItem{}, err
	}
	var existing feedbackDoc
	found, err := st.Collection(colItems).FindOne(ctx, datastore.Eq("feedbackId", id), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.FeedbackItem{}, err
	}
	if !found {
		return api.FeedbackItem{}, api.ErrNotFound
	}
	now := s.nowMillis()
	upd := datastore.NewUpdate().Set("updatedAt", now)
	statusChanged := false
	newStatus := existing.Status

	if in.Status != nil {
		stVal := strings.ToLower(strings.TrimSpace(*in.Status))
		if !validStatus(stVal) {
			return api.FeedbackItem{}, api.ErrInvalidInput
		}
		if stVal != existing.Status {
			statusChanged = true
			newStatus = stVal
		}
		upd = upd.Set("status", stVal)
		switch stVal {
		case api.StatusResolved:
			upd = upd.Set("resolvedAt", now).Unset("closedAt")
		case api.StatusClosed, api.StatusWontFix:
			upd = upd.Set("closedAt", now)
		default:
			upd = upd.Unset("closedAt").Unset("resolvedAt")
		}
	}
	if in.Priority != nil {
		pr := strings.ToLower(strings.TrimSpace(*in.Priority))
		if !validPriority(pr) {
			return api.FeedbackItem{}, api.ErrInvalidInput
		}
		upd = upd.Set("priority", pr).Set("priorityRank", priorityRank(pr))
	}
	if in.Category != nil {
		cat := strings.ToLower(strings.TrimSpace(*in.Category))
		if !slices.Contains(cfg.Categories, cat) {
			return api.FeedbackItem{}, api.ErrInvalidInput
		}
		upd = upd.Set("category", cat)
	}
	if in.AssigneeAccountID != nil {
		upd = upd.Set("assigneeAccountId", strings.TrimSpace(*in.AssigneeAccountID))
	}
	if in.Tags != nil {
		upd = upd.Set("tags", normalizeTags(*in.Tags))
	}
	if in.ResolutionNote != nil {
		upd = upd.Set("resolutionNote", truncateRunes(*in.ResolutionNote, 2000))
	}

	var updated feedbackDoc
	found, err = st.Collection(colItems).FindOneAndUpdate(
		ctx,
		datastore.Eq("feedbackId", id),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.FeedbackItem{}, err
	}
	if !found {
		return api.FeedbackItem{}, api.ErrNotFound
	}
	item := toFeedbackItem(updated)
	if statusChanged {
		if cfg.NotifyUserOnStatusChange && item.ReporterAccountID != in.ActorAccountID {
			s.notifyAccount(ctx, item.ReporterAccountID, "feedback.status_changed", item.TicketCode+": "+item.Title, newStatus, item.FeedbackID, in.ActorAccountID)
		}
		s.emitEvent(ctx, "feedback.status_changed", item, in.ActorAccountID)
	}
	return item, nil
}

func (s *Store) AdminBulk(ctx context.Context, in api.BulkFeedbackInput) (api.BulkFeedbackResult, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	bulkLimit := cfg.AdminBulkMaxItems
	if bulkLimit <= 0 {
		bulkLimit = maxBulkIDs
	}
	if len(in.FeedbackIDs) == 0 || len(in.FeedbackIDs) > bulkLimit {
		return api.BulkFeedbackResult{}, api.ErrInvalidInput
	}
	ids := make([]string, 0, len(in.FeedbackIDs))
	for _, raw := range in.FeedbackIDs {
		if id := strings.TrimSpace(raw); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return api.BulkFeedbackResult{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.BulkFeedbackResult{}, err
	}
	existingDocs, err := datastore.FindAll[feedbackDoc](ctx, st.Collection(colItems), datastore.In("feedbackId", ids...), datastore.WithPrimaryRead())
	if err != nil {
		return api.BulkFeedbackResult{}, err
	}
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "delete":
		var deleted int64
		err = st.WithinTx(ctx, func(tx context.Context) error {
			if _, err := st.Collection(colReplies).DeleteMany(tx, datastore.In("feedbackId", ids...)); err != nil {
				return err
			}
			n, err := st.Collection(colItems).DeleteMany(tx, datastore.In("feedbackId", ids...))
			deleted = n
			return err
		})
		if err != nil {
			return api.BulkFeedbackResult{}, err
		}
		if deleted > 0 {
			for _, doc := range existingDocs {
				s.emitEvent(ctx, "feedback.deleted", toFeedbackItem(doc), in.ActorAccountID)
			}
		}
		return api.BulkFeedbackResult{Affected: deleted}, nil
	case "update":
		now := s.nowMillis()
		upd := datastore.NewUpdate().Set("updatedAt", now)
		hasMutation := false
		var newStatus string
		if in.Status != nil {
			stVal := strings.ToLower(strings.TrimSpace(*in.Status))
			if !validStatus(stVal) {
				return api.BulkFeedbackResult{}, api.ErrInvalidInput
			}
			newStatus = stVal
			upd = upd.Set("status", stVal)
			switch stVal {
			case api.StatusResolved:
				upd = upd.Set("resolvedAt", now).Unset("closedAt")
			case api.StatusClosed, api.StatusWontFix:
				upd = upd.Set("closedAt", now)
			default:
				upd = upd.Unset("closedAt").Unset("resolvedAt")
			}
			hasMutation = true
		}
		if in.Priority != nil {
			pr := strings.ToLower(strings.TrimSpace(*in.Priority))
			if !validPriority(pr) {
				return api.BulkFeedbackResult{}, api.ErrInvalidInput
			}
			upd = upd.Set("priority", pr).Set("priorityRank", priorityRank(pr))
			hasMutation = true
		}
		if in.AssigneeAccountID != nil {
			upd = upd.Set("assigneeAccountId", strings.TrimSpace(*in.AssigneeAccountID))
			hasMutation = true
		}
		if !hasMutation {
			return api.BulkFeedbackResult{}, api.ErrInvalidInput
		}
		n, err := st.Collection(colItems).UpdateMany(ctx, datastore.In("feedbackId", ids...), upd)
		if err != nil {
			return api.BulkFeedbackResult{}, err
		}
		if n > 0 && newStatus != "" {
			const maxNotifyFanout = 100
			notified := 0
			for _, doc := range existingDocs {
				if doc.Status == newStatus {
					continue
				}
				item := toFeedbackItem(doc)
				item.Status = newStatus
				if cfg.NotifyUserOnStatusChange && item.ReporterAccountID != in.ActorAccountID && notified < maxNotifyFanout {
					s.notifyAccount(ctx, item.ReporterAccountID, "feedback.status_changed", item.TicketCode+": "+item.Title, newStatus, item.FeedbackID, in.ActorAccountID)
					notified++
				}
				s.emitEvent(ctx, "feedback.status_changed", item, in.ActorAccountID)
			}
		}
		return api.BulkFeedbackResult{Affected: n}, nil
	default:
		return api.BulkFeedbackResult{}, api.ErrInvalidInput
	}
}

func (s *Store) AdminDelete(ctx context.Context, feedbackID string) error {
	id := strings.TrimSpace(feedbackID)
	if id == "" {
		return api.ErrNotFound
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var existing feedbackDoc
	found, err := st.Collection(colItems).FindOne(ctx, datastore.Eq("feedbackId", id), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	var deleted int64
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		if _, err := st.Collection(colReplies).DeleteMany(tx, datastore.Eq("feedbackId", id)); err != nil {
			return err
		}
		n, err := st.Collection(colItems).DeleteMany(tx, datastore.Eq("feedbackId", id))
		deleted = n
		return err
	}); err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	s.emitEvent(ctx, "feedback.deleted", toFeedbackItem(existing), "")
	return nil
}

func (s *Store) IssueUserAttachmentGrant(ctx context.Context, reporterAccountID, feedbackID, blobHash, action string) (api.StreamGrant, error) {
	detail, err := s.GetMine(ctx, reporterAccountID, feedbackID)
	if err != nil {
		return api.StreamGrant{}, err
	}
	return s.issueAttachmentGrant(ctx, detail, reporterAccountID, blobHash, action)
}

func (s *Store) IssueAdminAttachmentGrant(ctx context.Context, actorAccountID, feedbackID, blobHash, action string) (api.StreamGrant, error) {
	detail, err := s.AdminGet(ctx, feedbackID)
	if err != nil {
		return api.StreamGrant{}, err
	}
	return s.issueAttachmentGrant(ctx, detail, actorAccountID, blobHash, action)
}

func (s *Store) issueAttachmentGrant(ctx context.Context, detail api.FeedbackDetail, actorAccountID, blobHash, action string) (api.StreamGrant, error) {
	if s.blobGrants == nil {
		return api.StreamGrant{}, api.ErrUnavailable
	}
	hash := strings.ToLower(strings.TrimSpace(blobHash))
	if !isValidSHA256(hash) {
		return api.StreamGrant{}, api.ErrAttachmentNotFound
	}
	var found *api.AttachmentRef
	for i := range detail.Item.Attachments {
		if detail.Item.Attachments[i].BlobHash == hash {
			found = &detail.Item.Attachments[i]
			break
		}
	}
	if found == nil {
		for _, r := range detail.Replies {
			for i := range r.Attachments {
				if r.Attachments[i].BlobHash == hash {
					found = &r.Attachments[i]
					break
				}
			}
			if found != nil {
				break
			}
		}
	}
	if found == nil {
		return api.StreamGrant{}, api.ErrAttachmentNotFound
	}
	in := StreamGrantInput{
		SHA256:    found.BlobHash,
		Filename:  found.Filename,
		MIMEType:  found.MIMEType,
		AccountID: actorAccountID,
		TTL:       streamGrantTTL,
	}
	var (
		grant PresignedGrant
		err   error
	)
	if action == "download" {
		grant, err = s.blobGrants.IssueDownloadGrant(ctx, in)
	} else {
		grant, err = s.blobGrants.IssuePreviewGrant(ctx, in)
	}
	if err != nil {
		return api.StreamGrant{}, err
	}
	return api.StreamGrant{
		URL:       grant.URL,
		Method:    grant.Method,
		Headers:   grant.Headers,
		ExpiresAt: grant.ExpiresAt,
	}, nil
}

// ReferencedBlobHashes implements blobs.uses@1 so orphan GC never deletes live feedback attachments.
func (s *Store) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	refs := make(map[string]struct{})
	items, err := datastore.FindAll[feedbackDoc](ctx, st.Collection(colItems), datastore.All())
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		for _, a := range it.Attachments {
			if a.BlobHash != "" {
				refs[a.BlobHash] = struct{}{}
			}
		}
	}
	replies, err := datastore.FindAll[replyDoc](ctx, st.Collection(colReplies), datastore.All())
	if err != nil {
		return nil, err
	}
	for _, r := range replies {
		for _, a := range r.Attachments {
			if a.BlobHash != "" {
				refs[a.BlobHash] = struct{}{}
			}
		}
	}
	return refs, nil
}

// CleanupAccount unassigns deleted accounts and scrubs diagnostic user-agent/pageUrl context
// from their tickets while preserving team triage history.
func (s *Store) CleanupAccount(ctx context.Context, accountID string) error {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return nil
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	if _, err := st.Collection(colItems).UpdateMany(
		ctx,
		datastore.Eq("assigneeAccountId", id),
		datastore.NewUpdate().Set("assigneeAccountId", ""),
	); err != nil {
		return err
	}
	_, err = st.Collection(colItems).UpdateMany(
		ctx,
		datastore.Eq("reporterAccountId", id),
		datastore.NewUpdate().Unset("clientContext"),
	)
	return err
}

// RunRetentionSweep removes resolved/closed/wont_fix feedback tickets older than retentionDays.
func (s *Store) RunRetentionSweep(ctx context.Context, now int64) (api.RetentionSweepResult, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if cfg.RetentionDays <= 0 {
		return api.RetentionSweepResult{}, nil
	}
	st, err := s.ds()
	if err != nil {
		return api.RetentionSweepResult{}, err
	}
	cutoff := now - int64(cfg.RetentionDays)*int64(24*time.Hour/time.Millisecond)
	expired, err := datastore.FindAll[feedbackDoc](
		ctx,
		st.Collection(colItems),
		datastore.And(
			datastore.In("status", api.StatusResolved, api.StatusClosed, api.StatusWontFix),
			datastore.Or(
				datastore.And(datastore.Exists("closedAt", true), datastore.Lte("closedAt", cutoff)),
				datastore.And(datastore.Exists("closedAt", false), datastore.Lte("updatedAt", cutoff)),
			),
		),
	)
	if err != nil || len(expired) == 0 {
		return api.RetentionSweepResult{}, err
	}
	ids := make([]string, 0, len(expired))
	for _, d := range expired {
		ids = append(ids, d.FeedbackID)
	}
	const chunkSize = 200
	var res api.RetentionSweepResult
	// rtt-guard:bounded chunked <=200-item retention sweep delete
	for start := 0; start < len(ids); start += chunkSize {
		chunk := ids[start:min(start+chunkSize, len(ids))]
		err = st.WithinTx(ctx, func(tx context.Context) error {
			rn, dErr := st.Collection(colReplies).DeleteMany(tx, datastore.In("feedbackId", chunk...))
			if dErr != nil {
				return dErr
			}
			tn, dErr := st.Collection(colItems).DeleteMany(tx, datastore.In("feedbackId", chunk...))
			if dErr != nil {
				return dErr
			}
			res.DeletedReplies += rn
			res.DeletedTickets += tn
			return nil
		})
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Store) notifyAdminsOnSubmit(ctx context.Context, cfg cfgpkg.Settings, item api.FeedbackItem) {
	if s.notifications == nil || !cfg.NotifyAdminsOnSubmit {
		return
	}
	recipients := s.resolveAdminRecipients(ctx, cfg, item.ReporterAccountID)
	for _, rid := range recipients {
		s.notifyAccount(ctx, rid, "feedback.submitted", item.TicketCode+": "+item.Title, truncateRunes(item.Description, 200), item.FeedbackID, item.ReporterAccountID)
	}
}

func (s *Store) notifyAssigneeOrAdmins(ctx context.Context, cfg cfgpkg.Settings, item api.FeedbackItem, kind, body, actorID string) {
	if s.notifications == nil {
		return
	}
	if item.AssigneeAccountID != "" && item.AssigneeAccountID != actorID {
		s.notifyAccount(ctx, item.AssigneeAccountID, kind, item.TicketCode+": "+item.Title, body, item.FeedbackID, actorID)
		return
	}
	if !cfg.NotifyAdminsOnSubmit {
		return
	}
	for _, rid := range s.resolveAdminRecipients(ctx, cfg, actorID) {
		s.notifyAccount(ctx, rid, kind, item.TicketCode+": "+item.Title, body, item.FeedbackID, actorID)
	}
}

func (s *Store) resolveAdminRecipients(ctx context.Context, cfg cfgpkg.Settings, excludeAccountID string) []string {
	seen := make(map[string]struct{}, maxNotifyRecipients)
	out := make([]string, 0, maxNotifyRecipients)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || id == excludeAccountID || len(out) >= maxNotifyRecipients {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, explicit := range cfg.NotifyAccountIDs {
		add(explicit)
	}
	if s.permHolders != nil && len(out) < maxNotifyRecipients {
		if holders, err := s.permHolders.AccountIDsWithPermission(ctx, "admin.feedback.write", maxNotifyRecipients); err == nil {
			for _, h := range holders {
				add(h)
			}
		}
	}
	return out
}

func (s *Store) notifyAccount(ctx context.Context, recipientID, kind, title, body, feedbackID, actorID string) {
	if s.notifications == nil || recipientID == "" {
		return
	}
	// Notification delivery is best-effort after ticket persistence succeeds.
	_ = s.notifications.Dispatch(ctx, NotifyInput{
		RecipientAccountID: recipientID,
		Kind:               kind,
		Title:              title,
		Body:               body,
		ResourceID:         feedbackID,
		ActorAccountID:     actorID,
	})
}

func (s *Store) emitEvent(ctx context.Context, evtType string, item api.FeedbackItem, actorID string) {
	if s.events == nil {
		return
	}
	// Domain event broadcast is best-effort after primary persistence succeeds.
	_ = domainevents.Publish(ctx, s.events, domainevents.Event{
		Type:           evtType,
		ActorAccountID: actorID,
		Payload: map[string]any{
			"feedbackId": item.FeedbackID,
			"ticketCode": item.TicketCode,
			"category":   item.Category,
			"priority":   item.Priority,
			"status":     item.Status,
			"title":      item.Title,
		},
	})
}

func toAttachmentRefs(docs []attachmentDoc) []api.AttachmentRef {
	if len(docs) == 0 {
		return []api.AttachmentRef{}
	}
	out := make([]api.AttachmentRef, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.AttachmentRef{
			BlobHash:  d.BlobHash,
			Filename:  d.Filename,
			MIMEType:  d.MIMEType,
			SizeBytes: d.SizeBytes,
		})
	}
	return out
}

func toFeedbackItem(d feedbackDoc) api.FeedbackItem {
	var ctx *api.ClientContext
	if d.ClientContext != nil {
		ctx = &api.ClientContext{
			App:        d.ClientContext.App,
			AppVersion: d.ClientContext.AppVersion,
			PageURL:    d.ClientContext.PageURL,
			SpaceID:    d.ClientContext.SpaceID,
			NodeID:     d.ClientContext.NodeID,
			Locale:     d.ClientContext.Locale,
			Viewport:   d.ClientContext.Viewport,
			UserAgent:  d.ClientContext.UserAgent,
		}
	}
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	return api.FeedbackItem{
		FeedbackID:        d.FeedbackID,
		TicketNo:          d.TicketNo,
		TicketCode:        formatTicketCode(d.TicketNo),
		ReporterAccountID: d.ReporterAccountID,
		Category:          d.Category,
		Priority:          d.Priority,
		Status:            d.Status,
		Title:             d.Title,
		Description:       d.Description,
		Attachments:       toAttachmentRefs(d.Attachments),
		Tags:              tags,
		AssigneeAccountID: d.AssigneeAccountID,
		ResolutionNote:    d.ResolutionNote,
		ClientContext:     ctx,
		ReplyCount:        d.ReplyCount,
		LastReplyAt:       d.LastReplyAt,
		ResolvedAt:        d.ResolvedAt,
		ClosedAt:          d.ClosedAt,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
	}
}

func toFeedbackMessage(d replyDoc) api.FeedbackMessage {
	return api.FeedbackMessage{
		ReplyID:         d.ReplyID,
		FeedbackID:      d.FeedbackID,
		AuthorAccountID: d.AuthorAccountID,
		AuthorRole:      d.AuthorRole,
		IsInternal:      d.IsInternal,
		Body:            d.Body,
		Attachments:     toAttachmentRefs(d.Attachments),
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
	}
}
