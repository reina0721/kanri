package store

import (
	"context"
	"encoding/json"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// NewNodeLifecycleHook builds the spaces.node-lifecycle-hooks@1 hook for collaborative
// cloud-native nodes (.kdoc, .ksheet, .kboard, .kmind, and collaborative markdown).
func NewNodeLifecycleHook(handle datastore.Handle) content.NodeLifecycleHook {
	return content.NodeLifecycleHook{
		ID:           "collab",
		PreviewKinds: []string{"doc", "markdown", "sheet", "whiteboard", "mindnote"},
		Extensions:   []string{".kdoc", ".md", ".ksheet", ".kboard", ".kmind"},
		CloneNodeData: func(ctx context.Context, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error {
			return cloneCollabNodeData(ctx, handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID, now)
		},
		MoveNodeSpace: func(ctx context.Context, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
			return moveCollabNodeSpace(ctx, handle, srcSpaceID, dstSpaceID, nodeID, now)
		},
		PurgeNodes: func(ctx context.Context, spaceID string, nodeIDs []string) error {
			return purgeCollabNodes(ctx, handle, spaceID, nodeIDs)
		},
		ExportReadableFiles: func(ctx context.Context, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
			return exportCollabReadableFiles(ctx, handle, spaceID, nodeID, baseName)
		},
	}
}

func cloneCollabNodeData(ctx context.Context, handle datastore.Handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error {
	if handle == nil {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	var doc CollabDocRecord
	found, err := st.Collection(colCollabDocs).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", srcNodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return err
	}
	updates, err := datastore.FindAll[CollabUpdateRecord](
		ctx,
		st.Collection(colCollabUpdates),
		datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", srcNodeID)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return err
	}
	refs, err := datastore.FindAll[CollabBlobRefRecord](
		ctx,
		st.Collection(colBlobRefs),
		datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", srcNodeID)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return err
	}
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		cp := doc
		cp.ID = docRecordID(dstSpaceID, dstNodeID)
		cp.SpaceID = dstSpaceID
		cp.NodeID = dstNodeID
		cp.ActiveActors = nil
		cp.LastActorID = actorAccountID
		cp.UpdatedAt = now
		if err := st.Collection(colCollabDocs).Insert(txCtx, cp); err != nil {
			return err
		}
		for _, u := range updates {
			ucp := u
			ucp.ID = updateRecordID(dstSpaceID, dstNodeID, u.Seq)
			ucp.SpaceID = dstSpaceID
			ucp.NodeID = dstNodeID
			if err := st.Collection(colCollabUpdates).Insert(txCtx, ucp); err != nil {
				return err
			}
		}
		for _, ref := range refs {
			rcp := ref
			rcp.ID = dstSpaceID + ":" + dstNodeID + ":" + ref.SHA256
			rcp.SpaceID = dstSpaceID
			rcp.NodeID = dstNodeID
			rcp.UpdatedAt = now
			if err := st.Collection(colBlobRefs).Insert(txCtx, rcp); err != nil {
				return err
			}
		}
		return nil
	})
}

func moveCollabNodeSpace(ctx context.Context, handle datastore.Handle, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
	if handle == nil || srcSpaceID == dstSpaceID {
		return nil
	}
	if err := cloneCollabNodeData(ctx, handle, srcSpaceID, nodeID, dstSpaceID, nodeID, "", now); err != nil {
		return err
	}
	return purgeCollabNodes(ctx, handle, srcSpaceID, []string{nodeID})
}

func purgeCollabNodes(ctx context.Context, handle datastore.Handle, spaceID string, nodeIDs []string) error {
	if handle == nil || len(nodeIDs) == 0 {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...))
	for _, col := range []string{colCollabDocs, colCollabUpdates, colBlobRefs} {
		if _, err := st.Collection(col).DeleteMany(ctx, filter); err != nil {
			return err
		}
	}
	return nil
}

func exportCollabReadableFiles(ctx context.Context, handle datastore.Handle, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
	if handle == nil {
		return nil, nil
	}
	st, err := handle.Store()
	if err != nil {
		return nil, err
	}
	var doc CollabDocRecord
	found, err := st.Collection(colCollabDocs).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return nil, err
	}
	meta, _ := json.MarshalIndent(map[string]any{
		"spaceId":       doc.SpaceID,
		"nodeId":        doc.NodeID,
		"modality":      doc.Modality,
		"baseVersionNo": doc.BaseVersionNo,
		"lastSeq":       doc.LastSeq,
		"updatedAt":     doc.UpdatedAt,
	}, "", "  ")
	return []content.ExportedFile{
		{RelName: baseName + ".collab.json", Data: meta},
	}, nil
}
