package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"golang.org/x/crypto/bcrypt"
)

func (s *Store) nextSpaceRevision(txCtx context.Context, st datastore.Store, spaceID string, now int64) (int64, error) {
	return s.advanceSpaceRevisionAndUsage(txCtx, st, spaceID, now, 0, 0, 0)
}

func (s *Store) advanceSpaceRevisionAndUsage(txCtx context.Context, st datastore.Store, spaceID string, now, logicalDelta, trashDelta, historyDelta int64) (int64, error) {
	upd := datastore.NewUpdate().Inc("headRevision", int64(1)).Set("updatedAt", now)
	if logicalDelta != 0 {
		upd = upd.Inc("logicalUsedBytes", logicalDelta)
	}
	if trashDelta != 0 {
		upd = upd.Inc("trashUsedBytes", trashDelta)
	}
	if historyDelta != 0 {
		upd = upd.Inc("historyUsedBytes", historyDelta)
	}
	var updated spaceDoc
	found, err := st.Collection(colSpaces).FindOneAndUpdate(
		txCtx,
		datastore.Eq("spaceId", spaceID),
		upd,
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, api.ErrNotFound
	}
	datastore.AfterCommit(txCtx, func() {
		s.invalidateSpaceMeta(spaceID)
	})
	return updated.HeadRevision, nil
}

func (s *Store) recordRevision(txCtx context.Context, st datastore.Store, spaceID string, revNo int64, actorID, source, clientID, summary string, changes []revisionChangeDoc, now int64) error {
	return st.Collection(colRevisions).Insert(txCtx, revisionDoc{
		SpaceID:        spaceID,
		RevisionNo:     revNo,
		ActorAccountID: actorID,
		Source:         source,
		ClientID:       clientID,
		Summary:        summary,
		Changes:        changes,
		CreatedAt:      now,
	})
}

func (s *Store) resolveParentForCreate(ctx context.Context, spaceID, parentID string, actor api.Actor) (parentNodeID string, ancestors []string, parentPath string, err error) {
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
			return "", nil, "", err
		}
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capCreate); err != nil {
			return "", nil, "", err
		}
		return "", []string{}, "", nil
	}
	parent, err := s.loadActiveNode(ctx, spaceID, parentID)
	if err != nil {
		return "", nil, "", err
	}
	if !canHostChildNodes(parent) {
		return "", nil, "", api.ErrNotAFolder
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, parent.NodeID, parent.AncestorIDs, actor, capCreate); err != nil {
		return "", nil, "", err
	}
	anc := append(slices.Clone(parent.AncestorIDs), parent.NodeID)
	return parent.NodeID, anc, s.buildNodePath(ctx, spaceID, parent), nil
}

func joinPath(parentPath, name string) string {
	if parentPath == "" {
		return name
	}
	return parentPath + "/" + name
}

func (s *Store) CreateFolder(ctx context.Context, in api.CreateFolderInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	dispName, normName, ok := spaces.ValidateNodeName(in.Name)
	if !ok {
		return api.Node{}, api.ErrInvalidName
	}
	cid, cidOK := validateClientNodeID(in.ClientNodeID)
	if !cidOK {
		return api.Node{}, api.ErrInvalidInput
	}
	if cid != "" {
		if existing, found, fErr := s.findExistingClientNode(ctx, in.SpaceID, cid, in.Actor); fErr == nil && found {
			return existing, nil
		}
	}
	parentID, ancestors, parentPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.ParentID, in.Actor)
	if err != nil {
		return api.Node{}, err
	}
	nodeID := cid
	if nodeID == "" {
		nodeID, err = spaces.NewID(time.UnixMilli(in.Now))
		if err != nil {
			return api.Node{}, err
		}
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	doc := nodeDoc{
		NodeID:           nodeID,
		SpaceID:          in.SpaceID,
		ParentID:         parentID,
		AncestorIDs:      ancestors,
		Name:             dispName,
		NormalizedName:   normName,
		Kind:               api.NodeKindFolder,
		Active:             true,
		CurrentVersionNo:   0,
		SensitivityLabelID: strings.TrimSpace(in.SensitivityLabelID),
		CreatedBy:          in.Actor.AccountID,
		CreatedAt:        in.Now,
		UpdatedBy:        in.Actor.AccountID,
		UpdatedAt:        in.Now,
	}
	var revNo int64
	cacheEpoch := hotcache.Epoch(s.spaceCache)
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(colNodes).Insert(txCtx, doc); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
			}
			return err
		}
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, st, in.SpaceID, in.Now)
		if revErr != nil {
			return revErr
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", "Create folder "+dispName, []revisionChangeDoc{{
			Op:       "mkdir",
			NodeID:   nodeID,
			Kind:     api.NodeKindFolder,
			Path:     joinPath(parentPath, dispName),
			ParentID: parentID,
		}}, in.Now)
	})
	if err != nil {
		return api.Node{}, err
	}
	s.cacheNodeName(ctx, in.SpaceID, doc.NodeID, doc.Name, cacheEpoch)
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, doc.NodeID)
	dec, _ := s.evalNode(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor)
	return toNode(doc, dec), nil
}

type resolvedBlob struct {
	info     BlobInfo
	mimeType string
}

func isGenericMIMEType(raw string) bool {
	mt := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	return mt == "" || mt == "application/octet-stream"
}

func (s *Store) resolveContentBlob(ctx context.Context, inlineText *string, blobHash, filename, mimeType, actorID string, now int64) (resolvedBlob, error) {
	if inlineText != nil {
		mt := strings.TrimSpace(mimeType)
		if isGenericMIMEType(mt) {
			mt = spaces.DefaultMIMEForName(filename)
		}
		info, err := s.blobs.PutBytes(ctx, []byte(*inlineText), mt, actorID, now)
		if err != nil {
			lower := strings.ToLower(err.Error())
			switch {
			case strings.Contains(lower, "quarantin"):
				return resolvedBlob{}, api.ErrQuarantined
			case strings.Contains(lower, "blocked by") || strings.Contains(lower, "ingestion"):
				return resolvedBlob{}, api.ErrIngestionBlocked
			case strings.Contains(lower, "size limit") || strings.Contains(lower, "exceeds"):
				return resolvedBlob{}, api.ErrContentTooLarge
			default:
				return resolvedBlob{}, err
			}
		}
		return resolvedBlob{info: info, mimeType: mt}, nil
	}
	info, found, err := s.blobs.GetBlob(ctx, blobHash)
	if err != nil {
		return resolvedBlob{}, api.ErrInvalidInput
	}
	if !found {
		return resolvedBlob{}, api.ErrBlobMissing
	}
	mt := strings.TrimSpace(mimeType)
	if isGenericMIMEType(mt) && !isGenericMIMEType(info.MIMEType) {
		mt = strings.TrimSpace(info.MIMEType)
	}
	if isGenericMIMEType(mt) {
		mt = spaces.DefaultMIMEForName(filename)
	}
	return resolvedBlob{info: info, mimeType: mt}, nil
}

func (s *Store) CreateFile(ctx context.Context, in api.CreateFileInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	dispName, normName, ok := spaces.ValidateNodeName(in.Name)
	if !ok {
		return api.Node{}, api.ErrInvalidName
	}
	if in.InlineText == nil && strings.TrimSpace(in.BlobHash) == "" {
		return api.Node{}, api.ErrInvalidInput
	}
	cid, cidOK := validateClientNodeID(in.ClientNodeID)
	if !cidOK {
		return api.Node{}, api.ErrInvalidInput
	}
	if cid != "" {
		if existing, found, fErr := s.findExistingClientNode(ctx, in.SpaceID, cid, in.Actor); fErr == nil && found {
			return existing, nil
		}
	}
	parentID, ancestors, parentPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.ParentID, in.Actor)
	if err != nil {
		return api.Node{}, err
	}
	if s.policyEval != nil && !in.Actor.SuperAdmin {
		if pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, in.SpaceID, parentID, ancestors); pErr == nil && pol.ApprovalRequired {
			pDec, _ := s.evalNode(ctx, in.SpaceID, parentID, ancestors, in.Actor)
			if !hasCap(pDec, capManageACL) {
				return api.Node{}, api.ErrApprovalRequired
			}
		}
	}
	resolved, err := s.resolveContentBlob(ctx, in.InlineText, in.BlobHash, dispName, in.MIMEType, in.Actor.AccountID, in.Now)
	if err != nil {
		return api.Node{}, err
	}
	blobInfo, mimeType := resolved.info, resolved.mimeType
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.Node{}, err
	}
	if sp.MaxFileSizeBytes > 0 && blobInfo.SizeBytes > sp.MaxFileSizeBytes {
		return api.Node{}, api.ErrContentTooLarge
	}
	if err := s.checkSpaceQuota(ctx, sp, blobInfo.SizeBytes); err != nil {
		return api.Node{}, err
	}
	nodeID := cid
	if nodeID == "" {
		nodeID, err = spaces.NewID(time.UnixMilli(in.Now))
		if err != nil {
			return api.Node{}, err
		}
	}
	versionID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Node{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	source := api.SourceWebUpload
	if in.InlineText != nil {
		source = api.SourceWebEdit
	}
	if !validLifecycleStatus(in.LifecycleStatus) || in.ReviewCycleDays < 0 || in.ReviewCycleDays > 3650 {
		return api.Node{}, api.ErrInvalidInput
	}
	ownerID := strings.TrimSpace(in.OwnerAccountID)
	if ownerID == "" {
		ownerID = in.Actor.AccountID
	}
	var nextReviewAt *int64
	if in.ReviewCycleDays > 0 {
		baseMs := in.Now
		if in.EffectiveAt != nil && *in.EffectiveAt > 0 {
			baseMs = *in.EffectiveAt
		}
		nextReviewAt = computeNextReviewAt(baseMs, in.ReviewCycleDays)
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
		MIMEType:         mimeType,
		PreviewKind:      spaces.ClassifyPreviewKind(dispName, mimeType),
		ETag:             blobInfo.SHA256,
		Tags:               spaces.NormalizeTags(in.Tags),
		SensitivityLabelID: strings.TrimSpace(in.SensitivityLabelID),
		OwnerAccountID:     ownerID,
		LifecycleStatus:  normalizeLifecycleStatus(in.LifecycleStatus),
		EffectiveAt:      in.EffectiveAt,
		ReviewCycleDays:  in.ReviewCycleDays,
		NextReviewAt:     nextReviewAt,
		CustomProperties: in.CustomProperties,
		CreatedBy:        in.Actor.AccountID,
		CreatedAt:        in.Now,
		UpdatedBy:        in.Actor.AccountID,
		UpdatedAt:        in.Now,
	}
	var revNo int64
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		// Strictly rejects duplicate name so create-only users can NEVER silently overwrite existing files!
		if err := st.Collection(colNodes).Insert(txCtx, doc); err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
			}
			return err
		}
		var revErr error
		revNo, revErr = s.advanceSpaceRevisionAndUsage(txCtx, st, in.SpaceID, in.Now, blobInfo.SizeBytes, 0, 0)
		if revErr != nil {
			return revErr
		}
		if err := st.Collection(colVersions).Insert(txCtx, versionDoc{
			VersionID:      versionID,
			SpaceID:        in.SpaceID,
			NodeID:         nodeID,
			VersionNo:      1,
			RevisionNo:     revNo,
			BlobHash:       blobInfo.SHA256,
			SizeBytes:      blobInfo.SizeBytes,
			MIMEType:       mimeType,
			ActorAccountID: in.Actor.AccountID,
			Source:         source,
			ChangeNote:     strings.TrimSpace(in.ChangeNote),
			CreatedAt:      in.Now,
		}); err != nil {
			return err
		}
		return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, source, "", "Add file "+dispName, []revisionChangeDoc{{
			Op:          "add",
			NodeID:      nodeID,
			Kind:        api.NodeKindFile,
			Path:        joinPath(parentPath, dispName),
			ParentID:    parentID,
			VersionNo:   1,
			NewBlobHash: blobInfo.SHA256,
			SizeBytes:   blobInfo.SizeBytes,
		}}, in.Now)
	})
	if err != nil {
		return api.Node{}, err
	}
	s.syncNodeLinks(ctx, in.SpaceID, doc.NodeID, doc.Name, doc.MIMEType, doc.BlobHash, in.InlineText, in.Now)
	s.pinIfProtected(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, doc.BlobHash)
	s.trackNodeMetric(in.SpaceID, doc.NodeID, 0, 0, 1)
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source, in.Actor.AccountID, doc.NodeID, spaceUpdateMeta{
		versionNo: doc.CurrentVersionNo,
		blobHash:  doc.BlobHash,
		updatedAt: doc.UpdatedAt,
		updatedBy: doc.UpdatedBy,
	})
	s.emitDomainEvent(ctx, "node.created", in.SpaceID, doc.NodeID, in.Actor.AccountID, map[string]any{
		"name": doc.Name, "kind": doc.Kind, "mimeType": doc.MIMEType, "blobHash": doc.BlobHash, "sizeBytes": doc.SizeBytes, "versionNo": doc.CurrentVersionNo, "source": source,
	})
	dec, _ := s.evalNode(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor)
	return toNode(doc, dec), nil
}

