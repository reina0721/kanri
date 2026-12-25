package store

import (
	"archive/zip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

func dedupeNonEmptyIDs(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, id := range raw {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func (s *Store) checkLocksBatch(ctx context.Context, spaceID string, nodeIDs []string, accountID string) error {
	if s.locks == nil || len(nodeIDs) == 0 {
		return nil
	}
	if batch, ok := s.locks.(batchLocksChecker); ok {
		results, err := batch.CheckWriteAllowedBatch(ctx, spaceID, nodeIDs, accountID)
		if err != nil {
			return err
		}
		for _, id := range nodeIDs {
			if r, exists := results[id]; exists && !r.Allowed {
				return api.ErrNodeLocked
			}
		}
		return nil
	}
	for _, id := range nodeIDs {
		r, err := s.locks.CheckWriteAllowed(ctx, spaceID, id, accountID)
		if err != nil {
			return err
		}
		if !r.Allowed {
			return api.ErrNodeLocked
		}
	}
	return nil
}

func (s *Store) BatchMoveNodes(ctx context.Context, in api.BatchMoveInput) (api.BatchOpResult, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.BatchOpResult{}, api.ErrForbidden
	}
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	targetPID := strings.TrimSpace(in.TargetParentID)
	if in.MoveToRoot {
		targetPID = ""
	}
	destPID, destAnc, destPath, err := s.resolveParentForCreate(ctx, in.SpaceID, targetPID, in.Actor)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.BatchOpResult{}, err
	}
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.In("nodeId", ids...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	if len(docs) != len(ids) {
		return api.BatchOpResult{}, api.ErrNotFound
	}
	targets := make([]ACLNodeTarget, 0, len(docs))
	fileIDs := make([]string, 0, len(docs))
	for _, d := range docs {
		if d.NodeID == destPID || slices.Contains(destAnc, d.NodeID) {
			return api.BatchOpResult{}, api.ErrMoveIntoSelf
		}
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
		if d.Kind == api.NodeKindFile {
			fileIDs = append(fileIDs, d.NodeID)
		}
	}
	decisions, err := s.acl.EvaluateBatch(ctx, in.SpaceID, in.Actor.AccountID, in.Actor.SuperAdmin, targets)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	for _, d := range docs {
		dec := decisions[d.NodeID]
		if (!hasCap(dec, capBrowse) && !dec.TraverseOnly) || !hasCap(dec, capRenameMove) {
			return api.BatchOpResult{}, api.ErrForbidden
		}
		if err := s.checkRetention(ctx, in.SpaceID, d.NodeID, d.AncestorIDs, d.OwnerAccountID, d.CreatedAt, "move", in.Actor.SuperAdmin); err != nil {
			return api.BatchOpResult{}, err
		}
	}
	if err := s.checkLocksBatch(ctx, in.SpaceID, fileIDs, in.Actor.AccountID); err != nil {
		return api.BatchOpResult{}, err
	}

	var revNo int64
	movedAncestors := make(map[string][]string, len(docs))
	changes := make([]revisionChangeDoc, 0, len(docs))
	movedIDs := make([]string, 0, len(docs))
	spaceTx := func(txCtx context.Context, txStore datastore.Store) error {
		nodesCol := txStore.Collection(colNodes)
		changes = changes[:0]
		movedIDs = movedIDs[:0]
		for k := range movedAncestors {
			delete(movedAncestors, k)
		}
		// rtt-guard:bounded atomic batch move bounded by cfg.BatchMaxItems
		for _, d := range docs {
			if d.ParentID == destPID {
				continue
			}
			oldPath := s.buildNodePath(txCtx, in.SpaceID, d)
			newPath := joinPath(destPath, d.Name)
			var updated nodeDoc
			found, uErr := nodesCol.FindOneAndUpdate(txCtx,
				datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", d.NodeID), datastore.Exists("deletedAt", false)),
				datastore.NewUpdate().
					Set("parentId", destPID).
					Set("ancestorIds", destAnc).
					Set("updatedBy", in.Actor.AccountID).
					Set("updatedAt", in.Now),
				&updated,
				datastore.WithReturnAfter(true),
			)
			if errors.Is(uErr, datastore.ErrDuplicateKey) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: newPath}
			}
			if uErr != nil {
				return uErr
			}
			if !found {
				return api.ErrNotFound
			}
			movedAncestors[d.NodeID] = slices.Clone(destAnc)
			movedIDs = append(movedIDs, d.NodeID)
			if d.Kind == api.NodeKindFolder {
				descendants, dErr := datastore.FindAll[nodeDoc](txCtx, nodesCol,
					datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.ArrayContains("ancestorIds", d.NodeID)),
					datastore.WithPrimaryRead(),
				)
				if dErr != nil {
					return dErr
				}
				// rtt-guard:bounded per-descendant ancestor path rewrite on batch folder move
				for _, desc := range descendants {
					idx := slices.Index(desc.AncestorIDs, d.NodeID)
					if idx < 0 {
						continue
					}
					rebuilt := append(slices.Clone(destAnc), desc.AncestorIDs[idx:]...)
					if _, e := nodesCol.UpdateOne(txCtx,
						datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", desc.NodeID)),
						datastore.NewUpdate().Set("ancestorIds", rebuilt).Set("updatedAt", in.Now),
					); e != nil {
						return e
					}
					movedAncestors[desc.NodeID] = rebuilt
				}
			}
			changes = append(changes, revisionChangeDoc{
				Op:          "move",
				NodeID:      d.NodeID,
				Kind:        d.Kind,
				Path:        newPath,
				OldPath:     oldPath,
				ParentID:    destPID,
				OldParentID: d.ParentID,
				VersionNo:   d.CurrentVersionNo,
				NewBlobHash: d.BlobHash,
				SizeBytes:   d.SizeBytes,
			})
		}
		if len(changes) == 0 {
			return nil
		}
		var rErr error
		revNo, rErr = s.nextSpaceRevision(txCtx, txStore, in.SpaceID, in.Now)
		if rErr != nil {
			return rErr
		}
		return s.recordRevision(txCtx, txStore, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", fmt.Sprintf("Batch move %d items", len(changes)), changes, in.Now)
	}
	err = s.withACLLifecycle(ctx, spaceTx, func(hookCtx context.Context) error {
		if len(movedAncestors) == 0 {
			return nil
		}
		return s.aclLifecycle.SyncNodeAncestors(hookCtx, in.SpaceID, movedAncestors, in.Now)
	}, nil)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	if revNo > 0 {
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, "")
		for _, id := range movedIDs {
			s.emitDomainEvent(ctx, "node.moved", in.SpaceID, id, in.Actor.AccountID, map[string]any{"batch": true})
		}
	}
	return api.BatchOpResult{
		SpaceID:    in.SpaceID,
		RevisionNo: revNo,
		Processed:  len(movedIDs),
		NodeIDs:    movedIDs,
	}, nil
}

