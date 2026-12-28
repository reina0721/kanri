package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

func toNodeDetail(doc nodeDoc) api.NodeDetail {
	anc := doc.AncestorIDs
	if anc == nil {
		anc = []string{}
	}
	tags := doc.Tags
	if tags == nil {
		tags = []string{}
	}
	return api.NodeDetail{
		Exists:           true,
		SpaceID:          doc.SpaceID,
		NodeID:           doc.NodeID,
		ParentID:         doc.ParentID,
		AncestorIDs:      anc,
		Name:             doc.Name,
		Kind:             doc.Kind,
		CurrentVersionNo: doc.CurrentVersionNo,
		BlobHash:         doc.BlobHash,
		SizeBytes:        doc.SizeBytes,
		MIMEType:         doc.MIMEType,
		PreviewKind:      doc.PreviewKind,
		Tags:             tags,
		UpdatedAt:        doc.UpdatedAt,
	}
}

func (l *NodeLookupStore) GetNodeDetail(ctx context.Context, spaceID, nodeID string) (api.NodeDetail, error) {
	st, err := l.store()
	if err != nil {
		return api.NodeDetail{}, err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", false),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.NodeDetail{}, err
	}
	if !found {
		return api.NodeDetail{Exists: false}, nil
	}
	return toNodeDetail(doc), nil
}

// NodeVersionDetail is an unnamed struct alias returned to cross-leaf preview/renderer
// for historical version preview without introducing cross-leaf Go imports.
type NodeVersionDetail = struct {
	Exists    bool
	VersionNo int64
	BlobHash  string
	SizeBytes int64
	MIMEType  string
	Name      string
}

func (l *NodeLookupStore) GetNodeVersionDetail(ctx context.Context, spaceID, nodeID string, versionNo int64) (NodeVersionDetail, error) {
	st, err := l.store()
	if err != nil {
		return NodeVersionDetail{}, err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", false),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return NodeVersionDetail{}, err
	}
	if !found {
		return NodeVersionDetail{Exists: false}, nil
	}
	var v versionDoc
	vFound, err := st.Collection(colVersions).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("versionNo", versionNo),
		),
		&v,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return NodeVersionDetail{}, err
	}
	if !vFound {
		return NodeVersionDetail{Exists: false}, nil
	}
	mime := v.MIMEType
	if mime == "" {
		mime = doc.MIMEType
	}
	return NodeVersionDetail{
		Exists:    true,
		VersionNo: v.VersionNo,
		BlobHash:  v.BlobHash,
		SizeBytes: v.SizeBytes,
		MIMEType:  mime,
		Name:      doc.Name,
	}, nil
}

// GetNodeSensitivityLabelIDs returns the ordered, deduplicated sensitivity label IDs
// applicable to a node (space default + ancestor folders + node itself).
func (l *NodeLookupStore) GetNodeSensitivityLabelIDs(ctx context.Context, spaceID, nodeID string) ([]string, error) {
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	var sp spaceDoc
	spFound, err := st.Collection(colSpaces).FindOne(ctx, datastore.Eq("spaceId", spaceID), &sp, datastore.WithOnePrimaryRead())
	if err != nil || !spFound {
		return nil, err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", false),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return nil, err
	}
	labelIDs := make([]string, 0, len(doc.AncestorIDs)+2)
	addLabel := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(labelIDs, trimmed) {
			labelIDs = append(labelIDs, trimmed)
		}
	}
	addLabel(sp.DefaultSensitivityLabelID)
	if len(doc.AncestorIDs) > 0 {
		ancDocs, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.In("nodeId", doc.AncestorIDs...),
			),
			datastore.WithProjection("nodeId", "sensitivityLabelId"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, err
		}
		ancLabels := make(map[string]string, len(ancDocs))
		for _, a := range ancDocs {
			if a.SensitivityLabelID != "" {
				ancLabels[a.NodeID] = a.SensitivityLabelID
			}
		}
		for _, ancID := range doc.AncestorIDs {
			addLabel(ancLabels[ancID])
		}
	}
	addLabel(doc.SensitivityLabelID)
	return labelIDs, nil
}

