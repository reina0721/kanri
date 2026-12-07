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

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/crypto/bcrypt"
)

func (s *Store) nextSpaceRevision(txCtx context.Context, spaceID string, now int64) (int64, error) {
	var updated spaceDoc
	err := s.spacesCol().FindOneAndUpdate(
		txCtx,
		bson.M{"spaceId": spaceID},
		bson.M{
			"$inc": bson.M{"headRevision": int64(1)},
			"$set": bson.M{"updatedAt": now},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, api.ErrNotFound
	}
	return updated.HeadRevision, err
}

func (s *Store) recordRevision(txCtx context.Context, spaceID string, revNo int64, actorID, source, clientID, summary string, changes []revisionChangeDoc, now int64) error {
	_, err := s.revisionsCol().InsertOne(txCtx, revisionDoc{
		SpaceID:        spaceID,
		RevisionNo:     revNo,
		ActorAccountID: actorID,
		Source:         source,
		ClientID:       clientID,
		Summary:        summary,
		Changes:        changes,
		CreatedAt:      now,
	})
	return err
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
	if parent.Kind != api.NodeKindFolder {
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
	parentID, ancestors, parentPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.ParentID, in.Actor)
	if err != nil {
		return api.Node{}, err
	}
	nodeID, err := spaces.NewID(time.UnixMilli(in.Now))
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
		Kind:             api.NodeKindFolder,
		Active:           true,
		CurrentVersionNo: 0,
		CreatedBy:        in.Actor.AccountID,
		CreatedAt:        in.Now,
		UpdatedBy:        in.Actor.AccountID,
		UpdatedAt:        in.Now,
	}
	var revNo int64
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		if _, err := s.nodesCol().InsertOne(txCtx, doc); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
			}
			return err
		}
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, in.SpaceID, in.Now)
		if revErr != nil {
			return revErr
		}
		return s.recordRevision(txCtx, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", "Create folder "+dispName, []revisionChangeDoc{{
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
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize)
	dec, _ := s.evalNode(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor)
	return toNode(doc, dec), nil
}

type resolvedBlob struct {
	info     BlobInfo
	mimeType string
}