func (s *Store) BatchCopyNodes(ctx context.Context, in api.BatchCopyInput) (api.BatchOpResult, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.BatchOpResult{}, api.ErrForbidden
	}
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	destPID, destAnc, destPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.TargetParentID, in.Actor)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	if s.policyEval != nil && !in.Actor.SuperAdmin {
		if pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, in.SpaceID, destPID, destAnc); pErr == nil && pol.ApprovalRequired {
			pDec, _ := s.evalNode(ctx, in.SpaceID, destPID, destAnc, in.Actor) // Check directory manage_acl override.
			if !hasCap(pDec, capManageACL) {
				return api.BatchOpResult{}, api.ErrApprovalRequired
			}
		}
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.BatchOpResult{}, err
	}
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.In("nodeId", ids...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	if len(docs) != len(ids) {
		return api.BatchOpResult{}, api.ErrNotFound
	}
	targets := make([]ACLNodeTarget, 0, len(docs))
	var totalBytes int64
	for _, d := range docs {
		if d.Kind != api.NodeKindFile {
			return api.BatchOpResult{}, api.ErrNotAFile
		}
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
		totalBytes += max(d.SizeBytes, 0)
	}
	decisions, err := s.acl.EvaluateBatch(ctx, in.SpaceID, in.Actor.AccountID, in.Actor.SuperAdmin, targets)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	for _, d := range docs {
		if !hasCap(decisions[d.NodeID], capPreview) {
			return api.BatchOpResult{}, api.ErrForbidden
		}
	}
	if err := s.checkSpaceQuota(ctx, sp, totalBytes); err != nil {
		return api.BatchOpResult{}, err
	}

	var revNo int64
	createdIDs := make([]string, 0, len(docs))
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		createdIDs = createdIDs[:0]
		changes := make([]revisionChangeDoc, 0, len(docs))
		var revErr error
		revNo, revErr = s.advanceSpaceRevisionAndUsage(txCtx, st, in.SpaceID, in.Now, totalBytes, 0, 0)
		if revErr != nil {
			return revErr
		}
		for _, src := range docs {
			newName := src.Name
			if src.ParentID == destPID {
				ext := path.Ext(src.Name)
				base := strings.TrimSuffix(src.Name, ext)
				newName = base + " (copy)" + ext
			}
			dispName, normName, ok := spaces.ValidateNodeName(newName)
			if !ok {
				return api.ErrInvalidName
			}
			nid, nErr := spaces.NewID(time.UnixMilli(in.Now))
			if nErr != nil {
				return nErr
			}
			vid, vErr := spaces.NewID(time.UnixMilli(in.Now))
			if vErr != nil {
				return vErr
			}
			nd := nodeDoc{
				NodeID:           nid,
				SpaceID:          in.SpaceID,
				ParentID:         destPID,
				AncestorIDs:      destAnc,
				Name:             dispName,
				NormalizedName:   normName,
				Kind:             api.NodeKindFile,
				Active:           true,
				CurrentVersionNo: 1,
				BlobHash:         src.BlobHash,
				SizeBytes:        src.SizeBytes,
				MIMEType:         src.MIMEType,
				PreviewKind:      src.PreviewKind,
				ETag:             src.BlobHash,
				Tags:             slices.Clone(src.Tags),
				OwnerAccountID:   in.Actor.AccountID,
				LifecycleStatus:  api.LifecycleDraft,
				CustomProperties: src.CustomProperties,
				CreatedBy:        in.Actor.AccountID,
				CreatedAt:        in.Now,
				UpdatedBy:        in.Actor.AccountID,
				UpdatedAt:        in.Now,
			}
			// rtt-guard:bounded atomic batch copy bounded by cfg.BatchMaxItems
			if iErr := st.Collection(colNodes).Insert(txCtx, nd); iErr != nil {
				if errors.Is(iErr, datastore.ErrDuplicateKey) {
					return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(destPath, dispName)}
				}
				return iErr
			}
			// rtt-guard:bounded atomic batch copy initial version insert bounded by cfg.BatchMaxItems
			if vInsErr := st.Collection(colVersions).Insert(txCtx, versionDoc{
				VersionID:      vid,
				SpaceID:        in.SpaceID,
				NodeID:         nid,
				VersionNo:      1,
				RevisionNo:     revNo,
				BlobHash:       src.BlobHash,
				SizeBytes:      src.SizeBytes,
				MIMEType:       src.MIMEType,
				ActorAccountID: in.Actor.AccountID,
				Source:         api.SourceWebOrganize,
				ChangeNote:     "Batch copy from " + src.Name,
				CreatedAt:      in.Now,
			}); vInsErr != nil {
				return vInsErr
			}
			createdIDs = append(createdIDs, nid)
			changes = append(changes, revisionChangeDoc{
				Op:          "add",
				NodeID:      nid,
				Kind:        api.NodeKindFile,
				Path:        joinPath(destPath, dispName),
				ParentID:    destPID,
				VersionNo:   1,
				NewBlobHash: src.BlobHash,
				SizeBytes:   src.SizeBytes,
			})
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", fmt.Sprintf("Batch copy %d files", len(changes)), changes, in.Now)
	})
	if err != nil {
		return api.BatchOpResult{}, err
	}
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, "")
	for _, nid := range createdIDs {
		s.emitDomainEvent(ctx, "node.created", in.SpaceID, nid, in.Actor.AccountID, map[string]any{"batch": true})
	}
	return api.BatchOpResult{
		SpaceID:    in.SpaceID,
		RevisionNo: revNo,
		Processed:  len(createdIDs),
		NodeIDs:    createdIDs,
	}, nil
}

