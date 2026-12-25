package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

// canHostChildNodes returns true when a node can act as a parent container in the Wiki tree:
// folders and all six cloud-native suites (Doc, Form, Bitable, Sheet, Board, MindNote) plus Markdown,
// excluding raw binary attachments and shortcuts.
func canHostChildNodes(d nodeDoc) bool {
	if d.Kind == api.NodeKindFolder {
		return true
	}
	if d.Kind != api.NodeKindFile {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(d.PreviewKind)) {
	case "doc", "markdown", "form", "bitable", "sheet", "whiteboard", "mindnote":
		return true
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(d.Name)))
	return ext == ".kdoc" || ext == ".md" || ext == ".markdown" || ext == ".mdx" ||
		ext == ".kform" || ext == ".kbase" || ext == ".ksheet" || ext == ".kboard" || ext == ".kmind"
}

func sortTreeNodes(nodes []api.Node) {
	slices.SortStableFunc(nodes, func(a, b api.Node) int {
		aPinned := a.PinnedAt != nil && *a.PinnedAt > 0
		bPinned := b.PinnedAt != nil && *b.PinnedAt > 0
		if aPinned != bPinned {
			if aPinned {
				return -1
			}
			return 1
		}
		if aPinned && bPinned && *a.PinnedAt != *b.PinnedAt {
			if *a.PinnedAt > *b.PinnedAt {
				return -1
			}
			return 1
		}
		if a.SortRank != "" && b.SortRank != "" && a.SortRank != b.SortRank {
			return strings.Compare(a.SortRank, b.SortRank)
		}
		if a.SortRank != "" && b.SortRank == "" {
			return -1
		}
		if a.SortRank == "" && b.SortRank != "" {
			return 1
		}
		aFolder := a.Kind == api.NodeKindFolder
		bFolder := b.Kind == api.NodeKindFolder
		if aFolder != bFolder {
			if aFolder {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

func (s *Store) hydrateHasChildren(ctx context.Context, st datastore.Store, spaceID string, nodes []api.Node) {
	if len(nodes) == 0 {
		return
	}
	ids := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n.Kind == api.NodeKindFolder || n.Kind == api.NodeKindFile {
			ids = append(ids, n.NodeID)
		}
	}
	if len(ids) == 0 {
		return
	}
	children, err := datastore.FindAll[struct {
		ParentID string `ds:"parentId"`
	}](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.In("parentId", ids...),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		datastore.WithProjection("parentId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return
	}
	hasChildSet := make(map[string]struct{}, len(children))
	for _, c := range children {
		if c.ParentID != "" {
			hasChildSet[c.ParentID] = struct{}{}
		}
	}
	for i := range nodes {
		if _, ok := hasChildSet[nodes[i].NodeID]; ok {
			nodes[i].HasChildren = true
		}
	}
}

// hydrateShortcuts resolves live target metadata for shortcut nodes while enforcing
// strict target-node ACL evaluation so shortcuts never bypass source permissions.
func (s *Store) hydrateShortcuts(ctx context.Context, st datastore.Store, actor api.Actor, nodes []api.Node) {
	byTargetSpace := make(map[string][]string)
	shortcutIdxs := make([]int, 0)
	for i, n := range nodes {
		if n.Kind != api.NodeKindShortcut || n.TargetSpaceID == "" || n.TargetNodeID == "" {
			continue
		}
		shortcutIdxs = append(shortcutIdxs, i)
		byTargetSpace[n.TargetSpaceID] = append(byTargetSpace[n.TargetSpaceID], n.TargetNodeID)
	}
	if len(shortcutIdxs) == 0 {
		return
	}
	targetDocs := make(map[string]nodeDoc, len(shortcutIdxs))
	targetCaps := make(map[string]ACLDecision, len(shortcutIdxs))
	// rtt-guard:bounded grouped by distinct targetSpaceId across one page of shortcuts
	for targetSpaceID, nodeIDs := range byTargetSpace {
		docs, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", targetSpaceID),
				datastore.In("nodeId", nodeIDs...),
				datastore.Eq("active", true),
				datastore.Exists("deletedAt", false),
			),
			datastore.WithPrimaryRead(),
		)
		if err != nil || len(docs) == 0 {
			continue
		}
		targets := make([]ACLNodeTarget, 0, len(docs))
		for _, d := range docs {
			targetDocs[targetSpaceID+":"+d.NodeID] = d
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
		}
		if s.acl != nil {
			decs, evalErr := s.acl.EvaluateBatch(ctx, targetSpaceID, actor.AccountID, actor.SuperAdmin, targets)
			if evalErr == nil {
				for nid, dec := range decs {
					targetCaps[targetSpaceID+":"+nid] = dec
				}
			}
		}
	}

	for _, idx := range shortcutIdxs {
		key := nodes[idx].TargetSpaceID + ":" + nodes[idx].TargetNodeID
		doc, found := targetDocs[key]
		if !found {
			nodes[idx].TargetMissing = true
			continue
		}
		dec := targetCaps[key]
		if !actor.SuperAdmin && !hasCap(dec, capBrowse) && !hasCap(dec, capPreview) {
			nodes[idx].TargetMissing = true
			continue
		}
		nodes[idx].TargetMissing = false
		nodes[idx].TargetName = doc.Name
		nodes[idx].TargetKind = doc.Kind
		nodes[idx].TargetPreviewKind = doc.PreviewKind
	}
}

func (s *Store) ListSpacesByKind(ctx context.Context, actor api.Actor, kind string, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" || kind == "all" {
		return s.ListSpaces(ctx, actor, includeArchived, page, pageSize)
	}
	if kind != api.SpaceKindTeam && kind != api.SpaceKindPersonal {
		return nil, 0, api.ErrInvalidInput
	}
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	var filters []datastore.Filter
	if !includeArchived {
		filters = append(filters, datastore.Exists("archivedAt", false))
	}
	if kind == api.SpaceKindPersonal {
		filters = append(filters, datastore.Eq("spaceKind", api.SpaceKindPersonal))
		filters = append(filters, datastore.Eq("ownerAccountId", actor.AccountID))
	} else {
		filters = append(filters, datastore.Or(
			datastore.Eq("spaceKind", api.SpaceKindTeam),
			datastore.Exists("spaceKind", false),
			datastore.Eq("spaceKind", ""),
		))
		if !actor.SuperAdmin {
			ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
			if err != nil {
				return nil, 0, err
			}
			if len(ids) == 0 {
				return []api.Space{}, 0, nil
			}
			filters = append(filters, datastore.In("spaceId", ids...))
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.And(filters...)
	skip := int64((page - 1) * pageSize)
	var total int64
	var docs []spaceDoc
	cacheEpoch := hotcache.Epoch(s.spaceCache)
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colSpaces, filter, &total),
		datastore.FindAllOp(colSpaces, filter, &docs,
			datastore.WithSort(datastore.Asc("name"), datastore.Asc("spaceId")),
			datastore.WithSkip(skip),
			datastore.WithLimit(int64(pageSize)),
			datastore.WithPrimaryRead(),
		),
	}); err != nil {
		return nil, 0, err
	}
	spaceIDs := make([]string, 0, len(docs))
	for _, d := range docs {
		spaceIDs = append(spaceIDs, d.SpaceID)
		if s.spaceCache != nil {
			hotcache.SetIfEpoch(ctx, s.spaceCache, d.SpaceID, hotcache.Entry{Value: d}, cacheEpoch)
		}
	}
	counts := s.spaceNodeCounts(ctx, st, docs)
	epochs := s.batchACLEpochs(ctx, spaceIDs)
	out := make([]api.Space, 0, len(docs))
	for _, d := range docs {
		dec, _ := s.evalNode(ctx, d.SpaceID, "", nil, actor)
		sp := toSpace(d, epochs[d.SpaceID], dec.Capabilities)
		if c, ok := counts[d.SpaceID]; ok {
			sp.FileCount = c[0]
			sp.FolderCount = c[1]
		}
		out = append(out, sp)
	}
	s.enrichSpacesGovernance(ctx, out)
	return out, total, nil
}

// GetOrCreatePersonalSpace lazily and idempotently initializes the authenticated user's
// private My Drive space ("personal" kind, owner-only ACL, isolated from team spaces).
func (s *Store) GetOrCreatePersonalSpace(ctx context.Context, actor api.Actor, now int64) (api.Space, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.Space{}, api.ErrForbidden
	}
	if strings.TrimSpace(actor.AccountID) == "" {
		return api.Space{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.Space{}, err
	}
	var existing spaceDoc
	found, err := st.Collection(colSpaces).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("ownerAccountId", actor.AccountID),
			datastore.Eq("spaceKind", api.SpaceKindPersonal),
			datastore.Exists("archivedAt", false),
		),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.Space{}, err
	}
	if found {
		ep, _ := s.acl.SpaceACLEpoch(ctx, existing.SpaceID)
		dec, _ := s.evalNode(ctx, existing.SpaceID, "", nil, actor)
		sp := toSpace(existing, ep, dec.Capabilities)
		if c, ok := s.spaceNodeCounts(ctx, st, []spaceDoc{existing})[existing.SpaceID]; ok {
			sp.FileCount = c[0]
			sp.FolderCount = c[1]
		}
		return sp, nil
	}

	if now <= 0 {
		now = time.Now().UTC().UnixMilli()
	}
	spaceID, err := spaces.NewID(time.UnixMilli(now))
	if err != nil {
		return api.Space{}, err
	}
	var suffix [4]byte
	if _, rErr := rand.Read(suffix[:]); rErr != nil {
		// Deterministic fallback suffix when crypto/rand is unavailable; uniqueness is still enforced by slug_unique index.
		copy(suffix[:], []byte(spaceID))
	}
	slug := "personal-" + hex.EncodeToString(suffix[:])
	displayName := strings.TrimSpace(actor.DisplayName)
	spaceName := "My Drive"
	if displayName != "" {
		spaceName = displayName + " · Drive"
	}

	doc := spaceDoc{
		SpaceID:             spaceID,
		Slug:                slug,
		Name:                spaceName,
		SpaceKind:           api.SpaceKindPersonal,
		DefaultSortMode:     api.SortModeManual,
		HeadRevision:        0,
		TrashRetentionDays:  defaultTrashRetentionDays,
		OwnerAccountID:      actor.AccountID,
		QuotaWarningPercent: 80,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := st.Collection(colSpaces).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return s.GetOrCreatePersonalSpace(ctx, actor, now)
		}
		return api.Space{}, err
	}
	if s.aclLifecycle != nil {
		if err := s.aclLifecycle.InitSpaceOwner(ctx, doc.SpaceID, actor.AccountID, now); err != nil {
			return api.Space{}, err
		}
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, doc.SpaceID)
	dec, _ := s.evalNode(ctx, doc.SpaceID, "", nil, actor)
	return toSpace(doc, ep, dec.Capabilities), nil
}

