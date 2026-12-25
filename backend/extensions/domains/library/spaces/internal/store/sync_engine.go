package store

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

// GetSyncManifest returns a paginated, ACL-filtered clean tree baseline for desktop sync clients.
// CRITICAL SECURITY RULE: files without `download` permission (e.g. preview-only confidential docs)
// are STRICTLY EXCLUDED so a desktop sync client can never bypass online-only view policies!
func (s *Store) GetSyncManifest(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int) (api.SyncManifestPage, error) {
	return s.GetSyncManifestSubtree(ctx, spaceID, accountID, superAdmin, cursor, limit, "")
}

// GetSyncManifestSubtree returns a cursor-paginated, ACL-filtered baseline pushed down to the
// datastore by cursor and optional rootNodeID subtree ancestry (O(pageSize) memory & query cost).
func (s *Store) GetSyncManifestSubtree(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int, rootNodeID string) (api.SyncManifestPage, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.SyncManifestPage{}, err
	}
	aclEpoch, err := s.acl.SpaceACLEpoch(ctx, spaceID)
	if err != nil {
		return api.SyncManifestPage{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.SyncManifestPage{}, err
	}

	rootNodeID = strings.TrimSpace(rootNodeID)
	scanCursor := strings.TrimSpace(cursor)
	chunkSize := limit * 2
	if chunkSize < 100 {
		chunkSize = 100
	}
	if chunkSize > 500 {
		chunkSize = 500
	}

	// Cache resolved ancestor folder/page metadata across chunks within this single request.
	type syncAncestorInfo struct {
		name string
		kind string
	}
	ancestorInfo := make(map[string]syncAncestorInfo, 64)
	filtered := make([]api.SyncManifestItem, 0, limit+1)

	for len(filtered) <= limit {
		conds := []datastore.Filter{
			datastore.Eq("spaceId", spaceID),
			datastore.Exists("deletedAt", false),
		}
		if scanCursor != "" {
			conds = append(conds, datastore.Gt("nodeId", scanCursor))
		}
		if rootNodeID != "" {
			conds = append(conds, datastore.Or(
				datastore.Eq("nodeId", rootNodeID),
				datastore.ArrayContains("ancestorIds", rootNodeID),
			))
		}
		chunk, qErr := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(conds...),
			datastore.WithSort(datastore.Asc("nodeId")),
			datastore.WithLimit(int64(chunkSize)),
			datastore.WithPrimaryRead(),
		)
		if qErr != nil {
			return api.SyncManifestPage{}, qErr
		}
		if len(chunk) == 0 {
			break
		}
		scanCursor = chunk[len(chunk)-1].NodeID

		targets := make([]ACLNodeTarget, 0, len(chunk))
		missingAncestors := make(map[string]struct{})
		for _, d := range chunk {
			ancestorInfo[d.NodeID] = syncAncestorInfo{name: d.Name, kind: d.Kind}
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
			for _, anc := range d.AncestorIDs {
				if _, known := ancestorInfo[anc]; !known && anc != "" {
					missingAncestors[anc] = struct{}{}
				}
			}
		}
		if len(missingAncestors) > 0 {
			ids := make([]string, 0, len(missingAncestors))
			for id := range missingAncestors {
				ids = append(ids, id)
			}
			ancDocs, aErr := datastore.FindAll[nodeDoc](
				ctx,
				st.Collection(colNodes),
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", ids...)),
				datastore.WithProjection("nodeId", "name", "kind"),
				datastore.WithPrimaryRead(),
			)
			if aErr != nil {
				return api.SyncManifestPage{}, aErr
			}
			for _, ad := range ancDocs {
				ancestorInfo[ad.NodeID] = syncAncestorInfo{name: ad.Name, kind: ad.Kind}
			}
		}

		decisions, dErr := s.acl.EvaluateBatch(ctx, spaceID, accountID, superAdmin, targets)
		if dErr != nil {
			return api.SyncManifestPage{}, dErr
		}

		for _, d := range chunk {
			dec := decisions[d.NodeID]
			cloudPointer := isCloudNativeSyncNode(d.Kind, d.Name)
			if d.Kind == api.NodeKindShortcut {
				if !hasCap(dec, capBrowse) {
					continue
				}
			} else if d.Kind == api.NodeKindFile {
				// Must have BOTH browse AND download to pull file bytes to local disk!
				if !hasCap(dec, capBrowse) || !hasCap(dec, capDownload) {
					continue
				}
			} else {
				if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
					continue
				}
			}
			parts := make([]string, 0, len(d.AncestorIDs)+1)
			for _, anc := range d.AncestorIDs {
				if info := ancestorInfo[anc]; info.name != "" {
					parts = append(parts, syncAncestorSegment(info.name, info.kind))
				}
			}
			parts = append(parts, d.Name)
			mimeType := d.MIMEType
			blobHash := d.BlobHash
			sizeBytes := d.SizeBytes
			if cloudPointer {
				// Cloud-native nodes (.kbase, .ksheet, .kboard, shortcut) map to read-only desktop cloud pointers
				// so desktop clients never download/push opaque JSON blobs or crash on shortcut nodes.
				mimeType = cloudPointerMIME
				blobHash = ""
				sizeBytes = 0
			}
			filtered = append(filtered, api.SyncManifestItem{
				NodeID:    d.NodeID,
				Path:      strings.Join(parts, "/"),
				Kind:      d.Kind,
				VersionNo: d.CurrentVersionNo,
				BlobHash:  blobHash,
				SizeBytes: sizeBytes,
				MIMEType:  mimeType,
				UpdatedAt: d.UpdatedAt,
			})
			if len(filtered) > limit {
				break
			}
		}

		if len(chunk) < chunkSize {
			break
		}
	}

	hasMore := len(filtered) > limit
	if hasMore {
		filtered = filtered[:limit]
	}
	nextCursor := ""
	if hasMore && len(filtered) > 0 {
		nextCursor = filtered[len(filtered)-1].NodeID
	}
	return api.SyncManifestPage{
		SpaceID:      spaceID,
		HeadRevision: sp.HeadRevision,
		ACLEpoch:     aclEpoch,
		Items:        filtered,
		NextCursor:   nextCursor,
		HasMore:      hasMore,
	}, nil
}