func (s *Store) BatchDeleteNodes(ctx context.Context, in api.BatchNodeIDsInput) (api.BatchOpResult, error) {
	if !in.Actor.ScopeAllowed("files:delete") {
		return api.BatchOpResult{}, api.ErrForbidden
	}
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	st, err := s.store()
	if err != nil {
		return api.BatchOpResult{}, err
	}
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.In("nodeId", ids...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	docByID := make(map[string]nodeDoc, len(docs))
	for _, d := range docs {
		docByID[d.NodeID] = d
	}
	failures := make([]api.BatchItemFailure, 0)
	var firstErr error
	recordFailure := func(nodeID string, fErr error) {
		if firstErr == nil {
			firstErr = fErr
		}
		failures = append(failures, api.BatchItemFailure{
			NodeID: nodeID,
			Code:   errorCodeForBatch(fErr),
			Reason: fErr.Error(),
		})
	}
	for _, id := range ids {
		if _, ok := docByID[id]; !ok {
			recordFailure(id, api.ErrNotFound)
		}
	}
	// Deduplicate nested targets: skip any node whose ancestor is already in the target batch
	// so folder + child in the same batch never double-count logicalUsedBytes/trashUsedBytes.
	rootDocs := make([]nodeDoc, 0, len(docs))
	for _, d := range docs {
		coveredByAncestor := false
		for _, ancID := range d.AncestorIDs {
			if _, ok := docByID[ancID]; ok {
				coveredByAncestor = true
				break
			}
		}
		if !coveredByAncestor {
			rootDocs = append(rootDocs, d)
		}
	}
	targets := make([]ACLNodeTarget, 0, len(rootDocs))
	for _, d := range rootDocs {
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	decisions, err := s.acl.EvaluateBatch(ctx, in.SpaceID, in.Actor.AccountID, in.Actor.SuperAdmin, targets)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	for _, d := range rootDocs {
		dec := decisions[d.NodeID]
		if (!hasCap(dec, capBrowse) && !dec.TraverseOnly) || !hasCap(dec, capDelete) {
			recordFailure(d.NodeID, api.ErrForbidden)
			continue
		}
		if rErr := s.checkRetention(ctx, in.SpaceID, d.NodeID, d.AncestorIDs, d.OwnerAccountID, d.CreatedAt, "delete", in.Actor.SuperAdmin); rErr != nil {
			recordFailure(d.NodeID, rErr)
			continue
		}
		if lErr := s.checkLocksBatch(ctx, in.SpaceID, []string{d.NodeID}, in.Actor.AccountID); lErr != nil {
			recordFailure(d.NodeID, lErr)
			continue
		}
		if d.Kind == api.NodeKindFolder {
			if subErr := s.validateFolderDescendantsForDelete(ctx, st, in.SpaceID, d, in.Actor, false); subErr != nil {
				recordFailure(d.NodeID, subErr)
				continue
			}
		}
	}
	if len(failures) > 0 {
		return api.BatchOpResult{
			SpaceID:  in.SpaceID,
			Failures: failures,
		}, firstErr
	}

	batchID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.BatchOpResult{}, err
	}
	var revNo int64
	deletedRootIDs := make([]string, 0, len(rootDocs))
	allDeletedIDs := make([]string, 0, len(rootDocs))
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		nodesCol := st.Collection(colNodes)
		changes := make([]revisionChangeDoc, 0, len(rootDocs))
		deletedRootIDs = deletedRootIDs[:0]
		allDeletedIDs = allDeletedIDs[:0]
		var totalDeletedBytes int64
		// rtt-guard:bounded atomic batch soft-delete bounded by cfg.BatchMaxItems
		for _, d := range rootDocs {
			oldPath := s.buildNodePath(txCtx, in.SpaceID, d)
			matched, uErr := nodesCol.UpdateOne(txCtx,
				datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", d.NodeID), datastore.Exists("deletedAt", false)),
				datastore.NewUpdate().
					Set("active", false).
					Inc("shareEpoch", int64(1)).
					Set("deletedAt", in.Now).
					Set("deletedBy", in.Actor.AccountID).
					Set("deleteBatchId", batchID).
					Set("originalParentId", d.ParentID).
					Set("originalPath", oldPath).
					Set("updatedBy", in.Actor.AccountID).
					Set("updatedAt", in.Now),
			)
			if uErr != nil {
				return uErr
			}
			if matched == 0 {
				continue
			}
			deletedRootIDs = append(deletedRootIDs, d.NodeID)
			allDeletedIDs = append(allDeletedIDs, d.NodeID)
			if d.Kind == api.NodeKindFile {
				totalDeletedBytes += max(d.SizeBytes, 0)
			} else {
				descendants, dErr := datastore.FindAll[nodeDoc](txCtx, nodesCol,
					datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.ArrayContains("ancestorIds", d.NodeID), datastore.Exists("deletedAt", false)),
					datastore.WithPrimaryRead(),
				)
				if dErr != nil {
					return dErr
				}
				// rtt-guard:bounded per-descendant soft-delete preserves each node's originalParentId
				for _, desc := range descendants {
					dMatched, mErr := nodesCol.UpdateOne(txCtx,
						datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", desc.NodeID), datastore.Exists("deletedAt", false)),
						datastore.NewUpdate().
							Set("active", false).
							Inc("shareEpoch", int64(1)).
							Set("deletedAt", in.Now).
							Set("deletedBy", in.Actor.AccountID).
							Set("deleteBatchId", batchID).
							Set("originalParentId", desc.ParentID).
							Set("updatedBy", in.Actor.AccountID).
							Set("updatedAt", in.Now),
					)
					if mErr != nil {
						return mErr
					}
					if dMatched > 0 {
						allDeletedIDs = append(allDeletedIDs, desc.NodeID)
						if desc.Kind == api.NodeKindFile {
							totalDeletedBytes += max(desc.SizeBytes, 0)
						}
					}
				}
			}
			changes = append(changes, revisionChangeDoc{
				Op:          "delete",
				NodeID:      d.NodeID,
				Kind:        d.Kind,
				Path:        oldPath,
				ParentID:    d.ParentID,
				OldBlobHash: d.BlobHash,
			})
		}
		if len(changes) == 0 {
			return nil
		}
		if err := s.adjustSpaceUsageTx(txCtx, st, in.SpaceID, -totalDeletedBytes, totalDeletedBytes, 0); err != nil {
			return err
		}
		var rErr error
		revNo, rErr = s.nextSpaceRevision(txCtx, st, in.SpaceID, in.Now)
		if rErr != nil {
			return rErr
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", fmt.Sprintf("Batch delete %d items", len(changes)), changes, in.Now)
	})
	if err != nil {
		return api.BatchOpResult{}, err
	}
	s.cleanupNodeLinks(ctx, in.SpaceID, allDeletedIDs)
	if revNo > 0 {
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, "")
	}
	for _, id := range allDeletedIDs {
		s.invalidateNodeName(in.SpaceID, id)
		s.emitDomainEvent(ctx, "node.deleted", in.SpaceID, id, in.Actor.AccountID, map[string]any{"batch": true})
	}
	return api.BatchOpResult{
		SpaceID:    in.SpaceID,
		RevisionNo: revNo,
		Processed:  len(deletedRootIDs),
		NodeIDs:    deletedRootIDs,
	}, nil
}

