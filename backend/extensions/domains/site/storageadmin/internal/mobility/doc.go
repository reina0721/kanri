package mobility

import "github.com/reina0721/kanri/backend/contracts/infra/storage"

type jobOptionsDoc struct {
	Owners               []string     `json:"owners,omitempty"`
	BindRole             storage.Role `json:"bindRole,omitempty"`
	GroupID              string       `json:"groupId,omitempty"`
	RedactPII            bool         `json:"redactPii,omitempty"`
	DeleteSourceAfter    bool         `json:"deleteSourceAfter,omitempty"`
	AllowSplitTxPartners bool         `json:"allowSplitTxPartners,omitempty"`
	MaxMBps              int          `json:"maxMBps,omitempty"`
	MaxIOPS              int          `json:"maxIOPS,omitempty"`
	Concurrency          int          `json:"concurrency,omitempty"`
	ColdThresholdDays    int          `json:"coldThresholdDays,omitempty"`
	AutoCutover          bool         `json:"autoCutover,omitempty"`
	OverwriteTarget      bool         `json:"overwriteTarget,omitempty"`
}

type jobProgressDoc struct {
	TotalItems     int64             `json:"totalItems"`
	ProcessedItems int64             `json:"processedItems"`
	SkippedItems   int64             `json:"skippedItems"`
	FailedItems    int64             `json:"failedItems"`
	TotalBytes     int64             `json:"totalBytes"`
	ProcessedBytes int64             `json:"processedBytes"`
	VerifiedItems  int64             `json:"verifiedItems"`
	HealedItems    int64             `json:"healedItems,omitempty"`
	CurrentPhase   string            `json:"currentPhase,omitempty"`
	CurrentItem    string            `json:"currentItem,omitempty"`
	LastCursor     string            `json:"lastCursor,omitempty"`
	SourceHashes   map[string]string `json:"sourceHashes,omitempty"`
	TargetHashes   map[string]string `json:"targetHashes,omitempty"`
	CorruptKeys    []string          `json:"corruptKeys,omitempty"`
	BackoffEvents  int64             `json:"backoffEvents,omitempty"`
}

type jobDoc struct {
	JobID            string                           `json:"jobId"`
	Kind             JobKind                          `json:"kind"`
	Status           JobStatus                        `json:"status"`
	SourceStoreID    string                           `json:"sourceStoreId"`
	TargetStoreID    string                           `json:"targetStoreId,omitempty"`
	Options          jobOptionsDoc                    `json:"options"`
	Progress         jobProgressDoc                   `json:"progress"`
	ActorAccountID   string                           `json:"actorAccountId,omitempty"`
	ErrorMessage     string                           `json:"errorMessage,omitempty"`
	RollbackRoles    *storage.RoleBindings            `json:"rollbackRoles,omitempty"`
	RollbackBindings map[string]storage.DomainBinding `json:"rollbackBindings,omitempty"`
	CreatedAt        int64                            `json:"createdAt"`
	StartedAt        *int64                           `json:"startedAt,omitempty"`
	UpdatedAt        int64                            `json:"updatedAt"`
	CompletedAt      *int64                           `json:"completedAt,omitempty"`
}

func (r JobRecord) asDoc() any {
	return jobDoc{
		JobID:            r.JobID,
		Kind:             r.Kind,
		Status:           r.Status,
		SourceStoreID:    r.SourceStoreID,
		TargetStoreID:    r.TargetStoreID,
		Options:          jobOptionsDoc(r.Options),
		Progress:         jobProgressDoc(r.Progress),
		ActorAccountID:   r.ActorAccountID,
		ErrorMessage:     r.ErrorMessage,
		RollbackRoles:    r.RollbackRoles,
		RollbackBindings: r.RollbackBindings,
		CreatedAt:        r.CreatedAt,
		StartedAt:        r.StartedAt,
		UpdatedAt:        r.UpdatedAt,
		CompletedAt:      r.CompletedAt,
	}
}

func fromJobDoc(d jobDoc) JobRecord {
	return JobRecord{
		JobID:            d.JobID,
		Kind:             d.Kind,
		Status:           d.Status,
		SourceStoreID:    d.SourceStoreID,
		TargetStoreID:    d.TargetStoreID,
		Options:          JobOptions(d.Options),
		Progress:         JobProgress(d.Progress),
		ActorAccountID:   d.ActorAccountID,
		ErrorMessage:     d.ErrorMessage,
		RollbackRoles:    d.RollbackRoles,
		RollbackBindings: d.RollbackBindings,
		CreatedAt:        d.CreatedAt,
		StartedAt:        d.StartedAt,
		UpdatedAt:        d.UpdatedAt,
		CompletedAt:      d.CompletedAt,
	}
}
