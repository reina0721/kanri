// Package api exposes the Kanri Base multidimensional tables, views, records,
// two-way relations, formulas, automations, spreadsheet import/export, calendar, and forms contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound     = errors.New("bitable table, view, field, or record not found")
	ErrForbidden    = errors.New("permission denied")
	ErrInvalidInput = errors.New("invalid bitable input")
	ErrConflict     = errors.New("bitable optimistic concurrency conflict")
	ErrUnavailable  = errors.New("bitable service unavailable")
	ErrFormulaCycle = errors.New("bitable formula cycle detected")
)

const (
	FieldText         = "text"
	FieldNumber       = "number"
	FieldSingleSelect = "single_select"
	FieldMultiSelect  = "multi_select"
	FieldDate         = "date"
	FieldCheckbox     = "checkbox"
	FieldPerson       = "person"
	FieldURL          = "url"
	FieldEmail        = "email"
	FieldPhone        = "phone"
	FieldAttachment   = "attachment"
	FieldRating       = "rating"
	FieldProgress     = "progress"
	FieldFormula      = "formula"
	FieldRelation     = "relation"
	FieldRollup       = "rollup"
	FieldLookup       = "lookup"
	FieldCreatedAt    = "created_at"
	FieldUpdatedAt    = "updated_at"
	FieldCreatedBy    = "created_by"
	FieldAutoNumber   = "auto_number"

	ViewGrid      = "grid"
	ViewKanban    = "kanban"
	ViewTimeline  = "timeline"
	ViewCalendar  = "calendar"
	ViewGallery   = "gallery"
	ViewList      = "list"
	ViewForm      = "form"
	ViewDashboard = "dashboard"
)

func ValidFieldType(t string) bool {
	switch t {
	case FieldText, FieldNumber, FieldSingleSelect, FieldMultiSelect, FieldDate,
		FieldCheckbox, FieldPerson, FieldURL, FieldEmail, FieldPhone,
		FieldAttachment, FieldRating, FieldProgress, FieldFormula,
		FieldRelation, FieldRollup, FieldLookup,
		FieldCreatedAt, FieldUpdatedAt, FieldCreatedBy, FieldAutoNumber:
		return true
	default:
		return false
	}
}

func IsComputedFieldType(t string) bool {
	switch t {
	case FieldFormula, FieldRollup, FieldLookup, FieldCreatedAt, FieldUpdatedAt, FieldCreatedBy, FieldAutoNumber:
		return true
	default:
		return false
	}
}

func ValidViewType(t string) bool {
	switch t {
	case ViewGrid, ViewKanban, ViewTimeline, ViewCalendar, ViewGallery, ViewList, ViewForm, ViewDashboard:
		return true
	default:
		return false
	}
}

type Actor struct {
	AccountID    string
	SuperAdmin   bool
	Scopes       map[string]struct{}
	AllowedSpace map[string]struct{}
}

func (a Actor) ScopeAllowed(scope string) bool {
	if len(a.Scopes) == 0 || scope == "" {
		return true
	}
	if _, ok := a.Scopes["*"]; ok {
		return true
	}
	_, ok := a.Scopes[scope]
	return ok
}

func (a Actor) SpaceAllowed(spaceID string) bool {
	if len(a.AllowedSpace) == 0 || spaceID == "" {
		return true
	}
	if _, ok := a.AllowedSpace["*"]; ok {
		return true
	}
	_, ok := a.AllowedSpace[spaceID]
	return ok
}

type BaseTable struct {
	TableID     string
	SpaceID     string
	NodeID      string
	Name        string
	Description string
	Icon        string
	OrderIndex  int
	CreatedBy   string
	CreatedAt   int64
	UpdatedAt   int64
}

type BaseField struct {
	FieldID    string
	TableID    string
	SpaceID    string
	NodeID     string
	Name       string
	Type       string
	Primary    bool
	Width      int
	OrderIndex int
	Config     map[string]any
	CreatedAt  int64
	UpdatedAt  int64
}

type BaseView struct {
	ViewID     string
	TableID    string
	SpaceID    string
	NodeID     string
	Name       string
	Type       string
	OrderIndex int
	FormToken  string
	FormPublic bool
	Config     map[string]any
	CreatedAt  int64
	UpdatedAt  int64
}

type BaseRecord struct {
	RecordID          string
	TableID           string
	SpaceID           string
	NodeID            string
	PageNodeID        string
	Cells             map[string]any
	Computed          map[string]any
	SortRank          string
	Version           int64
	SubmittedByFormID string
	CreatedBy         string
	UpdatedBy         string
	CreatedAt         int64
	UpdatedAt         int64
}

type BaseRecordComment struct {
	CommentID       string
	RecordID        string
	TableID         string
	SpaceID         string
	NodeID          string
	AuthorAccountID string
	Body            string
	CreatedAt       int64
}

type AutomationRule struct {
	RuleID        string
	SpaceID       string
	NodeID        string
	TableID       string
	Name          string
	Enabled       bool
	TriggerType   string // "record.created" | "record.updated" | "field.equals"
	TriggerConfig map[string]any
	ActionType    string // "update_field" | "notify_assignee" | "create_record"
	ActionConfig  map[string]any
	RunCount      int64
	LastRunAt     int64
	CreatedBy     string
	CreatedAt     int64
	UpdatedAt     int64
}

