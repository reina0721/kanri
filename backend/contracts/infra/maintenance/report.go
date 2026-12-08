package maintenance

import (
	"context"
	"errors"
	"time"
)

var (
	ErrTargetNotFound = errors.New("maintenance target not found")
	ErrInvalidMode    = errors.New("invalid maintenance mode")
	ErrReportNotFound = errors.New("maintenance report not found")
)

type InspectionItem struct {
	ID    string `json:"id"`
	Class string `json:"class"`
	Field string `json:"field,omitempty"`
	Type  string `json:"type,omitempty"`
	Count int64  `json:"count"`
}

type RetentionItem struct {
	Owner string `json:"owner"`
	View  string `json:"view"`
	Class string `json:"class"`
	Count int64  `json:"count"`
}

type TargetDescriptor struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Explicit bool   `json:"explicit,omitempty"`
}

type CheckpointSummary struct {
	ID         string     `json:"id"`
	Version    int        `json:"version"`
	Status     string     `json:"status"`
	Checked    int64      `json:"checked"`
	Pending    int64      `json:"pending"`
	Changed    int64      `json:"changed"`
	Invalid    int64      `json:"invalid"`
	LeaseUntil *time.Time `json:"leaseUntil,omitempty"`
}

type TargetsCatalog struct {
	Inspections []TargetDescriptor  `json:"inspections"`
	Repairs     []TargetDescriptor  `json:"repairs"`
	Retentions  []TargetDescriptor  `json:"retentions"`
	Checkpoints []CheckpointSummary `json:"checkpoints"`
}

type ReportRecord struct {
	ReportID       string           `json:"reportId"`
	Mode           string           `json:"mode"`
	Source         string           `json:"source"`
	Target         string           `json:"target,omitempty"`
	ActorAccountID string           `json:"actorAccountId,omitempty"`
	Failure        string           `json:"failure,omitempty"`
	DurationMs     int64            `json:"durationMs"`
	Inspections    []InspectionItem `json:"inspections,omitempty"`
	AsOf           *time.Time       `json:"asOf,omitempty"`
	Retention      []RetentionItem  `json:"retention,omitempty"`
	Repairs        []RepairResult   `json:"repairs,omitempty"`
	CreatedAt      time.Time        `json:"createdAt"`
}

type RunOptions struct {
	Mode           string
	Repair         string
	Report         string
	Source         string
	ActorAccountID string
	BatchLimit     int
}

type ReportListFilter struct {
	Mode     string
	Source   string
	Page     int
	PageSize int
}

type Service interface {
	ListTargets(ctx context.Context) (TargetsCatalog, error)
	Run(ctx context.Context, opts RunOptions) (ReportRecord, error)
	ListReports(ctx context.Context, filter ReportListFilter) ([]ReportRecord, int64, error)
	GetReport(ctx context.Context, reportID string) (ReportRecord, error)
	PruneReports(ctx context.Context, retentionDays, maxReports int) error
}
