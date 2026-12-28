package store

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

const (
	colRecordDocs        = "bitable_record_docs"
	maxBatchPatchItems   = 500
	maxSnippetRunes      = 240
	maxQueryScanRecords  = 10000
)

type recordDocBody struct {
	RecordID  string         `ds:"recordId"`
	TableID   string         `ds:"tableId"`
	SpaceID   string         `ds:"spaceId"`
	NodeID    string         `ds:"nodeId"`
	DocJSON   map[string]any `ds:"docJson"`
	PlainText string         `ds:"plainText,omitempty"`
	UpdatedBy string         `ds:"updatedBy,omitempty"`
	UpdatedAt int64          `ds:"updatedAt"`
}

func recordDocRoomKey(nodeID, recordID string) string {
	return "bitable-record:" + nodeID + ":" + recordID
}

func truncateSnippet(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func (s *Store) GetRecordDoc(ctx context.Context, spaceID, nodeID, tableID, recordID string, actor api.Actor) (api.RecordDoc, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.RecordDoc{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.RecordDoc{}, err
	}
	var rec recordDoc
	found, err := st.Collection(colRecords).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("tableId", tableID),
			datastore.Eq("recordId", recordID),
		),
		&rec,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.RecordDoc{}, err
	}
	if !found {
		return api.RecordDoc{}, api.ErrNotFound
	}
	var doc recordDocBody
	docFound, err := st.Collection(colRecordDocs).FindOne(
		ctx,
		datastore.Eq("recordId", recordID),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.RecordDoc{}, err
	}
	if !docFound {
		return api.RecordDoc{
			RecordID: recordID,
			TableID:  tableID,
			SpaceID:  spaceID,
			NodeID:   nodeID,
			RoomKey:  recordDocRoomKey(nodeID, recordID),
			DocJSON:  map[string]any{"type": "doc", "content": []any{}},
		}, nil
	}
	if doc.DocJSON == nil {
		doc.DocJSON = map[string]any{"type": "doc", "content": []any{}}
	}
	return api.RecordDoc{
		RecordID:  doc.RecordID,
		TableID:   doc.TableID,
		SpaceID:   doc.SpaceID,
		NodeID:    doc.NodeID,
		RoomKey:   recordDocRoomKey(nodeID, recordID),
		DocJSON:   doc.DocJSON,
		PlainText: doc.PlainText,
		UpdatedBy: doc.UpdatedBy,
		UpdatedAt: doc.UpdatedAt,
	}, nil
}

func (s *Store) SaveRecordDoc(ctx context.Context, spaceID, nodeID, tableID, recordID string, docJSON map[string]any, plainText string, actor api.Actor) (api.RecordDoc, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.RecordDoc{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.RecordDoc{}, err
	}
	var rec recordDoc
	found, err := st.Collection(colRecords).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("tableId", tableID),
			datastore.Eq("recordId", recordID),
		),
		&rec,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.RecordDoc{}, err
	}
	if !found {
		return api.RecordDoc{}, api.ErrNotFound
	}
	if docJSON == nil {
		docJSON = map[string]any{"type": "doc", "content": []any{}}
	}
	trimmedText := strings.TrimSpace(plainText)
	contentItems, _ := docJSON["content"].([]any)
	hasBody := trimmedText != "" || len(contentItems) > 0
	snippet := truncateSnippet(trimmedText, maxSnippetRunes)
	now := s.nowMillis()
	body := recordDocBody{
		RecordID:  recordID,
		TableID:   tableID,
		SpaceID:   spaceID,
		NodeID:    nodeID,
		DocJSON:   docJSON,
		PlainText: trimmedText,
		UpdatedBy: actor.AccountID,
		UpdatedAt: now,
	}
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		var existing recordDocBody
		exFound, findErr := st.Collection(colRecordDocs).FindOne(txCtx, datastore.Eq("recordId", recordID), &existing)
		if findErr != nil {
			return findErr
		}
		if exFound {
			_, uErr := st.Collection(colRecordDocs).UpdateOne(
				txCtx,
				datastore.Eq("recordId", recordID),
				datastore.NewUpdate().
					Set("docJson", docJSON).
					Set("plainText", trimmedText).
					Set("updatedBy", actor.AccountID).
					Set("updatedAt", now),
			)
			if uErr != nil {
				return uErr
			}
		} else {
			if iErr := st.Collection(colRecordDocs).Insert(txCtx, body); iErr != nil {
				return iErr
			}
		}
		_, rErr := st.Collection(colRecords).UpdateOne(
			txCtx,
			datastore.Eq("recordId", recordID),
			datastore.NewUpdate().
				Set("hasDocBody", hasBody).
				Set("docPreviewSnippet", snippet).
				Set("docUpdatedAt", now).
				Set("updatedBy", actor.AccountID).
				Set("updatedAt", now),
		)
		return rErr
	})
	if err != nil {
		return api.RecordDoc{}, err
	}
	s.publishRoom(ctx, spaceID, nodeID, "bitable.record.doc.updated", map[string]any{
		"tableId":   tableID,
		"recordId":  recordID,
		"roomKey":   recordDocRoomKey(nodeID, recordID),
		"updatedAt": now,
	})
	return api.RecordDoc{
		RecordID:  body.RecordID,
		TableID:   body.TableID,
		SpaceID:   body.SpaceID,
		NodeID:    body.NodeID,
		RoomKey:   recordDocRoomKey(nodeID, recordID),
		DocJSON:   body.DocJSON,
		PlainText: body.PlainText,
		UpdatedBy: body.UpdatedBy,
		UpdatedAt: body.UpdatedAt,
	}, nil
}

