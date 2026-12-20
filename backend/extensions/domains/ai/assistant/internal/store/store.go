package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
)

const (
	OwnerID      = "domains.ai"
	ColChunks    = "ai_vector_chunks"
	ColUsageDaily = "ai_usage_daily"
)

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ColChunks,
			Indexes: []datastore.IndexSpec{
				{Name: "chunkId_unique", Keys: []datastore.IndexKey{{Field: "chunkId"}}, Unique: true},
				{Name: "space_node_idx", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
			},
		},
		{
			Collection: ColUsageDaily,
			Indexes: []datastore.IndexSpec{
				{Name: "usageKey_unique", Keys: []datastore.IndexKey{{Field: "usageKey"}}, Unique: true},
				{Name: "day_idx", Keys: []datastore.IndexKey{{Field: "day"}}},
			},
		},
	}
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "ai",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ColChunks, ColUsageDaily},
		Order:       55,
	}.WithSchemas(Schemas(), nil)
}

type chunkDoc struct {
	ChunkID     string    `ds:"chunkId"`
	SpaceID     string    `ds:"spaceId"`
	NodeID      string    `ds:"nodeId"`
	AncestorIDs []string  `ds:"ancestorIds,omitempty"`
	Title       string    `ds:"title"`
	Path        string    `ds:"path,omitempty"`
	Content     string    `ds:"content"`
	BlobHash    string    `ds:"blobHash,omitempty"`
	Embedding   []float32 `ds:"embedding,omitempty"`
	UpdatedAt   int64     `ds:"updatedAt"`
}

type usageDoc struct {
	UsageKey         string `ds:"usageKey"`
	AccountID        string `ds:"accountId"`
	Day              string `ds:"day"`
	PromptTokens     int64  `ds:"promptTokens"`
	CompletionTokens int64  `ds:"completionTokens"`
	Requests         int64  `ds:"requests"`
}

type Store struct {
	handle datastore.Handle
}

func New(handle datastore.Handle) *Store {
	return &Store{handle: handle}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, errors.New("ai datastore unavailable")
	}
	return s.handle.Store()
}

func (s *Store) UpsertNodeChunks(ctx context.Context, spaceID, nodeID string, chunks []api.Chunk) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	col := st.Collection(ColChunks)
	_, _ = col.DeleteMany(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)))
	// rtt-guard:bounded per-document chunks capped by 512KiB inline text extraction limit
	for _, c := range chunks {
		if err := col.Insert(ctx, chunkDoc(c)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteNodeChunks(ctx context.Context, spaceID, nodeID string) ([]string, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	col := st.Collection(ColChunks)
	filter := datastore.And(
		datastore.Eq("spaceId", spaceID),
		datastore.Or(
			datastore.Eq("nodeId", nodeID),
			datastore.ArrayContains("ancestorIds", nodeID),
		),
	)
	rows, _ := datastore.FindAll[chunkDoc](ctx, col, filter)
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ChunkID)
	}
	_, err = col.DeleteMany(ctx, filter)
	return ids, err
}

func (s *Store) DeleteSpaceChunks(ctx context.Context, spaceID string) ([]string, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	col := st.Collection(ColChunks)
	filter := datastore.Eq("spaceId", spaceID)
	rows, _ := datastore.FindAll[chunkDoc](ctx, col, filter)
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ChunkID)
	}
	_, err = col.DeleteMany(ctx, filter)
	return ids, err
}

func (s *Store) ListAllChunks(ctx context.Context) ([]api.Chunk, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[chunkDoc](ctx, st.Collection(ColChunks), datastore.All())
	if err != nil {
		return nil, err
	}
	out := make([]api.Chunk, len(rows))
	for i, r := range rows {
		out[i] = api.Chunk(r)
	}
	return out, nil
}

func (s *Store) GetChunksByIDs(ctx context.Context, ids []string) ([]api.Chunk, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[chunkDoc](ctx, st.Collection(ColChunks), datastore.In("chunkId", ids...))
	if err != nil {
		return nil, err
	}
	out := make([]api.Chunk, len(rows))
	for i, r := range rows {
		out[i] = api.Chunk(r)
	}
	return out, nil
}