// GetSyncChanges returns ordered incremental changes since sinceRevision filtered by the caller's live ACLs.
// When clientACLEpoch differs from current ACLEpoch, ACLChanged + FullResyncRequired tell the desktop client
// to reconcile local files (removing any revoked directories and fetching newly granted ones).
func (s *Store) GetSyncChanges(ctx context.Context, spaceID, accountID string, superAdmin bool, sinceRevision, clientACLEpoch int64, limit int) (api.SyncChangesResult, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.SyncChangesResult{}, err
	}
	aclEpoch, err := s.acl.SpaceACLEpoch(ctx, spaceID)
	if err != nil {
		return api.SyncChangesResult{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.SyncChangesResult{}, err
	}
	aclChanged := clientACLEpoch > 0 && clientACLEpoch != aclEpoch
	revs, err := datastore.FindAll[revisionDoc](
		ctx,
		st.Collection(colRevisions),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Gt("revisionNo", sinceRevision)),
		datastore.WithSort(datastore.Asc("revisionNo")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.SyncChangesResult{}, err
	}

	// Batch-load all unique active nodes referenced by non-delete changes and evaluate ACLs once.
	uniqueNodeIDs := make([]string, 0)
	seenNodeIDs := make(map[string]struct{})
	for _, r := range revs {
		for _, c := range r.Changes {
			if c.Op == "delete" || c.NodeID == "" {
				continue
			}
			if _, ok := seenNodeIDs[c.NodeID]; !ok {
				seenNodeIDs[c.NodeID] = struct{}{}
				uniqueNodeIDs = append(uniqueNodeIDs, c.NodeID)
			}
		}
	}
	activeByID := make(map[string]nodeDoc, len(uniqueNodeIDs))
	decisions := make(map[string]ACLDecision, len(uniqueNodeIDs))
	if len(uniqueNodeIDs) > 0 {
		activeDocs, aErr := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.In("nodeId", uniqueNodeIDs...),
				datastore.Exists("deletedAt", false),
			),
			datastore.WithPrimaryRead(),
		)
		if aErr != nil {
			return api.SyncChangesResult{}, aErr
		}
		targets := make([]ACLNodeTarget, 0, len(activeDocs))
		for _, n := range activeDocs {
			activeByID[n.NodeID] = n
			targets = append(targets, ACLNodeTarget{NodeID: n.NodeID, AncestorIDs: n.AncestorIDs})
		}
		if len(targets) > 0 {
			decMap, dErr := s.acl.EvaluateBatch(ctx, spaceID, accountID, superAdmin, targets)
			if dErr != nil {
				return api.SyncChangesResult{}, dErr
			}
			decisions = decMap
		}
	}

	var out []api.SyncChangeItem
	for _, r := range revs {
		for _, c := range r.Changes {
			// Verify current node visibility before emitting non-delete content changes.
			if c.Op != "delete" {
				if n, ok := activeByID[c.NodeID]; ok {
					dec := decisions[n.NodeID]
					if n.Kind == api.NodeKindShortcut {
						if !hasCap(dec, capBrowse) {
							continue
						}
					} else if n.Kind == api.NodeKindFile && (!hasCap(dec, capBrowse) || !hasCap(dec, capDownload)) {
						continue
					}
					if n.Kind == api.NodeKindFolder && !hasCap(dec, capBrowse) && !dec.TraverseOnly {
						continue
					}
				}
			}
			out = append(out, api.SyncChangeItem{
				RevisionNo: r.RevisionNo,
				Op:         c.Op,
				NodeID:     c.NodeID,
				Kind:       c.Kind,
				Path:       c.Path,
				OldPath:    c.OldPath,
				VersionNo:  c.VersionNo,
				BlobHash:   c.NewBlobHash,
				SizeBytes:  c.SizeBytes,
				UpdatedAt:  r.CreatedAt,
			})
		}
	}
	if out == nil {
		out = []api.SyncChangeItem{}
	}
	return api.SyncChangesResult{
		SpaceID:            spaceID,
		FromRevision:       sinceRevision,
		HeadRevision:       sp.HeadRevision,
		ACLEpoch:           aclEpoch,
		ACLChanged:         aclChanged,
		FullResyncRequired: aclChanged,
		Changes:            out,
	}, nil
}

// loadSpaceTreeIndex loads active nodes in memory for fast path-based sync planning.
type treeIndex struct {
	byID       map[string]nodeDoc
	byNormPath map[string]nodeDoc
}

func (s *Store) buildSpaceTreeIndex(ctx context.Context, spaceID string) (treeIndex, error) {
	st, err := s.store()
	if err != nil {
		return treeIndex{}, err
	}
	all, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return treeIndex{}, err
	}
	idx := treeIndex{
		byID:       make(map[string]nodeDoc, len(all)),
		byNormPath: make(map[string]nodeDoc, len(all)),
	}
	for _, d := range all {
		idx.byID[d.NodeID] = d
	}
	for _, d := range all {
		parts := make([]string, 0, len(d.AncestorIDs)+1)
		for _, anc := range d.AncestorIDs {
			if a, ok := idx.byID[anc]; ok {
				parts = append(parts, strings.ToLower(syncAncestorSegment(a.Name, a.Kind)))
			}
		}
		parts = append(parts, d.NormalizedName)
		idx.byNormPath[strings.Join(parts, "/")] = d
	}
	return idx, nil
}

const cloudPointerMIME = "application/vnd.kanri.cloud-pointer"

