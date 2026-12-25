package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/api"
)

const (
	OwnerID     = "domains.mcp"
	colCallLogs = "mcp_call_logs"
)

type callLogDoc struct {
	LogID      string `ds:"logId"`
	AccountID  string `ds:"accountId"`
	TokenID    string `ds:"tokenId,omitempty"`
	ToolName   string `ds:"toolName"`
	SpaceID    string `ds:"spaceId,omitempty"`
	NodeID     string `ds:"nodeId,omitempty"`
	Status     string `ds:"status"`
	DurationMs int64  `ds:"durationMs"`
	Summary    string `ds:"summary,omitempty"`
	CreatedAt  int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "ai",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colCallLogs},
		Order:       68,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colCallLogs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_mcp_log_id", Keys: []datastore.IndexKey{{Field: "logId"}}, Unique: true},
				{Name: "idx_mcp_logs_account_created", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "createdAt"}}},
			},
		},
	}
}

type Store struct {
	handle datastore.Handle
	clock  clock.Source
}

func New(handle datastore.Handle, clk clock.Source) *Store {
	return &Store{handle: handle, clock: clk}
}

func newID() string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "mcp_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000")))
	}
	return "mcp_" + hex.EncodeToString(b[:])
}

func (s *Store) RecordCall(ctx context.Context, log api.CallLog) error {
	if s == nil || s.handle == nil {
		return nil
	}
	st, err := s.handle.Store()
	if err != nil {
		return err
	}
	now := log.CreatedAt
	if now <= 0 {
		now = clock.Now(s.clock).UTC().UnixMilli()
	}
	id := log.LogID
	if id == "" {
		id = newID()
	}
	return st.Collection(colCallLogs).Insert(ctx, callLogDoc{
		LogID:      id,
		AccountID:  log.AccountID,
		TokenID:    log.TokenID,
		ToolName:   log.ToolName,
		SpaceID:    log.SpaceID,
		NodeID:     log.NodeID,
		Status:     log.Status,
		DurationMs: log.DurationMs,
		Summary:    log.Summary,
		CreatedAt:  now,
	})
}

func (s *Store) ListMyCalls(ctx context.Context, accountID string, limit int) ([]api.CallLog, error) {
	if s == nil || s.handle == nil {
		return nil, nil
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	docs, err := datastore.FindAll[callLogDoc](
		ctx,
		st.Collection(colCallLogs),
		datastore.Eq("accountId", accountID),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.CallLog, 0, len(docs))
	for _, d := range docs {
		out = append(out, api.CallLog{
			LogID:      d.LogID,
			AccountID:  d.AccountID,
			TokenID:    d.TokenID,
			ToolName:   d.ToolName,
			SpaceID:    d.SpaceID,
			NodeID:     d.NodeID,
			Status:     d.Status,
			DurationMs: d.DurationMs,
			Summary:    d.Summary,
			CreatedAt:  d.CreatedAt,
		})
	}
	return out, nil
}