const maxConflictInlineBytes = 256 * 1024

func isConflictInlineTextMIME(mimeType, previewKind string) bool {
	switch previewKind {
	case "markdown", "code", "text", "kanri_doc", "kanri_mindmap", "kanri_board", "kanri_sheet":
		return true
	}
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if strings.HasPrefix(mt, "text/") {
		return true
	}
	switch mt {
	case "application/json", "application/xml", "application/javascript", "application/yaml", "application/x-yaml":
		return true
	}
	return strings.HasSuffix(mt, "+json") || strings.HasSuffix(mt, "+xml")
}

func (s *Store) buildVersionConflict(ctx context.Context, cur nodeDoc, expectedVer int64, actorAccountID, currentPath string) api.ConflictError {
	ce := api.ConflictError{
		Reason:            "version_mismatch",
		ExpectedVersionNo: expectedVer,
		CurrentVersionNo:  cur.CurrentVersionNo,
		CurrentBlobHash:   cur.BlobHash,
		CurrentPath:       currentPath,
		CurrentUpdatedBy:  cur.UpdatedBy,
		SameActor:         actorAccountID != "" && cur.UpdatedBy == actorAccountID,
	}
	if cur.UpdatedAt > 0 {
		ce.CurrentUpdatedAt = time.UnixMilli(cur.UpdatedAt).UTC()
	}
	if st, err := s.store(); err == nil && cur.NodeID != "" && cur.CurrentVersionNo > 0 {
		var ver versionDoc
		if found, fErr := st.Collection(colVersions).FindOne(
			ctx,
			datastore.And(datastore.Eq("nodeId", cur.NodeID), datastore.Eq("versionNo", cur.CurrentVersionNo)),
			&ver,
			datastore.WithOnePrimaryRead(),
		); fErr == nil && found {
			ce.CurrentSource = ver.Source
		}
	}
	if s.blobs != nil && cur.BlobHash != "" && cur.SizeBytes >= 0 && cur.SizeBytes <= maxConflictInlineBytes && isConflictInlineTextMIME(cur.MIMEType, cur.PreviewKind) {
		if raw, _, rErr := s.blobs.ReadBounded(ctx, cur.BlobHash, maxConflictInlineBytes); rErr == nil && utf8.Valid(raw) {
			ce.CurrentContent = string(raw)
		}
	}
	return ce
}