func isCloudNativeSyncNode(kind, name string) bool {
	if kind == api.NodeKindShortcut {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasSuffix(lower, ".kdoc") ||
		strings.HasSuffix(lower, ".kform") ||
		strings.HasSuffix(lower, ".kbase") ||
		strings.HasSuffix(lower, ".ksheet") ||
		strings.HasSuffix(lower, ".kboard") ||
		strings.HasSuffix(lower, ".kmind")
}

// syncAncestorSegment rewrites non-folder Page-under-Page ancestor segments to "<name>.pages"
// so a parent markdown page ("Roadmap.md") and its child subtree ("Roadmap.md.pages/Spec.md")
// never collide as file vs directory on NTFS or POSIX filesystems.
func syncAncestorSegment(name, kind string) string {
	if kind == api.NodeKindFolder || name == "" {
		return name
	}
	return name + ".pages"
}

func normRelPath(segs []string) string {
	parts := make([]string, len(segs))
	for i, s := range segs {
		parts[i] = strings.ToLower(s)
	}
	return strings.Join(parts, "/")
}

func (s *Store) nearestExistingParent(idx treeIndex, segs []string) (parentID string, ancestors []string) {
	for end := len(segs) - 1; end >= 1; end-- {
		key := normRelPath(segs[:end])
		if n, ok := idx.byNormPath[key]; ok && n.Kind == api.NodeKindFolder {
			return n.NodeID, append(slices.Clone(n.AncestorIDs), n.NodeID)
		}
	}
	return "", []string{}
}

// PlanSyncPush validates a batch of Windows desktop changes against naming rules,
// per-path fine-grained ACLs (requiring sync_push + operation capability), optimistic
// concurrency conflicts, and CAS blob existence — without mutating any data.
func (s *Store) PlanSyncPush(ctx context.Context, in api.SyncPlanInput) (api.SyncPlanResult, error) {
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.SyncPlanResult{}, err
	}
	aclEpoch, err := s.acl.SpaceACLEpoch(ctx, in.SpaceID)
	if err != nil {
		return api.SyncPlanResult{}, err
	}
	idx, err := s.buildSpaceTreeIndex(ctx, in.SpaceID)
	if err != nil {
		return api.SyncPlanResult{}, err
	}
	actor := api.Actor{AccountID: in.AccountID, SuperAdmin: in.SuperAdmin}

	var hashesToStat []string
	for _, op := range in.Operations {
		if op.Op == api.SyncOpUpsertFile && strings.TrimSpace(op.BlobHash) != "" {
			hashesToStat = append(hashesToStat, strings.ToLower(strings.TrimSpace(op.BlobHash)))
		}
	}
	existingBlobs, err := s.blobs.StatBlobs(ctx, hashesToStat)
	if err != nil {
		return api.SyncPlanResult{}, err
	}

	res := api.SyncPlanResult{
		SpaceID:       in.SpaceID,
		HeadRevision:  sp.HeadRevision,
		ACLEpoch:      aclEpoch,
		AcceptedOps:   make([]api.SyncPushOp, 0, len(in.Operations)),
		MissingHashes: make([]string, 0),
		Conflicts:     make([]api.SyncConflict, 0),
		DeniedOps:     make([]api.SyncDenied, 0),
	}
	missingSet := make(map[string]struct{})
	var batchAddedBytes int64

	for _, op := range in.Operations {
		segs, ok := spaces.SplitRelPath(op.Path)
		if !ok {
			res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "invalid_windows_name"})
			continue
		}
		np := normRelPath(segs)
		existing, exists := idx.byNormPath[np]

		switch op.Op {
		case api.SyncOpMkdir:
			if exists {
				if existing.Kind == api.NodeKindFolder {
					continue // idempotent already exists
				}
				res.Conflicts = append(res.Conflicts, api.SyncConflict{
					Op:              op.Op,
					Path:            op.Path,
					Reason:          "path_occupied_by_file",
					RemoteNodeID:    existing.NodeID,
					RemoteVersionNo: existing.CurrentVersionNo,
					RemoteBlobHash:  existing.BlobHash,
					RemoteSizeBytes: existing.SizeBytes,
					RemoteUpdatedAt: existing.UpdatedAt,
					RemoteUpdatedBy: existing.UpdatedBy,
				})
				continue
			}
			pid, anc := s.nearestExistingParent(idx, segs)
			dec, err := s.evalNode(ctx, in.SpaceID, pid, anc, actor)
			if err != nil || !hasCap(dec, capSyncPush) || !hasCap(dec, capCreate) {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_create_permission"})
				continue
			}
			res.AcceptedOps = append(res.AcceptedOps, op)

		case api.SyncOpUpsertFile:
			hash := strings.ToLower(strings.TrimSpace(op.BlobHash))
			if len(hash) != 64 {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "invalid_blob_hash"})
				continue
			}
			if sp.MaxFileSizeBytes > 0 && op.SizeBytes > sp.MaxFileSizeBytes {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "file_size_exceeded"})
				continue
			}
			var deltaBytes int64
			if exists {
				if existing.Kind != api.NodeKindFile {
					res.Conflicts = append(res.Conflicts, api.SyncConflict{
						Op:              op.Op,
						Path:            op.Path,
						Reason:          "path_occupied_by_folder",
						RemoteNodeID:    existing.NodeID,
						RemoteUpdatedAt: existing.UpdatedAt,
						RemoteUpdatedBy: existing.UpdatedBy,
					})
					continue
				}
				if existing.BlobHash == hash {
					continue // identical content — clean no-op!
				}
				dec, err := s.evalNode(ctx, in.SpaceID, existing.NodeID, existing.AncestorIDs, actor)
				if err != nil || !hasCap(dec, capSyncPush) || !hasCap(dec, capEdit) {
					res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_edit_permission"})
					continue
				}
				if s.locks != nil {
					lk, lkErr := s.locks.CheckWriteAllowed(ctx, in.SpaceID, existing.NodeID, in.AccountID)
					if lkErr != nil {
						res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "lock_check_unavailable"})
						continue
					}
					if !lk.Allowed {
						res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "node_locked"})
						continue
					}
				}
				if s.policyEval != nil && !in.SuperAdmin && !hasCap(dec, capManageACL) {
					if pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, in.SpaceID, existing.NodeID, existing.AncestorIDs); pErr == nil && pol.ApprovalRequired {
						res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "approval_required"})
						continue
					}
				}
				if rErr := s.checkRetention(ctx, in.SpaceID, existing.NodeID, existing.AncestorIDs, existing.OwnerAccountID, existing.CreatedAt, "overwrite", in.SuperAdmin); rErr != nil {
					res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "retention_protected"})
					continue
				}
				deltaBytes = max(op.SizeBytes-existing.SizeBytes, 0)
				if op.BaseVersionNo > 0 && existing.CurrentVersionNo != op.BaseVersionNo {
					res.Conflicts = append(res.Conflicts, api.SyncConflict{
						Op:              op.Op,
						Path:            op.Path,
						Reason:          "remote_modified",
						RemoteNodeID:    existing.NodeID,
						RemoteVersionNo: existing.CurrentVersionNo,
						RemoteBlobHash:  existing.BlobHash,
						RemoteSizeBytes: existing.SizeBytes,
						RemoteUpdatedAt: existing.UpdatedAt,
						RemoteUpdatedBy: existing.UpdatedBy,
					})
					continue
				}
				if op.BaseVersionNo == 0 {
					res.Conflicts = append(res.Conflicts, api.SyncConflict{
						Op:              op.Op,
						Path:            op.Path,
						Reason:          "file_already_exists",
						RemoteNodeID:    existing.NodeID,
						RemoteVersionNo: existing.CurrentVersionNo,
						RemoteBlobHash:  existing.BlobHash,
						RemoteSizeBytes: existing.SizeBytes,
						RemoteUpdatedAt: existing.UpdatedAt,
						RemoteUpdatedBy: existing.UpdatedBy,
					})
					continue
				}
			} else {
				pid, anc := s.nearestExistingParent(idx, segs)
				dec, err := s.evalNode(ctx, in.SpaceID, pid, anc, actor)
				if err != nil || !hasCap(dec, capSyncPush) || !hasCap(dec, capCreate) {
					res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_create_permission"})
					continue
				}
				if s.policyEval != nil && !in.SuperAdmin && !hasCap(dec, capManageACL) {
					if pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, in.SpaceID, pid, anc); pErr == nil && pol.ApprovalRequired {
						res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "approval_required"})
						continue
					}
				}
				deltaBytes = max(op.SizeBytes, 0)
			}
			if err := s.checkSpaceQuota(ctx, sp, batchAddedBytes+deltaBytes); err != nil {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "quota_exceeded"})
				continue
			}
			batchAddedBytes += deltaBytes
			if _, ok := existingBlobs[hash]; !ok {
				if _, seen := missingSet[hash]; !seen {
					missingSet[hash] = struct{}{}
					res.MissingHashes = append(res.MissingHashes, hash)
				}
			}
			op.BlobHash = hash
			res.AcceptedOps = append(res.AcceptedOps, op)

		case api.SyncOpMove:
			oldSegs, ok := spaces.SplitRelPath(op.OldPath)
			if !ok {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "invalid_old_path"})
				continue
			}
			src, srcFound := idx.byNormPath[normRelPath(oldSegs)]
			if !srcFound {
				res.Conflicts = append(res.Conflicts, api.SyncConflict{Op: op.Op, Path: op.Path, Reason: "source_missing"})
				continue
			}
			if exists && existing.NodeID != src.NodeID {
				res.Conflicts = append(res.Conflicts, api.SyncConflict{
					Op:              op.Op,
					Path:            op.Path,
					Reason:          "destination_exists",
					RemoteNodeID:    existing.NodeID,
					RemoteVersionNo: existing.CurrentVersionNo,
					RemoteBlobHash:  existing.BlobHash,
					RemoteSizeBytes: existing.SizeBytes,
					RemoteUpdatedAt: existing.UpdatedAt,
					RemoteUpdatedBy: existing.UpdatedBy,
				})
				continue
			}
			srcDec, err := s.evalNode(ctx, in.SpaceID, src.NodeID, src.AncestorIDs, actor)
			dstPID, dstAnc := s.nearestExistingParent(idx, segs)
			dstDec, err2 := s.evalNode(ctx, in.SpaceID, dstPID, dstAnc, actor)
			if err != nil || err2 != nil || !hasCap(srcDec, capSyncPush) || !hasCap(srcDec, capRenameMove) || !hasCap(dstDec, capCreate) {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_move_permission"})
				continue
			}
			if s.locks != nil && src.Kind == api.NodeKindFile {
				if lk, lkErr := s.locks.CheckWriteAllowed(ctx, in.SpaceID, src.NodeID, in.AccountID); lkErr != nil || !lk.Allowed {
					res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "node_locked"})
					continue
				}
			}
			if rErr := s.checkRetention(ctx, in.SpaceID, src.NodeID, src.AncestorIDs, src.OwnerAccountID, src.CreatedAt, "move", in.SuperAdmin); rErr != nil {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "retention_protected"})
				continue
			}
			res.AcceptedOps = append(res.AcceptedOps, op)

		case api.SyncOpDelete:
			if !exists {
				continue // already absent
			}
			dec, err := s.evalNode(ctx, in.SpaceID, existing.NodeID, existing.AncestorIDs, actor)
			if err != nil || !hasCap(dec, capSyncPush) || !hasCap(dec, capDelete) {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_delete_permission"})
				continue
			}
			if s.locks != nil && existing.Kind == api.NodeKindFile {
				if lk, lkErr := s.locks.CheckWriteAllowed(ctx, in.SpaceID, existing.NodeID, in.AccountID); lkErr != nil || !lk.Allowed {
					res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "node_locked"})
					continue
				}
			}
			if rErr := s.checkRetention(ctx, in.SpaceID, existing.NodeID, existing.AncestorIDs, existing.OwnerAccountID, existing.CreatedAt, "delete", in.SuperAdmin); rErr != nil {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "retention_protected"})
				continue
			}
			if existing.Kind == api.NodeKindFile && op.BaseVersionNo > 0 && existing.CurrentVersionNo != op.BaseVersionNo {
				res.Conflicts = append(res.Conflicts, api.SyncConflict{
					Op:              op.Op,
					Path:            op.Path,
					Reason:          "remote_modified_before_delete",
					RemoteNodeID:    existing.NodeID,
					RemoteVersionNo: existing.CurrentVersionNo,
					RemoteBlobHash:  existing.BlobHash,
					RemoteSizeBytes: existing.SizeBytes,
					RemoteUpdatedAt: existing.UpdatedAt,
					RemoteUpdatedBy: existing.UpdatedBy,
				})
				continue
			}
			res.AcceptedOps = append(res.AcceptedOps, op)

		default:
			res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "unsupported_op"})
		}
	}
	return res, nil
}

