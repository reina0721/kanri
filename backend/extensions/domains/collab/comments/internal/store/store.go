package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/comments/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/comments/internal/config"
)

const (
	OwnerID     = "domains.comments"
	colComments = "kb_comments"
)

var mentionPattern = regexp.MustCompile(`(?:^|[\s(（\[【,;，；])@([A-Za-z0-9._-]{2,32})`)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
}

type UsernameMatch = struct {
	AccountID string
	UID       int64
	Username  string
}

type UsernameLookup interface {
	BatchByUsernames(ctx context.Context, usernames []string) (map[string]UsernameMatch, error)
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

type commentDoc struct {
	CommentID       string   `ds:"commentId"`
	SpaceID         string   `ds:"spaceId"`
	NodeID          string   `ds:"nodeId"`
	VersionNo       int64    `ds:"versionNo,omitempty"`
	ParentCommentID string   `ds:"parentCommentId,omitempty"`
	AnchorType      string   `ds:"anchorType,omitempty"`
	AnchorRef       string   `ds:"anchorRef,omitempty"`
	Body            string   `ds:"body"`
	Mentions        []string `ds:"mentions,omitempty"`
	Status          string   `ds:"status"`
	AuthorAccountID string   `ds:"authorAccountId"`
	ResolvedBy      string   `ds:"resolvedBy,omitempty"`
	ResolvedAt      *int64   `ds:"resolvedAt,omitempty"`
	CreatedAt       int64    `ds:"createdAt"`
	UpdatedAt       int64    `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colComments},
		Order:       53,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colComments,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_comment_id", Keys: []datastore.IndexKey{{Field: "commentId"}}, Unique: true},
				{Name: "idx_comments_space_node_created", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "createdAt"}}},
			},
		},
	}
}

type Deps struct {
	Handle        datastore.Handle
	ACL           ACLEvaluator
	Metadata      MetadataReader
	Usernames     UsernameLookup
	Notifications NotificationDispatcher
	Realtime      realtime.Publisher
	Events        domainevents.Dispatcher
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
}

type Store struct {
	handle        datastore.Handle
	acl           ACLEvaluator
	metadata      MetadataReader
	usernames     UsernameLookup
	notifications NotificationDispatcher
	realtime      realtime.Publisher
	events        domainevents.Dispatcher
	runtimeCfg    runtimecfg.Reader
	clock         clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:        d.Handle,
		acl:           d.ACL,
		metadata:      d.Metadata,
		usernames:     d.Usernames,
		notifications: d.Notifications,
		realtime:      d.Realtime,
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

func (s *Store) requireNodeCap(ctx context.Context, spaceID, nodeID string, actor api.Actor, capName string) (NodeDetail, error) {
	var node NodeDetail
	if s.metadata != nil {
		var err error
		node, err = s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
		if err != nil || !node.Exists {
			return NodeDetail{}, api.ErrNotFound
		}
	} else {
		node = NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID}
	}
	if actor.SuperAdmin {
		return node, nil
	}
	if s.acl == nil {
		return NodeDetail{}, api.ErrForbidden
	}
	dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: node.AncestorIDs,
		AccountID:   actor.AccountID,
		SuperAdmin:  false,
	})
	if err != nil || !slices.Contains(dec.Capabilities, capName) {
		return NodeDetail{}, api.ErrForbidden
	}
	return node, nil
}

// ExtractMentionUsernames extracts deduplicated @username handles from comment body.
func ExtractMentionUsernames(body string, max int) []string {
	matches := mentionPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		u := strings.ToLower(strings.TrimSpace(m[1]))
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}

// resolveAuthorizedMentions resolves @username handles into account IDs and strictly
// gates EVERY target user through acl.evaluator@1 ("browse") so unauthorized users
// never receive mention notifications or learn about document existence.
func (s *Store) resolveAuthorizedMentions(ctx context.Context, node NodeDetail, authorID, body string, maxMentions int) []string {
	if s.usernames == nil || s.acl == nil {
		return nil
	}
	handles := ExtractMentionUsernames(body, maxMentions)
	if len(handles) == 0 {
		return nil
	}
	resolved, err := s.usernames.BatchByUsernames(ctx, handles)
	if err != nil || len(resolved) == 0 {
		return nil
	}
	seenAcc := make(map[string]struct{}, len(resolved))
	authorized := make([]string, 0, len(resolved))
	for _, handle := range handles {
		m, ok := resolved[handle]
		if !ok || m.AccountID == "" || m.AccountID == authorID {
			continue
		}
		if _, dup := seenAcc[m.AccountID]; dup {
			continue
		}
		seenAcc[m.AccountID] = struct{}{}
		dec, aErr := s.acl.Evaluate(ctx, ACLEvaluateInput{
			SpaceID:     node.SpaceID,
			NodeID:      node.NodeID,
			AncestorIDs: node.AncestorIDs,
			AccountID:   m.AccountID,
			SuperAdmin:  false,
		})
		if aErr != nil || !slices.Contains(dec.Capabilities, "browse") {
			continue
		}
		authorized = append(authorized, m.AccountID)
	}
	return authorized
}

func (s *Store) List(ctx context.Context, spaceID, nodeID string, filter api.ListFilter, actor api.Actor) ([]api.Comment, int64, error) {
	if _, err := s.requireNodeCap(ctx, spaceID, nodeID, actor, "browse"); err != nil {
		return nil, 0, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	conds := []datastore.Filter{
		datastore.Eq("spaceId", spaceID),
		datastore.Eq("nodeId", nodeID),
	}
	if filter.VersionNo != nil && *filter.VersionNo > 0 {
		conds = append(conds, datastore.Eq("versionNo", *filter.VersionNo))
	}
	if stVal := strings.ToLower(strings.TrimSpace(filter.Status)); stVal == api.StatusOpen || stVal == api.StatusResolved {
		conds = append(conds, datastore.Eq("status", stVal))
	}
	f := datastore.And(conds...)
	total, err := st.Collection(colComments).Count(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	cur, err := st.Collection(colComments).Find(
		ctx,
		f,
		datastore.WithSort(datastore.SortKey{Field: "createdAt"}),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		// Release comments query cursor after decoding results.
		_ = cur.Close(ctx)
	}()
	items := make([]api.Comment, 0)
	for cur.Next(ctx) {
		var d commentDoc
		if err := cur.Decode(&d); err != nil {
			continue
		}
		items = append(items, toComment(d))
	}
	return items, total, cur.Err()
}

func (s *Store) Create(ctx context.Context, in api.CreateInput) (api.Comment, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.Comment{}, api.ErrDisabled
	}
	node, err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, "preview")
	if err != nil {
		return api.Comment{}, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || utf8.RuneCountInString(body) > cfg.MaxBodyLength {
		return api.Comment{}, api.ErrInvalidInput
	}
	versionNo := in.VersionNo
	if !cfg.AllowVersionAnchors {
		versionNo = 0
	}
	st, err := s.ds()
	if err != nil {
		return api.Comment{}, err
	}
	var parentAuthor string
	parentID := strings.TrimSpace(in.ParentCommentID)
	if parentID != "" {
		var parent commentDoc
		found, fErr := st.Collection(colComments).FindOne(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("nodeId", in.NodeID),
				datastore.Eq("commentId", parentID),
			),
			&parent,
		)
		if fErr != nil || !found {
			return api.Comment{}, api.ErrNotFound
		}
		parentAuthor = parent.AuthorAccountID
	}

	authorizedMentions := s.resolveAuthorizedMentions(ctx, node, in.Actor.AccountID, body, cfg.MaxMentionsPerComment)
	now := clock.Now(s.clock).UnixMilli()
	doc := commentDoc{
		CommentID:       "cmt_" + randomHex(12),
		SpaceID:         in.SpaceID,
		NodeID:          in.NodeID,
		VersionNo:       versionNo,
		ParentCommentID: parentID,
		AnchorType:      strings.TrimSpace(in.AnchorType),
		AnchorRef:       strings.TrimSpace(in.AnchorRef),
		Body:            body,
		Mentions:        authorizedMentions,
		Status:          api.StatusOpen,
		AuthorAccountID: in.Actor.AccountID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.Collection(colComments).Insert(ctx, doc); err != nil {
		return api.Comment{}, err
	}

	// Emit notifications for authorized @mentions and parent comment author (if enabled & authorized).
	if s.notifications != nil {
		notified := make(map[string]struct{})
		docTitle := node.Name
		if docTitle == "" {
			docTitle = in.NodeID
		}
		for _, targetAcc := range authorizedMentions {
			notified[targetAcc] = struct{}{}
			_ = s.notifications.Dispatch(ctx, NotifyInput{
				RecipientAccountID: targetAcc,
				Kind:               "comment.mention",
				Title:              "Mentioned in " + docTitle,
				Body:               truncate(body, 200),
				SpaceID:            in.SpaceID,
				NodeID:             in.NodeID,
				ResourceID:         doc.CommentID,
				ActorAccountID:     in.Actor.AccountID,
			})
		}
		if cfg.NotifyOnReply && parentAuthor != "" && parentAuthor != in.Actor.AccountID {
			if _, already := notified[parentAuthor]; !already {
				// Gate reply notification on live browse ACL too!
				if s.acl != nil {
					if dec, aErr := s.acl.Evaluate(ctx, ACLEvaluateInput{
						SpaceID:     node.SpaceID,
						NodeID:      node.NodeID,
						AncestorIDs: node.AncestorIDs,
						AccountID:   parentAuthor,
						SuperAdmin:  false,
					}); aErr == nil && slices.Contains(dec.Capabilities, "browse") {
						_ = s.notifications.Dispatch(ctx, NotifyInput{
							RecipientAccountID: parentAuthor,
							Kind:               "comment.reply",
							Title:              "New reply on " + docTitle,
							Body:               truncate(body, 200),
							SpaceID:            in.SpaceID,
							NodeID:             in.NodeID,
							ResourceID:         doc.CommentID,
							ActorAccountID:     in.Actor.AccountID,
						})
					}
				}
			}
		}
	}

	s.emitEvent(ctx, "comment.created", doc, in.Actor.AccountID)
	return toComment(doc), nil
}

func (s *Store) Update(ctx context.Context, spaceID, nodeID, commentID, body string, actor api.Actor) (api.Comment, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.Comment{}, api.ErrDisabled
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > cfg.MaxBodyLength {
		return api.Comment{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.Comment{}, err
	}
	var existing commentDoc
	found, err := st.Collection(colComments).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("commentId", commentID)),
		&existing,
	)
	if err != nil {
		return api.Comment{}, err
	}
	if !found {
		return api.Comment{}, api.ErrNotFound
	}
	if existing.AuthorAccountID != actor.AccountID && !actor.SuperAdmin {
		return api.Comment{}, api.ErrForbidden
	}
	now := clock.Now(s.clock).UnixMilli()
	var updated commentDoc
	_, err = st.Collection(colComments).FindOneAndUpdate(
		ctx,
		datastore.Eq("commentId", commentID),
		datastore.NewUpdate().Set("body", body).Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Comment{}, err
	}
	return toComment(updated), nil
}

func (s *Store) Delete(ctx context.Context, spaceID, nodeID, commentID string, actor api.Actor) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	var existing commentDoc
	found, err := st.Collection(colComments).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("commentId", commentID)),
		&existing,
	)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if existing.AuthorAccountID != actor.AccountID && !actor.SuperAdmin {
		if _, err := s.requireNodeCap(ctx, spaceID, nodeID, actor, "manage_acl"); err != nil {
			return api.ErrForbidden
		}
	}
	_, err = st.Collection(colComments).DeleteOne(ctx, datastore.Eq("commentId", commentID))
	return err
}

func (s *Store) Resolve(ctx context.Context, spaceID, nodeID, commentID string, actor api.Actor) (api.Comment, error) {
	return s.setStatus(ctx, spaceID, nodeID, commentID, api.StatusResolved, actor)
}

func (s *Store) Reopen(ctx context.Context, spaceID, nodeID, commentID string, actor api.Actor) (api.Comment, error) {
	return s.setStatus(ctx, spaceID, nodeID, commentID, api.StatusOpen, actor)
}

func (s *Store) setStatus(ctx context.Context, spaceID, nodeID, commentID, status string, actor api.Actor) (api.Comment, error) {
	if _, err := s.requireNodeCap(ctx, spaceID, nodeID, actor, "preview"); err != nil {
		return api.Comment{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.Comment{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	upd := datastore.NewUpdate().Set("status", status).Set("updatedAt", now)
	if status == api.StatusResolved {
		upd = upd.Set("resolvedBy", actor.AccountID).Set("resolvedAt", now)
	} else {
		upd = upd.Unset("resolvedBy").Unset("resolvedAt")
	}
	var updated commentDoc
	found, err := st.Collection(colComments).FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("commentId", commentID)),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Comment{}, err
	}
	if !found {
		return api.Comment{}, api.ErrNotFound
	}
	evtType := "comment.reopened"
	if status == api.StatusResolved {
		evtType = "comment.resolved"
	}
	s.emitEvent(ctx, evtType, updated, actor.AccountID)
	return toComment(updated), nil
}

func (s *Store) emitEvent(ctx context.Context, evtType string, doc commentDoc, actorID string) {
	payload := map[string]any{
		"commentId": doc.CommentID,
		"spaceId":   doc.SpaceID,
		"nodeId":    doc.NodeID,
		"status":    doc.Status,
	}
	if s.realtime != nil {
		raw, _ := json.Marshal(payload)
		_ = realtime.PublishRoom(ctx, s.realtime, "space:"+doc.SpaceID, evtType, raw)
	}
	if s.events != nil {
		_ = domainevents.Publish(ctx, s.events, domainevents.Event{
			Type:           evtType,
			SpaceID:        doc.SpaceID,
			NodeID:         doc.NodeID,
			ActorAccountID: actorID,
			OccurredAt:     clock.Now(s.clock).UnixMilli(),
			Payload:        payload,
		})
	}
}

func toComment(d commentDoc) api.Comment {
	m := d.Mentions
	if m == nil {
		m = []string{}
	}
	return api.Comment{
		CommentID:       d.CommentID,
		SpaceID:         d.SpaceID,
		NodeID:          d.NodeID,
		VersionNo:       d.VersionNo,
		ParentCommentID: d.ParentCommentID,
		AnchorType:      d.AnchorType,
		AnchorRef:       d.AnchorRef,
		Body:            d.Body,
		Mentions:        m,
		Status:          d.Status,
		AuthorAccountID: d.AuthorAccountID,
		ResolvedBy:      d.ResolvedBy,
		ResolvedAt:      d.ResolvedAt,
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
	}
}

func truncate(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