type AutomationRun struct {
	RunID     string
	RuleID    string
	TableID   string
	RecordID  string
	Status    string // "succeeded" | "skipped_cycle" | "failed"
	Depth     int
	Summary   string
	CreatedAt int64
}

type CalendarEvent struct {
	EventID   string
	Source    string // "bitable"
	SpaceID   string
	NodeID    string
	TableID   string
	RecordID  string
	FieldID   string
	Title     string
	StartAt   string
	EndAt     string
	Status    string
	Color     string
}

type ImportTableResult struct {
	Table        BaseTable
	FieldCount   int
	ImportedRows int
}

type BaseSnapshot struct {
	SpaceID string
	NodeID  string
	Tables  []BaseTable
	Fields  []BaseField
	Views   []BaseView
}

type FormPublicView struct {
	FormToken   string
	ViewID      string
	TableID     string
	Title       string
	Description string
	Fields      []BaseField
	Config      map[string]any
}

type CreateTableInput struct {
	SpaceID     string
	NodeID      string
	Name        string
	Description string
	Icon        string
	Actor       Actor
}

type CreateFieldInput struct {
	SpaceID    string
	NodeID     string
	TableID    string
	Name       string
	Type       string
	Width      int
	OrderIndex int
	Config     map[string]any
	Actor      Actor
}

type UpdateFieldInput struct {
	SpaceID    string
	NodeID     string
	FieldID    string
	Name       *string
	Width      *int
	OrderIndex *int
	Config     map[string]any
	HasConfig  bool
	Actor      Actor
}

type CreateViewInput struct {
	SpaceID    string
	NodeID     string
	TableID    string
	Name       string
	Type       string
	FormPublic bool
	Config     map[string]any
	Actor      Actor
}

type UpdateViewInput struct {
	SpaceID    string
	NodeID     string
	ViewID     string
	Name       *string
	FormPublic *bool
	Config     map[string]any
	HasConfig  bool
	Actor      Actor
}

type CreateRecordInput struct {
	SpaceID    string
	NodeID     string
	TableID    string
	PageNodeID string
	Cells      map[string]any
	SortRank   string
	Actor      Actor
}

type PatchRecordCellsInput struct {
	SpaceID         string
	NodeID          string
	TableID         string
	RecordID        string
	PageNodeID      *string
	Cells           map[string]any
	SortRank        *string
	ExpectedVersion *int64
	Actor           Actor
}

type CreateAutomationInput struct {
	SpaceID       string
	NodeID        string
	TableID       string
	Name          string
	Enabled       bool
	TriggerType   string
	TriggerConfig map[string]any
	ActionType    string
	ActionConfig  map[string]any
	Actor         Actor
}

type RecordsPage struct {
	Items    []BaseRecord
	Total    int64
	Page     int
	PageSize int
}

type Store interface {
	GetBaseSnapshot(ctx context.Context, spaceID, nodeID string, actor Actor) (BaseSnapshot, error)
	CreateTable(ctx context.Context, in CreateTableInput) (BaseTable, error)
	DeleteTable(ctx context.Context, spaceID, nodeID, tableID string, actor Actor) error
	CreateField(ctx context.Context, in CreateFieldInput) (BaseField, error)
	UpdateField(ctx context.Context, in UpdateFieldInput) (BaseField, error)
	DeleteField(ctx context.Context, spaceID, nodeID, fieldID string, actor Actor) error
	CreateView(ctx context.Context, in CreateViewInput) (BaseView, error)
	UpdateView(ctx context.Context, in UpdateViewInput) (BaseView, error)
	DeleteView(ctx context.Context, spaceID, nodeID, viewID string, actor Actor) error
	ListRecords(ctx context.Context, spaceID, nodeID, tableID string, actor Actor, page, pageSize int) (RecordsPage, error)
	CreateRecord(ctx context.Context, in CreateRecordInput) (BaseRecord, error)
	PatchRecordCells(ctx context.Context, in PatchRecordCellsInput) (BaseRecord, error)
	DeleteRecord(ctx context.Context, spaceID, nodeID, tableID, recordID string, actor Actor) error
	ListRecordComments(ctx context.Context, spaceID, nodeID, tableID, recordID string, actor Actor) ([]BaseRecordComment, error)
	AddRecordComment(ctx context.Context, spaceID, nodeID, tableID, recordID, body string, actor Actor) (BaseRecordComment, error)
	GetFormByToken(ctx context.Context, formToken string, actor *Actor) (FormPublicView, error)
	SubmitFormByToken(ctx context.Context, formToken string, cells map[string]any, actor *Actor) (BaseRecord, error)
	ListAutomations(ctx context.Context, spaceID, nodeID, tableID string, actor Actor) ([]AutomationRule, error)
	CreateAutomation(ctx context.Context, in CreateAutomationInput) (AutomationRule, error)
	DeleteAutomation(ctx context.Context, spaceID, nodeID, ruleID string, actor Actor) error
	ListAutomationRuns(ctx context.Context, spaceID, nodeID, ruleID string, actor Actor, limit int) ([]AutomationRun, error)
	ImportSpreadsheet(ctx context.Context, spaceID, nodeID, tableName, fileName string, raw []byte, actor Actor) (ImportTableResult, error)
	ExportTableXLSX(ctx context.Context, spaceID, nodeID, tableID string, actor Actor) ([]byte, string, error)
	ListCalendarEvents(ctx context.Context, actor Actor, spaceIDs []string, fromISO, toISO string, limit int) ([]CalendarEvent, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
}