// BatchPatchRecords applies multiple cell updates atomically in a single transaction
// for Excel-grade fill-handle and rectangular paste operations.
func (s *Store) BatchPatchRecords(ctx context.Context, in api.BatchPatchRecordsInput) ([]api.BaseRecord, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return nil, err
	}
	if len(in.Patches) == 0 {
		return []api.BaseRecord{}, nil
	}
	if len(in.Patches) > maxBatchPatchItems {
		return nil, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return nil, err
	}
	now := s.nowMillis()
	updatedDocs := make([]recordDoc, 0, len(in.Patches))
	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		for _, patch := range in.Patches {
			var existing recordDoc
			found, findErr := st.Collection(colRecords).FindOne(
				txCtx,
				datastore.And(
					datastore.Eq("spaceId", in.SpaceID),
					datastore.Eq("nodeId", in.NodeID),
					datastore.Eq("tableId", in.TableID),
					datastore.Eq("recordId", patch.RecordID),
				),
				&existing,
				datastore.WithOnePrimaryRead(),
			)
			if findErr != nil {
				return findErr
			}
			if !found {
				return api.ErrNotFound
			}
			if patch.ExpectedVersion != nil && *patch.ExpectedVersion > 0 && *patch.ExpectedVersion != existing.Version {
				if !canAutoMergeCells(existing.Cells, patch.BaseCells, patch.Cells) {
					return makeRecordConflictError(*patch.ExpectedVersion, existing)
				}
			}
			merged := make(map[string]any, len(existing.Cells)+len(patch.Cells))
			for k, v := range existing.Cells {
				merged[k] = v
			}
			for k, v := range patch.Cells {
				if v == nil {
					delete(merged, k)
				} else {
					merged[k] = v
				}
			}
			var updated recordDoc
			matched, uErr := st.Collection(colRecords).FindOneAndUpdate(
				txCtx,
				datastore.And(datastore.Eq("recordId", patch.RecordID), datastore.Eq("version", existing.Version)),
				datastore.NewUpdate().
					Set("cells", merged).
					Set("version", existing.Version+1).
					Set("updatedBy", in.Actor.AccountID).
					Set("updatedAt", now),
				&updated,
				datastore.WithReturnAfter(true),
			)
			if uErr != nil {
				return uErr
			}
			if !matched {
				exp := existing.Version
				if patch.ExpectedVersion != nil && *patch.ExpectedVersion > 0 {
					exp = *patch.ExpectedVersion
				}
				return makeRecordConflictError(exp, existing)
			}
			updatedDocs = append(updatedDocs, updated)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	fDocs, _ := datastore.FindAll[fieldDoc](ctx, st.Collection(colFields), datastore.Eq("tableId", in.TableID))
	results := make([]api.BaseRecord, 0, len(updatedDocs))
	for _, doc := range updatedDocs {
		s.syncRecordBlobRefs(ctx, st, doc)
		s.syncRecordLinks(ctx, st, fDocs, doc)
		results = append(results, toRecord(doc))
	}
	s.hydrateComputedAndRollups(ctx, st, in.SpaceID, in.NodeID, in.TableID, in.Actor, results)
	s.publishRoom(ctx, in.SpaceID, in.NodeID, "bitable.records.batch_updated", map[string]any{
		"tableId": in.TableID,
		"count":   len(results),
	})
	return results, nil
}

