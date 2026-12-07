package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	defaultQueryPageSize = 50
	maxQueryPageSize     = 500
)

var errReaderUnavailable = errors.New("audit reader unavailable")

type querySource interface {
	query(context.Context, audit.QueryFilter) (audit.QueryPage, error)
}

func readIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "occurredAt", Value: -1}},
			Options: options.Index().SetName("audit_facts_occurred_desc"),
		},
		{
			Keys:    bson.D{{Key: "action", Value: 1}, {Key: "occurredAt", Value: -1}},
			Options: options.Index().SetName("audit_facts_action_occurred_desc"),
		},
		{
			Keys:    bson.D{{Key: "actor", Value: 1}, {Key: "occurredAt", Value: -1}},
			Options: options.Index().SetName("audit_facts_actor_occurred_desc"),
		},
		{
			Keys:    bson.D{{Key: "object", Value: 1}, {Key: "occurredAt", Value: -1}},
			Options: options.Index().SetName("audit_facts_object_occurred_desc"),
		},
	}
}

func normalizePagination(page, pageSize int) (int, int, int64) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultQueryPageSize
	}
	if pageSize > maxQueryPageSize {
		pageSize = maxQueryPageSize
	}
	skip := int64(page-1) * int64(pageSize)
	return page, pageSize, skip
}

func buildQueryFilter(filter audit.QueryFilter) bson.M {
	query := bson.M{}
	if action := strings.TrimSpace(filter.Action); action != "" {
		query["action"] = action
	}
	if actor := strings.TrimSpace(filter.Actor); actor != "" {
		query["actor"] = actor
	}
	if object := strings.TrimSpace(filter.Object); object != "" {
		query["object"] = object
	}
	if outcome := strings.TrimSpace(filter.Outcome); outcome != "" {
		query["outcome"] = outcome
	}
	if filter.From != nil || filter.To != nil {
		occurred := bson.M{}
		if filter.From != nil {
			occurred["$gte"] = filter.From.UTC()
		}
		if filter.To != nil {
			occurred["$lte"] = filter.To.UTC()
		}
		query["occurredAt"] = occurred
	}
	return query
}

func (d document) toFact() audit.Fact {
	return audit.Fact{
		ID:            d.ID,
		CorrelationID: d.Correlation,
		Action:        d.Action,
		Actor:         d.Actor,
		Object:        d.Object,
		Outcome:       d.Outcome,
		OccurredAt:    d.Occurred.UTC(),
	}
}

// Query implements contracts/infra/audit.Reader for paginated compliance and
// operational queries sorted by occurredAt descending.
func (s *Store) Query(ctx context.Context, filter audit.QueryFilter) (audit.QueryPage, error) {
	if s == nil || !s.Enabled() {
		return audit.QueryPage{}, audit.ErrDisabled
	}
	s.mu.RLock()
	p := s.primary
	s.mu.RUnlock()
	reader, ok := p.(querySource)
	if !ok || reader == nil {
		return audit.QueryPage{}, errReaderUnavailable
	}
	return reader.query(ctx, filter)
}

func (p *primary) query(ctx context.Context, filter audit.QueryFilter) (audit.QueryPage, error) {
	if p == nil || p.facts == nil {
		return audit.QueryPage{}, errReaderUnavailable
	}
	_, pageSize, skip := normalizePagination(filter.Page, filter.PageSize)
	query := buildQueryFilter(filter)
	readCtx := mongo.NewSessionContext(ctx, nil)

	total, err := p.facts.CountDocuments(readCtx, query)
	if err != nil {
		return audit.QueryPage{}, err
	}
	if total == 0 || skip >= total {
		return audit.QueryPage{Items: []audit.Fact{}, Total: total}, nil
	}

	findOpts := options.Find().
		SetSort(bson.D{{Key: "occurredAt", Value: -1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize))

	cursor, err := p.facts.Find(readCtx, query, findOpts)
	if err != nil {
		return audit.QueryPage{}, err
	}
	defer func() {
		// Cursor close after iteration; caller already holds decoded page or primary query error.
		_ = cursor.Close(context.WithoutCancel(readCtx))
	}()

	var docs []document
	if err := cursor.All(readCtx, &docs); err != nil {
		return audit.QueryPage{}, err
	}
	items := make([]audit.Fact, 0, len(docs))
	for _, doc := range docs {
		items = append(items, doc.toFact())
	}
	return audit.QueryPage{Items: items, Total: total}, nil
}
