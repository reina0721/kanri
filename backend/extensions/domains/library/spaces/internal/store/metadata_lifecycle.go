package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
)

const colPropertySchemas = "kb_space_property_schemas"

type propertySchemaDoc struct {
	SpaceID   string                 `ds:"spaceId"`
	Fields    []api.PropertyFieldDef `ds:"fields"`
	UpdatedBy string                 `ds:"updatedBy"`
	UpdatedAt int64                  `ds:"updatedAt"`
}

func validLifecycleStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", api.LifecycleDraft, api.LifecycleInReview, api.LifecyclePublished, api.LifecycleArchived:
		return true
	default:
		return false
	}
}

func normalizeLifecycleStatus(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func validatePropertyFieldDefs(fields []api.PropertyFieldDef) error {
	if len(fields) > 50 {
		return api.ErrInvalidInput
	}
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		key := strings.TrimSpace(f.Key)
		if key == "" || len(key) > 64 || strings.TrimSpace(f.Label) == "" || len(f.Label) > 120 {
			return api.ErrInvalidInput
		}
		if _, dup := seen[strings.ToLower(key)]; dup {
			return api.ErrInvalidInput
		}
		seen[strings.ToLower(key)] = struct{}{}
		switch strings.ToLower(strings.TrimSpace(f.Type)) {
		case api.PropTypeText, api.PropTypeNumber, api.PropTypeSelect, api.PropTypeDate, api.PropTypeBoolean, api.PropTypeUser:
		default:
			return api.ErrInvalidInput
		}
	}
	return nil
}

func flattenCustomProperties(props map[string]any) []string {
	if len(props) == 0 {
		return nil
	}
	out := make([]string, 0, len(props))
	for k, v := range props {
		key := strings.ToLower(strings.TrimSpace(k))
		if key == "" || v == nil {
			continue
		}
		val := strings.TrimSpace(fmt.Sprintf("%v", v))
		if val == "" {
			continue
		}
		out = append(out, key+"="+strings.ToLower(val))
	}
	slices.Sort(out)
	return out
}

func matchesPropertyFilters(props map[string]any, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	flat := flattenCustomProperties(props)
	for _, raw := range filters {
		q := strings.ToLower(strings.TrimSpace(raw))
		if q == "" {
			continue
		}
		// Accept both "key=value" and "key:value" syntax.
		if !strings.Contains(q, "=") {
			if k, v, ok := strings.Cut(q, ":"); ok {
				q = strings.TrimSpace(k) + "=" + strings.TrimSpace(v)
			}
		}
		if !slices.Contains(flat, q) {
			return false
		}
	}
	return true
}

func computeNextReviewAt(baseMs int64, reviewCycleDays int) *int64 {
	if reviewCycleDays <= 0 {
		return nil
	}
	next := baseMs + int64(reviewCycleDays)*24*60*60*1000
	return &next
}

// NodeStructuredMeta is the unnamed struct alias consumed structurally by domains/search/engine.
type NodeStructuredMeta = struct {
	OwnerAccountID  string
	LifecycleStatus string
	NextReviewAt    int64
	Properties      []string
}

// BatchNodeStructuredMeta implements domains/search/engine's optional structuredMetaReader port.
func (l *NodeLookupStore) BatchNodeStructuredMeta(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeStructuredMeta, error) {
	if len(nodeIDs) == 0 {
		return map[string]NodeStructuredMeta{}, nil
	}
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.In("nodeId", nodeIDs...),
			datastore.Exists("deletedAt", false),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NodeStructuredMeta, len(docs))
	// rtt-guard:bounded background reminder sweep bounded by WithLimit(500)
	for _, d := range docs {
		var nextRev int64
		if d.NextReviewAt != nil {
			nextRev = *d.NextReviewAt
		}
		out[d.NodeID] = NodeStructuredMeta{
			OwnerAccountID:  d.OwnerAccountID,
			LifecycleStatus: d.LifecycleStatus,
			NextReviewAt:    nextRev,
			Properties:      flattenCustomProperties(d.CustomProperties),
		}
	}
	return out, nil
}

func (s *Store) BatchNodeStructuredMeta(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeStructuredMeta, error) {
	return NewNodeLookup(s.handle).BatchNodeStructuredMeta(ctx, spaceID, nodeIDs)
}