func (s *Store) BatchUpdateTags(ctx context.Context, in api.BatchTagsInput) (api.BatchOpResult, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.BatchOpResult{}, api.ErrForbidden
	}
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	st, err := s.store()
	if err != nil {
		return api.BatchOpResult{}, err
	}
	docs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.In("nodeId", ids...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	if len(docs) != len(ids) {
		return api.BatchOpResult{}, api.ErrNotFound
	}
	targets := make([]ACLNodeTarget, 0, len(docs))
	for _, d := range docs {
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	decisions, err := s.acl.EvaluateBatch(ctx, in.SpaceID, in.Actor.AccountID, in.Actor.SuperAdmin, targets)
	if err != nil {
		return api.BatchOpResult{}, err
	}
	for _, d := range docs {
		dec := decisions[d.NodeID]
		if !hasCap(dec, capEdit) {
			return api.BatchOpResult{}, api.ErrForbidden
		}
	}
	addNorm := spaces.NormalizeTags(in.AddTags)
	delNorm := spaces.NormalizeTags(in.DelTags)
	setNorm := spaces.NormalizeTags(in.SetTags)

	updatedIDs := make([]string, 0, len(docs))
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		updatedIDs = updatedIDs[:0]
		nodesCol := st.Collection(colNodes)
		for _, d := range docs {
			var next []string
			if in.HasSet {
				next = slices.Clone(setNorm)
			} else {
				next = slices.Clone(d.Tags)
				for _, a := range addNorm {
					if !slices.Contains(next, a) {
						next = append(next, a)
					}
				}
				if len(delNorm) > 0 {
					filtered := make([]string, 0, len(next))
					for _, cur := range next {
						if !slices.Contains(delNorm, cur) {
							filtered = append(filtered, cur)
						}
					}
					next = filtered
				}
				next = spaces.NormalizeTags(next)
			}
			// rtt-guard:bounded batch tag update bounded by cfg.BatchMaxItems
			if _, uErr := nodesCol.UpdateOne(txCtx,
				datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", d.NodeID), datastore.Exists("deletedAt", false)),
				datastore.NewUpdate().Set("tags", next).Set("updatedBy", in.Actor.AccountID).Set("updatedAt", in.Now),
			); uErr != nil {
				return uErr
			}
			updatedIDs = append(updatedIDs, d.NodeID)
		}
		return nil
	})
	if err != nil {
		return api.BatchOpResult{}, err
	}
	for _, id := range updatedIDs {
		s.emitDomainEvent(ctx, "node.updated", in.SpaceID, id, in.Actor.AccountID, map[string]any{"batchTags": true})
	}
	return api.BatchOpResult{
		SpaceID:   in.SpaceID,
		Processed: len(updatedIDs),
		NodeIDs:   updatedIDs,
	}, nil
}

func (s *Store) BatchRestoreTrash(ctx context.Context, in api.BatchNodeIDsInput) (api.BatchOpResult, error) {
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	restored := make([]string, 0, len(ids))
	failures := make([]api.BatchItemFailure, 0)
	for _, id := range ids {
		n, err := s.RestoreTrashNode(ctx, in.SpaceID, id, "", "", in.Actor, in.Now)
		if err != nil {
			failures = append(failures, api.BatchItemFailure{NodeID: id, Code: errorCodeForBatch(err), Reason: err.Error()})
			continue
		}
		restored = append(restored, n.NodeID)
	}
	return api.BatchOpResult{
		SpaceID:   in.SpaceID,
		Processed: len(restored),
		NodeIDs:   restored,
		Failures:  failures,
	}, nil
}

func (s *Store) BatchPurgeTrash(ctx context.Context, in api.BatchNodeIDsInput) (api.BatchOpResult, error) {
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if len(ids) == 0 {
		return api.BatchOpResult{}, api.ErrInvalidInput
	}
	if len(ids) > cfg.BatchMaxItems {
		return api.BatchOpResult{}, api.ErrBatchLimitExceeded
	}
	purged := make([]string, 0, len(ids))
	failures := make([]api.BatchItemFailure, 0)
	for _, id := range ids {
		if err := s.PurgeTrashNode(ctx, in.SpaceID, id, in.Actor, in.Now); err != nil {
			failures = append(failures, api.BatchItemFailure{NodeID: id, Code: errorCodeForBatch(err), Reason: err.Error()})
			continue
		}
		purged = append(purged, id)
	}
	return api.BatchOpResult{
		SpaceID:   in.SpaceID,
		Processed: len(purged),
		NodeIDs:   purged,
		Failures:  failures,
	}, nil
}