// ensureFolderPathTx creates any missing intermediate folders along segs inside the sync transaction.
func (s *Store) ensureFolderPathTx(txCtx context.Context, st datastore.Store, spaceID string, segs []string, actorID string, now int64, changes *[]revisionChangeDoc) (string, []string, error) {
	parentID := ""
	ancestors := []string{}
	pathParts := make([]string, 0, len(segs))
	nodesCol := st.Collection(colNodes)
	// rtt-guard:bounded bounded by folder path depth, sequentially creating parent->child inside one tx
	for _, seg := range segs {
		disp, norm, ok := spaces.ValidateNodeName(seg)
		if !ok {
			return "", nil, api.ErrInvalidName
		}
		pathParts = append(pathParts, disp)
		var existing nodeDoc
		found, err := nodesCol.FindOne(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("parentId", parentID),
				datastore.Eq("normalizedName", norm),
				datastore.Exists("deletedAt", false),
			),
			&existing,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return "", nil, err
		}
		if found {
			if existing.Kind != api.NodeKindFolder {
				return "", nil, api.ErrNotAFolder
			}
			parentID = existing.NodeID
			ancestors = append(slices.Clone(existing.AncestorIDs), existing.NodeID)
			continue
		}
		id, err := spaces.NewID(time.UnixMilli(now))
		if err != nil {
			return "", nil, err
		}
		doc := nodeDoc{
			NodeID:         id,
			SpaceID:        spaceID,
			ParentID:       parentID,
			AncestorIDs:    slices.Clone(ancestors),
			Name:           disp,
			NormalizedName: norm,
			Kind:           api.NodeKindFolder,
			Active:         true,
			CreatedBy:      actorID,
			CreatedAt:      now,
			UpdatedBy:      actorID,
			UpdatedAt:      now,
		}
		if err := nodesCol.Insert(txCtx, doc); err != nil {
			return "", nil, err
		}
		*changes = append(*changes, revisionChangeDoc{
			Op:       "mkdir",
			NodeID:   id,
			Kind:     api.NodeKindFolder,
			Path:     strings.Join(pathParts, "/"),
			ParentID: parentID,
		})
		parentID = id
		ancestors = append(ancestors, id)
	}
	return parentID, ancestors, nil
}