func (s *Store) resolveContentBlob(ctx context.Context, inlineText *string, blobHash, filename, mimeType, actorID string, now int64) (resolvedBlob, error) {
	if inlineText != nil {
		mt := strings.TrimSpace(mimeType)
		if mt == "" {
			mt = spaces.DefaultMIMEForName(filename)
		}
		info, err := s.blobs.PutBytes(ctx, []byte(*inlineText), mt, actorID, now)
		return resolvedBlob{info: info, mimeType: mt}, err
	}
	info, found, err := s.blobs.GetBlob(ctx, blobHash)
	if err != nil {
		return resolvedBlob{}, api.ErrInvalidInput
	}
	if !found {
		return resolvedBlob{}, api.ErrBlobMissing
	}
	mt := strings.TrimSpace(mimeType)
	if mt == "" {
		mt = info.MIMEType
	}
	if mt == "" {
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
	parentID, ancestors, parentPath, err := s.resolveParentForCreate(ctx, in.SpaceID, in.ParentID, in.Actor)
	if err != nil {
		return api.Node{}, err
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
	nodeID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Node{}, err
	}
	versionID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Node{}, err
	}
	source := api.SourceWebUpload
	if in.InlineText != nil {
		source = api.SourceWebEdit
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
		Tags:             spaces.NormalizeTags(in.Tags),
		CreatedBy:        in.Actor.AccountID,
		CreatedAt:        in.Now,
		UpdatedBy:        in.Actor.AccountID,
		UpdatedAt:        in.Now,
	}
	var revNo int64
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		// Strictly rejects duplicate name so create-only users can NEVER silently overwrite existing files!
		if _, err := s.nodesCol().InsertOne(txCtx, doc); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
			}
			return err
		}
		var revErr error
		revNo, revErr = s.nextSpaceRevision(txCtx, in.SpaceID, in.Now)
		if revErr != nil {
			return revErr
		}
		if _, err := s.versionsCol().InsertOne(txCtx, versionDoc{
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
		return s.recordRevision(txCtx, in.SpaceID, revNo, in.Actor.AccountID, source, "", "Add file "+dispName, []revisionChangeDoc{{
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
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source)
	dec, _ := s.evalNode(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor)
	return toNode(doc, dec), nil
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
	if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capEdit); err != nil {
		return api.Node{}, err
	}
	resolved, err := s.resolveContentBlob(ctx, in.InlineText, in.BlobHash, doc.Name, in.MIMEType, in.Actor.AccountID, in.Now)
	if err != nil {
		return api.Node{}, err
	}
	blobInfo, mimeType := resolved.info, resolved.mimeType
	versionID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Node{}, err
	}
	source := api.SourceWebUpload
	if in.InlineText != nil {
		source = api.SourceWebEdit
	}
	fullPath := s.buildNodePath(ctx, in.SpaceID, doc)
	var updated nodeDoc
	var revNo int64
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		var cur nodeDoc
		if err := s.nodesCol().FindOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": in.NodeID, "deletedAt": bson.M{"$exists": false}}).Decode(&cur); err != nil {
			if errors.Is(err, mongo.ErrNoDocuments) {
				return api.ErrNotFound
			}
			return err
		}
		if in.BaseVersionNo > 0 && cur.CurrentVersionNo != in.BaseVersionNo {
			return api.ConflictError{
				Reason:           "version_mismatch",
				CurrentVersionNo: cur.CurrentVersionNo,
				CurrentBlobHash:  cur.BlobHash,
				CurrentPath:      fullPath,
			}
		}
		nextVer := cur.CurrentVersionNo + 1
		err := s.nodesCol().FindOneAndUpdate(
			txCtx,
			bson.M{"spaceId": in.SpaceID, "nodeId": in.NodeID, "currentVersionNo": cur.CurrentVersionNo, "deletedAt": bson.M{"$exists": false}},
			bson.M{"$set": bson.M{
				"currentVersionNo": nextVer,
				"blobHash":         blobInfo.SHA256,
				"sizeBytes":        blobInfo.SizeBytes,
				"mimeType":         mimeType,
				"previewKind":      spaces.ClassifyPreviewKind(cur.Name, mimeType),
				"etag":             blobInfo.SHA256,
				"updatedBy":        in.Actor.AccountID,
				"updatedAt":        in.Now,
			}},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&updated)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ConflictError{Reason: "version_mismatch", CurrentVersionNo: cur.CurrentVersionNo, CurrentBlobHash: cur.BlobHash, CurrentPath: fullPath}
		}
		if err != nil {
			return err
		}
		revNo, err = s.nextSpaceRevision(txCtx, in.SpaceID, in.Now)
		if err != nil {
			return err
		}
		if _, err := s.versionsCol().InsertOne(txCtx, versionDoc{
			VersionID:      versionID,
			SpaceID:        in.SpaceID,
			NodeID:         cur.NodeID,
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
		return s.recordRevision(txCtx, in.SpaceID, revNo, in.Actor.AccountID, source, "", "Update "+cur.Name, []revisionChangeDoc{{
			Op:          "modify",
			NodeID:      cur.NodeID,
			Kind:        api.NodeKindFile,
			Path:        fullPath,
			ParentID:    cur.ParentID,
			VersionNo:   nextVer,
			OldBlobHash: cur.BlobHash,
			NewBlobHash: blobInfo.SHA256,
			SizeBytes:   blobInfo.SizeBytes,
		}}, in.Now)
	})
	if err != nil {
		return api.Node{}, err
	}
	s.publishSpaceUpdated(ctx, in.SpaceID, revNo, source)
	dec, _ := s.evalNode(ctx, in.SpaceID, updated.NodeID, updated.AncestorIDs, in.Actor)
	return toNode(updated, dec), nil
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
	} else {
		if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capEdit); err != nil {
			return api.Node{}, err
		}
	}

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
	movedAncestors := make(map[string][]string)

	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		set := bson.M{
			"name":           newName,
			"normalizedName": newNorm,
			"parentId":       newParentID,
			"ancestorIds":    newAncestors,
			"updatedBy":      in.Actor.AccountID,
			"updatedAt":      in.Now,
		}
		if doc.Kind == api.NodeKindFile && newName != doc.Name {
			set["previewKind"] = spaces.ClassifyPreviewKind(newName, doc.MIMEType)
		}
		if in.HasTags {
			set["tags"] = spaces.NormalizeTags(in.Tags)
		}
		err := s.nodesCol().FindOneAndUpdate(
			txCtx,
			bson.M{"spaceId": in.SpaceID, "nodeId": in.NodeID, "deletedAt": bson.M{"$exists": false}},
			bson.M{"$set": set},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&updated)
		if mongo.IsDuplicateKeyError(err) {
			return api.ConflictError{Reason: "name_exists", CurrentPath: newPath}
		}
		if err != nil {
			return err
		}
		if moving {
			movedAncestors[updated.NodeID] = slices.Clone(newAncestors)
			if doc.Kind == api.NodeKindFolder {
				cur, err := s.nodesCol().Find(txCtx, bson.M{"spaceId": in.SpaceID, "ancestorIds": doc.NodeID})
				if err != nil {
					return err
				}
				var descendants []nodeDoc
				for cur.Next(txCtx) {
					var d nodeDoc
					if err := cur.Decode(&d); err != nil {
						_ = cur.Close(txCtx) // best-effort release after read completes or aborts
						return err
					}
					descendants = append(descendants, d)
				}
				_ = cur.Close(txCtx) // best-effort release after read completes or aborts
				for _, d := range descendants {
					idx := slices.Index(d.AncestorIDs, doc.NodeID)
					if idx < 0 {
						continue
					}
					rebuilt := make([]string, 0, len(newAncestors)+len(d.AncestorIDs)-idx)
					rebuilt = append(rebuilt, newAncestors...)
					rebuilt = append(rebuilt, d.AncestorIDs[idx:]...)
					if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": in.SpaceID, "nodeId": d.NodeID}, bson.M{
						"$set": bson.M{"ancestorIds": rebuilt, "updatedAt": in.Now},
					}); err != nil {
						return err
					}
					movedAncestors[d.NodeID] = rebuilt
				}
			}
			if err := s.aclLifecycle.SyncNodeAncestors(txCtx, in.SpaceID, movedAncestors, in.Now); err != nil {
				return err
			}
		}
		if needRenameMove {
			revNo, err = s.nextSpaceRevision(txCtx, in.SpaceID, in.Now)
			if err != nil {
				return err
			}
			return s.recordRevision(txCtx, in.SpaceID, revNo, in.Actor.AccountID, api.SourceWebOrganize, "", "Move/rename "+oldPath+" -> "+newPath, []revisionChangeDoc{{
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
	})
	if err != nil {
		return api.Node{}, err
	}
	if revNo > 0 {
		s.publishSpaceUpdated(ctx, in.SpaceID, revNo, api.SourceWebOrganize)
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
	// Zero-byte CAS copy reusing existing BlobHash!
	return s.CreateFile(ctx, api.CreateFileInput{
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
	batchID, err := spaces.NewID(time.UnixMilli(now))
	if err != nil {
		return err
	}
	oldPath := s.buildNodePath(ctx, spaceID, doc)
	var revNo int64
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": doc.NodeID, "deletedAt": bson.M{"$exists": false}}, bson.M{
			"$set": bson.M{
				"active":           false,
				"deletedAt":        now,
				"deletedBy":        actor.AccountID,
				"deleteBatchId":    batchID,
				"originalParentId": doc.ParentID,
				"originalPath":     oldPath,
				"updatedBy":        actor.AccountID,
				"updatedAt":        now,
			},
		}); err != nil {
			return err
		}
		if doc.Kind == api.NodeKindFolder {
			if _, err := s.nodesCol().UpdateMany(txCtx, bson.M{
				"spaceId":     spaceID,
				"ancestorIds": doc.NodeID,
				"deletedAt":   bson.M{"$exists": false},
			}, bson.M{
				"$set": bson.M{
					"active":        false,
					"deletedAt":     now,
					"deletedBy":     actor.AccountID,
					"deleteBatchId": batchID,
					"updatedBy":     actor.AccountID,
					"updatedAt":     now,
				},
			}); err != nil {
				return err
			}
		}
		revNo, err = s.nextSpaceRevision(txCtx, spaceID, now)
		if err != nil {
			return err
		}
		return s.recordRevision(txCtx, spaceID, revNo, actor.AccountID, api.SourceWebOrganize, "", "Move to trash "+oldPath, []revisionChangeDoc{{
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
	s.publishSpaceUpdated(ctx, spaceID, revNo, api.SourceWebOrganize)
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
	filter := bson.M{"spaceId": spaceID, "nodeId": nodeID}
	total, err := s.versionsCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := s.versionsCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "versionNo", Value: -1}}).SetSkip(skip).SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.NodeVersion, 0, pageSize)
	for cur.Next(ctx) {
		var v versionDoc
		if err := cur.Decode(&v); err != nil {
			return nil, 0, err
		}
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
	return out, total, cur.Err()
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
	var vFrom, vTo versionDoc
	if err := s.versionsCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "versionNo": fromVersion}).Decode(&vFrom); err != nil {
		return api.VersionDiff{}, api.ErrNotFound
	}
	if err := s.versionsCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "versionNo": toVersion}).Decode(&vTo); err != nil {
		return api.VersionDiff{}, api.ErrNotFound
	}
	bFrom, _, err := s.blobs.ReadBounded(ctx, vFrom.BlobHash, defaultMaxInlineTextBytes)
	if err != nil {
		return api.VersionDiff{}, api.ErrContentTooLarge
	}
	bTo, _, err := s.blobs.ReadBounded(ctx, vTo.BlobHash, defaultMaxInlineTextBytes)
	if err != nil {
		return api.VersionDiff{}, api.ErrContentTooLarge
	}
	return api.VersionDiff{
		NodeID:      nodeID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Lines:       spaces.ComputeLineDiff(string(bFrom), string(bTo)),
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
	var target versionDoc
	if err := s.versionsCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "versionNo": versionNo}).Decode(&target); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Node{}, api.ErrNotFound
		}
		return api.Node{}, err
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
	filter := bson.M{"spaceId": spaceID}
	total, err := s.revisionsCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := s.revisionsCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "revisionNo", Value: -1}}).SetSkip(skip).SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.SpaceRevision, 0, pageSize)
	for cur.Next(ctx) {
		var r revisionDoc
		if err := cur.Decode(&r); err != nil {
			return nil, 0, err
		}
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
	return out, total, cur.Err()
}