// CreateShortcut creates a lightweight cross-space pointer node while enforcing
// source write permissions and target read permissions without creating shortcut chains.
func (s *Store) CreateShortcut(ctx context.Context, in api.CreateShortcutInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	if strings.TrimSpace(in.TargetSpaceID) == "" || strings.TrimSpace(in.TargetNodeID) == "" {
		return api.Node{}, api.ErrInvalidInput
	}
	parentID, ancestors, parentPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.ParentID, in.Actor)
	if err != nil {
		return api.Node{}, err
	}
	targetDoc, err := s.loadActiveNode(ctx, in.TargetSpaceID, in.TargetNodeID)
	if err != nil {
		return api.Node{}, err
	}
	if targetDoc.Kind == api.NodeKindShortcut {
		return api.Node{}, api.ErrInvalidInput
	}
	tDec, err := s.evalNode(ctx, in.TargetSpaceID, targetDoc.NodeID, targetDoc.AncestorIDs, in.Actor)
	if err != nil {
		return api.Node{}, err
	}
	if !in.Actor.SuperAdmin && !hasCap(tDec, capBrowse) && !hasCap(tDec, capPreview) {
		return api.Node{}, api.ErrNotFound
	}
	rawName := strings.TrimSpace(in.Name)
	if rawName == "" {
		rawName = targetDoc.Name
	}
	dispName, normName, ok := spaces.ValidateNodeName(rawName)
	if !ok {
		return api.Node{}, api.ErrInvalidName
	}
	now := in.Now
	if now <= 0 {
		now = time.Now().UTC().UnixMilli()
	}
	nodeID, err := spaces.NewID(time.UnixMilli(now))
	if err != nil {
		return api.Node{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	doc := nodeDoc{
		NodeID:        nodeID,
		SpaceID:       in.SpaceID,
		ParentID:      parentID,
		AncestorIDs:   ancestors,
		Name:          dispName,
		NormalizedName: normName,
		Kind:          api.NodeKindShortcut,
		TargetSpaceID: in.TargetSpaceID,
		TargetNodeID:  in.TargetNodeID,
		CreatedBy:     in.Actor.AccountID,
		CreatedAt:     now,
		UpdatedBy:     in.Actor.AccountID,
		UpdatedAt:     now,
		Active:        true,
	}
	nodePath := joinPath(parentPath, dispName)
	var revNo int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(colNodes).Insert(txCtx, doc); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: nodePath}
			}
			return err
		}
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, st, in.SpaceID, now)
		if revErr != nil {
			return revErr
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", "Create shortcut "+nodePath, []revisionChangeDoc{{
			Op:       "create_shortcut",
			NodeID:   doc.NodeID,
			Kind:     doc.Kind,
			Path:     nodePath,
			ParentID: parentID,
		}}, now)
	})
	if err != nil {
		return api.Node{}, err
	}
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, doc.NodeID)
	s.emitDomainEvent(ctx, "node.created", in.SpaceID, doc.NodeID, in.Actor.AccountID, map[string]any{
		"name": doc.Name, "kind": doc.Kind, "targetSpaceId": doc.TargetSpaceID, "targetNodeId": doc.TargetNodeID,
	})
	dec, _ := s.evalNode(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor)
	out := toNode(doc, dec)
	out.TargetName = targetDoc.Name
	out.TargetKind = targetDoc.Kind
	out.TargetPreviewKind = targetDoc.PreviewKind
	return out, nil
}