func errorCodeForBatch(err error) string {
	switch {
	case errors.Is(err, api.ErrLegalHoldActive):
		return "spaces.legal_hold_active"
	case errors.Is(err, api.ErrWORMProtected):
		return "spaces.worm_protected"
	case errors.Is(err, api.ErrForbidden):
		return "spaces.forbidden"
	case errors.Is(err, api.ErrNotFound):
		return "spaces.not_found"
	case errors.Is(err, api.ErrConflict):
		return "spaces.conflict"
	case errors.Is(err, api.ErrNodeLocked):
		return "spaces.node_locked"
	default:
		return "spaces.unavailable"
	}
}

// --- Permission-Aware Streaming ZIP Archive Downloads ---

type zipTokenClaims struct {
	SpaceID     string
	NodeIDs     []string
	AccountID   string
	SuperAdmin  bool
	SessionID   string
	Watermark   string
	ArchiveName string
	ExpiresAt   int64
}

type zipTokenWire struct {
	SpaceID     string   `json:"sid"`
	NodeIDs     []string `json:"nids"`
	AccountID   string   `json:"aid"`
	SuperAdmin  bool     `json:"sa,omitempty"`
	SessionID   string   `json:"ses,omitempty"`
	Watermark   string   `json:"wm,omitempty"`
	ArchiveName string   `json:"name"`
	ExpiresAt   int64    `json:"exp"`
}

func (s *Store) ensureZipKey() []byte {
	s.zipKeyOnce.Do(func() {
		if deriver, ok := s.blobGrants.(interface{ DeriveSigningKey(string) ([]byte, bool) }); ok {
			if derived, valid := deriver.DeriveSigningKey("spaces:zip-archive-token:v1"); valid && len(derived) >= 16 {
				s.zipHMACKey = derived
				return
			}
		}
		key := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			sum := sha256.Sum256([]byte("kanri-zip-ephemeral-fallback"))
			copy(key, sum[:])
		}
		s.zipHMACKey = key
	})
	return s.zipHMACKey
}

func (s *Store) signZipToken(claims zipTokenClaims) (string, error) {
	wire := zipTokenWire{
		SpaceID:     claims.SpaceID,
		NodeIDs:     claims.NodeIDs,
		AccountID:   claims.AccountID,
		SuperAdmin:  claims.SuperAdmin,
		SessionID:   claims.SessionID,
		Watermark:   claims.Watermark,
		ArchiveName: claims.ArchiveName,
		ExpiresAt:   claims.ExpiresAt,
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, s.ensureZipKey())
	_, _ = mac.Write([]byte(payload)) // hash.Hash.Write never fails.
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig, nil
}

func (s *Store) verifyZipToken(token, expectedSpaceID string, now int64) (zipTokenClaims, error) {
	payload, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || payload == "" || sig == "" {
		return zipTokenClaims{}, api.ErrInvalidZipToken
	}
	mac := hmac.New(sha256.New, s.ensureZipKey())
	_, _ = mac.Write([]byte(payload)) // hash.Hash.Write never fails.
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return zipTokenClaims{}, api.ErrInvalidZipToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return zipTokenClaims{}, api.ErrInvalidZipToken
	}
	var wire zipTokenWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return zipTokenClaims{}, api.ErrInvalidZipToken
	}
	if wire.SpaceID != expectedSpaceID || wire.ExpiresAt < now || len(wire.NodeIDs) == 0 {
		return zipTokenClaims{}, api.ErrInvalidZipToken
	}
	return zipTokenClaims{
		SpaceID:     wire.SpaceID,
		NodeIDs:     wire.NodeIDs,
		AccountID:   wire.AccountID,
		SuperAdmin:  wire.SuperAdmin,
		SessionID:   wire.SessionID,
		Watermark:   wire.Watermark,
		ArchiveName: wire.ArchiveName,
		ExpiresAt:   wire.ExpiresAt,
	}, nil
}

type zipFileEntry struct {
	node    nodeDoc
	relPath string
}

type zipPlan struct {
	files                 []zipFileEntry
	skipped               []string
	totalBytes            int64
	disabledBySensitivity int
	stepUpBlocked         int
	forceWatermark        bool
}

func sanitizeZipRelPath(raw string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	clean = path.Clean("/" + clean)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || strings.HasPrefix(clean, "..") {
		return "file"
	}
	return clean
}

func dedupeZipPath(seen map[string]int, candidate string) string {
	low := strings.ToLower(candidate)
	cnt := seen[low]
	seen[low] = cnt + 1
	if cnt == 0 {
		return candidate
	}
	ext := path.Ext(candidate)
	base := strings.TrimSuffix(candidate, ext)
	return fmt.Sprintf("%s (%d)%s", base, cnt, ext)
}