func (s *Store) ListTrash(ctx context.Context, spaceID string, actor api.Actor, page, pageSize int) ([]api.Node, int64, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	// Show top-level deleted roots (those with originalPath recorded) that caller can browse/restore.
	cur, err := s.nodesCol().Find(ctx, bson.M{
		"spaceId":      spaceID,
		"deletedAt":    bson.M{"$exists": true},
		"originalPath": bson.M{"$exists": true, "$ne": ""},
	}, options.Find().SetSort(bson.D{{Key: "deletedAt", Value: -1}}).SetLimit(500))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var all []nodeDoc
	targets := make([]ACLNodeTarget, 0)
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		all = append(all, d)
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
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
	var doc nodeDoc
	if err := s.nodesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "deletedAt": bson.M{"$exists": true}}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.Node{}, api.ErrNotFound
		}
		return api.Node{}, err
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
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		err := s.nodesCol().FindOneAndUpdate(
			txCtx,
			bson.M{"spaceId": spaceID, "nodeId": doc.NodeID, "deletedAt": bson.M{"$exists": true}},
			bson.M{
				"$set": bson.M{
					"active":         true,
					"parentId":       pid,
					"ancestorIds":    newAnc,
					"name":           dispName,
					"normalizedName": normName,
					"updatedBy":      actor.AccountID,
					"updatedAt":      now,
				},
				"$unset": bson.M{
					"deletedAt":        "",
					"deletedBy":        "",
					"deleteBatchId":    "",
					"originalParentId": "",
					"originalPath":     "",
				},
			},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&restored)
		if mongo.IsDuplicateKeyError(err) {
			return api.ConflictError{Reason: "name_exists", CurrentPath: joinPath(parentPath, dispName)}
		}
		if err != nil {
			return err
		}
		movedAncestors := map[string][]string{restored.NodeID: newAnc}
		if doc.Kind == api.NodeKindFolder && doc.DeleteBatchID != "" {
			cur, err := s.nodesCol().Find(txCtx, bson.M{"spaceId": spaceID, "ancestorIds": doc.NodeID, "deleteBatchId": doc.DeleteBatchID})
			if err != nil {
				return err
			}
			var children []nodeDoc
			for cur.Next(txCtx) {
				var c nodeDoc
				if err := cur.Decode(&c); err != nil {
					_ = cur.Close(txCtx) // best-effort release after read completes or aborts
					return err
				}
				children = append(children, c)
			}
			_ = cur.Close(txCtx) // best-effort release after read completes or aborts
			for _, c := range children {
				idx := slices.Index(c.AncestorIDs, doc.NodeID)
				rebuilt := c.AncestorIDs
				if idx >= 0 {
					rebuilt = append(slices.Clone(newAnc), c.AncestorIDs[idx:]...)
				}
				if _, err := s.nodesCol().UpdateOne(txCtx, bson.M{"spaceId": spaceID, "nodeId": c.NodeID}, bson.M{
					"$set":   bson.M{"active": true, "ancestorIds": rebuilt, "updatedAt": now},
					"$unset": bson.M{"deletedAt": "", "deletedBy": "", "deleteBatchId": ""},
				}); err != nil {
					return err
				}
				movedAncestors[c.NodeID] = rebuilt
			}
		}
		if err := s.aclLifecycle.SyncNodeAncestors(txCtx, spaceID, movedAncestors, now); err != nil {
			return err
		}
		revNo, err = s.nextSpaceRevision(txCtx, spaceID, now)
		if err != nil {
			return err
		}
		return s.recordRevision(txCtx, spaceID, revNo, actor.AccountID, api.SourceRestore, "", "Restore "+dispName, []revisionChangeDoc{{
			Op:          "restore",
			NodeID:      restored.NodeID,
			Kind:        restored.Kind,
			Path:        joinPath(parentPath, dispName),
			ParentID:    pid,
			VersionNo:   restored.CurrentVersionNo,
			NewBlobHash: restored.BlobHash,
			SizeBytes:   restored.SizeBytes,
		}}, now)
	})
	if err != nil {
		return api.Node{}, err
	}
	s.publishSpaceUpdated(ctx, spaceID, revNo, api.SourceRestore)
	dec, _ := s.evalNode(ctx, spaceID, restored.NodeID, restored.AncestorIDs, actor)
	return toNode(restored, dec), nil
}