func (s *Store) GetPropertySchema(ctx context.Context, spaceID string, actor api.Actor) (api.SpacePropertySchema, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.SpacePropertySchema{}, api.ErrForbidden
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capBrowse); err != nil {
		return api.SpacePropertySchema{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.SpacePropertySchema{}, err
	}
	var doc propertySchemaDoc
	found, err := st.Collection(colPropertySchemas).FindOne(ctx, datastore.Eq("spaceId", spaceID), &doc)
	if err != nil {
		return api.SpacePropertySchema{}, err
	}
	if !found {
		return api.SpacePropertySchema{SpaceID: spaceID, Fields: []api.PropertyFieldDef{}}, nil
	}
	if doc.Fields == nil {
		doc.Fields = []api.PropertyFieldDef{}
	}
	return api.SpacePropertySchema{
		SpaceID:   doc.SpaceID,
		Fields:    doc.Fields,
		UpdatedBy: doc.UpdatedBy,
		UpdatedAt: doc.UpdatedAt,
	}, nil
}

func (s *Store) PutPropertySchema(ctx context.Context, spaceID string, fields []api.PropertyFieldDef, actor api.Actor, now int64) (api.SpacePropertySchema, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return api.SpacePropertySchema{}, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
		return api.SpacePropertySchema{}, err
	}
	if err := validatePropertyFieldDefs(fields); err != nil {
		return api.SpacePropertySchema{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.SpacePropertySchema{}, err
	}
	clean := make([]api.PropertyFieldDef, 0, len(fields))
	for _, f := range fields {
		clean = append(clean, api.PropertyFieldDef{
			Key:          strings.TrimSpace(f.Key),
			Label:        strings.TrimSpace(f.Label),
			Type:         strings.ToLower(strings.TrimSpace(f.Type)),
			Required:     f.Required,
			Options:      f.Options,
			DefaultValue: f.DefaultValue,
		})
	}
	doc := propertySchemaDoc{
		SpaceID:   spaceID,
		Fields:    clean,
		UpdatedBy: actor.AccountID,
		UpdatedAt: now,
	}
	if _, err := st.Collection(colPropertySchemas).Replace(ctx, datastore.Eq("spaceId", spaceID), doc, datastore.WithUpsert(true)); err != nil {
		return api.SpacePropertySchema{}, err
	}
	return api.SpacePropertySchema{
		SpaceID:   doc.SpaceID,
		Fields:    doc.Fields,
		UpdatedBy: doc.UpdatedBy,
		UpdatedAt: doc.UpdatedAt,
	}, nil
}

// MarkNodeReviewed records a completed periodic review on a document and schedules the next review date.
func (s *Store) MarkNodeReviewed(ctx context.Context, spaceID, nodeID string, actor api.Actor, now int64) (api.Node, error) {
	if !actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.Node{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.Node{}, api.ErrNotAFile
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capEdit); err != nil {
		return api.Node{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	upd := datastore.NewUpdate().
		Set("lastReviewedAt", now).
		Set("lastReviewedBy", actor.AccountID).
		Unset("lastReviewRemindedAt").
		Set("updatedBy", actor.AccountID).
		Set("updatedAt", now)
	if doc.ReviewCycleDays > 0 {
		upd = upd.Set("nextReviewAt", now+int64(doc.ReviewCycleDays)*24*60*60*1000)
	} else {
		upd = upd.Unset("nextReviewAt")
	}
	var updated nodeDoc
	found, err := st.Collection(colNodes).FindOneAndUpdate(ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Exists("deletedAt", false)),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Node{}, err
	}
	if !found {
		return api.Node{}, api.ErrNotFound
	}
	s.emitDomainEvent(ctx, "node.updated", spaceID, nodeID, actor.AccountID, map[string]any{
		"name": updated.Name, "kind": updated.Kind, "reviewed": true,
	})
	dec, _ := s.evalNode(ctx, spaceID, updated.NodeID, updated.AncestorIDs, actor) // Best-effort ACL cap echo.
	return toNode(updated, dec), nil
}

// ListDueReviews lists documents owned by actor (or all visible due docs for admins when requested)
// whose nextReviewAt is overdue or falls within includeUpcomingDays.
func (s *Store) ListDueReviews(ctx context.Context, actor api.Actor, includeUpcomingDays int) ([]api.ReviewDueItem, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if includeUpcomingDays <= 0 {
		includeUpcomingDays = cfg.ReviewReminderLeadDays
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	if s.clock != nil {
		now = s.clock.Now().UnixMilli()
	}
	horizon := now + int64(includeUpcomingDays)*24*60*60*1000
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(
			datastore.Eq("kind", api.NodeKindFile),
			datastore.Eq("ownerAccountId", actor.AccountID),
			datastore.Exists("deletedAt", false),
			datastore.Gt("nextReviewAt", int64(0)),
			datastore.Lte("nextReviewAt", horizon),
			datastore.Ne("lifecycleStatus", api.LifecycleArchived),
		),
		datastore.WithSort(datastore.Asc("nextReviewAt")),
		datastore.WithLimit(100),
	)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return []api.ReviewDueItem{}, nil
	}
	spaceSet := make(map[string]struct{})
	bySpace := make(map[string][]nodeDoc)
	for _, d := range docs {
		spaceSet[d.SpaceID] = struct{}{}
		bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
	}
	sids := make([]string, 0, len(spaceSet))
	for sid := range spaceSet {
		sids = append(sids, sid)
	}
	spaceNames := make(map[string]string, len(sids))
	if spRows, sErr := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces),
		datastore.And(datastore.In("spaceId", sids...), datastore.Exists("archivedAt", false)),
		datastore.WithProjection("spaceId", "name"),
	); sErr == nil {
		for _, sp := range spRows {
			spaceNames[sp.SpaceID] = sp.Name
		}
	}
	decisions := make(map[string]ACLDecision, len(docs))
	paths := make(map[string]string, len(docs))
	lookup := NewNodeLookup(s.handle)
	for sid, list := range bySpace {
		if _, active := spaceNames[sid]; !active {
			continue
		}
		targets := make([]ACLNodeTarget, 0, len(list))
		details := make([]api.NodeDetail, 0, len(list))
		for _, d := range list {
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
			details = append(details, toNodeDetail(d))
		}
		if m, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets); eErr == nil {
			for k, v := range m {
				decisions[k] = v
			}
		}
		if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
			for k, v := range pMap {
				paths[k] = v
			}
		}
	}
	out := make([]api.ReviewDueItem, 0, len(docs))
	for _, d := range docs {
		if _, active := spaceNames[d.SpaceID]; !active {
			continue
		}
		if !hasCap(decisions[d.NodeID], capBrowse) {
			continue
		}
		var nextRev int64
		if d.NextReviewAt != nil {
			nextRev = *d.NextReviewAt
		}
		out = append(out, api.ReviewDueItem{
			SpaceID:         d.SpaceID,
			SpaceName:       spaceNames[d.SpaceID],
			NodeID:          d.NodeID,
			Name:            d.Name,
			Path:            paths[d.NodeID],
			OwnerAccountID:  d.OwnerAccountID,
			LifecycleStatus: d.LifecycleStatus,
			ReviewCycleDays: d.ReviewCycleDays,
			NextReviewAt:    nextRev,
			LastReviewedAt:  d.LastReviewedAt,
			Overdue:         nextRev <= now,
		})
	}
	return out, nil
}

