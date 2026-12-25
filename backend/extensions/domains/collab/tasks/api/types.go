// Package api exposes Kanri Tasks Center and bidirectional Cloud Doc checkbox sync contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound     = errors.New("task not found")
	ErrForbidden    = errors.New("permission denied")
	ErrInvalidInput = errors.New("invalid task input")
	ErrUnavailable  = errors.New("tasks service unavailable")
)

const (
	StatusOpen = "open"
	StatusDone = "done"
)

type Actor struct {
	AccountID  string
	SuperAdmin bool
}

type Task struct {
	TaskID           string
	Title            string
	Description      string
	Status           string
	Priority         string // p0 | p1 | p2 | normal
	CreatorAccountID string
	AssigneeIDs      []string
	DueAt            *int64
	CompletedAt      *int64
	SourceSpaceID    string
	SourceNodeID     string
	SourceBlockRef   string
	CreatedAt        int64
	UpdatedAt        int64
}

type CreateTaskInput struct {
	Title          string
	Description    string
	Priority       string
	AssigneeIDs    []string
	DueAt          *int64
	SourceSpaceID  string
	SourceNodeID   string
	SourceBlockRef string
	Actor          Actor
}

type UpdateTaskInput struct {
	TaskID      string
	Title       *string
	Description *string
	Status      *string
	Priority    *string
	AssigneeIDs []string
	HasAssignees bool
	DueAt       *int64
	HasDueAt    bool
	Actor       Actor
}

type DocCheckboxItem struct {
	BlockRef    string
	Title       string
	Checked     bool
	AssigneeIDs []string
}

type Store interface {
	ListMyTasks(ctx context.Context, scope, status string, actor Actor) ([]Task, error)
	CreateTask(ctx context.Context, in CreateTaskInput) (Task, error)
	UpdateTask(ctx context.Context, in UpdateTaskInput) (Task, error)
	DeleteTask(ctx context.Context, taskID string, actor Actor) error
	SyncDocTasks(ctx context.Context, spaceID, nodeID string, items []DocCheckboxItem, actor Actor) ([]Task, error)
}