// QueryRecords executes engine-independent filtering, sorting, grouping, and column aggregations
// with 100% identical semantics across SQLite, PostgreSQL, and MongoDB.
func (s *Store) QueryRecords(ctx context.Context, in api.QueryRecordsInput) (api.QueryRecordsResult, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capPreview); err != nil {
		return api.QueryRecordsResult{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.QueryRecordsResult{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return api.QueryRecordsResult{}, err
	}
	if in.Page < 1 {
		in.Page = 1
	}
	if in.PageSize < 1 {
		in.PageSize = 100
	}
	if in.PageSize > 500 {
		in.PageSize = 500
	}

	filter := datastore.And(
		datastore.Eq("spaceId", in.SpaceID),
		datastore.Eq("nodeId", in.NodeID),
		datastore.Eq("tableId", in.TableID),
	)
	docs, err := datastore.FindAll[recordDoc](
		ctx,
		st.Collection(colRecords),
		filter,
		datastore.WithSort(datastore.Asc("createdAt"), datastore.Asc("recordId")),
		datastore.WithLimit(maxQueryScanRecords),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.QueryRecordsResult{}, err
	}
	all := make([]api.BaseRecord, 0, len(docs))
	for _, d := range docs {
		all = append(all, toRecord(d))
	}
	s.hydrateComputedAndRollups(ctx, st, in.SpaceID, in.NodeID, in.TableID, in.Actor, all)

	todayISO := time.UnixMilli(s.nowMillis()).UTC().Format("2006-01-02")
	filtered := make([]api.BaseRecord, 0, len(all))
	for _, rec := range all {
		if in.FilterGroup == nil || matchFilterGroup(*in.FilterGroup, rec, in.Actor.AccountID, todayISO) {
			filtered = append(filtered, rec)
		}
	}

	if len(in.Sorts) > 0 {
		slices.SortStableFunc(filtered, func(a, b api.BaseRecord) int {
			for _, rule := range in.Sorts {
				va := recordFieldVal(a, rule.FieldID)
				vb := recordFieldVal(b, rule.FieldID)
				c := compareCellValues(va, vb)
				if c != 0 {
					if rule.Desc {
						return -c
					}
					return c
				}
			}
			return cmp.Compare(a.CreatedAt, b.CreatedAt)
		})
	}

	var groups []api.RecordGroupSummary
	if len(in.GroupBy) > 0 && strings.TrimSpace(in.GroupBy[0]) != "" {
		gField := strings.TrimSpace(in.GroupBy[0])
		groupMap := map[string]*api.RecordGroupSummary{}
		groupOrder := make([]string, 0)
		for _, rec := range filtered {
			key := formatGroupKey(recordFieldVal(rec, gField))
			g, ok := groupMap[key]
			if !ok {
				g = &api.RecordGroupSummary{Key: key, FieldID: gField}
				groupMap[key] = g
				groupOrder = append(groupOrder, key)
			}
			g.Count++
			g.RecordIDs = append(g.RecordIDs, rec.RecordID)
		}
		groups = make([]api.RecordGroupSummary, 0, len(groupOrder))
		for _, k := range groupOrder {
			groups = append(groups, *groupMap[k])
		}
	}

	var aggs map[string]any
	if len(in.Aggregations) > 0 {
		aggs = make(map[string]any, len(in.Aggregations))
		for fieldID, fn := range in.Aggregations {
			aggs[fieldID] = computeColumnAggregation(filtered, fieldID, fn)
		}
	}

	total := int64(len(filtered))
	start := (in.Page - 1) * in.PageSize
	if start >= len(filtered) {
		return api.QueryRecordsResult{
			Items:        []api.BaseRecord{},
			Total:        total,
			Page:         in.Page,
			PageSize:     in.PageSize,
			Groups:       groups,
			Aggregations: aggs,
		}, nil
	}
	end := min(start+in.PageSize, len(filtered))
	return api.QueryRecordsResult{
		Items:        filtered[start:end],
		Total:        total,
		Page:         in.Page,
		PageSize:     in.PageSize,
		Groups:       groups,
		Aggregations: aggs,
	}, nil
}

func recordFieldVal(rec api.BaseRecord, fieldID string) any {
	if v, ok := rec.Computed[fieldID]; ok {
		return v
	}
	return rec.Cells[fieldID]
}

func isEmptyVal(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	default:
		return false
	}
}

func matchFilterGroup(g api.ViewFilterGroup, rec api.BaseRecord, actorID, todayISO string) bool {
	if len(g.Conditions) == 0 && len(g.Groups) == 0 {
		return true
	}
	isOr := strings.EqualFold(strings.TrimSpace(g.Conjunction), "or")
	for _, c := range g.Conditions {
		ok := matchFilterCondition(c, rec, actorID, todayISO)
		if isOr && ok {
			return true
		}
		if !isOr && !ok {
			return false
		}
	}
	for _, sub := range g.Groups {
		ok := matchFilterGroup(sub, rec, actorID, todayISO)
		if isOr && ok {
			return true
		}
		if !isOr && !ok {
			return false
		}
	}
	return !isOr
}