func (s *Store) UpdateFileContent(ctx context.Context, in api.UpdateFileContentInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	if in.InlineText == nil && strings.TrimSpace(in.BlobHash) == "" {
		return api.Node{}, api.ErrInvalidInput
	}
	doc, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.Node{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.Node{}, api.ErrNotAFile
	}
	// STRICT: requires capEdit (create-only users are denied!).
	editDec, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capEdit)
	if err != nil {
		return api.Node{}, err
	}
	if s.locks != nil {
		lk, lkErr := s.locks.CheckWriteAllowed(ctx, in.SpaceID, doc.NodeID, in.Actor.AccountID)
		if lkErr != nil {
			return api.Node{}, lkErr
		}
		if !lk.Allowed {
			return api.Node{}, api.ErrNodeLocked
		}
	}
	if s.policyEval != nil && !in.Actor.SuperAdmin && !hasCap(editDec, capManageACL) {
		if pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs); pErr == nil && pol.ApprovalRequired {
			return api.Node{}, api.ErrApprovalRequired
		}
	}
	if err := s.checkRetention(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, "overwrite", in.Actor.SuperAdmin); err != nil {
		return api.Node{}, err
	}
	resolved, err := s.resolveContentBlob(ctx, in.InlineText, in.BlobHash, doc.Name, in.MIMEType, in.Actor.AccountID, in.Now)
	if err != nil {
		return api.Node{}, err
	}
	blobInfo, mimeType := resolved.info, resolved.mimeType

	commit := func() (api.Node, error) {
		// Content-Hash Short-Circuit: identical content + MIME returns 200 OK with zero version burn and zero false 409.
		if blobInfo.SHA256 == doc.BlobHash && mimeType == doc.MIMEType {
			return toNode(doc, editDec), nil
		}
		sp, err := s.loadActiveSpace(ctx, in.SpaceID)
		if err != nil {
			return api.Node{}, err
		}
		if sp.MaxFileSizeBytes > 0 && blobInfo.SizeBytes > sp.MaxFileSizeBytes {
			return api.Node{}, api.ErrContentTooLarge
		}
		if err := s.checkSpaceQuota(ctx, sp, max(blobInfo.SizeBytes-doc.SizeBytes, 0)); err != nil {
			return api.Node{}, err
		}
		versionID, err := spaces.NewID(time.UnixMilli(in.Now))
		if err != nil {
			return api.Node{}, err
		}
		st, err := s.store()
		if err != nil {
			return api.Node{}, err
		}
		source := api.SourceWebUpload
		if in.InlineText != nil {
			source = api.SourceWebEdit
		}
		if in.BaseVersionNo > 0 && doc.CurrentVersionNo != in.BaseVersionNo {
			return api.Node{}, s.buildVersionConflict(ctx, doc, in.BaseVersionNo, in.Actor.AccountID, s.buildNodePath(ctx, in.SpaceID, doc))
		}
		fullPath := s.buildNodePath(ctx, in.SpaceID, doc)
		expectedVer := doc.CurrentVersionNo
		nextVer := expectedVer + 1
		var preloadedShareRefs map[string]bool
		if doc.AttachmentApprovalSeq > 0 {
			refs, rErr := s.preloadShareAttachmentRefs(ctx, in.SpaceID, doc.Name, mimeType, blobInfo.SHA256)
			if rErr != nil {
				return api.Node{}, rErr
			}
			preloadedShareRefs = refs
		}
		var updated nodeDoc
		var conflictDoc *nodeDoc
		var revNo int64
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			nodesCol := st.Collection(colNodes)
			upd := datastore.NewUpdate().
				Set("currentVersionNo", nextVer).
				Set("blobHash", blobInfo.SHA256).
				Set("sizeBytes", blobInfo.SizeBytes).
				Set("mimeType", mimeType).
				Set("etag", blobInfo.SHA256).
				Set("updatedBy", in.Actor.AccountID).
				Set("updatedAt", in.Now)
			if mimeType != doc.MIMEType {
				upd = upd.Set("previewKind", spaces.ClassifyPreviewKind(doc.Name, mimeType))
			}
			fauFound, err := nodesCol.FindOneAndUpdate(
				txCtx,
				datastore.And(
					datastore.Eq("spaceId", in.SpaceID),
					datastore.Eq("nodeId", in.NodeID),
					datastore.Eq("currentVersionNo", expectedVer),
					datastore.Eq("active", true),
					datastore.Exists("deletedAt", false),
				),
				upd,
				&updated,
				datastore.WithReturnAfter(true),
			)
			if err != nil {
				return err
			}
			if !fauFound {
				var cur nodeDoc
				found, qErr := nodesCol.FindOne(
					txCtx,
					datastore.And(
						datastore.Eq("spaceId", in.SpaceID),
						datastore.Eq("nodeId", in.NodeID),
						datastore.Exists("deletedAt", false),
					),
					&cur,
					datastore.WithOnePrimaryRead(),
				)
				if qErr != nil {
					return qErr
				}
				if !found {
					return api.ErrNotFound
				}
				curCopy := cur
				conflictDoc = &curCopy
				return api.ErrConflict
			}
			if err := s.pruneShareAttachments(txCtx, st, updated, preloadedShareRefs); err != nil {
				return err
			}
			revNo, err = s.advanceSpaceRevisionAndUsage(txCtx, st, in.SpaceID, in.Now, blobInfo.SizeBytes-doc.SizeBytes, 0, doc.SizeBytes)
			if err != nil {
				return err
			}
			if err := st.Collection(colVersions).Insert(txCtx, versionDoc{
				VersionID:      versionID,
				SpaceID:        in.SpaceID,
				NodeID:         doc.NodeID,
				VersionNo:      nextVer,
				RevisionNo:     revNo,
				BlobHash:       blobInfo.SHA256,
				SizeBytes:      blobInfo.SizeBytes,
				MIMEType:       mimeType,
				ActorAccountID: in.Actor.AccountID,
				Source:         source,
				ChangeNote:     strings.TrimSpace(in.ChangeNote),
				CreatedAt:      in.Now,
			}); err != nil {
				return err
			}
			curPath := fullPath
			if updated.Name != doc.Name || updated.ParentID != doc.ParentID {
				curPath = s.buildNodePath(txCtx, in.SpaceID, updated)
			}
			return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, source, "", "Update "+updated.Name, []revisionChangeDoc{{
				Op:          "modify",
				NodeID:      updated.NodeID,
				Kind:        api.NodeKindFile,
				Path:        curPath,
				ParentID:    updated.ParentID,
				VersionNo:   nextVer,
				OldBlobHash: doc.BlobHash,
				NewBlobHash: blobInfo.SHA256,
				SizeBytes:   blobInfo.SizeBytes,
			}}, in.Now)
		})
		if err != nil {
			if conflictDoc != nil {
				exp := expectedVer
				if in.BaseVersionNo > 0 {
					exp = in.BaseVersionNo
				}
				return api.Node{}, s.buildVersionConflict(ctx, *conflictDoc, exp, in.Actor.AccountID, fullPath)
			}
			return api.Node{}, err
		}
		s.syncNodeLinks(ctx, in.SpaceID, updated.NodeID, updated.Name, updated.MIMEType, updated.BlobHash, in.InlineText, in.Now)
		s.pinIfProtected(ctx, in.SpaceID, updated.NodeID, updated.AncestorIDs, updated.OwnerAccountID, updated.CreatedAt, updated.BlobHash)
		s.trackNodeMetric(in.SpaceID, updated.NodeID, 0, 0, 1)
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source, in.Actor.AccountID, updated.NodeID, spaceUpdateMeta{
			versionNo: updated.CurrentVersionNo,
			blobHash:  updated.BlobHash,
			updatedAt: updated.UpdatedAt,
			updatedBy: updated.UpdatedBy,
		})
		s.emitDomainEvent(ctx, "node.updated", in.SpaceID, updated.NodeID, in.Actor.AccountID, map[string]any{
			"name": updated.Name, "kind": updated.Kind, "mimeType": updated.MIMEType, "blobHash": updated.BlobHash, "sizeBytes": updated.SizeBytes, "versionNo": updated.CurrentVersionNo, "source": source,
		})
		dec, _ := s.evalNode(ctx, in.SpaceID, updated.NodeID, updated.AncestorIDs, in.Actor)
		return toNode(updated, dec), nil
	}

	idempKey := strings.TrimSpace(in.IdempotencyKey)
	if idempKey == "" {
		return commit()
	}
	cacheKey := in.Actor.AccountID + ":" + in.SpaceID + ":" + in.NodeID + ":" + idempKey
	ic := s.ensureIdempCache()
	if ic != nil {
		if receipt, ok := ic.GetIfPresent(cacheKey); ok {
			if receipt.PayloadSHA256 != blobInfo.SHA256 {
				return api.Node{}, api.ErrIdempotencyMismatch
			}
			return receipt.Node, nil
		}
	}
	val, err, shared := s.idempGroup.Do(cacheKey, func() (any, error) {
		if ic != nil {
			if receipt, ok := ic.GetIfPresent(cacheKey); ok {
				return receipt, nil
			}
		}
		node, cErr := commit()
		if cErr != nil {
			return nil, cErr
		}
		receipt := idempotencyReceipt{
			PayloadSHA256: blobInfo.SHA256,
			Node:          node,
		}
		if ic != nil {
			ic.Set(cacheKey, receipt)
		}
		return receipt, nil
	})
	if err != nil {
		return api.Node{}, err
	}
	receipt := val.(idempotencyReceipt)
	if shared && receipt.PayloadSHA256 != blobInfo.SHA256 {
		return api.Node{}, api.ErrIdempotencyMismatch
	}
	return receipt.Node, nil
}

