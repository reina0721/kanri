package store

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// GetSyncManifest returns a paginated, ACL-filtered clean tree baseline for desktop sync clients.
// CRITICAL SECURITY RULE: files without `download` permission (e.g. preview-only confidential docs)
// are STRICTLY EXCLUDED so a desktop sync client can never bypass online-only view policies!
func (s *Store) GetSyncManifest(ctx context.Context, spaceID, accountID string, superAdmin bool, cursor string, limit int) (api.SyncManifestPage, error) {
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
	filter := bson.M{"spaceId": spaceID, "deletedAt": bson.M{"$exists": false}}
	cur, err := s.nodesCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "nodeId", Value: 1}}))
	if err != nil {
		return api.SyncManifestPage{}, err
	}
	defer cur.Close(ctx)
	var all []nodeDoc
	byID := make(map[string]nodeDoc)
	targets := make([]ACLNodeTarget, 0)
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return api.SyncManifestPage{}, err
		}
		all = append(all, d)
		byID[d.NodeID] = d
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	if err := cur.Err(); err != nil {
		return api.SyncManifestPage{}, err
	}
	decisions, err := s.acl.EvaluateBatch(ctx, spaceID, accountID, superAdmin, targets)
	if err != nil {
		return api.SyncManifestPage{}, err
	}

	buildPathFromMap := func(n nodeDoc) string {
		parts := make([]string, 0, len(n.AncestorIDs)+1)
		for _, anc := range n.AncestorIDs {
			if a, ok := byID[anc]; ok {
				parts = append(parts, a.Name)
			}
		}
		parts = append(parts, n.Name)
		return strings.Join(parts, "/")
	}

	filtered := make([]api.SyncManifestItem, 0, len(all))
	for _, d := range all {
		if cursor != "" && d.NodeID <= cursor {
			continue
		}
		dec := decisions[d.NodeID]
		if d.Kind == api.NodeKindFile {
			// Must have BOTH browse AND download to pull file bytes to local disk!
			if !hasCap(dec, capBrowse) || !hasCap(dec, capDownload) {
				continue
			}
		} else {
			if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
				continue
			}
		}
		filtered = append(filtered, api.SyncManifestItem{
			NodeID:    d.NodeID,
			Path:      buildPathFromMap(d),
			Kind:      d.Kind,
			VersionNo: d.CurrentVersionNo,
			BlobHash:  d.BlobHash,
			SizeBytes: d.SizeBytes,
			MIMEType:  d.MIMEType,
			UpdatedAt: d.UpdatedAt,
		})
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
	aclChanged := clientACLEpoch > 0 && clientACLEpoch != aclEpoch
	cur, err := s.revisionsCol().Find(ctx, bson.M{
		"spaceId":    spaceID,
		"revisionNo": bson.M{"$gt": sinceRevision},
	}, options.Find().SetSort(bson.D{{Key: "revisionNo", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return api.SyncChangesResult{}, err
	}
	defer cur.Close(ctx)
	var out []api.SyncChangeItem
	for cur.Next(ctx) {
		var r revisionDoc
		if err := cur.Decode(&r); err != nil {
			return api.SyncChangesResult{}, err
		}
		for _, c := range r.Changes {
			// Verify current node visibility before emitting non-delete content changes.
			if c.Op != "delete" {
				if n, nErr := s.loadActiveNode(ctx, spaceID, c.NodeID); nErr == nil {
					dec, _ := s.evalNode(ctx, spaceID, n.NodeID, n.AncestorIDs, api.Actor{AccountID: accountID, SuperAdmin: superAdmin})
					if n.Kind == api.NodeKindFile && (!hasCap(dec, capBrowse) || !hasCap(dec, capDownload)) {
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
	}, cur.Err()
}

// loadSpaceTreeIndex loads active nodes in memory for fast path-based sync planning.
type treeIndex struct {
	byID       map[string]nodeDoc
	byNormPath map[string]nodeDoc
}

func (s *Store) buildSpaceTreeIndex(ctx context.Context, spaceID string) (treeIndex, error) {
	cur, err := s.nodesCol().Find(ctx, bson.M{"spaceId": spaceID, "deletedAt": bson.M{"$exists": false}})
	if err != nil {
		return treeIndex{}, err
	}
	defer cur.Close(ctx)
	idx := treeIndex{
		byID:       make(map[string]nodeDoc),
		byNormPath: make(map[string]nodeDoc),
	}
	var all []nodeDoc
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return treeIndex{}, err
		}
		idx.byID[d.NodeID] = d
		all = append(all, d)
	}
	if err := cur.Err(); err != nil {
		return treeIndex{}, err
	}
	for _, d := range all {
		parts := make([]string, 0, len(d.AncestorIDs)+1)
		for _, anc := range d.AncestorIDs {
			if a, ok := idx.byID[anc]; ok {
				parts = append(parts, a.NormalizedName)
			}
		}
		parts = append(parts, d.NormalizedName)
		idx.byNormPath[strings.Join(parts, "/")] = d
	}
	return idx, nil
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
				res.Conflicts = append(res.Conflicts, api.SyncConflict{Op: op.Op, Path: op.Path, Reason: "path_occupied_by_file", RemoteNodeID: existing.NodeID})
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
			if exists {
				if existing.Kind != api.NodeKindFile {
					res.Conflicts = append(res.Conflicts, api.SyncConflict{Op: op.Op, Path: op.Path, Reason: "path_occupied_by_folder", RemoteNodeID: existing.NodeID})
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
				if op.BaseVersionNo > 0 && existing.CurrentVersionNo != op.BaseVersionNo {
					res.Conflicts = append(res.Conflicts, api.SyncConflict{
						Op:              op.Op,
						Path:            op.Path,
						Reason:          "remote_modified",
						RemoteNodeID:    existing.NodeID,
						RemoteVersionNo: existing.CurrentVersionNo,
						RemoteBlobHash:  existing.BlobHash,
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
			}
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
				res.Conflicts = append(res.Conflicts, api.SyncConflict{Op: op.Op, Path: op.Path, Reason: "destination_exists", RemoteNodeID: existing.NodeID})
				continue
			}
			srcDec, err := s.evalNode(ctx, in.SpaceID, src.NodeID, src.AncestorIDs, actor)
			dstPID, dstAnc := s.nearestExistingParent(idx, segs)
			dstDec, err2 := s.evalNode(ctx, in.SpaceID, dstPID, dstAnc, actor)
			if err != nil || err2 != nil || !hasCap(srcDec, capSyncPush) || !hasCap(srcDec, capRenameMove) || !hasCap(dstDec, capCreate) {
				res.DeniedOps = append(res.DeniedOps, api.SyncDenied{Op: op.Op, Path: op.Path, Reason: "missing_sync_move_permission"})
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
			if existing.Kind == api.NodeKindFile && op.BaseVersionNo > 0 && existing.CurrentVersionNo != op.BaseVersionNo {
				res.Conflicts = append(res.Conflicts, api.SyncConflict{
					Op:              op.Op,
					Path:            op.Path,
					Reason:          "remote_modified_before_delete",
					RemoteNodeID:    existing.NodeID,
					RemoteVersionNo: existing.CurrentVersionNo,
					RemoteBlobHash:  existing.BlobHash,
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
func (s *Store) ensureFolderPathTx(txCtx context.Context, spaceID string, segs []string, actorID string, now int64, changes *[]revisionChangeDoc) (string, []string, error) {
	parentID := ""
	ancestors := []string{}
	pathParts := make([]string, 0, len(segs))
	for _, seg := range segs {
		disp, norm, ok := spaces.ValidateNodeName(seg)
		if !ok {
			return "", nil, api.ErrInvalidName
		}
		pathParts = append(pathParts, disp)
		var existing nodeDoc
		err := s.nodesCol().FindOne(txCtx, bson.M{
			"spaceId":        spaceID,
			"parentId":       parentID,
			"normalizedName": norm,
			"deletedAt":      bson.M{"$exists": false},
		}).Decode(&existing)
		if err == nil {
			if existing.Kind != api.NodeKindFolder {
				return "", nil, api.ErrNotAFolder
			}
			parentID = existing.NodeID
			ancestors = append(slices.Clone(existing.AncestorIDs), existing.NodeID)
			continue
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return "", nil, err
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
		if _, err := s.nodesCol().InsertOne(txCtx, doc); err != nil {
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

// CommitSyncPush atomically applies a batch of desktop sync changes inside ONE MongoDB
// Snapshot Transaction, producing a single clean spaceRevision (zero partial half-syncs!).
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
	for _, op := range execOps {
		if op.Op == api.SyncOpUpsertFile {
			hashes = append(hashes, strings.ToLower(strings.TrimSpace(op.BlobHash)))
		}
	}
	blobMap, err := s.blobs.StatBlobs(ctx, hashes)
	if err != nil {
		return out, err
	}

	var revNo int64
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		var changes []revisionChangeDoc
		movedAncestors := make(map[string][]string)

		// Pre-allocate next revision number once for the whole batch!
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, in.SpaceID, in.Now)
		if revErr != nil {
			return revErr
		}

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
				_, _, err := s.ensureFolderPathTx(txCtx, in.SpaceID, segs, in.AccountID, in.Now, &changes)
				if err != nil {
					return err
				}
				out.AddedCount++

			case api.SyncOpUpsertFile:
				hash := strings.ToLower(strings.TrimSpace(op.BlobHash))
				bInfo, ok := blobMap[hash]
				if !ok {
					return api.ErrBlobMissing
				}
				parentID, anc, err := s.ensureFolderPathTx(txCtx, in.SpaceID, parentSegs, in.AccountID, in.Now, &changes)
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
				findErr := s.nodesCol().FindOne(txCtx, bson.M{
					"spaceId":        in.SpaceID,
					"parentId":       parentID,
					"normalizedName": normLeaf,
					"deletedAt":      bson.M{"$exists": false},
				}).Decode(&existing)

				if errors.Is(findErr, mongo.ErrNoDocuments) {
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
					if _, err := s.nodesCol().InsertOne(txCtx, doc); err != nil {
						return err
					}
					if _, err := s.versionsCol().InsertOne(txCtx, versionDoc{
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
					out.AddedCount++
				} else if findErr == nil {
					if existing.BlobHash == bInfo.SHA256 {
						continue
					}
					nextVer := existing.CurrentVersionNo + 1
					verID, err := spaces.NewID(time.UnixMilli(in.Now))
					if err != nil {
						return err
					}
					if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": existing.NodeID}, bson.M{
						"$set": bson.M{
							"currentVersionNo": nextVer,
							"blobHash":         bInfo.SHA256,
							"sizeBytes":        bInfo.SizeBytes,
							"mimeType":         mt,
							"previewKind":      spaces.ClassifyPreviewKind(dispLeaf, mt),
							"etag":             bInfo.SHA256,
							"updatedBy":        in.AccountID,
							"updatedAt":        in.Now,
						},
					}); err != nil {
						return err
					}
					if _, err := s.versionsCol().InsertOne(txCtx, versionDoc{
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
					out.ModifiedCount++
				} else {
					return findErr
				}

			case api.SyncOpMove:
				oldSegs, _ := spaces.SplitRelPath(op.OldPath)
				src, found, err := s.resolvePathToParent(txCtx, in.SpaceID, op.OldPath)
				if err != nil {
					return err
				}
				if !found {
					continue
				}
				dstPID, dstAnc, err := s.ensureFolderPathTx(txCtx, in.SpaceID, parentSegs, in.AccountID, in.Now, &changes)
				if err != nil {
					return err
				}
				if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": src.NodeID}, bson.M{
					"$set": bson.M{
						"parentId":       dstPID,
						"ancestorIds":    dstAnc,
						"name":           dispLeaf,
						"normalizedName": normLeaf,
						"updatedBy":      in.AccountID,
						"updatedAt":      in.Now,
					},
				}); err != nil {
					return err
				}
				movedAncestors[src.NodeID] = dstAnc
				if src.Kind == api.NodeKindFolder {
					descCur, dErr := s.nodesCol().Find(txCtx, bson.M{
						"spaceId":     in.SpaceID,
						"ancestorIds": src.NodeID,
						"deletedAt":   bson.M{"$exists": false},
					})
					if dErr != nil {
						return dErr
					}
					var descs []nodeDoc
					for descCur.Next(txCtx) {
						var d nodeDoc
						if err := descCur.Decode(&d); err != nil {
							_ = descCur.Close(txCtx) // best-effort release after read completes or aborts
							return err
						}
						descs = append(descs, d)
					}
					_ = descCur.Close(txCtx) // best-effort release after read completes or aborts
					for _, d := range descs {
						pos := slices.Index(d.AncestorIDs, src.NodeID)
						if pos < 0 {
							continue
						}
						newDescAnc := make([]string, 0, len(dstAnc)+len(d.AncestorIDs)-pos)
						newDescAnc = append(newDescAnc, dstAnc...)
						newDescAnc = append(newDescAnc, d.AncestorIDs[pos:]...)
						if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": d.NodeID}, bson.M{
							"$set": bson.M{"ancestorIds": newDescAnc, "updatedAt": in.Now},
						}); err != nil {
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
				out.MovedCount++

			case api.SyncOpDelete:
				target, found, err := s.resolvePathToParent(txCtx, in.SpaceID, op.Path)
				if err != nil {
					return err
				}
				if !found {
					continue
				}
				batchID, _ := spaces.NewID(time.UnixMilli(in.Now))
				if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": target.NodeID}, bson.M{
					"$set": bson.M{
						"active":           false,
						"deletedAt":        in.Now,
						"deletedBy":        in.AccountID,
						"deleteBatchId":    batchID,
						"originalParentId": target.ParentID,
						"originalPath":     strings.Join(segs, "/"),
						"updatedBy":        in.AccountID,
						"updatedAt":        in.Now,
					},
				}); err != nil {
					return err
				}
				if target.Kind == api.NodeKindFolder {
					_, _ = s.nodesCol().UpdateMany(txCtx, bson.M{"spaceId": in.SpaceID, "ancestorIds": target.NodeID, "deletedAt": bson.M{"$exists": false}}, bson.M{
						"$set": bson.M{"active": false, "deletedAt": in.Now, "deletedBy": in.AccountID, "deleteBatchId": batchID, "updatedBy": in.AccountID, "updatedAt": in.Now},
					})
				}
				changes = append(changes, revisionChangeDoc{
					Op:          "delete",
					NodeID:      target.NodeID,
					Kind:        target.Kind,
					Path:        strings.Join(segs, "/"),
					ParentID:    target.ParentID,
					OldBlobHash: target.BlobHash,
				})
				out.DeletedCount++
			}
		}

		if len(movedAncestors) > 0 {
			if err := s.aclLifecycle.SyncNodeAncestors(txCtx, in.SpaceID, movedAncestors, in.Now); err != nil {
				return err
			}
		}
		summary := strings.TrimSpace(in.Summary)
		if summary == "" {
			summary = "Desktop sync update"
		}
		return s.recordRevision(txCtx, in.SpaceID, revNo, in.AccountID, api.SourceDesktopSync, in.ClientID, summary, changes, in.Now)
	})
	if err != nil {
		return out, err
	}
	out.RevisionNo = revNo
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceDesktopSync)
	return out, nil
}

// RollbackSyncRevision non-destructively reverses a previous desktop sync revision into a new revision.
// Enforces fine-grained capHistoryRestore on every affected node in the revision (so folder-scoped
// sync editors can roll back their own folder batches without needing space-root privileges).
func (s *Store) RollbackSyncRevision(ctx context.Context, spaceID string, revisionNo int64, accountID string, superAdmin bool, now int64) (int64, error) {
	actor := api.Actor{AccountID: accountID, SuperAdmin: superAdmin}
	var rev revisionDoc
	if err := s.revisionsCol().FindOne(ctx, bson.M{"spaceId": spaceID, "revisionNo": revisionNo}).Decode(&rev); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 0, api.ErrNotFound
		}
		return 0, err
	}
	if len(rev.Changes) == 0 {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capHistoryRestore); err != nil {
			return 0, err
		}
	} else {
		for _, ch := range rev.Changes {
			var nd nodeDoc
			err := s.nodesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": ch.NodeID}).Decode(&nd)
			if err != nil {
				if errors.Is(err, mongo.ErrNoDocuments) {
					if _, rErr := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capHistoryRestore); rErr != nil {
						return 0, rErr
					}
					continue
				}
				return 0, err
			}
			if _, err := s.requireVisibleAndCap(ctx, spaceID, nd.NodeID, nd.AncestorIDs, actor, capHistoryRestore); err != nil {
				return 0, err
			}
		}
	}
	var newRevNo int64
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		var revErr error
		newRevNo, revErr = s.nextSpaceRevision(txCtx, spaceID, now)
		if revErr != nil {
			return revErr
		}
		var rollbackChanges []revisionChangeDoc
		// Reverse operations in reverse order.
		for i := len(rev.Changes) - 1; i >= 0; i-- {
			ch := rev.Changes[i]
			switch ch.Op {
			case "add", "mkdir":
				_, _ = s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": ch.NodeID, "deletedAt": bson.M{"$exists": false}}, bson.M{
					"$set": bson.M{"active": false, "deletedAt": now, "deletedBy": accountID, "originalParentId": ch.ParentID, "originalPath": ch.Path, "updatedAt": now},
				})
				rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "delete", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, ParentID: ch.ParentID})
			case "modify":
				if ch.OldBlobHash != "" {
					var cur nodeDoc
					if s.nodesCol().FindOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": ch.NodeID}).Decode(&cur) == nil {
						nextVer := cur.CurrentVersionNo + 1
						verID, _ := spaces.NewID(time.UnixMilli(now))
						_, _ = s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": ch.NodeID}, bson.M{
							"$set": bson.M{"currentVersionNo": nextVer, "blobHash": ch.OldBlobHash, "etag": ch.OldBlobHash, "updatedBy": accountID, "updatedAt": now},
						})
						_, _ = s.versionsCol().InsertOne(txCtx, versionDoc{
							VersionID: verID, SpaceID: spaceID, NodeID: ch.NodeID, VersionNo: nextVer, RevisionNo: newRevNo,
							BlobHash: ch.OldBlobHash, SizeBytes: cur.SizeBytes, MIMEType: cur.MIMEType,
							ActorAccountID: accountID, Source: api.SourceRestore, ChangeNote: "Rollback sync revision", CreatedAt: now,
						})
						rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "modify", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, VersionNo: nextVer, OldBlobHash: cur.BlobHash, NewBlobHash: ch.OldBlobHash})
					}
				}
			case "delete":
				_, _ = s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": ch.NodeID, "deletedAt": bson.M{"$exists": true}}, bson.M{
					"$set":   bson.M{"active": true, "updatedBy": accountID, "updatedAt": now},
					"$unset": bson.M{"deletedAt": "", "deletedBy": "", "deleteBatchId": "", "originalParentId": "", "originalPath": ""},
				})
				rollbackChanges = append(rollbackChanges, revisionChangeDoc{Op: "restore", NodeID: ch.NodeID, Kind: ch.Kind, Path: ch.Path, ParentID: ch.ParentID, NewBlobHash: ch.OldBlobHash})
			}
		}
		return s.recordRevision(txCtx, spaceID, newRevNo, accountID, api.SourceRestore, "", "Rollback revision "+formatInt64(revisionNo), rollbackChanges, now)
	})
	if err != nil {
		return 0, err
	}
	s.publishSpaceUpdated(ctx, spaceID, newRevNo, api.SourceRestore)
	return newRevNo, nil
}