func (s *Store) PurgeTrashNode(ctx context.Context, spaceID, nodeID string, actor api.Actor, now int64) error {
	var doc nodeDoc
	if err := s.nodesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "deletedAt": bson.M{"$exists": true}}).Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrNotFound
		}
		return err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capManageACL); err != nil {
		return err
	}
	var purgedIDs []string
	err := s.tx.Within(ctx, func(txCtx context.Context) error {
		purgedIDs = []string{doc.NodeID}
		if doc.Kind == api.NodeKindFolder {
			cur, err := s.nodesCol().Find(txCtx, bson.M{"spaceId": spaceID, "ancestorIds": doc.NodeID, "deletedAt": bson.M{"$exists": true}}, options.Find().SetProjection(bson.M{"nodeId": 1}))
			if err != nil {
				return err
			}
			for cur.Next(txCtx) {
				var row struct {
					NodeID string `bson:"nodeId"`
				}
				if cur.Decode(&row) == nil && row.NodeID != "" {
					purgedIDs = append(purgedIDs, row.NodeID)
				}
			}
			_ = cur.Close(txCtx) // best-effort release after read completes or aborts
		}
		if _, err := s.nodesCol().DeleteMany(txCtx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": purgedIDs}}); err != nil {
			return err
		}
		if _, err := s.versionsCol().DeleteMany(txCtx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": purgedIDs}}); err != nil {
			return err
		}
		if _, err := s.sharesCol().DeleteMany(txCtx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": purgedIDs}}); err != nil {
			return err
		}
		return s.aclLifecycle.PurgeNodeRules(txCtx, spaceID, purgedIDs, now)
	})
	return err
}