// TransferNodeToSpace publishes a file from one space (such as a personal space) into a target
// team space while deduplicating the underlying CAS blob and recording source provenance.
func (s *Store) TransferNodeToSpace(ctx context.Context, in api.TransferNodeInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	srcDoc, err := s.loadActiveNode(ctx, in.SourceSpaceID, in.SourceNodeID)
	if err != nil {
		return api.Node{}, err
	}
	if srcDoc.Kind != api.NodeKindFile || (srcDoc.BlobHash == "" && !isCloudNativeSyncNode(srcDoc.Kind, srcDoc.Name)) {
		return api.Node{}, api.ErrNotAFile
	}
	if _, err := s.requireVisibleAndCap(ctx, in.SourceSpaceID, srcDoc.NodeID, srcDoc.AncestorIDs, in.Actor, capPreview); err != nil {
		return api.Node{}, err
	}
	name := strings.TrimSpace(in.NewName)
	if name == "" {
		name = srcDoc.Name
	}
	now := in.Now
	if now <= 0 {
		now = time.Now().UTC().UnixMilli()
	}
	created, err := s.CreateFile(ctx, api.CreateFileInput{
		SpaceID:    in.TargetSpaceID,
		ParentID:   in.TargetParentID,
		Name:       name,
		BlobHash:   srcDoc.BlobHash,
		MIMEType:   srcDoc.MIMEType,
		ChangeNote: "Published from space " + in.SourceSpaceID,
		Tags:       slices.Clone(srcDoc.Tags),
		Actor:      in.Actor,
		Now:        now,
	})
	if err != nil {
		return api.Node{}, err
	}
	if s.lifecycleHooks != nil {
		if cloneErr := s.lifecycleHooks.CloneNodeData(ctx, srcDoc.PreviewKind, srcDoc.Name, in.SourceSpaceID, srcDoc.NodeID, in.TargetSpaceID, created.NodeID, in.Actor.AccountID, now); cloneErr != nil {
			return api.Node{}, cloneErr
		}
	}
	if srcDoc.Icon != "" || srcDoc.Cover != "" {
		ic := srcDoc.Icon
		cv := srcDoc.Cover
		if updated, uErr := s.UpdateNode(ctx, api.UpdateNodeInput{
			SpaceID: in.TargetSpaceID,
			NodeID:  created.NodeID,
			Icon:    &ic,
			Cover:   &cv,
			Actor:   in.Actor,
			Now:     now,
		}); uErr == nil {
			return updated, nil
		}
	}
	return created, nil
}

