package store

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// NewNodeLifecycleHook builds the spaces.node-lifecycle-hooks@1 hook for Kanri Base (.kbase) nodes.
func NewNodeLifecycleHook(handle datastore.Handle) content.NodeLifecycleHook {
	return content.NodeLifecycleHook{
		ID:           "bitable",
		PreviewKinds: []string{"bitable"},
		Extensions:   []string{".kbase"},
		CloneNodeData: func(ctx context.Context, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error {
			return cloneBitableNodeData(ctx, handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID, now)
		},
		MoveNodeSpace: func(ctx context.Context, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
			return moveBitableNodeSpace(ctx, handle, srcSpaceID, dstSpaceID, nodeID, now)
		},
		PurgeNodes: func(ctx context.Context, spaceID string, nodeIDs []string) error {
			return purgeBitableNodes(ctx, handle, spaceID, nodeIDs)
		},
		ExtractIndexableText: func(ctx context.Context, spaceID, nodeID string) (string, error) {
			return extractBitableText(ctx, handle, spaceID, nodeID)
		},
		ExportReadableFiles: func(ctx context.Context, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
			return exportBitableReadableFiles(ctx, handle, spaceID, nodeID, baseName)
		},
	}
}

func cloneBitableNodeData(ctx context.Context, handle datastore.Handle, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error {
	if handle == nil {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", srcNodeID))
	tables, err := datastore.FindAll[tableDoc](ctx, st.Collection(colTables), filter, datastore.WithPrimaryRead())
	if err != nil || len(tables) == 0 {
		return err
	}
	fields, err := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), filter, datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	views, err := datastore.FindAll[viewDoc](ctx, st.Collection(colViews), filter, datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	records, err := datastore.FindAll[recordDoc](ctx, st.Collection(colRecords), filter, datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	recordDocs, err := datastore.FindAll[recordDocBody](ctx, st.Collection(colRecordDocs), filter, datastore.WithPrimaryRead())
	if err != nil {
		return err
	}
	recordDocByRec := make(map[string]recordDocBody, len(recordDocs))
	for _, rd := range recordDocs {
		recordDocByRec[rd.RecordID] = rd
	}

	tableIDMap := make(map[string]string, len(tables))
	fieldIDMap := make(map[string]string, len(fields))
	recordIDMap := make(map[string]string, len(records))
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		for _, t := range tables {
			newTID := newID("tbl")
			tableIDMap[t.TableID] = newTID
			cp := t
			cp.TableID = newTID
			cp.SpaceID = dstSpaceID
			cp.NodeID = dstNodeID
			cp.CreatedBy = actorAccountID
			cp.CreatedAt = now
			cp.UpdatedAt = now
			if err := st.Collection(colTables).Insert(txCtx, cp); err != nil {
				return err
			}
		}
		for _, f := range fields {
			newFID := newID("fld")
			fieldIDMap[f.FieldID] = newFID
			cp := f
			cp.FieldID = newFID
			cp.TableID = tableIDMap[f.TableID]
			cp.SpaceID = dstSpaceID
			cp.NodeID = dstNodeID
			cp.CreatedAt = now
			cp.UpdatedAt = now
			if err := st.Collection(colFields).Insert(txCtx, cp); err != nil {
				return err
			}
		}
		for _, v := range views {
			cp := v
			cp.ViewID = newID("viw")
			cp.TableID = tableIDMap[v.TableID]
			cp.SpaceID = dstSpaceID
			cp.NodeID = dstNodeID
			cp.FormToken = ""
			cp.FormPublic = false
			cp.CreatedAt = now
			cp.UpdatedAt = now
			if err := st.Collection(colViews).Insert(txCtx, cp); err != nil {
				return err
			}
		}
		for _, r := range records {
			newRecID := newID("rec")
			recordIDMap[r.RecordID] = newRecID
			cp := r
			cp.RecordID = newRecID
			cp.TableID = tableIDMap[r.TableID]
			cp.SpaceID = dstSpaceID
			cp.NodeID = dstNodeID
			cp.PageNodeID = ""
			cp.SubmittedByFormID = ""
			cp.Version = 1
			cp.CreatedBy = actorAccountID
			cp.UpdatedBy = actorAccountID
			cp.CreatedAt = now
			cp.UpdatedAt = now
			newCells := make(map[string]any, len(r.Cells))
			for oldFID, val := range r.Cells {
				if mapped, ok := fieldIDMap[oldFID]; ok {
					newCells[mapped] = val
				} else {
					newCells[oldFID] = val
				}
			}
			cp.Cells = newCells
			if err := st.Collection(colRecords).Insert(txCtx, cp); err != nil {
				return err
			}
			if rd, ok := recordDocByRec[r.RecordID]; ok {
				rdCopy := recordDocBody{
					RecordID:  newRecID,
					TableID:   cp.TableID,
					SpaceID:   dstSpaceID,
					NodeID:    dstNodeID,
					DocJSON:   remapDocBlockIDs(rd.DocJSON),
					PlainText: rd.PlainText,
					UpdatedBy: actorAccountID,
					UpdatedAt: now,
				}
				if err := st.Collection(colRecordDocs).Insert(txCtx, rdCopy); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func moveBitableNodeSpace(ctx context.Context, handle datastore.Handle, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
	if handle == nil || srcSpaceID == dstSpaceID {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.And(datastore.Eq("spaceId", srcSpaceID), datastore.Eq("nodeId", nodeID))
	upd := datastore.NewUpdate().Set("spaceId", dstSpaceID).Set("updatedAt", now)
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		for _, col := range []string{colTables, colFields, colViews, colRecords, colRecordDocs, colComments, colBlobRefs, colAutomations, colAutomationRuns} {
			if _, err := st.Collection(col).UpdateMany(txCtx, filter, upd); err != nil {
				return err
			}
		}
		if _, err := st.Collection(colRecordLinks).UpdateMany(
			txCtx,
			datastore.And(datastore.Eq("sourceSpaceId", srcSpaceID), datastore.Eq("sourceNodeId", nodeID)),
			datastore.NewUpdate().Set("sourceSpaceId", dstSpaceID),
		); err != nil {
			return err
		}
		_, err := st.Collection(colRecordLinks).UpdateMany(
			txCtx,
			datastore.And(datastore.Eq("targetSpaceId", srcSpaceID), datastore.Eq("targetNodeId", nodeID)),
			datastore.NewUpdate().Set("targetSpaceId", dstSpaceID),
		)
		return err
	})
}

func purgeBitableNodes(ctx context.Context, handle datastore.Handle, spaceID string, nodeIDs []string) error {
	if handle == nil || len(nodeIDs) == 0 {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", nodeIDs...))
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		for _, col := range []string{colTables, colFields, colViews, colRecords, colRecordDocs, colComments, colBlobRefs, colAutomations, colAutomationRuns} {
			if _, err := st.Collection(col).DeleteMany(txCtx, filter); err != nil {
				return err
			}
		}
		linkFilter := datastore.Or(
			datastore.And(datastore.Eq("sourceSpaceId", spaceID), datastore.In("sourceNodeId", nodeIDs...)),
			datastore.And(datastore.Eq("targetSpaceId", spaceID), datastore.In("targetNodeId", nodeIDs...)),
		)
		_, err := st.Collection(colRecordLinks).DeleteMany(txCtx, linkFilter)
		return err
	})
}

func extractBitableText(ctx context.Context, handle datastore.Handle, spaceID, nodeID string) (string, error) {
	if handle == nil {
		return "", nil
	}
	st, err := handle.Store()
	if err != nil {
		return "", err
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID))
	tables, err := datastore.FindAll[tableDoc](ctx, st.Collection(colTables), filter, datastore.WithPrimaryRead())
	if err != nil || len(tables) == 0 {
		return "", err
	}
	fields, _ := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), filter, datastore.WithPrimaryRead())
	records, _ := datastore.FindAll[recordDoc](ctx, st.Collection(colRecords), filter, datastore.WithLimit(500), datastore.WithPrimaryRead())
	recDocs, _ := datastore.FindAll[recordDocBody](ctx, st.Collection(colRecordDocs), filter, datastore.WithLimit(500), datastore.WithPrimaryRead())

	var parts []string
	for _, t := range tables {
		if t.Name != "" {
			parts = append(parts, t.Name)
		}
		if t.Description != "" {
			parts = append(parts, t.Description)
		}
	}
	for _, f := range fields {
		if f.Name != "" {
			parts = append(parts, f.Name)
		}
	}
	for _, r := range records {
		for _, v := range r.Cells {
			switch tv := v.(type) {
			case string:
				if strings.TrimSpace(tv) != "" {
					parts = append(parts, tv)
				}
			case []any:
				for _, item := range tv {
					if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
						parts = append(parts, s)
					}
				}
			}
		}
	}
	for _, rd := range recDocs {
		if strings.TrimSpace(rd.PlainText) != "" {
			parts = append(parts, rd.PlainText)
		}
	}
	return strings.Join(parts, " "), nil
}

func exportBitableReadableFiles(ctx context.Context, handle datastore.Handle, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
	if handle == nil {
		return nil, nil
	}
	st, err := handle.Store()
	if err != nil {
		return nil, err
	}
	filter := datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID))
	tables, err := datastore.FindAll[tableDoc](ctx, st.Collection(colTables), filter, datastore.WithPrimaryRead())
	if err != nil || len(tables) == 0 {
		return nil, err
	}
	fields, _ := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), filter, datastore.WithPrimaryRead())
	records, _ := datastore.FindAll[recordDoc](ctx, st.Collection(colRecords), filter, datastore.WithPrimaryRead())

	fieldsByTable := map[string][]fieldDoc{}
	for _, f := range fields {
		fieldsByTable[f.TableID] = append(fieldsByTable[f.TableID], f)
	}
	recordsByTable := map[string][]recordDoc{}
	for _, r := range records {
		recordsByTable[r.TableID] = append(recordsByTable[r.TableID], r)
	}

	var out []content.ExportedFile
	for i, t := range tables {
		tFields := fieldsByTable[t.TableID]
		tRecs := recordsByTable[t.TableID]
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		header := make([]string, len(tFields))
		for fi, f := range tFields {
			header[fi] = f.Name
		}
		_ = cw.Write(header)
		for _, r := range tRecs {
			row := make([]string, len(tFields))
			for fi, f := range tFields {
				if val, ok := r.Cells[f.FieldID]; ok && val != nil {
					switch tv := val.(type) {
					case string:
						row[fi] = tv
					default:
						raw, _ := json.Marshal(tv)
						row[fi] = string(raw)
					}
				}
			}
			_ = cw.Write(row)
		}
		cw.Flush()
		fname := fmt.Sprintf("%s.csv", baseName)
		if len(tables) > 1 {
			safeTable := strings.ReplaceAll(strings.TrimSpace(t.Name), "/", "_")
			if safeTable == "" {
				safeTable = fmt.Sprintf("table_%d", i+1)
			}
			fname = fmt.Sprintf("%s_%s.csv", baseName, safeTable)
		}
		out = append(out, content.ExportedFile{RelName: fname, Data: buf.Bytes()})
	}
	return out, nil
}