func (s *Store) expandNodesForZip(ctx context.Context, spaceID string, nodeIDs []string, actor api.Actor, clientIP string, maxFiles int, maxBytes int64) (zipPlan, error) {
	st, err := s.store()
	if err != nil {
		return zipPlan{}, err
	}
	roots, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return zipPlan{}, err
	}
	if len(roots) == 0 {
		return zipPlan{}, api.ErrNotFound
	}
	allMap := make(map[string]nodeDoc, len(roots)*4)
	folderIDs := make([]string, 0)
	for _, r := range roots {
		allMap[r.NodeID] = r
		if r.Kind == api.NodeKindFolder {
			folderIDs = append(folderIDs, r.NodeID)
		}
	}
	if len(folderIDs) > 0 {
		for _, fid := range folderIDs {
			desc, dErr := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
				datastore.And(datastore.Eq("spaceId", spaceID), datastore.ArrayContains("ancestorIds", fid), datastore.Exists("deletedAt", false)),
				datastore.WithLimit(int64(maxFiles*2)),
				datastore.WithPrimaryRead(),
			)
			if dErr != nil {
				return zipPlan{}, dErr
			}
			for _, d := range desc {
				allMap[d.NodeID] = d
			}
		}
	}

	nameByID := make(map[string]string, len(allMap))
	fileNodes := make([]nodeDoc, 0, len(allMap))
	targets := make([]ACLNodeTarget, 0, len(allMap))
	for _, d := range allMap {
		nameByID[d.NodeID] = d.Name
		if d.Kind == api.NodeKindFile {
			fileNodes = append(fileNodes, d)
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
		}
	}
	decisions := make(map[string]ACLDecision, len(fileNodes))
	if len(targets) > 0 {
		m, eErr := s.acl.EvaluateBatch(ctx, spaceID, actor.AccountID, actor.SuperAdmin, targets)
		if eErr != nil {
			return zipPlan{}, eErr
		}
		decisions = m
	}

	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return zipPlan{}, err
	}
	sensMap, err := s.resolveNodesSensitivityBatch(ctx, sp, fileNodes)
	if err != nil {
		return zipPlan{}, err
	}

	rootSet := make(map[string]struct{}, len(roots))
	for _, r := range roots {
		rootSet[r.NodeID] = struct{}{}
	}
	seenPaths := make(map[string]int, len(fileNodes))
	plan := zipPlan{}
	for _, f := range fileNodes {
		// Build relative path starting from whichever selected root contains this file.
		var relParts []string
		startIdx := -1
		for i, anc := range f.AncestorIDs {
			if _, isRoot := rootSet[anc]; isRoot {
				startIdx = i
				break
			}
		}
		if startIdx >= 0 {
			for i := startIdx; i < len(f.AncestorIDs); i++ {
				if nm := nameByID[f.AncestorIDs[i]]; nm != "" {
					relParts = append(relParts, nm)
				}
			}
		}
		relParts = append(relParts, f.Name)
		relPath := sanitizeZipRelPath(strings.Join(relParts, "/"))

		dec := decisions[f.NodeID]
		if !hasCap(dec, capBrowse) || !hasCap(dec, capDownload) {
			plan.skipped = append(plan.skipped, relPath+" (no download permission)")
			continue
		}
		var effPolicy EffectiveNodePolicy
		if s.policyEval != nil {
			if p, pErr := s.policyEval.EffectiveNodePolicy(ctx, spaceID, f.NodeID, f.AncestorIDs); pErr == nil {
				effPolicy = p
			}
		}
		dlActor := actor
		if clientIP != "" {
			dlActor.ClientIP = clientIP
		}
		sensPol := sensMap[f.NodeID]
		if dErr := s.checkDownloadPolicyWithSensitivity(ctx, f, dlActor, effPolicy, sensPol); dErr != nil {
			if errors.Is(dErr, api.ErrSensitivityDownloadDisabled) {
				plan.disabledBySensitivity++
				plan.skipped = append(plan.skipped, relPath+" (download disabled by sensitivity label)")
			} else if errors.Is(dErr, api.ErrStepUpRequired) {
				plan.stepUpBlocked++
				plan.skipped = append(plan.skipped, relPath+" (step-up 2FA required)")
			} else {
				plan.skipped = append(plan.skipped, relPath+" (blocked by DLP/step-up policy)")
			}
			continue
		}
		if sensPol.ForceWatermark {
			plan.forceWatermark = true
		}
		if len(plan.files) >= maxFiles || (maxBytes > 0 && plan.totalBytes+f.SizeBytes > maxBytes) {
			return zipPlan{}, api.ErrZipLimitExceeded
		}
		plan.files = append(plan.files, zipFileEntry{
			node:    f,
			relPath: dedupeZipPath(seenPaths, relPath),
		})
		plan.totalBytes += max(f.SizeBytes, 0)
	}
	return plan, nil
}

