package store

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/internal/formula"
	"github.com/xuri/excelize/v2"
)

const (
	colBlobRefs        = "bitable_blob_refs"
	colRecordLinks     = "bitable_record_links"
	colAutomations     = "bitable_automations"
	colAutomationRuns  = "bitable_automation_runs"
	maxAutomationDepth = 3
	maxFormCellBytes   = 16 << 10
	maxImportRows      = 2000
	maxImportCols      = 80
)

type blobRefDoc struct {
	ID       string `ds:"_id"`
	SpaceID  string `ds:"spaceId"`
	NodeID   string `ds:"nodeId"`
	TableID  string `ds:"tableId"`
	RecordID string `ds:"recordId"`
	BlobHash string `ds:"blobHash"`
}

type recordLinkDoc struct {
	LinkID         string `ds:"linkId"`
	SourceSpaceID  string `ds:"sourceSpaceId"`
	SourceNodeID   string `ds:"sourceNodeId"`
	SourceTableID  string `ds:"sourceTableId"`
	SourceRecordID string `ds:"sourceRecordId"`
	SourceFieldID  string `ds:"sourceFieldId"`
	TargetSpaceID  string `ds:"targetSpaceId"`
	TargetNodeID   string `ds:"targetNodeId"`
	TargetTableID  string `ds:"targetTableId"`
	TargetRecordID string `ds:"targetRecordId"`
	CreatedAt      int64  `ds:"createdAt"`
}

type automationRuleDoc struct {
	RuleID        string         `ds:"ruleId"`
	SpaceID       string         `ds:"spaceId"`
	NodeID        string         `ds:"nodeId"`
	TableID       string         `ds:"tableId"`
	Name          string         `ds:"name"`
	Enabled       bool           `ds:"enabled"`
	TriggerType   string         `ds:"triggerType"`
	TriggerConfig map[string]any `ds:"triggerConfig,omitempty"`
	ActionType    string         `ds:"actionType"`
	ActionConfig  map[string]any `ds:"actionConfig,omitempty"`
	RunCount      int64          `ds:"runCount"`
	LastRunAt     int64          `ds:"lastRunAt,omitempty"`
	CreatedBy     string         `ds:"createdBy"`
	CreatedAt     int64          `ds:"createdAt"`
	UpdatedAt     int64          `ds:"updatedAt"`
}

type automationRunDoc struct {
	RunID     string `ds:"runId"`
	RuleID    string `ds:"ruleId"`
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	TableID   string `ds:"tableId"`
	RecordID  string `ds:"recordId"`
	Status    string `ds:"status"`
	Depth     int    `ds:"depth"`
	Summary   string `ds:"summary"`
	CreatedAt int64  `ds:"createdAt"`
}

// verifyTableBelongs closes cross-base tableId IDOR by asserting tableID is owned by (spaceID, nodeID).
func (s *Store) verifyTableBelongs(ctx context.Context, st datastore.Store, spaceID, nodeID, tableID string) (tableDoc, error) {
	tableID = strings.TrimSpace(tableID)
	if tableID == "" {
		return tableDoc{}, api.ErrInvalidInput
	}
	var tbl tableDoc
	found, err := st.Collection(colTables).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID)),
		&tbl,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return tableDoc{}, err
	}
	if !found {
		return tableDoc{}, api.ErrNotFound
	}
	return tbl, nil
}