// --- Controlled Shares ---

func hashShareToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Store) CreateShare(ctx context.Context, in api.CreateShareInput) (api.ShareLink, string, error) {
	doc, err := s.loadActiveNode(ctx, in.SpaceID, in.NodeID)
	if err != nil {
		return api.ShareLink{}, "", err
	}
	dec, err := s.requireVisibleAndCap(ctx, in.SpaceID, doc.NodeID, doc.AncestorIDs, in.Actor, capShare)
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
	if mode == api.ShareModePreviewAndDL && !hasCap(dec, capDownload) {
		return api.ShareLink{}, "", api.ErrForbidden
	}
	scope := in.AccessScope
	if scope == "" {
		scope = api.ShareScopeInternal
	}
	if scope != api.ShareScopeInternal && scope != api.ShareScopePublic {
		return api.ShareLink{}, "", api.ErrInvalidInput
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
	sd := shareDoc{
		ShareID:      shareID,
		TokenHash:    hashShareToken(rawToken),
		SpaceID:      in.SpaceID,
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
	if _, err := s.sharesCol().InsertOne(ctx, sd); err != nil {
		return api.ShareLink{}, "", err
	}
	return toShareLink(sd), rawToken, nil
}

func toShareLink(d shareDoc) api.ShareLink {
	return api.ShareLink{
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
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, err
	}
	dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
	if err != nil {
		return nil, err
	}
	filter := bson.M{"spaceId": spaceID, "revokedAt": bson.M{"$exists": false}}
	if !hasCap(dec, capManageACL) {
		filter["createdBy"] = actor.AccountID
	}
	cur, err := s.sharesCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(100))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.ShareLink, 0)
	for cur.Next(ctx) {
		var d shareDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out = append(out, toShareLink(d))
	}
	return out, cur.Err()
}