func (s *Store) CreateZipArchiveSession(ctx context.Context, in api.CreateZipSessionInput) (api.ZipArchiveSession, error) {
	if !in.Actor.ScopeAllowed("files:download") {
		return api.ZipArchiveSession{}, api.ErrForbidden
	}
	ids := dedupeNonEmptyIDs(in.NodeIDs)
	if len(ids) == 0 {
		return api.ZipArchiveSession{}, api.ErrInvalidInput
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.ZipArchiveSession{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	plan, err := s.expandNodesForZip(ctx, in.SpaceID, ids, in.Actor, in.Actor.ClientIP, cfg.ZipMaxFiles, cfg.ZipMaxBytes)
	if err != nil {
		return api.ZipArchiveSession{}, err
	}
	if len(plan.files) == 0 && len(plan.skipped) > 0 {
		if plan.disabledBySensitivity > 0 && plan.disabledBySensitivity == len(plan.skipped) {
			return api.ZipArchiveSession{}, api.ErrSensitivityDownloadDisabled
		}
		if plan.stepUpBlocked > 0 && plan.stepUpBlocked == len(plan.skipped) {
			return api.ZipArchiveSession{}, api.ErrStepUpRequired
		}
		return api.ZipArchiveSession{}, api.ErrForbidden
	}
	archiveName := strings.TrimSpace(in.ArchiveName)
	if archiveName == "" {
		archiveName = sp.Slug + "-archive.zip"
	}
	if !strings.HasSuffix(strings.ToLower(archiveName), ".zip") {
		archiveName += ".zip"
	}
	expiresAt := in.Now + int64(s.streamGrantTTL(ctx)/time.Millisecond)
	wm := ""
	if (sp.WatermarkEnabled && sp.WatermarkOnDownload) || plan.forceWatermark {
		wm = s.watermarkText(sp, archiveName, in.Actor, plan.forceWatermark)
	}
	token, err := s.signZipToken(zipTokenClaims{
		SpaceID:     in.SpaceID,
		NodeIDs:     ids,
		AccountID:   in.Actor.AccountID,
		SuperAdmin:  in.Actor.SuperAdmin,
		SessionID:   in.Actor.SessionID,
		Watermark:   wm,
		ArchiveName: archiveName,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		return api.ZipArchiveSession{}, err
	}
	return api.ZipArchiveSession{
		SpaceID:        in.SpaceID,
		DownloadURL:    fmt.Sprintf("/api/v1/spaces/%s/archives/zip/%s", in.SpaceID, token),
		ArchiveName:    archiveName,
		EstimatedFiles: len(plan.files),
		EstimatedBytes: plan.totalBytes,
		SkippedCount:   len(plan.skipped),
		ExpiresAt:      expiresAt,
	}, nil
}

func (s *Store) streamZipEntries(ctx context.Context, sp spaceDoc, plan zipPlan, wmText string, w io.Writer) error {
	zw := zip.NewWriter(w)
	opener, hasOpener := s.blobs.(blobOpener)
	for _, entry := range plan.files {
		if ctx.Err() != nil {
			_ = zw.Close() // Flush partial zip footer on context cancellation.
			return ctx.Err()
		}
		if s.lifecycleHooks != nil && isCloudNativeSyncNode(entry.node.Kind, entry.node.Name) {
			baseDir := path.Dir(entry.relPath)
			baseName := strings.TrimSuffix(path.Base(entry.relPath), path.Ext(entry.relPath))
			exported, expErr := s.lifecycleHooks.ExportReadableFiles(ctx, entry.node.PreviewKind, entry.node.Name, sp.SpaceID, entry.node.NodeID, baseName)
			if expErr == nil && len(exported) > 0 {
				for _, ef := range exported {
					rel := ef.RelName
					if baseDir != "" && baseDir != "." {
						rel = path.Join(baseDir, ef.RelName)
					}
					ehdr := &zip.FileHeader{
						Name:     rel,
						Method:   zip.Deflate,
						Modified: time.UnixMilli(entry.node.UpdatedAt).UTC(),
					}
					efw, cerr := zw.CreateHeader(ehdr)
					if cerr != nil {
						_ = zw.Close()
						return cerr
					}
					if _, werr := efw.Write(ef.Data); werr != nil {
						_ = zw.Close()
						return werr
					}
				}
				s.trackNodeMetric(sp.SpaceID, entry.node.NodeID, 0, 1, 0)
				continue
			}
		}
		hdr := &zip.FileHeader{
			Name:     entry.relPath,
			Method:   zip.Deflate,
			Modified: time.UnixMilli(entry.node.UpdatedAt).UTC(),
		}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close() // Release zip writer on header creation error.
			return err
		}
		// Enforce download watermarking on PDF/images when space requires watermarkOnDownload.
		wroteWatermarked := false
		if wmText != "" && s.previewConv != nil && isDownloadWatermarkable(entry.node.MIMEType, entry.node.Name) {
			out, rErr := s.previewConv.Render(ctx, docpreview.RenderInput{
				SHA256:                 entry.node.BlobHash,
				Filename:               entry.node.Name,
				MIMEType:               entry.node.MIMEType,
				WatermarkText:          wmText,
				EnforceWatermarkPolicy: true,
				ForDownload:            true,
			})
			if out.Body != nil {
				if rErr == nil && out.Watermarked {
					_, copyErr := io.Copy(fw, out.Body)
					_ = out.Body.Close() // Close rendered watermark stream.
					if copyErr != nil {
						_ = zw.Close() // Release zip writer on copy failure.
						return copyErr
					}
					wroteWatermarked = true
				} else {
					_ = out.Body.Close() // Close unusable converter stream.
				}
			}
			if !wroteWatermarked && !(rErr == nil && out.UseOriginalPDF) {
				// Fail closed on required watermark error rather than leaking unwatermarked bytes.
				plan.skipped = append(plan.skipped, entry.relPath+" (watermark enforcement failed)")
				continue
			}
		}
		if !wroteWatermarked {
			if hasOpener {
				rc, _, oErr := opener.OpenBlob(ctx, entry.node.BlobHash)
				if oErr != nil {
					plan.skipped = append(plan.skipped, entry.relPath+" (blob unavailable)")
					continue
				}
				_, copyErr := io.Copy(fw, rc)
				_ = rc.Close() // Close direct blob object reader.
				if copyErr != nil {
					_ = zw.Close() // Release zip writer on stream error.
					return copyErr
				}
			} else {
				data, _, rErr := s.blobs.ReadBounded(ctx, entry.node.BlobHash, 64<<20)
				if rErr != nil {
					plan.skipped = append(plan.skipped, entry.relPath+" (blob unavailable)")
					continue
				}
				if _, wErr := fw.Write(data); wErr != nil {
					_ = zw.Close() // Release zip writer on write failure.
					return wErr
				}
			}
		}
		s.trackNodeMetric(sp.SpaceID, entry.node.NodeID, 0, 1, 0)
	}
	if len(plan.skipped) > 0 {
		if mw, err := zw.Create("_MANIFEST.txt"); err == nil {
			var b strings.Builder
			b.WriteString("Kanri Archive Manifest\n")
			b.WriteString("The following items were omitted due to permissions, DLP, or watermark policy:\n\n")
			for _, line := range plan.skipped {
				b.WriteString("- ")
				b.WriteString(line)
				b.WriteByte('\n')
			}
			_, _ = io.WriteString(mw, b.String()) // Best-effort manifest summary inside archive.
		}
	}
	return zw.Close()
}

func isDownloadWatermarkable(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	low := strings.ToLower(strings.TrimSpace(filename))
	if mt == "application/pdf" || strings.HasSuffix(low, ".pdf") {
		return true
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp":
		return true
	}
	return strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".webp")
}

func (s *Store) StreamZipArchive(ctx context.Context, spaceID, token, clientIP string, w io.Writer, onHeaders func(filename string, skipped int)) error {
	now := clock.Now(s.clock).UnixMilli()
	claims, err := s.verifyZipToken(token, spaceID, now)
	if err != nil {
		return err
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	actor := api.Actor{
		AccountID:  claims.AccountID,
		SuperAdmin: claims.SuperAdmin,
		SessionID:  claims.SessionID,
		ClientIP:   clientIP,
	}
	plan, err := s.expandNodesForZip(ctx, spaceID, claims.NodeIDs, actor, clientIP, cfg.ZipMaxFiles, cfg.ZipMaxBytes)
	if err != nil {
		return err
	}
	if len(plan.files) == 0 && len(plan.skipped) > 0 {
		if plan.disabledBySensitivity > 0 && plan.disabledBySensitivity == len(plan.skipped) {
			return api.ErrSensitivityDownloadDisabled
		}
		if plan.stepUpBlocked > 0 && plan.stepUpBlocked == len(plan.skipped) {
			return api.ErrStepUpRequired
		}
		return api.ErrForbidden
	}
	wm := claims.Watermark
	if wm == "" && plan.forceWatermark {
		wm = s.watermarkText(sp, claims.ArchiveName, actor, true)
	}
	if onHeaders != nil {
		onHeaders(claims.ArchiveName, len(plan.skipped))
	}
	return s.streamZipEntries(ctx, sp, plan, wm, w)
}

func (s *Store) StreamShareZipArchive(ctx context.Context, rawToken, password, clientIP string, actor api.Actor, w io.Writer, onHeaders func(filename string, skipped int)) error {
	now := clock.Now(s.clock).UnixMilli()
	ctx = hotcache.WithFreshReads(ctx)
	runArchive := func(sh shareDoc, root nodeDoc, sp spaceDoc, issuer api.Actor) error {
		if sh.Mode != api.ShareModePreviewAndDL {
			return api.ErrForbidden
		}
		if _, err := s.canDelegate(ctx, root, issuer, true); err != nil {
			return err
		}
		rootSens, err := s.resolveNodeSensitivity(ctx, sp, root)
		if err != nil {
			return err
		}
		if err := checkSensitivityShare(rootSens, sh.AccessScope, sh.Mode); err != nil {
			return err
		}
		if s.dlp != nil {
			res := s.dlp.CheckDownloadIP(ctx, clientIP, rootSens.AllowedCidrs)
			if !res.Allowed {
				return api.ErrDownloadIPDenied
			}
		} else if len(rootSens.AllowedCidrs) > 0 && !ipAllowedByCIDRs(clientIP, rootSens.AllowedCidrs) {
			return api.ErrDownloadIPDenied
		}
		st, err := s.store()
		if err != nil {
			return err
		}
		cfg := cfgpkg.Load(ctx, s.runtimeCfg)
		var nodes []nodeDoc
		if root.Kind == api.NodeKindFile {
			nodes = []nodeDoc{root}
		} else {
			nodes, err = datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
				datastore.And(datastore.Eq("spaceId", sh.SpaceID), datastore.ArrayContains("ancestorIds", root.NodeID), datastore.Exists("deletedAt", false)),
				datastore.WithLimit(int64(cfg.ZipMaxFiles*2)),
			)
			if err != nil {
				return err
			}
			nodes = append([]nodeDoc{root}, nodes...)
		}
		nameByID := make(map[string]string, len(nodes))
		fileNodes := make([]nodeDoc, 0, len(nodes))
		for _, n := range nodes {
			nameByID[n.NodeID] = n.Name
			if n.Kind == api.NodeKindFile {
				fileNodes = append(fileNodes, n)
			}
		}
		sensMap, err := s.resolveNodesSensitivityBatch(ctx, sp, fileNodes)
		if err != nil {
			return err
		}
		seenPaths := make(map[string]int, len(nodes))
		plan := zipPlan{forceWatermark: rootSens.ForceWatermark}
		for _, n := range fileNodes {
			var parts []string
			startIdx := slices.Index(n.AncestorIDs, root.NodeID)
			if startIdx >= 0 {
				for i := startIdx; i < len(n.AncestorIDs); i++ {
					if nm := nameByID[n.AncestorIDs[i]]; nm != "" {
						parts = append(parts, nm)
					}
				}
			}
			parts = append(parts, n.Name)
			relPath := dedupeZipPath(seenPaths, sanitizeZipRelPath(strings.Join(parts, "/")))
			if _, dErr := s.canDelegate(ctx, n, issuer, true); dErr != nil {
				plan.skipped = append(plan.skipped, relPath+" (skipped: insufficient issuer permission)")
				continue
			}
			sensPol := sensMap[n.NodeID]
			if sensPol.ForbidAnyShare || (sh.AccessScope == api.ShareScopePublic && sensPol.ForbidPublicShare) || sensPol.DisableDownload {
				plan.disabledBySensitivity++
				plan.skipped = append(plan.skipped, relPath+" (blocked by sensitivity label)")
				continue
			}
			if sensPol.ForceWatermark {
				plan.forceWatermark = true
			}
			if len(plan.files) >= cfg.ZipMaxFiles || (cfg.ZipMaxBytes > 0 && plan.totalBytes+n.SizeBytes > cfg.ZipMaxBytes) {
				return api.ErrZipLimitExceeded
			}
			plan.files = append(plan.files, zipFileEntry{node: n, relPath: relPath})
			plan.totalBytes += max(n.SizeBytes, 0)
		}
		if len(plan.files) == 0 && plan.disabledBySensitivity > 0 {
			return api.ErrSensitivityDownloadDisabled
		}
		wm := ""
		if (sp.WatermarkEnabled && sp.WatermarkOnDownload) || plan.forceWatermark {
			wm = s.watermarkText(sp, root.Name, actor, true)
		}
		if onHeaders != nil {
			onHeaders(root.Name+".zip", len(plan.skipped))
		}
		return s.streamZipEntries(ctx, sp, plan, wm, w)
	}
	_, err := s.withShareView(ctx, rawToken, password, actor, now, func(d shareAccess, root nodeDoc, sp spaceDoc, issuer api.Actor, _ shareView) error {
		return runArchive(d.shareDoc, root, sp, issuer)
	})
	return err
}