func (l *NodeLookupStore) BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]api.NodeDetail, error) {
	if len(nodeIDs) == 0 {
		return map[string]api.NodeDetail{}, nil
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
	out := make(map[string]api.NodeDetail, len(docs))
	for _, d := range docs {
		out[d.NodeID] = toNodeDetail(d)
	}
	return out, nil
}

func (l *NodeLookupStore) BatchNodeUpdatedBy(ctx context.Context, spaceID string, nodeIDs []string) (map[string]string, error) {
	if len(nodeIDs) == 0 {
		return map[string]string{}, nil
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
		datastore.WithProjection("nodeId", "updatedBy"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(docs))
	for _, d := range docs {
		out[d.NodeID] = d.UpdatedBy
	}
	return out, nil
}

func (l *NodeLookupStore) ResolveNodePaths(ctx context.Context, spaceID string, nodes []api.NodeDetail) (map[string]string, error) {
	if len(nodes) == 0 {
		return map[string]string{}, nil
	}
	ancSet := make(map[string]struct{})
	for _, n := range nodes {
		for _, a := range n.AncestorIDs {
			if a != "" {
				ancSet[a] = struct{}{}
			}
		}
	}
	names := make(map[string]string, len(ancSet))
	if len(ancSet) > 0 {
		ids := make([]string, 0, len(ancSet))
		for id := range ancSet {
			ids = append(ids, id)
		}
		if st, err := l.store(); err == nil {
			if ancDocs, qErr := datastore.FindAll[nodeDoc](
				ctx,
				st.Collection(colNodes),
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", ids...)),
				datastore.WithProjection("nodeId", "name"),
			); qErr == nil {
				for _, d := range ancDocs {
					names[d.NodeID] = d.Name
				}
			}
		}
	}
	out := make(map[string]string, len(nodes))
	for _, n := range nodes {
		parts := make([]string, 0, len(n.AncestorIDs)+1)
		for _, a := range n.AncestorIDs {
			if nm := names[a]; nm != "" {
				parts = append(parts, nm)
			}
		}
		parts = append(parts, n.Name)
		out[n.NodeID] = "/" + strings.Join(parts, "/")
	}
	return out, nil
}

func (l *NodeLookupStore) ListSpaceFileNodes(ctx context.Context, spaceID, cursor string, limit int) ([]api.NodeDetail, string, error) {
	return l.ListSpaceIndexableNodes(ctx, spaceID, cursor, limit, false)
}

func (l *NodeLookupStore) ListSpaceIndexableNodes(ctx context.Context, spaceID, cursor string, limit int, includeFolders bool) ([]api.NodeDetail, string, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	st, err := l.store()
	if err != nil {
		return nil, "", err
	}
	filters := []datastore.Filter{
		datastore.Eq("spaceId", spaceID),
		datastore.Exists("deletedAt", false),
	}
	if !includeFolders {
		filters = append(filters, datastore.Eq("kind", api.NodeKindFile))
	}
	if strings.TrimSpace(cursor) != "" {
		filters = append(filters, datastore.Gt("nodeId", strings.TrimSpace(cursor)))
	}
	docs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(filters...),
		datastore.WithSort(datastore.Asc("nodeId")),
		datastore.WithLimit(int64(limit+1)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, "", err
	}
	var nextCursor string
	if len(docs) > limit {
		docs = docs[:limit]
		nextCursor = docs[len(docs)-1].NodeID
	}
	out := make([]api.NodeDetail, 0, len(docs))
	for _, d := range docs {
		out = append(out, toNodeDetail(d))
	}
	return out, nextCursor, nil
}

func (l *NodeLookupStore) ListActiveSpaceIDs(ctx context.Context) ([]string, error) {
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[struct {
		SpaceID string `json:"spaceId"`
	}](
		ctx,
		st.Collection(colSpaces),
		datastore.Exists("archivedAt", false),
		datastore.WithProjection("spaceId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		if d.SpaceID != "" {
			out = append(out, d.SpaceID)
		}
	}
	return out, nil
}

func (l *NodeLookupStore) GetSpaceBrief(ctx context.Context, spaceID string) (api.SpaceBrief, error) {
	st, err := l.store()
	if err != nil {
		return api.SpaceBrief{}, err
	}
	var doc spaceDoc
	found, err := st.Collection(colSpaces).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Exists("archivedAt", false),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return api.SpaceBrief{}, err
	}
	return api.SpaceBrief{
		Exists:            true,
		SpaceID:           doc.SpaceID,
		Name:              doc.Name,
		WatermarkEnabled:  doc.WatermarkEnabled,
		WatermarkTemplate: doc.WatermarkTemplate,
	}, nil
}

func (s *Store) GetNodeDetail(ctx context.Context, spaceID, nodeID string) (api.NodeDetail, error) {
	return NewNodeLookup(s.handle).GetNodeDetail(ctx, spaceID, nodeID)
}

func (s *Store) GetSpaceBrief(ctx context.Context, spaceID string) (api.SpaceBrief, error) {
	return NewNodeLookup(s.handle).GetSpaceBrief(ctx, spaceID)
}

func (s *Store) ListSpaceFileNodes(ctx context.Context, spaceID, cursor string, limit int) ([]api.NodeDetail, string, error) {
	return NewNodeLookup(s.handle).ListSpaceFileNodes(ctx, spaceID, cursor, limit)
}

func (s *Store) ListSpaceIndexableNodes(ctx context.Context, spaceID, cursor string, limit int, includeFolders bool) ([]api.NodeDetail, string, error) {
	return NewNodeLookup(s.handle).ListSpaceIndexableNodes(ctx, spaceID, cursor, limit, includeFolders)
}

func (s *Store) BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]api.NodeDetail, error) {
	return NewNodeLookup(s.handle).BatchNodeDetails(ctx, spaceID, nodeIDs)
}