func (s *Store) RevokeShare(ctx context.Context, spaceID, shareID string, actor api.Actor, now int64) error {
	var d shareDoc
	if err := s.sharesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "shareId": shareID}).Decode(&d); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ErrNotFound
		}
		return err
	}
	if d.CreatedBy != actor.AccountID {
		if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
			return err
		}
	}
	_, err := s.sharesCol().UpdateOne(ctx, bson.M{"spaceId": spaceID, "shareId": shareID}, bson.M{"$set": bson.M{"revokedAt": now}})
	return err
}

func (s *Store) AccessShare(ctx context.Context, rawToken, password, authenticatedAccountID string, now int64) (api.ShareAccessResult, error) {
	var d shareDoc
	if err := s.sharesCol().FindOne(ctx, bson.M{"tokenHash": hashShareToken(strings.TrimSpace(rawToken))}).Decode(&d); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return api.ShareAccessResult{}, api.ErrNotFound
		}
		return api.ShareAccessResult{}, err
	}
	if d.RevokedAt != nil || (d.ExpiresAt != nil && *d.ExpiresAt > 0 && *d.ExpiresAt <= now) || (d.MaxViews > 0 && d.ViewCount >= d.MaxViews) {
		return api.ShareAccessResult{}, api.ErrShareExpired
	}
	if d.AccessScope == api.ShareScopeInternal && authenticatedAccountID == "" {
		return api.ShareAccessResult{}, api.ErrShareUnauthorized
	}
	if d.PasswordHash != "" {
		if bcrypt.CompareHashAndPassword([]byte(d.PasswordHash), []byte(password)) != nil {
			return api.ShareAccessResult{}, api.ErrShareUnauthorized
		}
	}
	node, err := s.loadActiveNode(ctx, d.SpaceID, d.NodeID)
	if err != nil {
		return api.ShareAccessResult{}, err
	}
	_, _ = s.sharesCol().UpdateOne(ctx, bson.M{"shareId": d.ShareID}, bson.M{"$inc": bson.M{"viewCount": int64(1)}})
	out := api.ShareAccessResult{
		ShareID:     d.ShareID,
		SpaceID:     d.SpaceID,
		NodeID:      node.NodeID,
		Name:        node.Name,
		Kind:        node.Kind,
		Mode:        d.Mode,
		MIMEType:    node.MIMEType,
		PreviewKind: node.PreviewKind,
		SizeBytes:   node.SizeBytes,
	}
	if node.Kind == api.NodeKindFile {
		prev, err := s.blobGrants.IssuePreviewGrant(ctx, StreamGrantInput{
			SHA256:    node.BlobHash,
			Filename:  node.Name,
			MIMEType:  node.MIMEType,
			AccountID: authenticatedAccountID,
			TTL:       defaultStreamGrantTTL,
		})
		if err != nil {
			return api.ShareAccessResult{}, err
		}
		out.PreviewURL = prev.URL
		out.ExpiresAt = prev.ExpiresAt
		if d.Mode == api.ShareModePreviewAndDL {
			dl, err := s.blobGrants.IssueDownloadGrant(ctx, StreamGrantInput{
				SHA256:    node.BlobHash,
				Filename:  node.Name,
				MIMEType:  node.MIMEType,
				AccountID: authenticatedAccountID,
				TTL:       defaultStreamGrantTTL,
			})
			if err != nil {
				return api.ShareAccessResult{}, err
			}
			out.DownloadURL = dl.URL
		}
	}
	return out, nil
}

