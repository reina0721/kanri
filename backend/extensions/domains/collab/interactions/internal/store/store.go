package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/interactions/api"
)

const (
	OwnerID        = "domains.interactions"
	colReactions   = "doc_reactions"
	colSuggestions = "doc_suggestions"
	colPolls       = "doc_poll_votes"
	colPollDefs    = "doc_polls"
	capPreview     = "preview"
	capBrowse      = "browse"
	capEdit        = "edit"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type NodeMeta = struct {
	Exists      bool
	SpaceID     string
	NodeID      string
	Kind        string
	AncestorIDs []string
}

type NodeLookup interface {
	LookupSpace(ctx context.Context, spaceID string) (exists bool, err error)
	LookupNode(ctx context.Context, spaceID, nodeID string) (NodeMeta, error)
}

type EvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type Decision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in EvaluateInput) (Decision, error)
}

type reactionDoc struct {
	ReactionKey string `ds:"reactionKey"` // spaceId:nodeId:emoji:accountId
	SpaceID     string `ds:"spaceId"`
	NodeID      string `ds:"nodeId"`
	Emoji       string `ds:"emoji"`
	AccountID   string `ds:"accountId"`
	CreatedAt   int64  `ds:"createdAt"`
}

type suggestionDoc struct {
	SuggestionID    string `ds:"suggestionId"`
	SpaceID         string `ds:"spaceId"`
	NodeID          string `ds:"nodeId"`
	AuthorAccountID string `ds:"authorAccountId"`
	Quote           string `ds:"quote"`
	ProposedText    string `ds:"proposedText"`
	AnchorJSON      string `ds:"anchorJson,omitempty"`
	Status          string `ds:"status"`
	ReviewedBy      string `ds:"reviewedBy,omitempty"`
	ReviewedAt      *int64 `ds:"reviewedAt,omitempty"`
	CreatedAt       int64  `ds:"createdAt"`
	UpdatedAt       int64  `ds:"updatedAt"`
}

type pollVoteDoc struct {
	VoteKey   string `ds:"voteKey"` // spaceId:nodeId:pollId:accountId
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	PollID    string `ds:"pollId"`
	AccountID string `ds:"accountId"`
	OptionKey string `ds:"optionKey"`
	UpdatedAt int64  `ds:"updatedAt"`
}