// ReorderNode updates a node's manual sortRank and optional parent container in one operation.
func (s *Store) ReorderNode(ctx context.Context, in api.ReorderNodeInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	rank := strings.TrimSpace(in.SortRank)
	if rank == "" && in.TargetParentID == nil && !in.MoveToRoot {
		return api.Node{}, api.ErrInvalidInput
	}
	var rankPtr *string
	if rank != "" {
		rankPtr = &rank
	}
	return s.UpdateNode(ctx, api.UpdateNodeInput{
		SpaceID:        in.SpaceID,
		NodeID:         in.NodeID,
		TargetParentID: in.TargetParentID,
		MoveToRoot:     in.MoveToRoot,
		SortRank:       rankPtr,
		Actor:          in.Actor,
		Now:            in.Now,
	})
}

// SetNodePinned pins or unpins a document node to its space overview.
func (s *Store) SetNodePinned(ctx context.Context, spaceID, nodeID string, pinned bool, actor api.Actor, now int64) (api.Node, error) {
	if !actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.Node{}, err
	}
	dec, err := s.evalNode(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor)
	if err != nil {
		return api.Node{}, err
	}
	if !actor.SuperAdmin && !hasCap(dec, capEdit) && !hasCap(dec, capManageACL) {
		return api.Node{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	if now <= 0 {
		now = time.Now().UTC().UnixMilli()
	}
	upd := datastore.NewUpdate().Set("updatedAt", now).Set("updatedBy", actor.AccountID)
	if pinned {
		upd = upd.Set("pinnedAt", now)
	} else {
		upd = upd.Unset("pinnedAt")
	}
	var updated nodeDoc
	found, err := st.Collection(colNodes).FindOneAndUpdate(
		ctx,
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
	s.publishSpaceUpdated(ctx, spaceID, 0, api.SourceWebOrganize, actor.AccountID, updated.NodeID)
	s.emitDomainEvent(ctx, "node.updated", spaceID, updated.NodeID, actor.AccountID, map[string]any{
		"name": updated.Name, "pinned": pinned,
	})
	return toNode(updated, dec), nil
}