// --- Background Workers (Blob References + Expired Trash Purge) ---

func ReferencedBlobHashes(ctx context.Context, db *mongo.Database) (map[string]struct{}, error) {
	hashes := make(map[string]struct{})
	for _, col := range []string{colNodes, colVersions} {
		cur, err := db.Collection(col).Find(ctx, bson.M{"blobHash": bson.M{"$exists": true, "$ne": ""}}, options.Find().SetProjection(bson.M{"blobHash": 1}))
		if err != nil {
			return nil, err
		}
		for cur.Next(ctx) {
			var row struct {
				BlobHash string `bson:"blobHash"`
			}
			if cur.Decode(&row) == nil && row.BlobHash != "" {
				hashes[row.BlobHash] = struct{}{}
			}
		}
		if err := cur.Err(); err != nil {
			_ = cur.Close(ctx) // best-effort release after read completes or aborts
			return nil, err
		}
		_ = cur.Close(ctx) // best-effort release after read completes or aborts
	}
	return hashes, nil
}

func PurgeExpiredTrash(ctx context.Context, db *mongo.Database, aclLifecycle ACLLifecycle, now int64) (int64, error) {
	cur, err := db.Collection(colSpaces).Find(ctx, bson.M{})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	var totalPurged int64
	for cur.Next(ctx) {
		var sp spaceDoc
		if err := cur.Decode(&sp); err != nil {
			return totalPurged, err
		}
		days := sp.TrashRetentionDays
		if days <= 0 {
			days = defaultTrashRetentionDays
		}
		cutoff := now - int64(days)*int64(24*time.Hour/time.Millisecond)
		ncur, err := db.Collection(colNodes).Find(ctx, bson.M{
			"spaceId":   sp.SpaceID,
			"deletedAt": bson.M{"$lte": cutoff},
		}, options.Find().SetProjection(bson.M{"nodeId": 1}))
		if err != nil {
			return totalPurged, err
		}
		var ids []string
		for ncur.Next(ctx) {
			var row struct {
				NodeID string `bson:"nodeId"`
			}
			if ncur.Decode(&row) == nil && row.NodeID != "" {
				ids = append(ids, row.NodeID)
			}
		}
		_ = ncur.Close(ctx) // best-effort release after read completes or aborts
		if len(ids) == 0 {
			continue
		}
		if _, err := db.Collection(colNodes).DeleteMany(ctx, bson.M{"spaceId": sp.SpaceID, "nodeId": bson.M{"$in": ids}}); err != nil {
			return totalPurged, err
		}
		_, _ = db.Collection(colVersions).DeleteMany(ctx, bson.M{"spaceId": sp.SpaceID, "nodeId": bson.M{"$in": ids}})
		_, _ = db.Collection(colShares).DeleteMany(ctx, bson.M{"spaceId": sp.SpaceID, "nodeId": bson.M{"$in": ids}})
		if aclLifecycle != nil {
			_ = aclLifecycle.PurgeNodeRules(ctx, sp.SpaceID, ids, now)
		}
		totalPurged += int64(len(ids))
	}
	return totalPurged, cur.Err()
}