// SendReviewReminders scans documents due for periodic review and dispatches deduplicated
// owner reminders via notifications.dispatcher@1.
func SendReviewReminders(ctx context.Context, handle datastore.Handle, runtimeCfg runtimecfg.Reader, notify NotificationsDispatcher, now int64) (int64, error) {
	if handle == nil {
		return 0, datastore.ErrUnavailable
	}
	st, err := handle.Store()
	if err != nil {
		return 0, err
	}
	cfg := cfgpkg.Load(ctx, runtimeCfg)
	horizon := now + int64(cfg.ReviewReminderLeadDays)*24*60*60*1000
	dedupeCutoff := now - 24*60*60*1000
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(
			datastore.Eq("kind", api.NodeKindFile),
			datastore.Exists("deletedAt", false),
			datastore.Gt("nextReviewAt", int64(0)),
			datastore.Lte("nextReviewAt", horizon),
			datastore.Ne("lifecycleStatus", api.LifecycleArchived),
		),
		datastore.WithLimit(500),
	)
	if err != nil {
		return 0, err
	}
	var reminded int64
	// rtt-guard:bounded background reminder sweep bounded by WithLimit(500)
	for _, d := range docs {
		recipient := strings.TrimSpace(d.OwnerAccountID)
		if recipient == "" {
			recipient = strings.TrimSpace(d.UpdatedBy)
		}
		if recipient == "" {
			continue
		}
		if d.LastReviewRemindedAt != nil && *d.LastReviewRemindedAt >= dedupeCutoff {
			continue
		}
		if notify != nil {
			dueDate := ""
			if d.NextReviewAt != nil {
				dueDate = time.UnixMilli(*d.NextReviewAt).UTC().Format("2006-01-02")
			}
			if dErr := notify.Dispatch(ctx, NotifyInput{
				RecipientAccountID: recipient,
				Kind:               "document.review_due",
				Title:              "Document review due: " + d.Name,
				Body:               "Scheduled review date: " + dueDate,
				SpaceID:            d.SpaceID,
				NodeID:             d.NodeID,
				ResourceID:         d.NodeID,
			}); dErr != nil {
				continue
			}
		}
		if _, uErr := st.Collection(colNodes).UpdateOne(ctx,
			datastore.And(datastore.Eq("spaceId", d.SpaceID), datastore.Eq("nodeId", d.NodeID)),
			datastore.NewUpdate().Set("lastReviewRemindedAt", now),
		); uErr == nil {
			reminded++
		}
	}
	return reminded, nil
}
