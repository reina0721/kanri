package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	defaultQueryPageSize = 50
	maxQueryPageSize     = 500
)

var errReaderUnavailable = errors.New("audit reader unavailable")

type querySource interface {
	query(context.Context, audit.QueryFilter) (audit.QueryPage, error)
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

func buildQueryFilter(filter audit.QueryFilter) datastore.Filter {
	var conds []datastore.Filter
	if action := strings.TrimSpace(filter.Action); action != "" {
		conds = append(conds, datastore.Eq("action", action))
	} else if prefix := strings.TrimSpace(filter.ActionPrefix); prefix != "" {
		conds = append(conds, datastore.Gte("action", prefix), datastore.Lt("action", prefix+"\uffff"))
	}
	if category := strings.TrimSpace(filter.Category); category != "" {
		conds = append(conds, datastore.Eq("category", category))
	}
	if actor := strings.TrimSpace(filter.Actor); actor != "" {
		conds = append(conds, datastore.Eq("actor", actor))
	}
	if object := strings.TrimSpace(filter.Object); object != "" {
		conds = append(conds, datastore.Eq("object", object))
	}
	if outcome := strings.TrimSpace(filter.Outcome); outcome != "" {
		conds = append(conds, datastore.Eq("outcome", outcome))
	}
	if clientIP := strings.TrimSpace(filter.ClientIP); clientIP != "" {
		conds = append(conds, datastore.Eq("clientIp", clientIP))
	}
	if corrID := strings.TrimSpace(filter.CorrelationID); corrID != "" {
		conds = append(conds, datastore.Eq("correlationId", corrID))
	}
	if sessionID := strings.TrimSpace(filter.SessionID); sessionID != "" {
		conds = append(conds, datastore.Eq("sessionId", sessionID))
	}
	if filter.From != nil {
		conds = append(conds, datastore.Gte("occurredAt", filter.From.UTC()))
	}
	if filter.To != nil {
		conds = append(conds, datastore.Lte("occurredAt", filter.To.UTC()))
	}
	return datastore.And(conds...)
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
		ChainStream:   d.ChainStream,
		ChainSeq:      d.ChainSeq,
		PrevHash:      d.PrevHash,
		EntryHash:     d.EntryHash,
		HashVersion:   d.HashVersion,
		Category:      d.Category,
		ActorDisplay:  d.ActorDisplay,
		ObjectDisplay: d.ObjectDisplay,
		ClientIP:      d.ClientIP,
		UserAgent:     d.UserAgent,
		SessionID:     d.SessionID,
		Summary:       d.Summary,
		Details:       d.Details,
	}
}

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
	if p == nil || p.handle == nil {
		return audit.QueryPage{}, errReaderUnavailable
	}
	ds, err := p.handle.Store()
	if err != nil {
		return audit.QueryPage{}, errReaderUnavailable
	}
	_, pageSize, skip := normalizePagination(filter.Page, filter.PageSize)
	q := buildQueryFilter(filter)
	col := ds.Collection(factsCollection)

	total, err := col.Count(ctx, q)
	if err != nil {
		return audit.QueryPage{}, err
	}
	if total == 0 || skip >= total {
		return audit.QueryPage{Items: []audit.Fact{}, Total: total}, nil
	}
	docs, err := datastore.FindAll[document](ctx, col, q,
		datastore.WithSort(datastore.Desc("occurredAt")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return audit.QueryPage{}, err
	}
	items := make([]audit.Fact, 0, len(docs))
	for _, d := range docs {
		items = append(items, d.toFact())
	}
	return audit.QueryPage{Items: items, Total: total}, nil
}