func matchFilterCondition(c api.ViewFilterCondition, rec api.BaseRecord, actorID, todayISO string) bool {
	val := recordFieldVal(rec, c.FieldID)
	op := strings.ToLower(strings.TrimSpace(c.Operator))
	switch op {
	case "is_empty":
		return isEmptyVal(val)
	case "is_not_empty":
		return !isEmptyVal(val)
	case "eq":
		return strings.EqualFold(strings.TrimSpace(fmt.Sprint(val)), strings.TrimSpace(fmt.Sprint(c.Value)))
	case "neq":
		return !strings.EqualFold(strings.TrimSpace(fmt.Sprint(val)), strings.TrimSpace(fmt.Sprint(c.Value)))
	case "contains":
		return strings.Contains(strings.ToLower(fmt.Sprint(val)), strings.ToLower(fmt.Sprint(c.Value)))
	case "not_contains":
		return !strings.Contains(strings.ToLower(fmt.Sprint(val)), strings.ToLower(fmt.Sprint(c.Value)))
	case "starts_with":
		return strings.HasPrefix(strings.ToLower(fmt.Sprint(val)), strings.ToLower(fmt.Sprint(c.Value)))
	case "contains_me":
		if actorID == "" {
			return false
		}
		return strings.Contains(fmt.Sprint(val), actorID)
	case "before_today":
		s := strings.TrimSpace(fmt.Sprint(val))
		return len(s) >= 10 && s[:10] < todayISO
	case "after_today":
		s := strings.TrimSpace(fmt.Sprint(val))
		return len(s) >= 10 && s[:10] > todayISO
	case "gt", "gte", "lt", "lte":
		a, okA := asFloat(val)
		b, okB := asFloat(c.Value)
		if okA && okB {
			switch op {
			case "gt":
				return a > b
			case "gte":
				return a >= b
			case "lt":
				return a < b
			case "lte":
				return a <= b
			}
		}
		sa, sb := fmt.Sprint(val), fmt.Sprint(c.Value)
		switch op {
		case "gt":
			return sa > sb
		case "gte":
			return sa >= sb
		case "lt":
			return sa < sb
		case "lte":
			return sa <= sb
		}
	case "in", "not_in":
		needle := strings.TrimSpace(fmt.Sprint(val))
		matched := false
		if arr, ok := c.Value.([]any); ok {
			for _, item := range arr {
				if strings.EqualFold(needle, strings.TrimSpace(fmt.Sprint(item))) {
					matched = true
					break
				}
			}
		}
		if op == "in" {
			return matched
		}
		return !matched
	}
	return true
}

func compareCellValues(a, b any) int {
	fa, okA := asFloat(a)
	fb, okB := asFloat(b)
	if okA && okB {
		return cmp.Compare(fa, fb)
	}
	return cmp.Compare(strings.ToLower(fmt.Sprint(a)), strings.ToLower(fmt.Sprint(b)))
}

func formatGroupKey(v any) string {
	if isEmptyVal(v) {
		return "(empty)"
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func computeColumnAggregation(records []api.BaseRecord, fieldID, fn string) any {
	total := len(records)
	switch strings.ToLower(strings.TrimSpace(fn)) {
	case "count":
		return total
	case "filled":
		n := 0
		for _, r := range records {
			if !isEmptyVal(recordFieldVal(r, fieldID)) {
				n++
			}
		}
		return n
	case "empty_ratio":
		if total == 0 {
			return 0.0
		}
		empty := 0
		for _, r := range records {
			if isEmptyVal(recordFieldVal(r, fieldID)) {
				empty++
			}
		}
		return math.Round((float64(empty)/float64(total))*10000) / 100
	case "sum", "avg", "min", "max":
		var sum, minV, maxV float64
		n := 0
		for _, r := range records {
			if f, ok := asFloat(recordFieldVal(r, fieldID)); ok {
				sum += f
				if n == 0 || f < minV {
					minV = f
				}
				if n == 0 || f > maxV {
					maxV = f
				}
				n++
			}
		}
		if n == 0 {
			return nil
		}
		switch strings.ToLower(strings.TrimSpace(fn)) {
		case "sum":
			return sum
		case "avg":
			return sum / float64(n)
		case "min":
			return minV
		case "max":
			return maxV
		}
	}
	return nil
}

// remapDocBlockIDs deterministically remaps blockId fields inside a cloned record doc JSON tree.
func remapDocBlockIDs(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if k == "blockId" {
			out[k] = newID("blk")
			continue
		}
		switch tv := v.(type) {
		case map[string]any:
			out[k] = remapDocBlockIDs(tv)
		case []any:
			arr := make([]any, len(tv))
			for i, item := range tv {
				if m, ok := item.(map[string]any); ok {
					arr[i] = remapDocBlockIDs(m)
				} else {
					arr[i] = item
				}
			}
			out[k] = arr
		default:
			out[k] = v
		}
	}
	return out
}