func extractAttachmentHashes(cells map[string]any) []string {
	seen := make(map[string]struct{})
	for _, val := range cells {
		arr, ok := val.([]any)
		if !ok {
			continue
		}
		for _, elem := range arr {
			if m, ok := elem.(map[string]any); ok {
				if h, ok := m["blobHash"].(string); ok && len(h) == 64 {
					seen[strings.ToLower(h)] = struct{}{}
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}

func (s *Store) syncRecordBlobRefs(ctx context.Context, st datastore.Store, rec recordDoc) {
	hashes := extractAttachmentHashes(rec.Cells)
	_, _ = st.Collection(colBlobRefs).DeleteMany(ctx, datastore.Eq("recordId", rec.RecordID))
	if len(hashes) == 0 {
		return
	}
	docs := make([]any, 0, len(hashes))
	for _, h := range hashes {
		docs = append(docs, blobRefDoc{
			ID:       rec.RecordID + ":" + h,
			SpaceID:  rec.SpaceID,
			NodeID:   rec.NodeID,
			TableID:  rec.TableID,
			RecordID: rec.RecordID,
			BlobHash: h,
		})
	}
	_ = datastore.InsertBatch(ctx, st, colBlobRefs, docs)
}

func (s *Store) syncRecordLinks(ctx context.Context, st datastore.Store, fields []fieldDoc, rec recordDoc) {
	_, _ = st.Collection(colRecordLinks).DeleteMany(ctx, datastore.Eq("sourceRecordId", rec.RecordID))
	now := s.nowMillis()
	var docs []any
	for _, f := range fields {
		if f.Type != api.FieldRelation {
			continue
		}
		targetTableID, _ := f.Config["targetTableId"].(string)
		targetSpaceID, _ := f.Config["targetSpaceId"].(string)
		targetNodeID, _ := f.Config["targetNodeId"].(string)
		if targetSpaceID == "" {
			targetSpaceID = rec.SpaceID
		}
		if targetNodeID == "" {
			targetNodeID = rec.NodeID
		}
		if targetTableID == "" {
			continue
		}
		rawVal, ok := rec.Cells[f.FieldID]
		if !ok || rawVal == nil {
			continue
		}
		var targetIDs []string
		switch v := rawVal.(type) {
		case []any:
			for _, item := range v {
				if id, ok := item.(string); ok && strings.TrimSpace(id) != "" {
					targetIDs = append(targetIDs, strings.TrimSpace(id))
				}
			}
		case []string:
			for _, id := range v {
				if strings.TrimSpace(id) != "" {
					targetIDs = append(targetIDs, strings.TrimSpace(id))
				}
			}
		case string:
			if strings.TrimSpace(v) != "" {
				targetIDs = append(targetIDs, strings.TrimSpace(v))
			}
		}
		for _, tid := range targetIDs {
			docs = append(docs, recordLinkDoc{
				LinkID:         newID("lnk"),
				SourceSpaceID:  rec.SpaceID,
				SourceNodeID:   rec.NodeID,
				SourceTableID:  rec.TableID,
				SourceRecordID: rec.RecordID,
				SourceFieldID:  f.FieldID,
				TargetSpaceID:  targetSpaceID,
				TargetNodeID:   targetNodeID,
				TargetTableID:  targetTableID,
				TargetRecordID: tid,
				CreatedAt:      now,
			})
		}
	}
	if len(docs) > 0 {
		_ = datastore.InsertBatch(ctx, st, colRecordLinks, docs)
	}
}

func (s *Store) hydrateComputedAndRollups(ctx context.Context, st datastore.Store, spaceID, nodeID, tableID string, actor api.Actor, records []api.BaseRecord) {
	if len(records) == 0 {
		return
	}
	fDocs, err := datastore.FindAll[fieldDoc](
		ctx,
		st.Collection(colFields),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID)),
		datastore.WithSort(datastore.Asc("orderIndex")),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(fDocs) == 0 {
		return
	}
	fields := make([]api.BaseField, 0, len(fDocs))
	hasFormula := false
	hasRollup := false
	hasSystem := false
	for _, fd := range fDocs {
		bf := toField(fd)
		fields = append(fields, bf)
		switch bf.Type {
		case api.FieldFormula:
			hasFormula = true
		case api.FieldRollup, api.FieldLookup:
			hasRollup = true
		case api.FieldCreatedAt, api.FieldUpdatedAt, api.FieldCreatedBy, api.FieldAutoNumber:
			hasSystem = true
		}
	}
	if !hasFormula && !hasRollup && !hasSystem {
		return
	}

	// Preload linked records for rollup/lookup fields with strict cross-base ACL verification.
	linkedByTargetID := map[string]recordDoc{}
	accessibleTarget := map[string]bool{}
	if hasRollup {
		var neededTargetIDs []string
		for _, rec := range records {
			for _, f := range fields {
				if f.Type != api.FieldRelation {
					continue
				}
				switch v := rec.Cells[f.FieldID].(type) {
				case []any:
					for _, x := range v {
						if id, ok := x.(string); ok && id != "" {
							neededTargetIDs = append(neededTargetIDs, id)
						}
					}
				case string:
					if v != "" {
						neededTargetIDs = append(neededTargetIDs, v)
					}
				}
			}
		}
		if len(neededTargetIDs) > 0 {
			targets, tErr := datastore.FindAll[recordDoc](ctx, st.Collection(colRecords), datastore.In("recordId", neededTargetIDs...))
			if tErr == nil {
				for _, td := range targets {
					key := td.SpaceID + ":" + td.NodeID
					allowed, cached := accessibleTarget[key]
					if !cached {
						allowed = s.requireNodeCap(ctx, td.SpaceID, td.NodeID, actor, capPreview) == nil
						accessibleTarget[key] = allowed
					}
					if allowed {
						linkedByTargetID[td.RecordID] = td
					}
				}
			}
		}
	}

	now := time.UnixMilli(s.nowMillis()).UTC()
	for i := range records {
		comp := make(map[string]any)
		if hasSystem {
			for _, f := range fields {
				switch f.Type {
				case api.FieldCreatedAt:
					comp[f.FieldID] = time.UnixMilli(records[i].CreatedAt).UTC().Format(time.RFC3339)
				case api.FieldUpdatedAt:
					comp[f.FieldID] = time.UnixMilli(records[i].UpdatedAt).UTC().Format(time.RFC3339)
				case api.FieldCreatedBy:
					comp[f.FieldID] = records[i].CreatedBy
				case api.FieldAutoNumber:
					comp[f.FieldID] = i + 1
				}
			}
		}
		if hasRollup {
			for _, f := range fields {
				if f.Type != api.FieldRollup && f.Type != api.FieldLookup {
					continue
				}
				relFieldID, _ := f.Config["relationFieldId"].(string)
				targetFieldID, _ := f.Config["targetFieldId"].(string)
				agg, _ := f.Config["aggregation"].(string)
				if agg == "" {
					agg = "values"
				}
				var linkedIDs []string
				switch v := records[i].Cells[relFieldID].(type) {
				case []any:
					for _, x := range v {
						if id, ok := x.(string); ok && id != "" {
							linkedIDs = append(linkedIDs, id)
						}
					}
				case string:
					if v != "" {
						linkedIDs = append(linkedIDs, v)
					}
				}
				var vals []any
				redactedCount := 0
				for _, tid := range linkedIDs {
					td, ok := linkedByTargetID[tid]
					if !ok {
						redactedCount++
						continue
					}
					if v, exists := td.Cells[targetFieldID]; exists && v != nil {
						vals = append(vals, v)
					}
				}
				comp[f.FieldID] = aggregateRollup(agg, vals, len(linkedIDs), redactedCount)
			}
		}
		if hasFormula {
			mergedCells := make(map[string]any, len(records[i].Cells)+len(comp))
			for k, v := range records[i].Cells {
				mergedCells[k] = v
			}
			for k, v := range comp {
				mergedCells[k] = v
			}
			for k, v := range formula.EvaluateRecord(fields, mergedCells, now) {
				comp[k] = v
			}
		}
		if len(comp) > 0 {
			records[i].Computed = comp
		}
	}
}

func aggregateRollup(agg string, vals []any, totalLinked, redactedCount int) any {
	switch strings.ToLower(strings.TrimSpace(agg)) {
	case "count":
		return totalLinked
	case "count_visible":
		return len(vals)
	case "sum":
		var sum float64
		for _, v := range vals {
			if n, ok := asFloat(v); ok {
				sum += n
			}
		}
		return sum
	case "avg":
		var sum float64
		n := 0
		for _, v := range vals {
			if f, ok := asFloat(v); ok {
				sum += f
				n++
			}
		}
		if n == 0 {
			return 0
		}
		return sum / float64(n)
	default:
		if redactedCount > 0 && len(vals) == 0 {
			return map[string]any{"redacted": true, "count": redactedCount}
		}
		return vals
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// ── Automations (with maxDepth=3 Cycle Breaker) ──────────────────────────────

func toAutomationRule(d automationRuleDoc) api.AutomationRule {
	return api.AutomationRule{
		RuleID:        d.RuleID,
		SpaceID:       d.SpaceID,
		NodeID:        d.NodeID,
		TableID:       d.TableID,
		Name:          d.Name,
		Enabled:       d.Enabled,
		TriggerType:   d.TriggerType,
		TriggerConfig: d.TriggerConfig,
		ActionType:    d.ActionType,
		ActionConfig:  d.ActionConfig,
		RunCount:      d.RunCount,
		LastRunAt:     d.LastRunAt,
		CreatedBy:     d.CreatedBy,
		CreatedAt:     d.CreatedAt,
		UpdatedAt:     d.UpdatedAt,
	}
}

func (s *Store) ListAutomations(ctx context.Context, spaceID, nodeID, tableID string, actor api.Actor) ([]api.AutomationRule, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, spaceID, nodeID, tableID); err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[automationRuleDoc](
		ctx,
		st.Collection(colAutomations),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID)),
		datastore.WithSort(datastore.Asc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.AutomationRule, 0, len(docs))
	for _, d := range docs {
		out = append(out, toAutomationRule(d))
	}
	return out, nil
}

func (s *Store) CreateAutomation(ctx context.Context, in api.CreateAutomationInput) (api.AutomationRule, error) {
	if err := s.requireNodeCap(ctx, in.SpaceID, in.NodeID, in.Actor, capEdit); err != nil {
		return api.AutomationRule{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameRunes {
		return api.AutomationRule{}, api.ErrInvalidInput
	}
	switch in.TriggerType {
	case "record.created", "record.updated", "field.equals":
	default:
		return api.AutomationRule{}, api.ErrInvalidInput
	}
	switch in.ActionType {
	case "update_field", "notify_assignee", "create_record":
	default:
		return api.AutomationRule{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.AutomationRule{}, err
	}
	if _, err := s.verifyTableBelongs(ctx, st, in.SpaceID, in.NodeID, in.TableID); err != nil {
		return api.AutomationRule{}, err
	}
	now := s.nowMillis()
	doc := automationRuleDoc{
		RuleID:        newID("aut"),
		SpaceID:       in.SpaceID,
		NodeID:        in.NodeID,
		TableID:       in.TableID,
		Name:          name,
		Enabled:       in.Enabled,
		TriggerType:   in.TriggerType,
		TriggerConfig: in.TriggerConfig,
		ActionType:    in.ActionType,
		ActionConfig:  in.ActionConfig,
		CreatedBy:     in.Actor.AccountID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.Collection(colAutomations).Insert(ctx, doc); err != nil {
		return api.AutomationRule{}, err
	}
	return toAutomationRule(doc), nil
}

func (s *Store) DeleteAutomation(ctx context.Context, spaceID, nodeID, ruleID string, actor api.Actor) error {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	deleted, err := st.Collection(colAutomations).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("ruleId", ruleID)),
	)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) ListAutomationRuns(ctx context.Context, spaceID, nodeID, ruleID string, actor api.Actor, limit int) ([]api.AutomationRun, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[automationRunDoc](
		ctx,
		st.Collection(colAutomationRuns),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("ruleId", ruleID)),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.AutomationRun, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.AutomationRun{
			RunID:     d.RunID,
			RuleID:    d.RuleID,
			TableID:   d.TableID,
			RecordID:  d.RecordID,
			Status:    d.Status,
			Depth:     d.Depth,
			Summary:   d.Summary,
			CreatedAt: d.CreatedAt,
		})
	}
	return out, nil
}

func (s *Store) runAutomations(ctx context.Context, st datastore.Store, event string, rec recordDoc, depth int) {
	rules, err := datastore.FindAll[automationRuleDoc](
		ctx,
		st.Collection(colAutomations),
		datastore.And(
			datastore.Eq("spaceId", rec.SpaceID),
			datastore.Eq("nodeId", rec.NodeID),
			datastore.Eq("tableId", rec.TableID),
			datastore.Eq("enabled", true),
		),
	)
	if err != nil || len(rules) == 0 {
		return
	}
	now := s.nowMillis()
	for _, rule := range rules {
		if !matchesAutomationTrigger(rule, event, rec) {
			continue
		}
		if depth >= maxAutomationDepth {
			_ = st.Collection(colAutomationRuns).Insert(ctx, automationRunDoc{
				RunID:     newID("run"),
				RuleID:    rule.RuleID,
				SpaceID:   rec.SpaceID,
				NodeID:    rec.NodeID,
				TableID:   rec.TableID,
				RecordID:  rec.RecordID,
				Status:    "skipped_cycle",
				Depth:     depth,
				Summary:   fmt.Sprintf("Cycle breaker halted automation at depth %d", depth),
				CreatedAt: now,
			})
			continue
		}
		summary := "Executed"
		status := "succeeded"
		switch rule.ActionType {
		case "update_field":
			fieldID, _ := rule.ActionConfig["fieldId"].(string)
			val := rule.ActionConfig["value"]
			if fieldID != "" && fmt.Sprint(rec.Cells[fieldID]) != fmt.Sprint(val) {
				nextCells := make(map[string]any, len(rec.Cells)+1)
				for k, v := range rec.Cells {
					nextCells[k] = v
				}
				nextCells[fieldID] = val
				var updated recordDoc
				if ok, uErr := st.Collection(colRecords).FindOneAndUpdate(
					ctx,
					datastore.Eq("recordId", rec.RecordID),
					datastore.NewUpdate().Set("cells", nextCells).Inc("version", int64(1)).Set("updatedAt", now),
					&updated,
					datastore.WithReturnAfter(true),
				); uErr == nil && ok {
					summary = fmt.Sprintf("Set field %s = %v", fieldID, val)
					s.publishRoom(ctx, rec.SpaceID, rec.NodeID, "bitable.record.updated", map[string]any{"tableId": rec.TableID, "recordId": rec.RecordID, "automationRuleId": rule.RuleID})
					s.runAutomations(ctx, st, "record.updated", updated, depth+1)
				} else {
					status = "failed"
					summary = "Failed to update record field"
				}
			} else {
				summary = "No-op (field already matches target value)"
			}
		case "notify_assignee":
			summary = "Dispatched automation room notification"
			s.publishRoom(ctx, rec.SpaceID, rec.NodeID, "bitable.automation.notified", map[string]any{
				"ruleId":   rule.RuleID,
				"tableId":  rec.TableID,
				"recordId": rec.RecordID,
				"message":  rule.ActionConfig["message"],
			})
		}
		_, _ = st.Collection(colAutomations).UpdateOne(
			ctx,
			datastore.Eq("ruleId", rule.RuleID),
			datastore.NewUpdate().Inc("runCount", int64(1)).Set("lastRunAt", now),
		)
		_ = st.Collection(colAutomationRuns).Insert(ctx, automationRunDoc{
			RunID:     newID("run"),
			RuleID:    rule.RuleID,
			SpaceID:   rec.SpaceID,
			NodeID:    rec.NodeID,
			TableID:   rec.TableID,
			RecordID:  rec.RecordID,
			Status:    status,
			Depth:     depth,
			Summary:   summary,
			CreatedAt: now,
		})
	}
}

func matchesAutomationTrigger(rule automationRuleDoc, event string, rec recordDoc) bool {
	switch rule.TriggerType {
	case "record.created":
		return event == "record.created"
	case "record.updated":
		return event == "record.updated"
	case "field.equals":
		if event != "record.created" && event != "record.updated" {
			return false
		}
		fieldID, _ := rule.TriggerConfig["fieldId"].(string)
		expected := rule.TriggerConfig["equals"]
		if fieldID == "" {
			return false
		}
		return fmt.Sprint(rec.Cells[fieldID]) == fmt.Sprint(expected)
	default:
		return false
	}
}

// ── Streaming Excel / CSV Import & Export (excelize/v2) ──────────────────────

func (s *Store) ImportSpreadsheet(ctx context.Context, spaceID, nodeID, tableName, fileName string, raw []byte, actor api.Actor) (api.ImportTableResult, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.ImportTableResult{}, err
	}
	if len(raw) == 0 {
		return api.ImportTableResult{}, api.ErrInvalidInput
	}
	var rows [][]string
	lowerName := strings.ToLower(strings.TrimSpace(fileName))
	if strings.HasSuffix(lowerName, ".xlsx") {
		f, err := excelize.OpenReader(bytes.NewReader(raw))
		if err != nil {
			return api.ImportTableResult{}, api.ErrInvalidInput
		}
		defer func() { _ = f.Close() }()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return api.ImportTableResult{}, api.ErrInvalidInput
		}
		allRows, err := f.GetRows(sheets[0])
		if err != nil {
			return api.ImportTableResult{}, api.ErrInvalidInput
		}
		rows = allRows
	} else {
		r := csv.NewReader(bytes.NewReader(raw))
		r.FieldsPerRecord = -1
		allRows, err := r.ReadAll()
		if err != nil {
			return api.ImportTableResult{}, api.ErrInvalidInput
		}
		rows = allRows
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		return api.ImportTableResult{}, api.ErrInvalidInput
	}

	headers := rows[0]
	if len(headers) > maxImportCols {
		headers = headers[:maxImportCols]
	}
	dataRows := rows[1:]
	if len(dataRows) > maxImportRows {
		dataRows = dataRows[:maxImportRows]
	}

	name := strings.TrimSpace(tableName)
	if name == "" {
		name = strings.TrimSuffix(strings.TrimSpace(fileName), ".xlsx")
		name = strings.TrimSuffix(name, ".csv")
		if name == "" {
			name = "Imported Table"
		}
	}
	st, err := s.ds()
	if err != nil {
		return api.ImportTableResult{}, err
	}
	cnt, _ := st.Collection(colTables).Count(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)))
	now := s.nowMillis()
	tbl := tableDoc{
		TableID:    newID("tbl"),
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Name:       name,
		Icon:       "table",
		OrderIndex: int(cnt),
		CreatedBy:  actor.AccountID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	fields := make([]fieldDoc, 0, len(headers))
	for colIdx, h := range headers {
		colName := strings.TrimSpace(h)
		if colName == "" {
			colName = fmt.Sprintf("Column %d", colIdx+1)
		}
		inferredType, cfg := inferColumnType(dataRows, colIdx)
		fields = append(fields, fieldDoc{
			FieldID:    newID("fld"),
			TableID:    tbl.TableID,
			SpaceID:    spaceID,
			NodeID:     nodeID,
			Name:       colName,
			Type:       inferredType,
			Primary:    colIdx == 0,
			Width:      defaultWidth,
			OrderIndex: colIdx,
			Config:     cfg,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
	}
	gridView := viewDoc{
		ViewID:     newID("viw"),
		TableID:    tbl.TableID,
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Name:       "Grid View",
		Type:       api.ViewGrid,
		OrderIndex: 0,
		Config:     map[string]any{},
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	recDocs := make([]any, 0, len(dataRows))
	for rowIdx, row := range dataRows {
		cells := make(map[string]any, len(fields))
		hasNonEmpty := false
		for colIdx, f := range fields {
			if colIdx >= len(row) {
				continue
			}
			rawVal := strings.TrimSpace(row[colIdx])
			if rawVal == "" {
				continue
			}
			hasNonEmpty = true
			cells[f.FieldID] = coerceImportedValue(f.Type, rawVal)
		}
		if !hasNonEmpty {
			continue
		}
		recDocs = append(recDocs, recordDoc{
			RecordID:  newID("rec"),
			TableID:   tbl.TableID,
			SpaceID:   spaceID,
			NodeID:    nodeID,
			Cells:     cells,
			Version:   1,
			CreatedBy: actor.AccountID,
			UpdatedBy: actor.AccountID,
			CreatedAt: now + int64(rowIdx),
			UpdatedAt: now + int64(rowIdx),
		})
	}

	err = st.WithinTx(ctx, func(txCtx context.Context) error {
		if err := st.Collection(colTables).Insert(txCtx, tbl); err != nil {
			return err
		}
		fAny := make([]any, 0, len(fields))
		for _, f := range fields {
			fAny = append(fAny, f)
		}
		if err := datastore.InsertBatch(txCtx, st, colFields, fAny); err != nil {
			return err
		}
		if err := st.Collection(colViews).Insert(txCtx, gridView); err != nil {
			return err
		}
		if len(recDocs) > 0 {
			return datastore.InsertBatch(txCtx, st, colRecords, recDocs)
		}
		return nil
	})
	if err != nil {
		return api.ImportTableResult{}, err
	}
	s.publishRoom(ctx, spaceID, nodeID, "bitable.schema.updated", map[string]any{"tableId": tbl.TableID, "imported": len(recDocs)})
	return api.ImportTableResult{
		Table:        toTable(tbl),
		FieldCount:   len(fields),
		ImportedRows: len(recDocs),
	}, nil
}

func inferColumnType(rows [][]string, colIdx int) (string, map[string]any) {
	nonEmpty := 0
	allNum := true
	allBool := true
	allDate := true
	distinct := make(map[string]struct{})
	for _, r := range rows {
		if colIdx >= len(r) {
			continue
		}
		v := strings.TrimSpace(r[colIdx])
		if v == "" {
			continue
		}
		nonEmpty++
		distinct[v] = struct{}{}
		if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64); err != nil {
			allNum = false
		}
		lv := strings.ToLower(v)
		if lv != "true" && lv != "false" && lv != "yes" && lv != "no" && lv != "0" && lv != "1" {
			allBool = false
		}
		if !looksLikeISODate(v) {
			allDate = false
		}
	}
	if nonEmpty == 0 {
		return api.FieldText, nil
	}
	if allBool {
		return api.FieldCheckbox, nil
	}
	if allNum {
		return api.FieldNumber, nil
	}
	if allDate {
		return api.FieldDate, nil
	}
	if nonEmpty >= 4 && len(distinct) >= 2 && len(distinct) <= 10 && colIdx > 0 {
		palette := []string{"blue", "emerald", "amber", "violet", "rose", "slate"}
		opts := make([]map[string]any, 0, len(distinct))
		keys := make([]string, 0, len(distinct))
		for k := range distinct {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for i, k := range keys {
			opts = append(opts, map[string]any{
				"id":    k,
				"label": k,
				"color": palette[i%len(palette)],
			})
		}
		return api.FieldSingleSelect, map[string]any{"options": opts}
	}
	return api.FieldText, nil
}

func looksLikeISODate(v string) bool {
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006/01/02"} {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	return false
}

func coerceImportedValue(fieldType, raw string) any {
	switch fieldType {
	case api.FieldNumber:
		if f, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64); err == nil {
			return f
		}
	case api.FieldCheckbox:
		lv := strings.ToLower(raw)
		return lv == "true" || lv == "yes" || lv == "1"
	}
	return raw
}

func (s *Store) ExportTableXLSX(ctx context.Context, spaceID, nodeID, tableID string, actor api.Actor) ([]byte, string, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, "", err
	}
	st, err := s.ds()
	if err != nil {
		return nil, "", err
	}
	tbl, err := s.verifyTableBelongs(ctx, st, spaceID, nodeID, tableID)
	if err != nil {
		return nil, "", err
	}
	fDocs, err := datastore.FindAll[fieldDoc](
		ctx,
		st.Collection(colFields),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("tableId", tableID)),
		datastore.WithSort(datastore.Asc("orderIndex")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, "", err
	}
	page, err := s.ListRecords(ctx, spaceID, nodeID, tableID, actor, 1, 500)
	if err != nil {
		return nil, "", err
	}
	wb := excelize.NewFile()
	defer func() { _ = wb.Close() }()
	sheet := "Sheet1"
	for c, f := range fDocs {
		cell, _ := excelize.CoordinatesToCellName(c+1, 1)
		_ = wb.SetCellValue(sheet, cell, f.Name)
	}
	for r, rec := range page.Items {
		for c, f := range fDocs {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			val := rec.Cells[f.FieldID]
			if val == nil && rec.Computed != nil {
				val = rec.Computed[f.FieldID]
			}
			if val != nil {
				_ = wb.SetCellValue(sheet, cell, val)
			}
		}
	}
	var buf bytes.Buffer
	if err := wb.Write(&buf); err != nil {
		return nil, "", err
	}
	safeName := strings.ReplaceAll(strings.TrimSpace(tbl.Name), " ", "_")
	if safeName == "" {
		safeName = tableID
	}
	return buf.Bytes(), safeName + ".xlsx", nil
}

// ── Unified Workspace Calendar Aggregation ───────────────────────────────────

func (s *Store) ListCalendarEvents(ctx context.Context, actor api.Actor, spaceIDs []string, fromISO, toISO string, limit int) ([]api.CalendarEvent, error) {
	if actor.AccountID == "" && !actor.SuperAdmin {
		return nil, api.ErrForbidden
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	conds := []datastore.Filter{datastore.Eq("type", api.FieldDate)}
	if len(spaceIDs) > 0 {
		conds = append(conds, datastore.In("spaceId", spaceIDs...))
	}
	dateFields, err := datastore.FindAll[fieldDoc](
		ctx,
		st.Collection(colFields),
		datastore.And(conds...),
		datastore.WithLimit(100),
	)
	if err != nil {
		return nil, err
	}
	var out []api.CalendarEvent
	aclCache := map[string]bool{}
	for _, df := range dateFields {
		if len(out) >= limit {
			break
		}
		if !actor.SpaceAllowed(df.SpaceID) {
			continue
		}
		key := df.SpaceID + ":" + df.NodeID
		allowed, cached := aclCache[key]
		if !cached {
			allowed = s.requireNodeCap(ctx, df.SpaceID, df.NodeID, actor, capPreview) == nil
			aclCache[key] = allowed
		}
		if !allowed {
			continue
		}
		// Find primary title field for this table
		var primaryField fieldDoc
		_, _ = st.Collection(colFields).FindOne(
			ctx,
			datastore.And(datastore.Eq("tableId", df.TableID), datastore.Eq("primary", true)),
			&primaryField,
		)
		recs, rErr := datastore.FindAll[recordDoc](
			ctx,
			st.Collection(colRecords),
			datastore.And(datastore.Eq("spaceId", df.SpaceID), datastore.Eq("nodeId", df.NodeID), datastore.Eq("tableId", df.TableID)),
			datastore.WithLimit(200),
		)
		if rErr != nil {
			continue
		}
		for _, rec := range recs {
			if len(out) >= limit {
				break
			}
			rawDate, _ := rec.Cells[df.FieldID].(string)
			rawDate = strings.TrimSpace(rawDate)
			if rawDate == "" {
				continue
			}
			if fromISO != "" && rawDate < fromISO {
				continue
			}
			if toISO != "" && rawDate > toISO {
				continue
			}
			title := rec.RecordID
			if primaryField.FieldID != "" {
				if tVal, ok := rec.Cells[primaryField.FieldID].(string); ok && strings.TrimSpace(tVal) != "" {
					title = strings.TrimSpace(tVal)
				}
			}
			out = append(out, api.CalendarEvent{
				EventID:  rec.RecordID + ":" + df.FieldID,
				Source:   "bitable",
				SpaceID:  rec.SpaceID,
				NodeID:   rec.NodeID,
				TableID:  rec.TableID,
				RecordID: rec.RecordID,
				FieldID:  df.FieldID,
				Title:    title,
				StartAt:  rawDate,
				EndAt:    rawDate,
				Color:    "blue",
			})
		}
	}
	return out, nil
}