func (s *Store) KeywordSearchChunks(ctx context.Context, query, spaceID string, limit int) ([]api.Chunk, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	filter := datastore.All()
	if strings.TrimSpace(spaceID) != "" {
		filter = datastore.Eq("spaceId", strings.TrimSpace(spaceID))
	}
	rows, err := datastore.FindAll[chunkDoc](ctx, st.Collection(ColChunks), filter, datastore.WithLimit(2000))
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(terms) == 0 {
		return nil, nil
	}
	type scored struct {
		chunk api.Chunk
		hits  int
	}
	var matched []scored
	for _, r := range rows {
		hay := strings.ToLower(r.Title + " " + r.Content)
		hits := 0
		for _, t := range terms {
			if strings.Contains(hay, t) {
				hits++
			}
		}
		if hits > 0 {
			matched = append(matched, scored{chunk: api.Chunk(r), hits: hits})
		}
	}
	// Simple insertion/selection sort by hits descending
	for i := 0; i < len(matched); i++ {
		best := i
		for j := i + 1; j < len(matched); j++ {
			if matched[j].hits > matched[best].hits {
				best = j
			}
		}
		matched[i], matched[best] = matched[best], matched[i]
	}
	if limit > 0 && len(matched) > limit {
		matched = matched[:limit]
	}
	out := make([]api.Chunk, len(matched))
	for i, m := range matched {
		out[i] = m.chunk
	}
	return out, nil
}

func (s *Store) Stats(ctx context.Context) (api.IndexStats, error) {
	st, err := s.ds()
	if err != nil {
		return api.IndexStats{}, err
	}
	rows, err := datastore.FindAll[chunkDoc](ctx, st.Collection(ColChunks), datastore.All())
	if err != nil {
		return api.IndexStats{}, err
	}
	docs := map[string]struct{}{}
	spaces := map[string]struct{}{}
	for _, r := range rows {
		docs[r.SpaceID+":"+r.NodeID] = struct{}{}
		spaces[r.SpaceID] = struct{}{}
	}
	return api.IndexStats{
		TotalChunks:      int64(len(rows)),
		IndexedDocuments: int64(len(docs)),
		IndexedSpaces:    int64(len(spaces)),
	}, nil
}

func (s *Store) GetUserDailyUsage(ctx context.Context, accountID, day string) (api.UsageRecord, error) {
	st, err := s.ds()
	if err != nil {
		return api.UsageRecord{}, err
	}
	var doc usageDoc
	found, err := st.Collection(ColUsageDaily).FindOne(ctx, datastore.Eq("usageKey", accountID+"|"+day), &doc)
	if err != nil || !found {
		return api.UsageRecord{AccountID: accountID, Day: day}, err
	}
	return api.UsageRecord{
		AccountID:        doc.AccountID,
		Day:              doc.Day,
		PromptTokens:     doc.PromptTokens,
		CompletionTokens: doc.CompletionTokens,
		TotalTokens:      doc.PromptTokens + doc.CompletionTokens,
		Requests:         doc.Requests,
	}, nil
}

func (s *Store) AddUsage(ctx context.Context, accountID, day string, promptTokens, completionTokens int64) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	key := accountID + "|" + day
	var out usageDoc
	_, err = st.Collection(ColUsageDaily).FindOneAndUpdate(
		ctx,
		datastore.Eq("usageKey", key),
		datastore.NewUpdate().
			SetOnInsert("usageKey", key).
			SetOnInsert("accountId", accountID).
			SetOnInsert("day", day).
			Inc("promptTokens", promptTokens).
			Inc("completionTokens", completionTokens).
			Inc("requests", int64(1)),
		&out,
		datastore.WithFAUUpsert(true),
		datastore.WithReturnAfter(true),
	)
	return err
}

func (s *Store) ListRecentUsage(ctx context.Context, day string, limit int) ([]api.UsageRecord, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	filter := datastore.All()
	if strings.TrimSpace(day) != "" {
		filter = datastore.Eq("day", strings.TrimSpace(day))
	}
	rows, err := datastore.FindAll[usageDoc](ctx, st.Collection(ColUsageDaily), filter, datastore.WithLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	out := make([]api.UsageRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.UsageRecord{
			AccountID:        r.AccountID,
			Day:              r.Day,
			PromptTokens:     r.PromptTokens,
			CompletionTokens: r.CompletionTokens,
			TotalTokens:      r.PromptTokens + r.CompletionTokens,
			Requests:         r.Requests,
		})
	}
	return out, nil
}