type pollDefDoc struct {
	PollKey   string   `ds:"pollKey"` // spaceId:nodeId:pollId
	SpaceID   string   `ds:"spaceId"`
	NodeID    string   `ds:"nodeId"`
	PollID    string   `ds:"pollId"`
	Title     string   `ds:"title"`
	Options   []string `ds:"options"`
	CreatedBy string   `ds:"createdBy,omitempty"`
	UpdatedAt int64    `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colReactions, colSuggestions, colPolls, colPollDefs},
		Order:       54,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colReactions,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_doc_reaction_key", Keys: []datastore.IndexKey{{Field: "reactionKey"}}, Unique: true},
				{Name: "idx_doc_reactions_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
			},
		},
		{
			Collection: colSuggestions,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_doc_suggestion_id", Keys: []datastore.IndexKey{{Field: "suggestionId"}}, Unique: true},
				{Name: "idx_doc_suggestions_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "createdAt"}}},
			},
		},
		{
			Collection: colPolls,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_doc_poll_vote_key", Keys: []datastore.IndexKey{{Field: "voteKey"}}, Unique: true},
				{Name: "idx_doc_poll_votes_poll", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "pollId"}}},
			},
		},
		{
			Collection: colPollDefs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_doc_poll_key", Keys: []datastore.IndexKey{{Field: "pollKey"}}, Unique: true},
				{Name: "idx_doc_polls_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	NodeLookup NodeLookup
	ACL        ACLEvaluator
	Realtime   realtime.Publisher
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	nodeLookup NodeLookup
	acl        ACLEvaluator
	realtime   realtime.Publisher
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		nodeLookup: d.NodeLookup,
		acl:        d.ACL,
		realtime:   d.Realtime,
		clock:      d.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UTC().UnixMilli()
}

func newID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000")))
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

func (s *Store) requireNodeCap(ctx context.Context, spaceID, nodeID string, actor api.Actor, requiredCap string) error {
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	if spaceID == "" || nodeID == "" {
		return api.ErrInvalidInput
	}
	var anc []string
	if s.nodeLookup != nil {
		meta, err := s.nodeLookup.LookupNode(ctx, spaceID, nodeID)
		if err != nil {
			return err
		}
		if !meta.Exists {
			return api.ErrNotFound
		}
		anc = meta.AncestorIDs
	}
	if actor.SuperAdmin {
		return nil
	}
	if actor.AccountID == "" {
		return api.ErrForbidden
	}
	if s.acl == nil {
		return nil
	}
	dec, err := s.acl.Evaluate(ctx, EvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: anc,
		AccountID:   actor.AccountID,
		SuperAdmin:  false,
	})
	if err != nil {
		return err
	}
	if requiredCap == capPreview {
		if slices.Contains(dec.Capabilities, capPreview) || slices.Contains(dec.Capabilities, capBrowse) {
			return nil
		}
		return api.ErrNotFound
	}
	if !slices.Contains(dec.Capabilities, requiredCap) {
		return api.ErrForbidden
	}
	return nil
}

func (s *Store) ListReactions(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.ReactionGroup, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	return s.aggregateReactions(ctx, spaceID, nodeID, actor.AccountID)
}

func (s *Store) ToggleReaction(ctx context.Context, spaceID, nodeID, emoji string, actor api.Actor) ([]api.ReactionGroup, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	emoji = strings.TrimSpace(emoji)
	if emoji == "" || utf8.RuneCountInString(emoji) > 16 {
		return nil, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	key := spaceID + ":" + nodeID + ":" + emoji + ":" + actor.AccountID
	deleted, err := st.Collection(colReactions).DeleteOne(ctx, datastore.Eq("reactionKey", key))
	if err != nil {
		return nil, err
	}
	if deleted == 0 {
		doc := reactionDoc{
			ReactionKey: key,
			SpaceID:     spaceID,
			NodeID:      nodeID,
			Emoji:       emoji,
			AccountID:   actor.AccountID,
			CreatedAt:   s.nowMillis(),
		}
		if err := st.Collection(colReactions).Insert(ctx, doc); err != nil {
			return nil, err
		}
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.reactions.updated", map[string]any{"emoji": emoji})
	return s.aggregateReactions(ctx, spaceID, nodeID, actor.AccountID)
}

func (s *Store) aggregateReactions(ctx context.Context, spaceID, nodeID, meAccountID string) ([]api.ReactionGroup, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[reactionDoc](
		ctx,
		st.Collection(colReactions),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.WithSort(datastore.Asc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	byEmoji := make(map[string]*api.ReactionGroup)
	order := make([]string, 0)
	for _, d := range docs {
		g, ok := byEmoji[d.Emoji]
		if !ok {
			g = &api.ReactionGroup{Emoji: d.Emoji, AccountIDs: []string{}}
			byEmoji[d.Emoji] = g
			order = append(order, d.Emoji)
		}
		g.Count++
		g.AccountIDs = append(g.AccountIDs, d.AccountID)
		if d.AccountID == meAccountID {
			g.MeReacted = true
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		return byEmoji[order[i]].Count > byEmoji[order[j]].Count
	})
	out := make([]api.ReactionGroup, 0, len(order))
	for _, em := range order {
		out = append(out, *byEmoji[em])
	}
	return out, nil
}

func toSuggestion(d suggestionDoc) api.DocSuggestion {
	return api.DocSuggestion{
		SuggestionID:    d.SuggestionID,
		SpaceID:         d.SpaceID,
		NodeID:          d.NodeID,
		AuthorAccountID: d.AuthorAccountID,
		Quote:           d.Quote,
		ProposedText:    d.ProposedText,
		AnchorJSON:      d.AnchorJSON,
		Status:          d.Status,
		ReviewedBy:      d.ReviewedBy,
		ReviewedAt:      d.ReviewedAt,
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
	}
}

func (s *Store) ListSuggestions(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.DocSuggestion, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[suggestionDoc](
		ctx,
		st.Collection(colSuggestions),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID)),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.DocSuggestion, 0, len(docs))
	for _, d := range docs {
		out = append(out, toSuggestion(d))
	}
	return out, nil
}

func (s *Store) CreateSuggestion(ctx context.Context, spaceID, nodeID, quote, proposedText, anchorJSON string, actor api.Actor) (api.DocSuggestion, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.DocSuggestion{}, err
	}
	quote = strings.TrimSpace(quote)
	proposedText = strings.TrimSpace(proposedText)
	if (quote == "" && proposedText == "") || utf8.RuneCountInString(quote) > 4000 || utf8.RuneCountInString(proposedText) > 8000 {
		return api.DocSuggestion{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.DocSuggestion{}, err
	}
	now := s.nowMillis()
	doc := suggestionDoc{
		SuggestionID:    newID("sug"),
		SpaceID:         spaceID,
		NodeID:          nodeID,
		AuthorAccountID: actor.AccountID,
		Quote:           quote,
		ProposedText:    proposedText,
		AnchorJSON:      strings.TrimSpace(anchorJSON),
		Status:          "open",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.Collection(colSuggestions).Insert(ctx, doc); err != nil {
		return api.DocSuggestion{}, err
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.suggestions.updated", map[string]any{"suggestionId": doc.SuggestionID})
	return toSuggestion(doc), nil
}

func (s *Store) DecideSuggestion(ctx context.Context, spaceID, nodeID, suggestionID, status string, actor api.Actor) (api.DocSuggestion, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.DocSuggestion{}, err
	}
	if status != "accepted" && status != "rejected" {
		return api.DocSuggestion{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.DocSuggestion{}, err
	}
	now := s.nowMillis()
	var updated suggestionDoc
	// Strict CAS state transition: only "open" suggestions can be accepted or rejected.
	found, err := st.Collection(colSuggestions).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("suggestionId", suggestionID),
			datastore.Eq("status", "open"),
		),
		datastore.NewUpdate().Set("status", status).Set("reviewedBy", actor.AccountID).Set("reviewedAt", now).Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.DocSuggestion{}, err
	}
	if !found {
		// Distinguish not-found from already-resolved state conflict.
		var existing suggestionDoc
		exists, findErr := st.Collection(colSuggestions).FindOne(
			ctx,
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("suggestionId", suggestionID)),
			&existing,
		)
		if findErr != nil {
			return api.DocSuggestion{}, findErr
		}
		if exists {
			return api.DocSuggestion{}, api.ErrConflict
		}
		return api.DocSuggestion{}, api.ErrNotFound
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.suggestions.updated", map[string]any{"suggestionId": suggestionID, "status": status})
	return toSuggestion(updated), nil
}

func (s *Store) WithdrawSuggestion(ctx context.Context, spaceID, nodeID, suggestionID string, actor api.Actor) (api.DocSuggestion, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.DocSuggestion{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.DocSuggestion{}, err
	}
	var existing suggestionDoc
	exists, err := st.Collection(colSuggestions).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("suggestionId", suggestionID)),
		&existing,
	)
	if err != nil {
		return api.DocSuggestion{}, err
	}
	if !exists {
		return api.DocSuggestion{}, api.ErrNotFound
	}
	if !actor.SuperAdmin && existing.AuthorAccountID != actor.AccountID {
		return api.DocSuggestion{}, api.ErrForbidden
	}
	if existing.Status != "open" {
		return api.DocSuggestion{}, api.ErrConflict
	}
	now := s.nowMillis()
	var updated suggestionDoc
	found, err := st.Collection(colSuggestions).FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("suggestionId", suggestionID),
			datastore.Eq("status", "open"),
		),
		datastore.NewUpdate().Set("status", "withdrawn").Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.DocSuggestion{}, err
	}
	if !found {
		return api.DocSuggestion{}, api.ErrConflict
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.suggestions.updated", map[string]any{"suggestionId": suggestionID, "status": "withdrawn"})
	return toSuggestion(updated), nil
}

func (s *Store) UpsertPoll(ctx context.Context, spaceID, nodeID, pollID, title string, options []string, actor api.Actor) (api.PollSummary, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capEdit); err != nil {
		return api.PollSummary{}, err
	}
	pollID = strings.TrimSpace(pollID)
	title = strings.TrimSpace(title)
	if pollID == "" || utf8.RuneCountInString(title) > 200 {
		return api.PollSummary{}, api.ErrInvalidInput
	}
	cleanOpts := make([]string, 0, len(options))
	seen := make(map[string]struct{}, len(options))
	for _, opt := range options {
		o := strings.TrimSpace(opt)
		if o == "" || utf8.RuneCountInString(o) > 120 {
			continue
		}
		if _, dup := seen[o]; dup {
			continue
		}
		seen[o] = struct{}{}
		cleanOpts = append(cleanOpts, o)
		if len(cleanOpts) >= 20 {
			break
		}
	}
	if len(cleanOpts) < 2 {
		return api.PollSummary{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.PollSummary{}, err
	}
	key := spaceID + ":" + nodeID + ":" + pollID
	now := s.nowMillis()
	matched, err := st.Collection(colPollDefs).UpdateOne(
		ctx,
		datastore.Eq("pollKey", key),
		datastore.NewUpdate().Set("title", title).Set("options", cleanOpts).Set("updatedAt", now),
	)
	if err != nil {
		return api.PollSummary{}, err
	}
	if matched == 0 {
		if err := st.Collection(colPollDefs).Insert(ctx, pollDefDoc{
			PollKey:   key,
			SpaceID:   spaceID,
			NodeID:    nodeID,
			PollID:    pollID,
			Title:     title,
			Options:   cleanOpts,
			CreatedBy: actor.AccountID,
			UpdatedAt: now,
		}); err != nil {
			return api.PollSummary{}, err
		}
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.poll.updated", map[string]any{"pollId": pollID})
	return s.summarizePoll(ctx, spaceID, nodeID, pollID, actor.AccountID)
}

func (s *Store) GetPoll(ctx context.Context, spaceID, nodeID, pollID string, actor api.Actor) (api.PollSummary, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.PollSummary{}, err
	}
	return s.summarizePoll(ctx, spaceID, nodeID, pollID, actor.AccountID)
}

func (s *Store) VotePoll(ctx context.Context, spaceID, nodeID, pollID, optionKey string, actor api.Actor) (api.PollSummary, error) {
	if err := s.requireNodeCap(ctx, spaceID, nodeID, actor, capPreview); err != nil {
		return api.PollSummary{}, err
	}
	pollID = strings.TrimSpace(pollID)
	optionKey = strings.TrimSpace(optionKey)
	if pollID == "" || optionKey == "" || utf8.RuneCountInString(optionKey) > 120 {
		return api.PollSummary{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.PollSummary{}, err
	}
	key := spaceID + ":" + nodeID + ":" + pollID + ":" + actor.AccountID
	now := s.nowMillis()
	matched, err := st.Collection(colPolls).UpdateOne(
		ctx,
		datastore.Eq("voteKey", key),
		datastore.NewUpdate().Set("optionKey", optionKey).Set("updatedAt", now),
	)
	if err != nil {
		return api.PollSummary{}, err
	}
	if matched == 0 {
		if err := st.Collection(colPolls).Insert(ctx, pollVoteDoc{
			VoteKey:   key,
			SpaceID:   spaceID,
			NodeID:    nodeID,
			PollID:    pollID,
			AccountID: actor.AccountID,
			OptionKey: optionKey,
			UpdatedAt: now,
		}); err != nil {
			return api.PollSummary{}, err
		}
	}
	s.publishRoom(ctx, spaceID, nodeID, "doc.poll.updated", map[string]any{"pollId": pollID})
	return s.summarizePoll(ctx, spaceID, nodeID, pollID, actor.AccountID)
}

func (s *Store) summarizePoll(ctx context.Context, spaceID, nodeID, pollID, meAccountID string) (api.PollSummary, error) {
	st, err := s.ds()
	if err != nil {
		return api.PollSummary{}, err
	}
	votes, err := datastore.FindAll[pollVoteDoc](
		ctx,
		st.Collection(colPolls),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("nodeId", nodeID), datastore.Eq("pollId", pollID)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.PollSummary{}, err
	}
	counts := make(map[string]int)
	myOpt := ""
	for _, v := range votes {
		counts[v.OptionKey]++
		if v.AccountID == meAccountID {
			myOpt = v.OptionKey
		}
	}
	var def pollDefDoc
	_, _ = st.Collection(colPollDefs).FindOne(
		ctx,
		datastore.Eq("pollKey", spaceID+":"+nodeID+":"+pollID),
		&def,
	)
	return api.PollSummary{
		PollID:     pollID,
		SpaceID:    spaceID,
		NodeID:     nodeID,
		Title:      def.Title,
		Options:    def.Options,
		Counts:     counts,
		TotalVotes: len(votes),
		MyOption:   myOpt,
	}, nil
}

func (s *Store) publishRoom(ctx context.Context, spaceID, nodeID, event string, data map[string]any) {
	if s.realtime == nil || spaceID == "" || nodeID == "" {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	// Best-effort room fanout; HTTP responses return the authoritative state.
	_ = realtime.PublishRoom(ctx, s.realtime, "doc:"+spaceID+":"+nodeID, event, raw)
}