// CommitSyncPush atomically applies a batch of desktop sync changes inside one datastore
// transaction (co-located with domains.acl when sharing a physical store, or split-store
// compensating sync when separated), producing a single clean spaceRevision.
func (s *Store) CommitSyncPush(ctx context.Context, in api.SyncCommitInput) (api.SyncCommitResult, error) {
	policy := in.ConflictPolicy
	if policy == "" {
		policy = api.ConflictAbort
	}
	plan, err := s.PlanSyncPush(ctx, api.SyncPlanInput{
		SpaceID:    in.SpaceID,
		AccountID:  in.AccountID,
		SuperAdmin: in.SuperAdmin,
		Operations: in.Operations,
	})
	if err != nil {
		return api.SyncCommitResult{}, err
	}
	out := api.SyncCommitResult{
		SpaceID:      in.SpaceID,
		ACLEpoch:     plan.ACLEpoch,
		RenamedPaths: make(map[string]string),
		Conflicts:    plan.Conflicts,
		DeniedOps:    plan.DeniedOps,
	}
	if len(plan.MissingHashes) > 0 {
		return out, api.ErrBlobMissing
	}
	if len(plan.DeniedOps) > 0 && policy == api.ConflictAbort {
		allInputErrs := true
		for _, d := range plan.DeniedOps {
			switch d.Reason {
			case "unsupported_op", "invalid_windows_name", "invalid_blob_hash", "invalid_old_path", "file_size_exceeded":
				// validation / wire-contract error, not an ACL permission failure
			default:
				allInputErrs = false
			}
		}
		if allInputErrs {
			return out, api.ErrInvalidInput
		}
		return out, api.ErrForbidden
	}
	if len(plan.Conflicts) > 0 && policy == api.ConflictAbort {
		return out, api.ConflictError{Reason: "sync_conflicts_detected"}
	}

	// Build final execution list honoring conflict resolution policy.
	execOps := make([]api.SyncPushOp, 0, len(in.Operations))
	conflictMap := make(map[string]api.SyncConflict, len(plan.Conflicts))
	for _, c := range plan.Conflicts {
		conflictMap[c.Op+":"+c.Path] = c
	}
	deniedSet := make(map[string]struct{}, len(plan.DeniedOps))
	for _, d := range plan.DeniedOps {
		deniedSet[d.Op+":"+d.Path] = struct{}{}
	}
	for _, op := range in.Operations {
		key := op.Op + ":" + op.Path
		if _, denied := deniedSet[key]; denied {
			out.SkippedCount++
			continue
		}
		if _, hasConflict := conflictMap[key]; hasConflict {
			switch policy {
			case api.ConflictSkip:
				out.SkippedCount++
				continue
			case api.ConflictOverwrite:
				if op.Op == api.SyncOpUpsertFile || op.Op == api.SyncOpDelete {
					op.BaseVersionNo = 0 // explicit user overwrite
					execOps = append(execOps, op)
				} else {
					out.SkippedCount++
				}
			case api.ConflictKeepRename:
				if op.Op == api.SyncOpUpsertFile {
					ext := path.Ext(op.Path)
					stem := strings.TrimSuffix(op.Path, ext)
					alt := stem + " (synced " + time.UnixMilli(in.Now).UTC().Format("20060102-150405") + ")" + ext
					out.RenamedPaths[op.Path] = alt
					op.Path = alt
					op.BaseVersionNo = 0
					execOps = append(execOps, op)
				} else {
					out.SkippedCount++
				}
			default:
				return out, api.ConflictError{Reason: "sync_conflicts_detected"}
			}
			continue
		}
		execOps = append(execOps, op)
	}
	if len(execOps) == 0 {
		out.RevisionNo = plan.HeadRevision
		return out, nil
	}

	// Pre-fetch blob metadata for all upsert ops.
	var hashes []string
	hasMoves := false
	for _, op := range execOps {
		if op.Op == api.SyncOpUpsertFile {
			hashes = append(hashes, strings.ToLower(strings.TrimSpace(op.BlobHash)))
		}
		if op.Op == api.SyncOpMove {
			hasMoves = true
		}
	}
	blobMap, err := s.blobs.StatBlobs(ctx, hashes)
	if err != nil {
		return out, err
	}
	// Preload markdown attachment references outside WithinTx to avoid object-storage I/O under DB locks.
	preloadedRefsByBlob := make(map[string]map[string]bool)
	for _, op := range execOps {
		if op.Op != api.SyncOpUpsertFile {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(op.BlobHash))
		if _, seen := preloadedRefsByBlob[hash]; seen {
			continue
		}
		bInfo, ok := blobMap[hash]
		if !ok {
			continue
		}
		mt := strings.TrimSpace(op.MIMEType)
		if mt == "" {
			mt = bInfo.MIMEType
		}
		if spaces.ClassifyPreviewKind(path.Base(op.Path), mt) == "markdown" {
			refs, rErr := s.preloadShareAttachmentRefs(ctx, in.SpaceID, path.Base(op.Path), mt, bInfo.SHA256)
			if rErr != nil {
				return out, rErr
			}
			preloadedRefsByBlob[bInfo.SHA256] = refs
		}
	}

	var revNo int64
	var added, modified, moved, deleted int
	var movedAncestors map[string][]string

	spaceTx := func(txCtx context.Context, st datastore.Store) error {
		nodesCol := st.Collection(colNodes)
		versionsCol := st.Collection(colVersions)
		var changes []revisionChangeDoc
		movedAncestors = make(map[string][]string)
		added, modified, moved, deleted = 0, 0, 0, 0
		var logicalDelta, trashDelta, historyDelta int64

		// Pre-allocate next revision number once for the whole batch!
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, st, in.SpaceID, in.Now)
		if revErr != nil {
			return revErr
		}

		// rtt-guard:bounded ordered sync push mutations inside one tx where later ops depend on earlier ops
		for _, op := range execOps {
			segs, ok := spaces.SplitRelPath(op.Path)
			if !ok {
				return api.ErrInvalidName
			}
			parentSegs := segs[:len(segs)-1]
			leafName := segs[len(segs)-1]
			dispLeaf, normLeaf, _ := spaces.ValidateNodeName(leafName)

			switch op.Op {
			case api.SyncOpMkdir:
				_, _, err := s.ensureFolderPathTx(txCtx, st, in.SpaceID, segs, in.AccountID, in.Now, &changes)
				if err != nil {
					return err
				}
				added++

			case api.SyncOpUpsertFile:
				hash := strings.ToLower(strings.TrimSpace(op.BlobHash))
				bInfo, ok := blobMap[hash]
				if !ok {
					return api.ErrBlobMissing
				}
				parentID, anc, err := s.ensureFolderPathTx(txCtx, st, in.SpaceID, parentSegs, in.AccountID, in.Now, &changes)
				if err != nil {
					return err
				}
				mt := strings.TrimSpace(op.MIMEType)
				if mt == "" {
					mt = bInfo.MIMEType
				}
				if mt == "" {
					mt = spaces.DefaultMIMEForName(dispLeaf)
				}
				var existing nodeDoc
				found, findErr := nodesCol.FindOne(
					txCtx,
					datastore.And(
						datastore.Eq("spaceId", in.SpaceID),
						datastore.Eq("parentId", parentID),
						datastore.Eq("normalizedName", normLeaf),
						datastore.Exists("deletedAt", false),
					),
					&existing,
					datastore.WithOnePrimaryRead(),
				)
				if findErr != nil {
					return findErr
				}

				if !found {
					nodeID, err := spaces.NewID(time.UnixMilli(in.Now))
					if err != nil {
						return err
					}
					verID, err := spaces.NewID(time.UnixMilli(in.Now))
					if err != nil {
						return err
					}
					doc := nodeDoc{
						NodeID:           nodeID,
						SpaceID:          in.SpaceID,
						ParentID:         parentID,
						AncestorIDs:      anc,
						Name:             dispLeaf,
						NormalizedName:   normLeaf,
						Kind:             api.NodeKindFile,
						Active:           true,
						CurrentVersionNo: 1,
						BlobHash:         bInfo.SHA256,
						SizeBytes:        bInfo.SizeBytes,
						MIMEType:         mt,
						PreviewKind:      spaces.ClassifyPreviewKind(dispLeaf, mt),
						ETag:             bInfo.SHA256,
						CreatedBy:        in.AccountID,
						CreatedAt:        in.Now,
						UpdatedBy:        in.AccountID,
						UpdatedAt:        in.Now,
					}
					if err := nodesCol.Insert(txCtx, doc); err != nil {
						return err
					}
					if err := versionsCol.Insert(txCtx, versionDoc{
						VersionID:      verID,
						SpaceID:        in.SpaceID,
						NodeID:         nodeID,
						VersionNo:      1,
						RevisionNo:     revNo,
						BlobHash:       bInfo.SHA256,
						SizeBytes:      bInfo.SizeBytes,
						MIMEType:       mt,
						ActorAccountID: in.AccountID,
						Source:         api.SourceDesktopSync,
						ChangeNote:     in.Summary,
						CreatedAt:      in.Now,
					}); err != nil {
						return err
					}
					changes = append(changes, revisionChangeDoc{
						Op:          "add",
						NodeID:      nodeID,
						Kind:        api.NodeKindFile,
						Path:        strings.Join(segs, "/"),
						ParentID:    parentID,
						VersionNo:   1,
						NewBlobHash: bInfo.SHA256,
						SizeBytes:   bInfo.SizeBytes,
					})
					logicalDelta += max(bInfo.SizeBytes, 0)
					added++
				} else {
					if existing.BlobHash == bInfo.SHA256 {
						continue
					}
					nextVer := existing.CurrentVersionNo + 1
					verID, err := spaces.NewID(time.UnixMilli(in.Now))
					if err != nil {
						return err
					}
					var updated nodeDoc
					ok, err := nodesCol.FindOneAndUpdate(
						txCtx,
						datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", existing.NodeID)),
						datastore.NewUpdate().
							Set("currentVersionNo", nextVer).
							Set("blobHash", bInfo.SHA256).
							Set("sizeBytes", bInfo.SizeBytes).
							Set("mimeType", mt).
							Set("previewKind", spaces.ClassifyPreviewKind(dispLeaf, mt)).
							Set("etag", bInfo.SHA256).
							Set("updatedBy", in.AccountID).
							Set("updatedAt", in.Now),
						&updated, datastore.WithReturnAfter(true),
					)
					if err != nil {
						return err
					}
					if !ok {
						return api.ErrConflict
					}
					if err := s.pruneShareAttachments(txCtx, st, updated, preloadedRefsByBlob[bInfo.SHA256]); err != nil {
						return err
					}
					if err := versionsCol.Insert(txCtx, versionDoc{
						VersionID:      verID,
						SpaceID:        in.SpaceID,
						NodeID:         existing.NodeID,
						VersionNo:      nextVer,
						RevisionNo:     revNo,
						BlobHash:       bInfo.SHA256,
						SizeBytes:      bInfo.SizeBytes,
						MIMEType:       mt,
						ActorAccountID: in.AccountID,
						Source:         api.SourceDesktopSync,
						ChangeNote:     in.Summary,
						CreatedAt:      in.Now,
					}); err != nil {
						return err
					}
					changes = append(changes, revisionChangeDoc{
						Op:          "modify",
						NodeID:      existing.NodeID,
						Kind:        api.NodeKindFile,
						Path:        strings.Join(segs, "/"),
						ParentID:    parentID,
						VersionNo:   nextVer,
						OldBlobHash: existing.BlobHash,
						NewBlobHash: bInfo.SHA256,
						SizeBytes:   bInfo.SizeBytes,
					})
					logicalDelta += bInfo.SizeBytes - existing.SizeBytes
					historyDelta += max(existing.SizeBytes, 0)
					modified++
				}

			case api.SyncOpMove:
				oldSegs, _ := spaces.SplitRelPath(op.OldPath)
				src, found, err := s.resolvePathToParent(txCtx, st, in.SpaceID, op.OldPath)
				if err != nil {
					return err
				}
				if !found {
					continue
				}
				dstPID, dstAnc, err := s.ensureFolderPathTx(txCtx, st, in.SpaceID, parentSegs, in.AccountID, in.Now, &changes)
				if err != nil {
					return err
				}
				if _, err := nodesCol.UpdateOne(
					txCtx,
					datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", src.NodeID)),
					datastore.NewUpdate().
						Set("parentId", dstPID).
						Set("ancestorIds", dstAnc).
						Set("name", dispLeaf).
						Set("normalizedName", normLeaf).
						Set("updatedBy", in.AccountID).
						Set("updatedAt", in.Now),
				); err != nil {
					return err
				}
				movedAncestors[src.NodeID] = dstAnc
				if src.Kind == api.NodeKindFolder {
					srcID := src.NodeID
					datastore.AfterCommit(txCtx, func() {
						s.invalidateNodeName(in.SpaceID, srcID)
					})
					descs, dErr := datastore.FindAll[nodeDoc](
						txCtx,
						nodesCol,
						datastore.And(
							datastore.Eq("spaceId", in.SpaceID),
							datastore.ArrayContains("ancestorIds", src.NodeID),
							datastore.Exists("deletedAt", false),
						),
						datastore.WithPrimaryRead(),
					)
					if dErr != nil {
						return dErr
					}
					for _, d := range descs {
						pos := slices.Index(d.AncestorIDs, src.NodeID)
						if pos < 0 {
							continue
						}
						newDescAnc := make([]string, 0, len(dstAnc)+len(d.AncestorIDs)-pos)
						newDescAnc = append(newDescAnc, dstAnc...)
						newDescAnc = append(newDescAnc, d.AncestorIDs[pos:]...)
						if _, err := nodesCol.UpdateOne(
							txCtx,
							datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", d.NodeID)),
							datastore.NewUpdate().Set("ancestorIds", newDescAnc).Set("updatedAt", in.Now),
						); err != nil {
							return err
						}
						movedAncestors[d.NodeID] = newDescAnc
					}
				}
				changes = append(changes, revisionChangeDoc{
					Op:          "move",
					NodeID:      src.NodeID,
					Kind:        src.Kind,
					Path:        strings.Join(segs, "/"),
					OldPath:     strings.Join(oldSegs, "/"),
					ParentID:    dstPID,
					OldParentID: src.ParentID,
					VersionNo:   src.CurrentVersionNo,
					NewBlobHash: src.BlobHash,
					SizeBytes:   src.SizeBytes,
				})
				moved++

			case api.SyncOpDelete:
				target, found, err := s.resolvePathToParent(txCtx, st, in.SpaceID, op.Path)
				if err != nil {
					return err
				}
				if !found {
					continue
				}
				batchID, _ := spaces.NewID(time.UnixMilli(in.Now))
				if _, err := nodesCol.UpdateOne(
					txCtx,
					datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", target.NodeID)),
					datastore.NewUpdate().
						Set("active", false).
						Inc("shareEpoch", int64(1)).
						Set("deletedAt", in.Now).
						Set("deletedBy", in.AccountID).
						Set("deleteBatchId", batchID).
						Set("originalParentId", target.ParentID).
						Set("originalPath", strings.Join(segs, "/")).
						Set("updatedBy", in.AccountID).
						Set("updatedAt", in.Now),
				); err != nil {
					return err
				}
				if target.Kind == api.NodeKindFile {
					logicalDelta -= max(target.SizeBytes, 0)
					trashDelta += max(target.SizeBytes, 0)
				}
				if target.Kind == api.NodeKindFolder {
					targetID := target.NodeID
					descNodes, _ := datastore.FindAll[nodeDoc](
						txCtx,
						nodesCol,
						datastore.And(
							datastore.Eq("spaceId", in.SpaceID),
							datastore.ArrayContains("ancestorIds", target.NodeID),
							datastore.Exists("deletedAt", false),
						),
						datastore.WithProjection("nodeId", "kind", "sizeBytes"),
						datastore.WithPrimaryRead(),
					)
					delFolderIDs := []string{targetID}
					for _, dn := range descNodes {
						if dn.Kind == api.NodeKindFile {
							logicalDelta -= max(dn.SizeBytes, 0)
							trashDelta += max(dn.SizeBytes, 0)
						} else if dn.Kind == api.NodeKindFolder && dn.NodeID != "" {
							delFolderIDs = append(delFolderIDs, dn.NodeID)
						}
					}
					datastore.AfterCommit(txCtx, func() {
						for _, fid := range delFolderIDs {
							s.invalidateNodeName(in.SpaceID, fid)
						}
					})
					// Best-effort cascade soft-delete for descendants of deleted folder.
					_, _ = nodesCol.UpdateMany(
						txCtx,
						datastore.And(
							datastore.Eq("spaceId", in.SpaceID),
							datastore.ArrayContains("ancestorIds", target.NodeID),
							datastore.Exists("deletedAt", false),
						),
						datastore.NewUpdate().
							Set("active", false).
							Inc("shareEpoch", int64(1)).
							Set("deletedAt", in.Now).
							Set("deletedBy", in.AccountID).
							Set("deleteBatchId", batchID).
							Set("updatedBy", in.AccountID).
							Set("updatedAt", in.Now),
					)
				}
				changes = append(changes, revisionChangeDoc{
					Op:          "delete",
					NodeID:      target.NodeID,
					Kind:        target.Kind,
					Path:        strings.Join(segs, "/"),
					ParentID:    target.ParentID,
					OldBlobHash: target.BlobHash,
				})
				deleted++
			}
		}

		if err := s.adjustSpaceUsageTx(txCtx, st, in.SpaceID, logicalDelta, trashDelta, historyDelta); err != nil {
			return err
		}
		summary := strings.TrimSpace(in.Summary)
		if summary == "" {
			summary = "Desktop sync update"
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.AccountID, api.SourceDesktopSync, in.ClientID, summary, changes, in.Now)
	}

	if hasMoves {
		err = s.withACLLifecycle(
			ctx,
			spaceTx,
			func(hookCtx context.Context) error {
				if len(movedAncestors) == 0 {
					return nil
				}
				return s.aclLifecycle.SyncNodeAncestors(hookCtx, in.SpaceID, movedAncestors, in.Now)
			},
			nil,
		)
	} else {
		st, stErr := s.store()
		if stErr != nil {
			return out, stErr
		}
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			return spaceTx(txCtx, st)
		})
	}
	if err != nil {
		return out, err
	}
	out.AddedCount = added
	out.ModifiedCount = modified
	out.MovedCount = moved
	out.DeletedCount = deleted
	out.RevisionNo = revNo
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceDesktopSync, in.AccountID, "")
	s.emitDomainEvent(ctx, "sync.committed", in.SpaceID, "", in.AccountID, map[string]any{
		"revisionNo": revNo, "clientId": in.ClientID, "added": added, "modified": modified, "moved": moved, "deleted": deleted,
	})
	return out, nil
}