func (s *Store) UpdateNode(ctx context.Context, in api.UpdateNodeInput) (api.Node, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Node{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.Node{}, err
	}
	needRenameMove := in.Name != nil || in.MoveToRoot || in.TargetParentID != nil
	if needRenameMove {
		if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capRenameMove); err != nil {
			return api.Node{}, err
		}
		if err := s.checkRetention(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, "move", in.Actor.SuperAdmin); err != nil {
			return api.Node{}, err
		}
		if s.locks != nil && doc.Kind == api.NodeKindFile {
			lk, lkErr := s.locks.CheckWriteAllowed(ctx, in.SpaceID, doc.NodeID, in.Actor.AccountID)
			if lkErr != nil {
				return api.Node{}, lkErr
			}
			if !lk.Allowed {
				return api.Node{}, api.ErrNodeLocked
			}
		}
	} else {
		if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capEdit); err != nil {
			return api.Node{}, err
		}
	}

	if in.LifecycleStatus != nil && !validLifecycleStatus(*in.LifecycleStatus) {
		return api.Node{}, api.ErrInvalidInput
	}
	if in.ReviewCycleDays != nil && (*in.ReviewCycleDays < 0 || *in.ReviewCycleDays > 3650) {
		return api.Node{}, api.ErrInvalidInput
	}
	metaChanged := in.HasTags || in.Icon != nil || in.Cover != nil || in.SortRank != nil || in.SensitivityLabelID != nil || in.OwnerAccountID != nil || in.LifecycleStatus != nil || in.EffectiveAt != nil || in.ClearEffectiveAt || in.ReviewCycleDays != nil || in.HasCustomProperties

	newName := doc.Name
	newNorm := doc.NormalizedName
	if in.Name != nil {
		disp, norm, ok := spaces.ValidateNodeName(*in.Name)
		if !ok {
			return api.Node{}, api.ErrInvalidName
		}
		newName, newNorm = disp, norm
	}

	newParentID := doc.ParentID
	newAncestors := slices.Clone(doc.AncestorIDs)
	moving := false
	newParentPath := ""
	if in.MoveToRoot || in.TargetParentID != nil {
		targetPID := ""
		if !in.MoveToRoot && in.TargetParentID != nil {
			targetPID = strings.TrimSpace(*in.TargetParentID)
		}
		if targetPID != doc.ParentID {
			if targetPID == doc.NodeID {
				return api.Node{}, api.ErrMoveIntoSelf
			}
			pid, anc, ppath, err := s.resolveParentForCreate(ctx, in.SpaceID, targetPID, in.Actor)
			if err != nil {
				return api.Node{}, err
			}
			if slices.Contains(anc, doc.NodeID) {
				return api.Node{}, api.ErrMoveIntoSelf
			}
			newParentID = pid
			newAncestors = anc
			newParentPath = ppath
			moving = true
		}
	}
	oldPath := s.buildNodePath(ctx, in.SpaceID, doc)
	if !moving {
		if idx := strings.LastIndexByte(oldPath, '/'); idx >= 0 {
			newParentPath = oldPath[:idx]
		}
	}
	newPath := joinPath(newParentPath, newName)

	var updated nodeDoc
	var revNo int64
	var movedAncestors map[string][]string
	var preloadedShareRefs map[string]bool
	if doc.AttachmentApprovalSeq > 0 && doc.Kind == api.NodeKindFile && spaces.ClassifyPreviewKind(newName, doc.MIMEType) != doc.PreviewKind {
		refs, rErr := s.preloadShareAttachmentRefs(ctx, in.SpaceID, newName, doc.MIMEType, doc.BlobHash)
		if rErr != nil {
			return api.Node{}, rErr
		}
		preloadedShareRefs = refs
	}

	spaceTx := func(txCtx context.Context, st datastore.Store) error {
		nodesCol := st.Collection(colNodes)
		movedAncestors = make(map[string][]string)
		upd := datastore.NewUpdate().
			Set("name", newName).
			Set("normalizedName", newNorm).
			Set("parentId", newParentID).
			Set("ancestorIds", newAncestors).
			Set("updatedBy", in.Actor.AccountID).
			Set("updatedAt", in.Now)
		if doc.Kind == api.NodeKindFile && newName != doc.Name {
			upd = upd.Set("previewKind", spaces.ClassifyPreviewKind(newName, doc.MIMEType))
		}
		if in.HasTags {
			upd = upd.Set("tags", spaces.NormalizeTags(in.Tags))
		}
		if in.SensitivityLabelID != nil {
			lbl := strings.TrimSpace(*in.SensitivityLabelID)
			if lbl == "" {
				upd = upd.Unset("sensitivityLabelId")
			} else {
				upd = upd.Set("sensitivityLabelId", lbl)
			}
		}
		if in.OwnerAccountID != nil {
			upd = upd.Set("ownerAccountId", strings.TrimSpace(*in.OwnerAccountID))
		}
		if in.LifecycleStatus != nil {
			upd = upd.Set("lifecycleStatus", normalizeLifecycleStatus(*in.LifecycleStatus))
		}
		if in.ClearEffectiveAt {
			upd = upd.Unset("effectiveAt")
		} else if in.EffectiveAt != nil {
			upd = upd.Set("effectiveAt", *in.EffectiveAt)
		}
		if in.ReviewCycleDays != nil {
			days := *in.ReviewCycleDays
			upd = upd.Set("reviewCycleDays", days)
			if days > 0 {
				baseMs := in.Now
				if doc.LastReviewedAt != nil && *doc.LastReviewedAt > 0 {
					baseMs = *doc.LastReviewedAt
				} else if in.EffectiveAt != nil && *in.EffectiveAt > 0 {
					baseMs = *in.EffectiveAt
				} else if doc.EffectiveAt != nil && *doc.EffectiveAt > 0 {
					baseMs = *doc.EffectiveAt
				}
				upd = upd.Set("nextReviewAt", baseMs+int64(days)*24*60*60*1000)
			} else {
				upd = upd.Unset("nextReviewAt")
			}
		}
		if in.HasCustomProperties {
			upd = upd.Set("customProperties", in.CustomProperties)
		}
		if in.Icon != nil {
			ic := strings.TrimSpace(*in.Icon)
			if ic == "" {
				upd = upd.Unset("icon")
			} else {
				upd = upd.Set("icon", ic)
			}
		}
		if in.Cover != nil {
			cv := strings.TrimSpace(*in.Cover)
			if cv == "" {
				upd = upd.Unset("cover")
			} else {
				upd = upd.Set("cover", cv)
			}
		}
		if in.SortRank != nil {
			sr := strings.TrimSpace(*in.SortRank)
			if sr == "" {
				upd = upd.Unset("sortRank")
			} else {
				upd = upd.Set("sortRank", sr)
			}
		}
		found, err := nodesCol.FindOneAndUpdate(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", in.SpaceID),
				datastore.Eq("nodeId", in.NodeID),
				datastore.Exists("deletedAt", false),
			),
			upd,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.ConflictError{Reason: "name_exists", CurrentPath: newPath}
		}
		if err != nil {
			return err
		}
		if !found {
			return api.ErrNotFound
		}
		if updated.PreviewKind != doc.PreviewKind {
			if err := s.pruneShareAttachments(txCtx, st, updated, preloadedShareRefs); err != nil {
				return err
			}
		}
		if moving {
			movedAncestors[updated.NodeID] = slices.Clone(newAncestors)
			if canHostChildNodes(doc) {
				descendants, err := datastore.FindAll[nodeDoc](
					txCtx,
					nodesCol,
					datastore.And(
						datastore.Eq("spaceId", in.SpaceID),
						datastore.ArrayContains("ancestorIds", doc.NodeID),
					),
					datastore.WithPrimaryRead(),
				)
				if err != nil {
					return err
				}
				// rtt-guard:bounded per-descendant ancestor path rewrite on folder move
				for _, d := range descendants {
					idx := slices.Index(d.AncestorIDs, doc.NodeID)
					if idx < 0 {
						continue
					}
					rebuilt := make([]string, 0, len(newAncestors)+len(d.AncestorIDs)-idx)
					rebuilt = append(rebuilt, newAncestors...)
					rebuilt = append(rebuilt, d.AncestorIDs[idx:]...)
					if _, err := nodesCol.UpdateOne(
						txCtx,
						datastore.And(datastore.Eq("spaceId", in.SpaceID), datastore.Eq("nodeId", d.NodeID)),
						datastore.NewUpdate().Set("ancestorIds", rebuilt).Set("updatedAt", in.Now),
					); err != nil {
						return err
					}
					movedAncestors[d.NodeID] = rebuilt
				}
			}
		}
		if needRenameMove {
			revNo, err = s.nextSpaceRevision(txCtx, st, in.SpaceID, in.Now)
			if err != nil {
				return err
			}
			return s.recordRevision(txCtx, st, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", "Move/rename "+oldPath+" -> "+newPath, []revisionChangeDoc{{
				Op:          "move",
				NodeID:      updated.NodeID,
				Kind:        updated.Kind,
				Path:        newPath,
				OldPath:     oldPath,
				ParentID:    newParentID,
				OldParentID: doc.ParentID,
				VersionNo:   updated.CurrentVersionNo,
				NewBlobHash: updated.BlobHash,
				SizeBytes:   updated.SizeBytes,
			}}, in.Now)
		}
		return nil
	}

	if moving {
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
			return api.Node{}, stErr
		}
		err = st.WithinTx(ctx, func(txCtx context.Context) error {
			return spaceTx(txCtx, st)
		})
	}
	if err != nil {
		return api.Node{}, err
	}
	if revNo > 0 {
		if in.Name != nil {
			s.invalidateNodeName(in.SpaceID, updated.NodeID)
			if updated.Kind == api.NodeKindFile && updated.Name != doc.Name {
				s.rewriteIncomingWikilinks(ctx, in.SpaceID, updated.NodeID, doc.Name, updated.Name, in.Actor, in.Now)
			}
		}
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize, in.Actor.AccountID, updated.NodeID)
		s.emitDomainEvent(ctx, "node.moved", in.SpaceID, updated.NodeID, in.Actor.AccountID, map[string]any{
			"name": updated.Name, "oldPath": oldPath, "newPath": newPath,
		})
	} else if metaChanged {
		s.emitDomainEvent(ctx, "node.updated", in.SpaceID, updated.NodeID, in.Actor.AccountID, map[string]any{
			"name": updated.Name, "kind": updated.Kind, "metadataUpdated": true,
		})
	}
	dec, _ := s.evalNode(ctx, in.SpaceID, updated.NodeID, updated.AncestorIDs, in.Actor)
	return toNode(updated, dec), nil
}

func (s *Store) CopyNode(ctx context.Context, in api.CopyNodeInput) (api.Node, error) {
	src, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.Node{}, err
	}
	if src.Kind != api.NodeKindFile {
		return api.Node{}, api.ErrNotAFile
	}
	if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, src.NodeID, src.AncestorIDs, in.Actor, capPreview); err != nil {
		return api.Node{}, err
	}
	name := strings.TrimSpace(in.NewName)
	if name == "" {
		name = src.Name
	}
	// Zero-byte CAS copy reusing existing BlobHash, plus deep-clone for cloud-native domain data.
	created, err := s.CreateFile(ctx, api.CreateFileInput{
		SpaceID:    in.SpaceID,
		ParentID:   in.TargetParentID,
		Name:       name,
		BlobHash:   src.BlobHash,
		MIMEType:   src.MIMEType,
		ChangeNote: "Copied from " + src.Name,
		Tags:       src.Tags,
		Actor:      in.Actor,
		Now:        in.Now,
	})
	if err != nil {
		return api.Node{}, err
	}
	if s.lifecycleHooks != nil {
		if cloneErr := s.lifecycleHooks.CloneNodeData(ctx, src.PreviewKind, src.Name, in.SpaceID, src.NodeID, in.SpaceID, created.NodeID, in.Actor.AccountID, in.Now); cloneErr != nil {
			return api.Node{}, cloneErr
		}
	}
	return created, nil
}

func (s *Store) validateFolderDescendantsForDelete(ctx context.Context, st datastore.Store, spaceID string, root nodeDoc, actor api.Actor, isPurge bool) error {
	if !canHostChildNodes(root) {
		return nil
	}
	descendants, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.ArrayContains("ancestorIds", root.NodeID),
			datastore.Exists("deletedAt", isPurge),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return err
	}
	if len(descendants) == 0 {
		return nil
	}
	targets := make([]ACLNodeTarget, 0, len(descendants))
	lockNodeIDs := make([]string, 0, len(descendants))
	for _, desc := range descendants {
		targets = append(targets, ACLNodeTarget{NodeID: desc.NodeID, AncestorIDs: desc.AncestorIDs})
		lockNodeIDs = append(lockNodeIDs, desc.NodeID)
	}
	decisions, err := s.acl.EvaluateBatch(ctx, spaceID, actor.AccountID, actor.SuperAdmin, targets)
	if err != nil {
		return err
	}
	reqCap := capDelete
	retentionOp := "delete"
	if isPurge {
		reqCap = capManageACL
		retentionOp = "purge"
	}
	for _, desc := range descendants {
		dec := decisions[desc.NodeID]
		if (!hasCap(dec, capBrowse) && !dec.TraverseOnly) || !hasCap(dec, reqCap) {
			return api.ErrForbidden
		}
		if err := s.checkRetention(ctx, spaceID, desc.NodeID, desc.AncestorIDs, desc.OwnerAccountID, desc.CreatedAt, retentionOp, actor.SuperAdmin); err != nil {
			return err
		}
	}
	if err := s.checkLocksBatch(ctx, spaceID, lockNodeIDs, actor.AccountID); err != nil {
		return err
	}
	return nil
}