func (s *Store) BatchNodeUpdatedBy(ctx context.Context, spaceID string, nodeIDs []string) (map[string]string, error) {
	return NewNodeLookup(s.handle).BatchNodeUpdatedBy(ctx, spaceID, nodeIDs)
}

func (s *Store) ResolveNodePaths(ctx context.Context, spaceID string, nodes []api.NodeDetail) (map[string]string, error) {
	return NewNodeLookup(s.handle).ResolveNodePaths(ctx, spaceID, nodes)
}

func (s *Store) ListActiveSpaceIDs(ctx context.Context) ([]string, error) {
	return NewNodeLookup(s.handle).ListActiveSpaceIDs(ctx)
}

func (s *Store) emitDomainEvent(ctx context.Context, evtType, spaceID, nodeID, actorID string, payload map[string]any) {
	if s.events == nil || evtType == "" {
		return
	}
	_ = domainevents.Publish(ctx, s.events, domainevents.Event{
		Type:           evtType,
		SpaceID:        spaceID,
		NodeID:         nodeID,
		ActorAccountID: actorID,
		OccurredAt:     clock.Now(s.clock).UnixMilli(),
		Payload:        payload,
	})
}

// CommitFileVersion is the trusted internal publishing seam ("spaces.version-writer@1")
// used by domains/library/approvals (publishing approved drafts) and domains/library/locks
// (archiving collaborative Yjs snapshots into official kb_node_versions).
func (s *Store) CommitFileVersion(ctx context.Context, in api.CommitFileInput) (api.CommitFileResult, error) {
	now := in.Now
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	blobInfo, found, err := s.blobs.GetBlob(ctx, in.BlobHash)
	if err != nil {
		return api.CommitFileResult{}, api.ErrInvalidInput
	}
	if !found {
		return api.CommitFileResult{}, api.ErrBlobMissing
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.CommitFileResult{}, err
	}
	if sp.MaxFileSizeBytes > 0 && blobInfo.SizeBytes > sp.MaxFileSizeBytes {
		return api.CommitFileResult{}, api.ErrContentTooLarge
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = api.SourceAPI
	}
	st, err := s.store()
	if err != nil {
		return api.CommitFileResult{}, err
	}

	// Create new file when NodeID is empty.
	if strings.TrimSpace(in.NodeID) == "" {
		dispName, normName, ok := spaces.ValidateNodeName(in.Name)
		if !ok {
			return api.CommitFileResult{}, api.ErrInvalidName
		}
		if err := s.checkSpaceQuota(ctx, sp, blobInfo.SizeBytes); err != nil {
			return api.CommitFileResult{}, err
		}
		parentID := strings.TrimSpace(in.ParentID)
		ancestors := []string{}
		parentPath := ""
		if parentID != "" {
			parent, err := s.loadActiveNode(ctx, in.SpaceID, parentID)
			if err != nil {
				return api.CommitFileResult{}, err
			}
			if !canHostChildNodes(parent) {
				return api.CommitFileResult{}, api.ErrNotAFolder
			}
			ancestors = append(slices.Clone(parent.AncestorIDs), parent.NodeID)
			parentPath = s.buildNodePath(ctx, in.SpaceID, parent)
		}
		mt := strings.TrimSpace(in.MIMEType)
		if mt == "" {
			mt = blobInfo.MIMEType
		}
		if mt == "" {
			mt = spaces.DefaultMIMEForName(dispName)
		}
		nodeID, err := spaces.NewID(time.UnixMilli(now))
		if err != nil {
			return api.CommitFileResult{}, err
		}
		verID, err := spaces.NewID(time.UnixMilli(now))
		if err != nil {
			return api.CommitFileResult{}, err
		}
		doc := nodeDoc{
			NodeID:           nodeID,
			SpaceID:          in.SpaceID,
			ParentID:         parentID,
			AncestorIDs:      ancestors,
			Name:             dispName,
			NormalizedName:   normName,
			Kind:             api.NodeKindFile,
			Active:           true,
			CurrentVersionNo: 1,
			BlobHash:         blobInfo.SHA256,
			SizeBytes:        blobInfo.SizeBytes,
			MIMEType:         mt,
			PreviewKind:      spaces.ClassifyPreviewKind(dispName, mt),
			ETag:             blobInfo.SHA256,
			OwnerAccountID:   in.ActorAccountID,
			LifecycleStatus:  lifecycleForCommitSource(source),
			CreatedBy:        in.ActorAccountID,
			CreatedAt:        now,
			UpdatedBy:        in.ActorAccountID,
			UpdatedAt:        now,
		}
		var revNo int64
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			if err := st.Collection(colNodes).Insert(txCtx, doc); err != nil {
				if errors.Is(err, datastore.ErrDuplicateKey) {
					return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
				}
				return err
			}
			var revErr error
			revNo, revErr = s.nextSpaceRevision(txCtx, st, in.SpaceID, now)
			if revErr != nil {
				return revErr
			}
			if err := s.adjustSpaceUsageTx(txCtx, st, in.SpaceID, blobInfo.SizeBytes, 0, 0); err != nil {
				return err
			}
			if err := st.Collection(colVersions).Insert(txCtx, versionDoc{
				VersionID:      verID,
				SpaceID:        in.SpaceID,
				NodeID:         nodeID,
				VersionNo:      1,
				RevisionNo:     revNo,
				BlobHash:       blobInfo.SHA256,
				SizeBytes:      blobInfo.SizeBytes,
				MIMEType:       mt,
				ActorAccountID: in.ActorAccountID,
				Source:         source,
				ChangeNote:     strings.TrimSpace(in.ChangeNote),
				CreatedAt:      now,
			}); err != nil {
				return err
			}
			return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.ActorAccountID, source, "", "Publish "+dispName, []revisionChangeDoc{{
				Op:          "add",
				NodeID:      nodeID,
				Kind:        api.NodeKindFile,
				Path:        joinPath(parentPath, dispName),
				ParentID:    parentID,
				VersionNo:   1,
				NewBlobHash: blobInfo.SHA256,
				SizeBytes:   blobInfo.SizeBytes,
			}}, now)
		})
		if err != nil {
			return api.CommitFileResult{}, err
		}
		s.syncNodeLinks(ctx, in.SpaceID, nodeID, dispName, mt, blobInfo.SHA256, nil, now)
		s.pinIfProtected(ctx, in.SpaceID, nodeID, ancestors, in.ActorAccountID, now, blobInfo.SHA256)
		s.trackNodeMetric(in.SpaceID, nodeID, 0, 0, 1)
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source, in.ActorAccountID, nodeID, spaceUpdateMeta{
			versionNo: 1,
			blobHash:  blobInfo.SHA256,
			updatedAt: now,
			updatedBy: in.ActorAccountID,
		})
		s.emitDomainEvent(ctx, "node.created", in.SpaceID, nodeID, in.ActorAccountID, map[string]any{
			"name": dispName, "kind": api.NodeKindFile, "blobHash": blobInfo.SHA256, "versionNo": int64(1), "source": source,
		})
		return api.CommitFileResult{
			SpaceID:    in.SpaceID,
			NodeID:     nodeID,
			VersionNo:  1,
			RevisionNo: revNo,
			BlobHash:   blobInfo.SHA256,
			SizeBytes:  blobInfo.SizeBytes,
		}, nil
	}

	// Update existing file node with a new immutable version.
	doc, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.CommitFileResult{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.CommitFileResult{}, api.ErrNotAFile
	}
	if err := s.checkRetention(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, "overwrite", false); err != nil {
		return api.CommitFileResult{}, err
	}
	delta := blobInfo.SizeBytes - doc.SizeBytes
	if err := s.checkSpaceQuota(ctx, sp, max(delta, 0)); err != nil {
		return api.CommitFileResult{}, err
	}
	mt := strings.TrimSpace(in.MIMEType)
	if mt == "" {
		mt = blobInfo.MIMEType
	}
	if mt == "" {
		mt = doc.MIMEType
	}
	verID, err := spaces.NewID(time.UnixMilli(now))
	if err != nil {
		return api.CommitFileResult{}, err
	}
	fullPath := s.buildNodePath(ctx, in.SpaceID, doc)
	var preloadedShareRefs map[string]bool
	if doc.AttachmentApprovalSeq > 0 {
		refs, rErr := s.preloadShareAttachmentRefs(ctx, in.SpaceID, doc.Name, mt, blobInfo.SHA256)
		if rErr != nil {
			return api.CommitFileResult{}, rErr
		}
		preloadedShareRefs = refs
	}
	var nextVer, revNo int64
	var conflictDoc *nodeDoc
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		nodesCol := st.Collection(colNodes)
		var cur nodeDoc
		fnd, err := nodesCol.FindOne(
			txCtx,
			datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", in.NodeID), datastore.Exists("deletedAt", false)),
			&cur,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return err
		}
		if !fnd {
			return api.ErrNotFound
		}
		if in.BaseVersionNo > 0 && cur.CurrentVersionNo != in.BaseVersionNo {
			curCopy := cur
			conflictDoc = &curCopy
			return api.ErrConflict
		}
		nextVer = cur.CurrentVersionNo + 1
		var updated nodeDoc
			updCommit := datastore.NewUpdate().
				Set("currentVersionNo", nextVer).
				Set("blobHash", blobInfo.SHA256).
				Set("sizeBytes", blobInfo.SizeBytes).
				Set("mimeType", mt).
				Set("previewKind", spaces.ClassifyPreviewKind(cur.Name, mt)).
				Set("etag", blobInfo.SHA256).
				Set("updatedBy", in.ActorAccountID).
				Set("updatedAt", now)
			if source == "approval" {
				updCommit = updCommit.Set("lifecycleStatus", api.LifecyclePublished)
			}
			fauFound, err := nodesCol.FindOneAndUpdate(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("nodeId", in.NodeID),
				datastore.Eq("currentVersionNo", cur.CurrentVersionNo),
				datastore.Exists("deletedAt", false),
			),
			updCommit,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return err
		}
		if !fauFound {
			curCopy := cur
			conflictDoc = &curCopy
			return api.ErrConflict
		}
		if err := s.pruneShareAttachments(txCtx, st, updated, preloadedShareRefs); err != nil {
			return err
		}
		revNo, err = s.nextSpaceRevision(txCtx, st, in.SpaceID, now)
		if err != nil {
			return err
		}
		if err := s.adjustSpaceUsageTx(txCtx, st, in.SpaceID, blobInfo.SizeBytes-cur.SizeBytes, 0, cur.SizeBytes); err != nil {
			return err
		}
		if err := st.Collection(colVersions).Insert(txCtx, versionDoc{
			VersionID:      verID,
			SpaceID:        in.SpaceID,
			NodeID:         cur.NodeID,
			VersionNo:      nextVer,
			RevisionNo:     revNo,
			BlobHash:       blobInfo.SHA256,
			SizeBytes:      blobInfo.SizeBytes,
			MIMEType:       mt,
			ActorAccountID: in.ActorAccountID,
			Source:         source,
			ChangeNote:     strings.TrimSpace(in.ChangeNote),
			CreatedAt:      now,
		}); err != nil {
			return err
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.ActorAccountID, source, "", "Publish "+cur.Name, []revisionChangeDoc{{
			Op:          "modify",
			NodeID:      cur.NodeID,
			Kind:        api.NodeKindFile,
			Path:        fullPath,
			ParentID:    cur.ParentID,
			VersionNo:   nextVer,
			OldBlobHash: cur.BlobHash,
			NewBlobHash: blobInfo.SHA256,
			SizeBytes:   blobInfo.SizeBytes,
		}}, now)
	})
	if err != nil {
		if conflictDoc != nil {
			exp := in.BaseVersionNo
			if exp <= 0 {
				exp = conflictDoc.CurrentVersionNo
			}
			return api.CommitFileResult{}, s.buildVersionConflict(ctx, *conflictDoc, exp, in.ActorAccountID, fullPath)
		}
		return api.CommitFileResult{}, err
	}
	s.syncNodeLinks(ctx, in.SpaceID, doc.NodeID, doc.Name, mt, blobInfo.SHA256, nil, now)
	s.pinIfProtected(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, blobInfo.SHA256)
	s.trackNodeMetric(in.SpaceID, doc.NodeID, 0, 0, 1)
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source, in.ActorAccountID, doc.NodeID, spaceUpdateMeta{
		versionNo: nextVer,
		blobHash:  blobInfo.SHA256,
		updatedAt: now,
		updatedBy: in.ActorAccountID,
	})
	s.emitDomainEvent(ctx, "node.updated", in.SpaceID, doc.NodeID, in.ActorAccountID, map[string]any{
		"name": doc.Name, "kind": api.NodeKindFile, "blobHash": blobInfo.SHA256, "versionNo": nextVer, "source": source,
	})
	return api.CommitFileResult{
		SpaceID:    in.SpaceID,
		NodeID:     doc.NodeID,
		VersionNo:  nextVer,
		RevisionNo: revNo,
		BlobHash:   blobInfo.SHA256,
		SizeBytes:  blobInfo.SizeBytes,
	}, nil
}

func lifecycleForCommitSource(source string) string {
	if source == "approval" {
		return api.LifecyclePublished
	}
	return api.LifecycleDraft
}