// RollbackSyncRevision non-destructively reverses a previous desktop sync revision into a new revision.
// Enforces fine-grained capHistoryRestore on every affected node in the revision (so folder-scoped
// sync editors can roll back their own folder batches without needing space-root privileges).
func (s *Store) RollbackSyncRevision(ctx context.Context, spaceID string, revisionNo int64, accountID string, superAdmin bool, now int64) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	actor := api.Actor{AccountID: accountID, SuperAdmin: superAdmin}
	var rev revisionDoc
	found, err := st.Collection(colRevisions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("revisionNo", revisionNo)),
		&rev,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, api.ErrNotFound
	}
	nodesCol := st.Collection(colNodes)
	if len(rev.Changes) == 0 {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capHistoryRestore); err != nil {
			return 0, err
		}
	} else {
		nodeIDs := make([]string, 0, len(rev.Changes))
		for _, ch := range rev.Changes {
			if ch.NodeID != "" && !slices.Contains(nodeIDs, ch.NodeID) {
				nodeIDs = append(nodeIDs, ch.NodeID)
			}
		}
		nodeByID := make(map[string]nodeDoc, len(nodeIDs))
		if len(nodeIDs) > 0 {
			rows, err := datastore.FindAll[nodeDoc](
				ctx,
				nodesCol,
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...)),
				datastore.WithPrimaryRead(),
			)
			if err != nil {
				return 0, err
			}
			for _, row := range rows {
				nodeByID[row.NodeID] = row
			}
		}
		for _, ch := range rev.Changes {
			nd, nFound := nodeByID[ch.NodeID]
			if !nFound {
				if _, rErr := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capHistoryRestore); rErr != nil {
					return 0, rErr
				}
				continue
			}
			if _, err := s.requireVisibleAndCap(ctx, spaceID, nd.NodeID, nd.AncestorIDs, actor, capHistoryRestore); err != nil {
				return 0, err
			}
		}
	}
	// Preload markdown attachment references for rollback targets outside WithinTx.
	rollbackPreloadedRefs := make(map[string]map[string]bool)
	for _, ch := range rev.Changes {
		if ch.Op == "modify" && ch.OldBlobHash != "" {
			if _, seen := rollbackPreloadedRefs[ch.OldBlobHash]; seen {
				continue
			}
			if spaces.ClassifyPreviewKind(path.Base(ch.Path), "") == "markdown" {
				refs, rErr := s.preloadShareAttachmentRefs(ctx, spaceID, path.Base(ch.Path), "", ch.OldBlobHash)
				if rErr != nil {
					return 0, rErr
				}
				rollbackPreloadedRefs[ch.OldBlobHash] = refs
			}
		}
	}
	var newRevNo int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		txNodes := st.Collection(colNodes)
		txVersions := st.Collection(colVersions)
		var revErr error
		newRevNo, revErr = s.nextSpaceRevision(txCtx, st, spaceID, now)
		if revErr != nil {
			return revErr
		}
		var rollbackChanges []revisionChangeDoc
		var rbLogicalDelta, rbTrashDelta int64
		var invalidFolderIDs []string
		// Reverse operations in reverse order.
		// rtt-guard:bounded ordered reverse-replay of revision changes inside one tx
		for i := len(rev.Changes) - 1; i >= 0; i-- {
			ch := rev.Changes[i]
			switch ch.Op {
			case "add", "mkdir":
				var cur nodeDoc
				matched, _ := txNodes.FindOneAndUpdate(
					txCtx,
					datastore.And(
						datastore.Eq("spaceId", spaceID),
						datastore.Eq("nodeId", ch.NodeID),
						datastore.Exists("deletedAt", false),
					),
					datastore.NewUpdate().
						Set("active", false).
						Inc("shareEpoch", int64(1)).
						Set("deletedAt", now).
						Set("deletedBy", accountID).
						Set("originalParentId", ch.ParentID).
						Set("originalPath", ch.Path).
						Set("updatedAt", now),
					&cur,
					datastore.WithReturnAfter(false),
				)
				if matched {
					if cur.Kind == api.NodeKindFile {
						rbLogicalDelta -= max(cur.SizeBytes, 0)
						rbTrashDelta += max(cur.SizeBytes, 0)
					} else if cur.Kind == api.NodeKindFolder {
						invalidFolderIDs = append(invalidFolderIDs, cur.NodeID)
					}
				}
				rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "delete", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, ParentID: ch.ParentID})
			case "modify":
				if ch.OldBlobHash != "" {
					var cur nodeDoc
					cFound, cErr := txNodes.FindOne(
						txCtx,
						datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", ch.NodeID)),
						&cur,
						datastore.WithOnePrimaryRead(),
					)
					if cErr == nil && cFound {
						nextVer := cur.CurrentVersionNo + 1
						verID, _ := spaces.NewID(time.UnixMilli(now))
						var updated nodeDoc
						ok, err := txNodes.FindOneAndUpdate(
							txCtx,
							datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", ch.NodeID)),
							datastore.NewUpdate().
								Set("currentVersionNo", nextVer).
								Set("blobHash", ch.OldBlobHash).
								Set("etag", ch.OldBlobHash).
								Set("updatedBy", accountID).
								Set("updatedAt", now),
							&updated, datastore.WithReturnAfter(true),
						)
						if err != nil {
							return err
						}
						if !ok {
							return api.ErrConflict
						}
						if err := s.pruneShareAttachments(txCtx, st, updated, rollbackPreloadedRefs[ch.OldBlobHash]); err != nil {
							return err
						}
						_ = txVersions.Insert(txCtx, versionDoc{
							VersionID: verID, SpaceID: spaceID, NodeID: ch.NodeID, VersionNo: nextVer, RevisionNo: newRevNo,
							BlobHash: ch.OldBlobHash, SizeBytes: cur.SizeBytes, MIMEType: cur.MIMEType,
							ActorAccountID: accountID, Source: api.SourceRestore, ChangeNote: "Rollback sync revision", CreatedAt: now,
						})
						rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "modify", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, VersionNo: nextVer, OldBlobHash: cur.BlobHash, NewBlobHash: ch.OldBlobHash})
					}
				}
			case "move":
				var cur nodeDoc
				cFound, cErr := txNodes.FindOne(
					txCtx,
					datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", ch.NodeID), datastore.Exists("deletedAt", false)),
					&cur,
					datastore.WithOnePrimaryRead(),
				)
				if cErr == nil && cFound {
					oldParentID := ch.OldParentID
					oldAnc := []string{}
					if oldParentID != "" {
						var parent nodeDoc
						pFound, pErr := txNodes.FindOne(
							txCtx,
							datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", oldParentID), datastore.Exists("deletedAt", false)),
							&parent,
							datastore.WithOnePrimaryRead(),
						)
						if pErr == nil && pFound {
							oldAnc = append(slices.Clone(parent.AncestorIDs), parent.NodeID)
						} else {
							oldParentID = ""
						}
					}
					oldLeaf := cur.Name
					if ch.OldPath != "" {
						if segs, ok := spaces.SplitRelPath(ch.OldPath); ok && len(segs) > 0 {
							oldLeaf = segs[len(segs)-1]
						}
					}
					dispLeaf, normLeaf, ok := spaces.ValidateNodeName(oldLeaf)
					if !ok {
						dispLeaf, normLeaf = cur.Name, cur.NormalizedName
					}
					_, _ = txNodes.UpdateOne(
						txCtx,
						datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", cur.NodeID)),
						datastore.NewUpdate().
							Set("parentId", oldParentID).
							Set("ancestorIds", oldAnc).
							Set("name", dispLeaf).
							Set("normalizedName", normLeaf).
							Set("updatedBy", accountID).
							Set("updatedAt", now),
					)
					if cur.Kind == api.NodeKindFolder {
						invalidFolderIDs = append(invalidFolderIDs, cur.NodeID)
						descs, dErr := datastore.FindAll[nodeDoc](
							txCtx,
							txNodes,
							datastore.And(datastore.Eq("spaceId", spaceID), datastore.ArrayContains("ancestorIds", cur.NodeID), datastore.Exists("deletedAt", false)),
							datastore.WithPrimaryRead(),
						)
						if dErr == nil {
							for _, d := range descs {
								pos := slices.Index(d.AncestorIDs, cur.NodeID)
								if pos < 0 {
									continue
								}
								newDescAnc := make([]string, 0, len(oldAnc)+len(d.AncestorIDs)-pos)
								newDescAnc = append(newDescAnc, oldAnc...)
								newDescAnc = append(newDescAnc, d.AncestorIDs[pos:]...)
								_, _ = txNodes.UpdateOne(
									txCtx,
									datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", d.NodeID)),
									datastore.NewUpdate().Set("ancestorIds", newDescAnc).Set("updatedAt", now),
								)
							}
						}
					}
					rollbackChanges = append(rollbackChanges, revisionChangeDoc{
						Op:          "move",
						NodeID:      cur.NodeID,
						Kind:        cur.Kind,
						Path:        ch.OldPath,
						OldPath:     ch.Path,
						ParentID:    oldParentID,
						OldParentID: cur.ParentID,
						VersionNo:   cur.CurrentVersionNo,
						NewBlobHash: cur.BlobHash,
						SizeBytes:   cur.SizeBytes,
					})
				}
			case "delete":
				var restoredDoc nodeDoc
				matched, _ := txNodes.FindOneAndUpdate(
					txCtx,
					datastore.And(
						datastore.Eq("spaceId", spaceID),
						datastore.Eq("nodeId", ch.NodeID),
						datastore.Exists("deletedAt", true),
					),
					datastore.NewUpdate().
						Set("active", true).
						Set("updatedBy", accountID).
						Set("updatedAt", now).
						Unset("deletedAt").
						Unset("deletedBy").
						Unset("deleteBatchId").
						Unset("originalParentId").
						Unset("originalPath"),
					&restoredDoc,
					datastore.WithReturnAfter(true),
				)
				if matched {
					if restoredDoc.Kind == api.NodeKindFile {
						rbLogicalDelta += max(restoredDoc.SizeBytes, 0)
						rbTrashDelta -= max(restoredDoc.SizeBytes, 0)
					} else if restoredDoc.Kind == api.NodeKindFolder {
						invalidFolderIDs = append(invalidFolderIDs, restoredDoc.NodeID)
					}
				}
				rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "restore", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, ParentID: ch.ParentID, NewBlobHash: ch.OldBlobHash})
			}
		}
		if len(invalidFolderIDs) > 0 {
			folderIDs := slices.Clone(invalidFolderIDs)
			datastore.AfterCommit(txCtx, func() {
				for _, fid := range folderIDs {
					s.invalidateNodeName(spaceID, fid)
				}
			})
		}
		if err := s.adjustSpaceUsageTx(txCtx, st, spaceID, rbLogicalDelta, rbTrashDelta, 0); err != nil {
			return err
		}
		return s.recordRevision(txCtx, st, spaceID, newRevNo, accountID, api.SourceRestore, "", "Rollback revision "+formatInt64(revisionNo), rollbackChanges, now)
	})
	if err != nil {
		return 0, err
	}
	s.publishSpaceUpdated(ctx, spaceID, newRevNo, api.SourceRestore, accountID, "")
	return newRevNo, nil
}