func (s *Store) DeleteNode(ctx context.Context, spaceID, nodeID string, actor api.Actor, now int64) error {
	if !actor.ScopeAllowed("files:delete") {
		return api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capDelete); err != nil {
		return err
	}
	if err := s.checkRetention(ctx, spaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, "delete", actor.SuperAdmin); err != nil {
		return err
	}
	if s.locks != nil {
		if err := s.checkLocksBatch(ctx, spaceID, []string{doc.NodeID}, actor.AccountID); err != nil {
			return err
		}
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	if err := s.validateFolderDescendantsForDelete(ctx, st, spaceID, doc, actor, false); err != nil {
		return err
	}
	batchID, err := spaces.NewID(time.UnixMilli(now))
	if err != nil {
		return err
	}
	oldPath := s.buildNodePath(ctx, spaceID, doc)
	var revNo int64
	deletedIDs := make([]string, 0, 1)
	deletedDocs := make([]nodeDoc, 0, 1)
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		nodesCol := st.Collection(colNodes)
		deletedIDs = deletedIDs[:0]
		deletedDocs = deletedDocs[:0]
		matched, err := nodesCol.UpdateOne(
			txCtx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("nodeId", doc.NodeID),
				datastore.Exists("deletedAt", false),
			),
			datastore.NewUpdate().
				Set("active", false).
				Inc("shareEpoch", int64(1)).
				Set("deletedAt", now).
				Set("deletedBy", actor.AccountID).
				Set("deleteBatchId", batchID).
				Set("originalParentId", doc.ParentID).
				Set("originalPath", oldPath).
				Set("updatedBy", actor.AccountID).
				Set("updatedAt", now),
		)
		if err != nil {
			return err
		}
		if matched == 0 {
			return api.ErrNotFound
		}
		deletedIDs = append(deletedIDs, doc.NodeID)
		var deletedBytes int64
		if doc.Kind == api.NodeKindFile {
			deletedBytes += max(doc.SizeBytes, 0)
		}
		if canHostChildNodes(doc) {
			descendants, dErr := datastore.FindAll[nodeDoc](
				txCtx,
				nodesCol,
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.ArrayContains("ancestorIds", doc.NodeID),
					datastore.Exists("deletedAt", false),
				),
				datastore.WithPrimaryRead(),
			)
			if dErr != nil {
				return dErr
			}
			// rtt-guard:bounded per-descendant soft-delete preserves each node's originalParentId
			for _, desc := range descendants {
				dMatched, uErr := nodesCol.UpdateOne(
					txCtx,
					datastore.And(
						datastore.Eq("spaceId", spaceID),
						datastore.Eq("nodeId", desc.NodeID),
						datastore.Exists("deletedAt", false),
					),
					datastore.NewUpdate().
						Set("active", false).
						Inc("shareEpoch", int64(1)).
						Set("deletedAt", now).
						Set("deletedBy", actor.AccountID).
						Set("deleteBatchId", batchID).
						Set("originalParentId", desc.ParentID).
						Set("updatedBy", actor.AccountID).
						Set("updatedAt", now),
				)
				if uErr != nil {
					return uErr
				}
				if dMatched > 0 {
					deletedIDs = append(deletedIDs, desc.NodeID)
					deletedDocs = append(deletedDocs, desc)
					if desc.Kind == api.NodeKindFile {
						deletedBytes += max(desc.SizeBytes, 0)
					}
				}
			}
		}
		if err := s.adjustSpaceUsageTx(txCtx, st, spaceID, -deletedBytes, deletedBytes, 0); err != nil {
			return err
		}
		revNo, err = s.nextSpaceRevision(txCtx, st, spaceID, now)
		if err != nil {
			return err
		}
		return s.recordRevision(txCtx, st, spaceID, revNo, actor.AccountID, api.SourceWebOrganize, "", "Move to trash "+oldPath, []revisionChangeDoc{{
			Op:          "delete",
			NodeID:      doc.NodeID,
			Kind:        doc.Kind,
			Path:        oldPath,
			ParentID:    doc.ParentID,
			OldBlobHash: doc.BlobHash,
		}}, now)
	})
	if err != nil {
		return err
	}
	s.cleanupNodeLinks(ctx, spaceID, deletedIDs)
	if s.lifecycleHooks != nil {
		s.lifecycleHooks.OnSoftDelete(ctx, spaceID, deletedIDs, now)
	}
	for _, id := range deletedIDs {
		s.invalidateNodeName(spaceID, id)
	}
	s.publishSpaceUpdated(ctx, spaceID, revNo, api.SourceWebOrganize, actor.AccountID, doc.NodeID)
	s.emitDomainEvent(ctx, "node.deleted", spaceID, doc.NodeID, actor.AccountID, map[string]any{
		"name": doc.Name, "kind": doc.Kind, "path": oldPath,
	})
	for _, desc := range deletedDocs {
		s.emitDomainEvent(ctx, "node.deleted", spaceID, desc.NodeID, actor.AccountID, map[string]any{
			"name": desc.Name, "kind": desc.Kind, "parentDeleted": doc.NodeID,
		})
	}
	return nil
}

// --- Versions, Diff, Activity & Trash ---

func (s *Store) ListNodeVersions(ctx context.Context, spaceID, nodeID string, actor api.Actor, page, pageSize int) ([]api.NodeVersion, int64, error) {
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return nil, 0, err
	}
	if doc.Kind != api.NodeKindFile {
		return nil, 0, api.ErrNotAFile
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capHistoryView); err != nil {
		return nil, 0, err
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(colVersions)
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID))
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[versionDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("versionNo")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.NodeVersion, 0, len(docs))
	for _, v := range docs {
		out = append(out, api.NodeVersion{
			VersionID:      v.VersionID,
			SpaceID:        v.SpaceID,
			NodeID:         v.NodeID,
			VersionNo:      v.VersionNo,
			RevisionNo:     v.RevisionNo,
			BlobHash:       v.BlobHash,
			SizeBytes:      v.SizeBytes,
			MIMEType:       v.MIMEType,
			ActorAccountID: v.ActorAccountID,
			Source:         v.Source,
			ChangeNote:     v.ChangeNote,
			CreatedAt:      v.CreatedAt,
		})
	}
	return out, total, nil
}

func (s *Store) DiffNodeVersions(ctx context.Context, spaceID, nodeID string, fromVersion, toVersion int64, actor api.Actor) (api.VersionDiff, error) {
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.VersionDiff{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.VersionDiff{}, api.ErrNotAFile
	}
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capHistoryView)
	if err != nil {
		return api.VersionDiff{}, err
	}
	if !hasCap(dec, capPreview) {
		return api.VersionDiff{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.VersionDiff{}, err
	}
	col := st.Collection(colVersions)
	var vFrom, vTo versionDoc
	found, err := col.FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("versionNo", fromVersion)),
		&vFrom,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return api.VersionDiff{}, api.ErrNotFound
	}
	found, err = col.FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("versionNo", toVersion)),
		&vTo,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return api.VersionDiff{}, api.ErrNotFound
	}
	var oldText, newText string
	if spaces.IsTextPreviewKind(doc.PreviewKind) {
		bFrom, _, err := s.blobs.ReadBounded(ctx, vFrom.BlobHash, defaultMaxInlineTextBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		bTo, _, err := s.blobs.ReadBounded(ctx, vTo.BlobHash, defaultMaxInlineTextBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		oldText = string(bFrom)
		newText = string(bTo)
	} else if s.docEngine != nil && (doc.PreviewKind == "office" || doc.PreviewKind == "pdf" || doc.PreviewKind == "email" || doc.PreviewKind == "ebook") {
		const maxExtractDiffBytes = 32 << 20
		bFrom, _, err := s.blobs.ReadBounded(ctx, vFrom.BlobHash, maxExtractDiffBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		bTo, _, err := s.blobs.ReadBounded(ctx, vTo.BlobHash, maxExtractDiffBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		mFrom := vFrom.MIMEType
		if mFrom == "" {
			mFrom = doc.MIMEType
		}
		mTo := vTo.MIMEType
		if mTo == "" {
			mTo = doc.MIMEType
		}
		oldText, err = s.docEngine.ExtractText(ctx, bFrom, mFrom, doc.Name)
		if err != nil {
			return api.VersionDiff{}, api.ErrInvalidInput
		}
		newText, err = s.docEngine.ExtractText(ctx, bTo, mTo, doc.Name)
		if err != nil {
			return api.VersionDiff{}, api.ErrInvalidInput
		}
	} else {
		bFrom, _, err := s.blobs.ReadBounded(ctx, vFrom.BlobHash, defaultMaxInlineTextBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		bTo, _, err := s.blobs.ReadBounded(ctx, vTo.BlobHash, defaultMaxInlineTextBytes)
		if err != nil {
			return api.VersionDiff{}, api.ErrContentTooLarge
		}
		oldText = string(bFrom)
		newText = string(bTo)
	}
	return api.VersionDiff{
		NodeID:      nodeID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Lines:       spaces.ComputeLineDiff(oldText, newText),
	}, nil
}

func (s *Store) RestoreNodeVersion(ctx context.Context, spaceID, nodeID string, versionNo int64, actor api.Actor, now int64) (api.Node, error) {
	if !actor.ScopeAllowed("history:restore") {
		return api.Node{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.Node{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.Node{}, api.ErrNotAFile
	}
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capHistoryRestore)
	if err != nil {
		return api.Node{}, err
	}
	if !hasCap(dec, capEdit) {
		return api.Node{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	var target versionDoc
	found, err := st.Collection(colVersions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("versionNo", versionNo)),
		&target,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.Node{}, err
	}
	if !found {
		return api.Node{}, api.ErrNotFound
	}
	return s.UpdateFileContent(ctx, api.UpdateFileContentInput{
		SpaceID:       spaceID,
		NodeID:        nodeID,
		BaseVersionNo: doc.CurrentVersionNo,
		BlobHash:      target.BlobHash,
		MIMEType:      target.MIMEType,
		ChangeNote:    "Restored from version " + formatInt64(versionNo),
		Actor:         actor,
		Now:           now,
	})
}

func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (s *Store) ListRevisions(ctx context.Context, spaceID string, actor api.Actor, page, pageSize int) ([]api.SpaceRevision, int64, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capBrowse); err != nil {
		return nil, 0, err
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(colRevisions)
	filter := datastore.Eq("spaceId", spaceID)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	docs, err := datastore.FindAll[revisionDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("revisionNo")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.SpaceRevision, 0, len(docs))
	for _, r := range docs {
		changes := make([]api.RevisionChange, 0, len(r.Changes))
		for _, c := range r.Changes {
			changes = append(changes, api.RevisionChange{
				Op:          c.Op,
				NodeID:      c.NodeID,
				Kind:        c.Kind,
				Path:        c.Path,
				OldPath:     c.OldPath,
				ParentID:    c.ParentID,
				OldParentID: c.OldParentID,
				VersionNo:   c.VersionNo,
				OldBlobHash: c.OldBlobHash,
				NewBlobHash: c.NewBlobHash,
				SizeBytes:   c.SizeBytes,
			})
		}
		out = append(out, api.SpaceRevision{
			SpaceID:        r.SpaceID,
			RevisionNo:     r.RevisionNo,
			ActorAccountID: r.ActorAccountID,
			Source:         r.Source,
			ClientID:       r.ClientID,
			Summary:        r.Summary,
			Changes:        changes,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, total, nil
}

func (s *Store) ListTrash(ctx context.Context, spaceID string, actor api.Actor, page, pageSize int) ([]api.Node, int64, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	// Show top-level deleted roots (those with originalPath recorded) that caller can browse/restore.
	all, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Exists("deletedAt", true),
			datastore.Exists("originalPath", true),
			datastore.Ne("originalPath", ""),
		),
		datastore.WithSort(datastore.Desc("deletedAt")),
		datastore.WithLimit(500),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	targets := make([]ACLNodeTarget, 0, len(all))
	for _, d := range all {
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	decisions, err := s.acl.EvaluateBatch(ctx, spaceID, actor.AccountID, actor.SuperAdmin, targets)
	if err != nil {
		return nil, 0, err
	}
	visible := make([]api.Node, 0, len(all))
	for _, d := range all {
		dec := decisions[d.NodeID]
		if !hasCap(dec, capHistoryRestore) && !hasCap(dec, capDelete) && !hasCap(dec, capManageACL) {
			continue
		}
		visible = append(visible, toNode(d, dec))
	}
	total := int64(len(visible))
	start := (page - 1) * pageSize
	if start >= len(visible) {
		return []api.Node{}, total, nil
	}
	end := min(start+pageSize, len(visible))
	return visible[start:end], total, nil
}

func (s *Store) RestoreTrashNode(ctx context.Context, spaceID, nodeID, targetParentID, newName string, actor api.Actor, now int64) (api.Node, error) {
	if !actor.ScopeAllowed("history:restore") {
		return api.Node{}, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", true),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.Node{}, err
	}
	if !found {
		return api.Node{}, api.ErrNotFound
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capHistoryRestore); err != nil {
		return api.Node{}, err
	}
	destParent := strings.TrimSpace(targetParentID)
	if destParent == "" {
		destParent = doc.OriginalParentID
	}
	// If original parent no longer exists (or is deleted), fall back to root if caller requested default.
	if destParent != "" {
		if _, err := s.loadActiveNode(ctx, spaceID, destParent); err != nil {
			if targetParentID == "" {
				destParent = ""
			} else {
				return api.Node{}, api.ErrNotFound
			}
		}
	}
	pid, newAnc, parentPath, err := s.resolveParentForCreate(ctx, spaceID, destParent, actor)
	if err != nil {
		return api.Node{}, err
	}
	dispName, normName := doc.Name, doc.NormalizedName
	if strings.TrimSpace(newName) != "" {
		d, n, ok := spaces.ValidateNodeName(newName)
		if !ok {
			return api.Node{}, api.ErrInvalidName
		}
		dispName, normName = d, n
	}
	var restored nodeDoc
	var revNo int64
	var movedAncestors map[string][]string
	err = s.withACLLifecycle(
		ctx,
		func(txCtx context.Context, txStore datastore.Store) error {
			nodesCol := txStore.Collection(colNodes)
			fauFound, err := nodesCol.FindOneAndUpdate(
				txCtx,
				datastore.And(
					datastore.Eq("spaceId", spaceID),
					datastore.Eq("nodeId", doc.NodeID),
					datastore.Exists("deletedAt", true),
				),
				datastore.NewUpdate().
					Set("active", true).
					Set("parentId", pid).
					Set("ancestorIds", newAnc).
					Set("name", dispName).
					Set("normalizedName", normName).
					Set("updatedBy", actor.AccountID).
					Set("updatedAt", now).
					Unset("deletedAt").
					Unset("deletedBy").
					Unset("deleteBatchId").
					Unset("originalParentId").
					Unset("originalPath"),
				&restored,
				datastore.WithReturnAfter(true),
			)
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
			}
			if err != nil {
				return err
			}
			if !fauFound {
				return api.ErrNotFound
			}
			var restoredBytes int64
			if restored.Kind == api.NodeKindFile {
				restoredBytes += max(restored.SizeBytes, 0)
			}
			movedAncestors = map[string][]string{restored.NodeID: slices.Clone(newAnc)}
			if canHostChildNodes(doc) && doc.DeleteBatchID != "" {
				children, err := datastore.FindAll[nodeDoc](
					txCtx,
					nodesCol,
					datastore.And(
						datastore.Eq("spaceId", spaceID),
						datastore.ArrayContains("ancestorIds", doc.NodeID),
						datastore.Eq("deleteBatchId", doc.DeleteBatchID),
					),
					datastore.WithPrimaryRead(),
				)
				if err != nil {
					return err
				}
				// rtt-guard:bounded per-descendant ancestor path restore on folder undelete
				for _, c := range children {
					if c.Kind == api.NodeKindFile {
						restoredBytes += max(c.SizeBytes, 0)
					}
					idx := slices.Index(c.AncestorIDs, doc.NodeID)
					rebuilt := c.AncestorIDs
					if idx >= 0 {
						rebuilt = append(slices.Clone(newAnc), c.AncestorIDs[idx:]...)
					}
					if _, err := nodesCol.UpdateOne(
						txCtx,
						datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", c.NodeID)),
						datastore.NewUpdate().
							Set("active", true).
							Set("ancestorIds", rebuilt).
							Set("updatedAt", now).
							Unset("deletedAt").
							Unset("deletedBy").
							Unset("deleteBatchId"),
					); err != nil {
						return err
					}
					movedAncestors[c.NodeID] = rebuilt
				}
			}
			if err := s.adjustSpaceUsageTx(txCtx, txStore, spaceID, restoredBytes, -restoredBytes, 0); err != nil {
				return err
			}
			if canHostChildNodes(restored) {
				restoredID := restored.NodeID
				datastore.AfterCommit(txCtx, func() {
					s.invalidateNodeName(spaceID, restoredID)
				})
			}
			revNo, err = s.nextSpaceRevision(txCtx, txStore, spaceID, now)
			if err != nil {
				return err
			}
			return s.recordRevision(txCtx, txStore, spaceID, revNo, actor.AccountID, api.SourceRestore, "", "Restore "+dispName, []revisionChangeDoc{{
				Op:          "restore",
				NodeID:      restored.NodeID,
				Kind:        restored.Kind,
				Path:        joinPath(parentPath, dispName),
				ParentID:    pid,
				VersionNo:   restored.CurrentVersionNo,
				NewBlobHash: restored.BlobHash,
				SizeBytes:   restored.SizeBytes,
			}}, now)
		},
		func(hookCtx context.Context) error {
			return s.aclLifecycle.SyncNodeAncestors(hookCtx, spaceID, movedAncestors, now)
		},
		nil,
	)
	if err != nil {
		return api.Node{}, err
	}
	s.publishSpaceUpdated(ctx, spaceID, revNo, api.SourceRestore, actor.AccountID, restored.NodeID, spaceUpdateMeta{
		versionNo: restored.CurrentVersionNo,
		blobHash:  restored.BlobHash,
		updatedAt: restored.UpdatedAt,
		updatedBy: restored.UpdatedBy,
	})
	if s.lifecycleHooks != nil {
		restoredIDs := make([]string, 0, len(movedAncestors)+1)
		restoredIDs = append(restoredIDs, restored.NodeID)
		for id := range movedAncestors {
			if id != restored.NodeID {
				restoredIDs = append(restoredIDs, id)
			}
		}
		s.lifecycleHooks.OnRestore(ctx, spaceID, restoredIDs, now)
	}
	s.emitDomainEvent(ctx, "node.restored", spaceID, restored.NodeID, actor.AccountID, map[string]any{
		"name": restored.Name, "kind": restored.Kind, "blobHash": restored.BlobHash, "versionNo": restored.CurrentVersionNo,
	})
	dec, _ := s.evalNode(ctx, spaceID, restored.NodeID, restored.AncestorIDs, actor)
	return toNode(restored, dec), nil
}

func (s *Store) PurgeTrashNode(ctx context.Context, spaceID, nodeID string, actor api.Actor, now int64) error {
	if !actor.ScopeAllowed("files:delete") {
		return api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", true),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capManageACL); err != nil {
		return err
	}
	if err := s.checkRetention(ctx, spaceID, doc.NodeID, doc.AncestorIDs, doc.OwnerAccountID, doc.CreatedAt, "purge", actor.SuperAdmin); err != nil {
		return err
	}
	if err := s.checkLocksBatch(ctx, spaceID, []string{doc.NodeID}, actor.AccountID); err != nil {
		return err
	}
	if err := s.validateFolderDescendantsForDelete(ctx, st, spaceID, doc, actor, true); err != nil {
		return err
	}
	var purgedIDs []string
	err = s.withACLLifecycle(
		ctx,
		func(txCtx context.Context, txStore datastore.Store) error {
			nodesCol := txStore.Collection(colNodes)
			purgedIDs = []string{doc.NodeID}
			var purgedTrashBytes int64
			if doc.Kind == api.NodeKindFile {
				purgedTrashBytes += max(doc.SizeBytes, 0)
			}
			if canHostChildNodes(doc) {
				rows, err := datastore.FindAll[nodeDoc](
					txCtx,
					nodesCol,
					datastore.And(
						datastore.Eq("spaceId", spaceID),
						datastore.ArrayContains("ancestorIds", doc.NodeID),
						datastore.Exists("deletedAt", true),
					),
					datastore.WithPrimaryRead(),
				)
				if err != nil {
					return err
				}
				for _, row := range rows {
					if row.NodeID != "" {
						purgedIDs = append(purgedIDs, row.NodeID)
						if row.Kind == api.NodeKindFile {
							purgedTrashBytes += max(row.SizeBytes, 0)
						}
					}
				}
			}
			delFilter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", purgedIDs...))
			if _, err := nodesCol.DeleteMany(txCtx, delFilter); err != nil {
				return err
			}
			if _, err := txStore.Collection(colVersions).DeleteMany(txCtx, delFilter); err != nil {
				return err
			}
			if _, err := txStore.Collection(colShares).DeleteMany(txCtx, delFilter); err != nil {
				return err
			}
			if purgedTrashBytes > 0 {
				if err := s.adjustSpaceUsageTx(txCtx, txStore, spaceID, 0, -purgedTrashBytes, 0); err != nil {
					return err
				}
			}
			return nil
		},
		func(hookCtx context.Context) error {
			return s.aclLifecycle.PurgeNodeRules(hookCtx, spaceID, purgedIDs, now)
		},
		nil,
	)
	if err != nil {
		return err
	}
	s.cleanupNodeLinks(ctx, spaceID, purgedIDs)
	if s.lifecycleHooks != nil {
		s.lifecycleHooks.PurgeNodes(ctx, spaceID, purgedIDs)
	}
	return nil
}

// --- Controlled Shares ---

func compareSharePassword(hash, password string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

func hashShareToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Store) CreateShare(ctx context.Context, in api.CreateShareInput) (api.ShareLink, string, error) {
	ctx = hotcache.WithFreshReads(ctx)
	doc, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	dec, err := s.canDelegate(ctx, doc, in.Actor, false)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	mode := in.Mode
	if mode == "" {
		mode = api.ShareModePreviewOnly
	}
	if mode != api.ShareModePreviewOnly && mode != api.ShareModePreviewAndDL {
		return api.ShareLink{}, "", api.ErrInvalidInput
	}
	// Never allow a user who lacks download permission to mint a download-enabled share link!
	if mode == api.ShareModePreviewAndDL && (!hasCap(dec, capDownload) || !in.Actor.ScopeAllowed("files:download")) {
		return api.ShareLink{}, "", api.ErrForbidden
	}
	scope := in.AccessScope
	if scope == "" {
		scope = api.ShareScopeInternal
	}
	if scope != api.ShareScopeInternal && scope != api.ShareScopePublic {
		return api.ShareLink{}, "", api.ErrInvalidInput
	}
	policy, err := s.readSharePolicy(ctx)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	if scope == api.ShareScopePublic && !policy.AllowPublicShares {
		return api.ShareLink{}, "", api.ErrPublicSharesDisabled
	}
	sp, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	sensPol, err := s.resolveNodeSensitivity(ctx, sp, doc)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	if err := checkSensitivityShare(sensPol, scope, mode); err != nil {
		return api.ShareLink{}, "", err
	}
	var passHash string
	if pw := strings.TrimSpace(in.Password); pw != "" {
		if len(pw) > 72 {
			return api.ShareLink{}, "", api.ErrInvalidInput
		}
		h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		if err != nil {
			return api.ShareLink{}, "", err
		}
		passHash = string(h)
	}
	var tokenBytes [24]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return api.ShareLink{}, "", err
	}
	rawToken := "ks_" + base64.RawURLEncoding.EncodeToString(tokenBytes[:])
	shareID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.ShareLink{}, "", err
	}
	st, err := s.store()
	if err != nil {
		return api.ShareLink{}, "", err
	}
	var tokenCiphertext string
	if s.allowTokenRevealAfterCreate(ctx) {
		tokenCiphertext = s.sealShareToken(shareID, rawToken)
	}
	sd := shareDoc{
		Revision: 1, RootEpoch: doc.ShareEpoch, CreatedWithOverride: in.Actor.SuperAdmin,
		ShareID:         shareID,
		TokenHash:       hashShareToken(rawToken),
		TokenCiphertext: tokenCiphertext,
		SpaceID:         in.SpaceID,
		NodeID:       in.NodeID,
		Mode:         mode,
		AccessScope:  scope,
		PasswordHash: passHash,
		ExpiresAt:    in.ExpiresAt,
		MaxViews:     in.MaxViews,
		ViewCount:    0,
		CreatedBy:    in.Actor.AccountID,
		CreatedAt:    in.Now,
	}
	if in.MaxViews < 0 || (in.ExpiresAt != nil && *in.ExpiresAt <= in.Now) {
		return api.ShareLink{}, "", api.ErrInvalidInput
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		root, err := s.loadActiveNode(tx, in.SpaceID, in.NodeID)
		if err != nil {
			return err
		}
		if root.ShareEpoch != doc.ShareEpoch {
			return api.ErrConflict
		}
		sd.Attachments, err = s.approveAttachments(tx, root, in.AttachmentNodeIDs, in.DocumentVersionNo, in.Actor, in.Actor, mode == api.ShareModePreviewAndDL, policy)
		if err != nil {
			return err
		}
		return st.Collection(colShares).Insert(tx, sd)
	})
	if err != nil {
		return api.ShareLink{}, "", err
	}
	return toShareLink(sd), rawToken, nil
}

func (s *Store) allowTokenRevealAfterCreate(ctx context.Context) bool {
	if s == nil || s.runtimeCfg == nil {
		return true
	}
	cfg, _, err := runtimecfg.Load(ctx, s.runtimeCfg, "site.portal", struct {
		AllowTokenRevealAfterCreate bool `json:"allowTokenRevealAfterCreate"`
	}{AllowTokenRevealAfterCreate: true})
	if err != nil {
		return true
	}
	return cfg.AllowTokenRevealAfterCreate
}

func (s *Store) sealShareToken(shareID, rawToken string) string {
	if s == nil || s.cipher == nil || !s.cipher.Enabled() || rawToken == "" {
		return ""
	}
	sealed, err := s.cipher.Encrypt([]byte(rawToken), []byte("share:"+shareID))
	if err != nil {
		return ""
	}
	return sealed
}

func (s *Store) openShareToken(shareID, ciphertext string) string {
	if s == nil || s.cipher == nil || !s.cipher.Enabled() || ciphertext == "" {
		return ""
	}
	plain, err := s.cipher.Decrypt(ciphertext, []byte("share:"+shareID))
	if err != nil {
		return ""
	}
	return string(plain)
}

func toShareLink(d shareDoc) api.ShareLink {
	return api.ShareLink{
		Revision: d.Revision, AttachmentNodeIDs: attachmentIDs(d),
		ShareID:     d.ShareID,
		SpaceID:     d.SpaceID,
		NodeID:      d.NodeID,
		Mode:        d.Mode,
		AccessScope: d.AccessScope,
		HasPassword: d.PasswordHash != "",
		ExpiresAt:   d.ExpiresAt,
		MaxViews:    d.MaxViews,
		ViewCount:   d.ViewCount,
		CreatedBy:   d.CreatedBy,
		CreatedAt:   d.CreatedAt,
		RevokedAt:   d.RevokedAt,
	}
}

func (s *Store) ListShares(ctx context.Context, spaceID string, actor api.Actor) ([]api.ShareLink, error) {
	links, _, err := s.ListNodeShares(ctx, spaceID, "", actor, 1, 100)
	return links, err
}

func (s *Store) ListNodeShares(ctx context.Context, spaceID, nodeID string, actor api.Actor, page, pageSize int) ([]api.ShareLink, int64, error) {
	ctx = hotcache.WithFreshReads(ctx)
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
	if err != nil {
		return nil, 0, err
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filters := []datastore.Filter{
		datastore.Eq("spaceId", spaceID),
		datastore.Exists("revokedAt", false),
	}
	if !hasCap(dec, capManageACL) {
		filters = append(filters, datastore.Eq("createdBy", actor.AccountID))
	}
	if nodeID != "" {
		filters = append(filters, datastore.Eq("nodeId", nodeID))
	}
	if page < 1 || pageSize < 1 || pageSize > 100 {
		return nil, 0, api.ErrInvalidInput
	}
	total, err := st.Collection(colShares).Count(ctx, datastore.And(filters...))
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[shareDoc](
		ctx,
		st.Collection(colShares),
		datastore.And(filters...),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64(page-1)*int64(pageSize)), datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	epochs, err := currentAttachmentEpochs(ctx, st, spaceID, docs)
	if err != nil {
		return nil, 0, err
	}
	reveal := s.allowTokenRevealAfterCreate(ctx)
	out := make([]api.ShareLink, 0, len(docs))
	for _, d := range docs {
		d.Attachments = currentAttachments(d, epochs)
		link := toShareLink(d)
		if reveal && (d.CreatedBy == actor.AccountID || hasCap(dec, capManageACL)) {
			link.Token = s.openShareToken(d.ShareID, d.TokenCiphertext)
		}
		out = append(out, link)
	}
	return out, total, nil
}

func (s *Store) RevokeShare(ctx context.Context, spaceID, shareID string, actor api.Actor, now int64) error {
	ctx = hotcache.WithFreshReads(ctx)
	st, err := s.store()
	if err != nil {
		return err
	}
	col := st.Collection(colShares)
	var d shareDoc
	found, err := col.FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("shareId", shareID)),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if d.CreatedBy != actor.AccountID {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
			return err
		}
	}
	_, err = col.UpdateOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("shareId", shareID)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	return err
}

func (s *Store) renderShareWatermark(sp spaceDoc, node nodeDoc, d shareDoc, actor api.Actor) (bool, string) {
	enabled := sp.WatermarkEnabled || d.Mode == api.ShareModePreviewOnly
	return enabled, s.watermarkText(sp, node.Name, actor, d.Mode == api.ShareModePreviewOnly)
}

func (s *Store) watermarkText(sp spaceDoc, fileName string, actor api.Actor, force bool) string {
	if !sp.WatermarkEnabled && !force {
		return ""
	}
	name := strings.TrimSpace(actor.DisplayName)
	if name == "" {
		name = strings.TrimSpace(actor.Watermark)
	}
	if name == "" {
		name = actor.AccountID
	}
	if name == "" {
		name = "Shared Preview"
	}
	return spaces.RenderWatermarkTemplate(sp.WatermarkTemplate, spaces.WatermarkVars{
		UserName: name, UID: actor.UID, Email: actor.Email, SpaceName: sp.Name, FileName: fileName,
		ClientIP: actor.ClientIP, Now: clock.Now(s.clock),
	})
}

func (s *Store) PeekShare(ctx context.Context, rawToken, authenticatedAccountID string, now int64) (api.ShareInfo, error) {
	ctx = hotcache.WithFreshReads(ctx)
	st, err := s.store()
	if err != nil {
		return api.ShareInfo{}, err
	}
	var d shareDoc
	found, err := st.Collection(colShares).FindOne(
		ctx,
		datastore.Eq("tokenHash", hashShareToken(strings.TrimSpace(rawToken))),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.ShareInfo{}, err
	}
	if !found {
		return api.ShareInfo{}, api.ErrNotFound
	}
	expired := d.RevokedAt != nil || (d.ExpiresAt != nil && *d.ExpiresAt > 0 && *d.ExpiresAt <= now) || (d.MaxViews > 0 && d.ViewCount >= d.MaxViews)
	requiresAuth := d.AccessScope == api.ShareScopeInternal && authenticatedAccountID == ""
	requiresPassword := d.PasswordHash != ""
	info := api.ShareInfo{
		ShareID:          d.ShareID,
		AccessScope:      d.AccessScope,
		Mode:             d.Mode,
		RequiresAuth:     requiresAuth,
		RequiresPassword: requiresPassword,
		Expired:          expired,
		ExpiresAt:        d.ExpiresAt,
		MaxViews:         d.MaxViews,
		ViewCount:        d.ViewCount,
	}
	if !expired && !requiresAuth && !requiresPassword {
		sp, err := s.loadActiveSpace(ctx, d.SpaceID)
		if err != nil {
			return info, err
		}
		policy, err := s.readSharePolicy(ctx)
		if err != nil {
			return info, err
		}
		if sp.ArchivedAt != nil || d.AccessScope == api.ShareScopePublic && !policy.AllowPublicShares {
			info.Expired = true
			return info, nil
		}
		root, err := s.loadActiveNode(ctx, d.SpaceID, d.NodeID)
		if err != nil {
			return info, err
		}
		issuer, err := s.activeIssuer(ctx, d, now)
		if err != nil {
			return info, err
		}
		if root.ShareEpoch != d.RootEpoch {
			info.Expired = true
			return info, nil
		}
		if _, err = s.canDelegate(ctx, root, issuer, false); err != nil {
			return info, api.ErrNotFound
		}
		info.Kind, info.Name = root.Kind, root.Name
	}
	return info, nil
}

func (s *Store) ListShareTree(ctx context.Context, rawToken, password, parentID string, actor api.Actor, now int64, page, pageSize int) ([]api.ShareNodeItem, int64, error) {
	var items []api.ShareNodeItem
	var total int64
	_, err := s.withShareView(ctx, rawToken, password, actor, now, func(d shareAccess, root nodeDoc, _ spaceDoc, issuer api.Actor, _ shareView) error {
		var err error
		items, total, err = s.readShareTree(ctx, d, root, parentID, issuer, page, pageSize)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Store) readShareTree(ctx context.Context, d shareAccess, rootNode nodeDoc, parentID string, issuer api.Actor, page, pageSize int) ([]api.ShareNodeItem, int64, error) {
	if rootNode.Kind != api.NodeKindFolder {
		return nil, 0, api.ErrNotAFolder
	}
	if _, err := s.shareTarget(ctx, d, rootNode, rootNode.NodeID, issuer); err != nil {
		return nil, 0, err
	}
	targetParentID := strings.TrimSpace(parentID)
	if targetParentID == "" {
		targetParentID = rootNode.NodeID
	}
	if targetParentID != rootNode.NodeID {
		targetNode, err := s.shareTarget(ctx, d, rootNode, targetParentID, issuer)
		if err != nil {
			return nil, 0, err
		}
		if targetNode.Kind != api.NodeKindFolder {
			return nil, 0, api.ErrNotAFolder
		}
		if !slices.Contains(targetNode.AncestorIDs, rootNode.NodeID) {
			return nil, 0, api.ErrNotFound
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.And(
		datastore.Eq("spaceId", d.SpaceID),
		datastore.Eq("parentId", targetParentID),
		datastore.Exists("deletedAt", false),
	)
	if page < 1 || pageSize < 1 || pageSize > 100 {
		return nil, 0, api.ErrInvalidInput
	}
	start := int64(page-1) * int64(pageSize)
	items := make([]api.ShareNodeItem, 0, pageSize)
	var total int64
	for offset := int64(0); ; offset += shareReadBatchSize {
		nodes, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes), filter, datastore.WithPrimaryRead(), datastore.WithSort(datastore.Asc("kind"), datastore.Asc("normalizedName"), datastore.Asc("nodeId")), datastore.WithSkip(offset), datastore.WithLimit(shareReadBatchSize))
		if err != nil {
			return nil, 0, err
		}
		if len(nodes) == 0 {
			break
		}
		targets := make([]ACLNodeTarget, 0, len(nodes))
		for _, n := range nodes {
			targets = append(targets, ACLNodeTarget{NodeID: n.NodeID, AncestorIDs: n.AncestorIDs})
		}
		decisions, err := s.acl.EvaluateBatch(ctx, d.SpaceID, issuer.AccountID, issuer.SuperAdmin, targets)
		if err != nil {
			return nil, 0, err
		}
		for _, nd := range nodes {
			if dec := decisions[nd.NodeID]; !hasCap(dec, capPreview) || !hasCap(dec, capShare) {
				continue
			}
			if total >= start && len(items) < pageSize {
				items = append(items, api.ShareNodeItem{NodeID: nd.NodeID, ParentID: nd.ParentID, Name: nd.Name, Kind: nd.Kind, SizeBytes: nd.SizeBytes, MIMEType: nd.MIMEType, PreviewKind: nd.PreviewKind, UpdatedAt: nd.UpdatedAt})
			}
			total++
		}
		if len(nodes) < shareReadBatchSize {
			break
		}
	}
	return items, total, nil
}

// --- Background Workers (Blob References + Expired Trash Purge) ---

func ReferencedBlobHashes(ctx context.Context, st datastore.Store) (map[string]struct{}, error) {
	hashes := make(map[string]struct{})
	filter := datastore.And(datastore.Exists("blobHash", true), datastore.Ne("blobHash", ""))
	for _, colName := range []string{colNodes, colVersions} {
		// rtt-guard:bounded fixed 2-collection scan for referenced node and version blob hashes
		rows, err := datastore.FindAll[struct {
			BlobHash string `json:"blobHash"`
		}](
			ctx,
			st.Collection(colName),
			filter,
			datastore.WithProjection("blobHash"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.BlobHash != "" {
				hashes[row.BlobHash] = struct{}{}
			}
		}
	}
	impRows, err := datastore.FindAll[struct {
		SourceBlobHash string `json:"sourceBlobHash"`
	}](
		ctx,
		st.Collection(colImportJobs),
		datastore.And(
			datastore.In("status", api.ImportStatusQueued, api.ImportStatusRunning),
			datastore.Exists("sourceBlobHash", true),
			datastore.Ne("sourceBlobHash", ""),
		),
		datastore.WithProjection("sourceBlobHash"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range impRows {
		if row.SourceBlobHash != "" {
			hashes[row.SourceBlobHash] = struct{}{}
		}
	}
	return hashes, nil
}

func PurgeExpiredTrash(ctx context.Context, router datastore.Router, handle datastore.Handle, aclLifecycle ACLLifecycle, now int64) (int64, error) {
	return PurgeExpiredTrashWithRetention(ctx, router, handle, aclLifecycle, nil, now)
}

func PurgeExpiredTrashWithRetention(ctx context.Context, router datastore.Router, handle datastore.Handle, aclLifecycle ACLLifecycle, retention RetentionGuard, now int64) (int64, error) {
	st, err := handle.Store()
	if err != nil {
		return 0, err
	}
	allSpaces, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return 0, err
	}
	var totalPurged int64
	// rtt-guard:bounded background maintenance job purging expired trash per space
	for _, sp := range allSpaces {
		days := sp.TrashRetentionDays
		if days <= 0 {
			days = defaultTrashRetentionDays
		}
		cutoff := now - int64(days)*int64(24*time.Hour/time.Millisecond)
		rows, err := datastore.FindAll[nodeDoc](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", sp.SpaceID),
				datastore.Exists("deletedAt", true),
				datastore.Lte("deletedAt", cutoff),
			),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return totalPurged, err
		}
		ids := make([]string, 0, len(rows))
		var purgedTrashBytes int64
		for _, row := range rows {
			if row.NodeID == "" {
				continue
			}
			if retention != nil {
				res, rErr := retention.CheckAllowed(ctx, RetentionCheckInput{
					SpaceID:        sp.SpaceID,
					NodeID:         row.NodeID,
					AncestorIDs:    row.AncestorIDs,
					OwnerAccountID: row.OwnerAccountID,
					NodeCreatedAt:  row.CreatedAt,
					Operation:      "purge",
				})
				if rErr != nil || !res.Allowed {
					// Fail closed: skip protected nodes under Legal Hold or WORM retention.
					continue
				}
			}
			ids = append(ids, row.NodeID)
			if row.Kind == api.NodeKindFile {
				purgedTrashBytes += max(row.SizeBytes, 0)
			}
		}
		if len(ids) == 0 {
			continue
		}
		var aclHook func(context.Context) error
		if aclLifecycle != nil {
			spaceID := sp.SpaceID
			nodeIDs := ids
			aclHook = func(hookCtx context.Context) error {
				return aclLifecycle.PurgeNodeRules(hookCtx, spaceID, nodeIDs, now)
			}
		}
		if err := runWithACLLifecycle(
			ctx,
			router,
			handle,
			aclLifecycle,
			func(txCtx context.Context, txStore datastore.Store) error {
				delFilter := datastore.And(datastore.Eq("spaceId", sp.SpaceID), datastore.In("nodeId", ids...))
				if _, err := txStore.Collection(colNodes).DeleteMany(txCtx, delFilter); err != nil {
					return err
				}
				// Best-effort cleanup of orphaned versions and shares after expired nodes were removed.
				_, _ = txStore.Collection(colVersions).DeleteMany(txCtx, delFilter)
				_, _ = txStore.Collection(colShares).DeleteMany(txCtx, delFilter)
				if purgedTrashBytes > 0 {
					if err := adjustSpaceUsageRawTx(txCtx, txStore, sp.SpaceID, 0, -purgedTrashBytes, 0); err != nil {
						return err
					}
				}
				return nil
			},
			aclHook,
			nil,
		); err != nil {
			return totalPurged, err
		}
		totalPurged += int64(len(ids))
	}
	return totalPurged, nil
}
