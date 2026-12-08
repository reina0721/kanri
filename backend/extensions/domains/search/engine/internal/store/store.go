package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/searchindex"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/search/engine/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/search/engine/internal/config"
)

const (
	OwnerID    = "domains.search"
	colState   = "search_index_state"
	globalKey  = "global"
	maxTextLen = 256 << 10 // cap extracted text per document at 256 KiB
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
}

type NodeDetail = struct {
	Exists           bool
	SpaceID          string
	NodeID           string
	ParentID         string
	AncestorIDs      []string
	Name             string
	Kind             string
	CurrentVersionNo int64
	BlobHash         string
	SizeBytes        int64
	MIMEType         string
	PreviewKind      string
	Tags             []string
	UpdatedAt        int64
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	ListSpaceFileNodes(ctx context.Context, spaceID, cursor string, limit int) ([]NodeDetail, string, error)
	ListActiveSpaceIDs(ctx context.Context) ([]string, error)
}

type ACLNodeTarget = struct {
	NodeID      string
	AncestorIDs []string
}

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluator interface {
	EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []ACLNodeTarget) (map[string]ACLDecision, error)
}

type stateDoc struct {
	Key             string `ds:"key"`
	LastReindexJob  string `ds:"lastReindexJob,omitempty"`
	LastReindexAt   int64  `ds:"lastReindexAt,omitempty"`
	LastReindexDocs int64  `ds:"lastReindexDocs,omitempty"`
	Status          string `ds:"status,omitempty"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colState},
		Order:       49,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colState,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_search_state_key", Keys: []datastore.IndexKey{{Field: "key"}}, Unique: true},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	Client     searchindex.Client
	Extractor  docpreview.Engine
	Blobs      BlobStore
	Metadata   MetadataReader
	ACL        ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type Service struct {
	handle     datastore.Handle
	client     searchindex.Client
	extractor  docpreview.Engine
	blobs      BlobStore
	metadata   MetadataReader
	acl        ACLEvaluator
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
}

func New(d Deps) *Service {
	return &Service{
		handle:     d.Handle,
		client:     d.Client,
		extractor:  d.Extractor,
		blobs:      d.Blobs,
		metadata:   d.Metadata,
		acl:        d.ACL,
		enqueuer:   d.Enqueuer,
		runtimeCfg: d.RuntimeCfg,
		clock:      d.Clock,
	}
}

func (s *Service) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func docID(spaceID, nodeID string) string {
	return spaceID + ":" + nodeID
}

// Search queries the configured full-text search backend and enforces mandatory
// live ACL filtering via acl.evaluator@1 before returning any hit or snippet.
func (s *Service) Search(ctx context.Context, query string, spaceIDs []string, kind string, accountID string, superAdmin bool, page, pageSize int) (api.FulltextSearchResult, error) {
	if s == nil || s.client == nil {
		return api.FulltextSearchResult{}, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.FulltextSearchResult{}, api.ErrUnavailable
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return api.FulltextSearchResult{}, nil
	}
	// Fail-closed: non-superAdmin requests require live ACL evaluation and metadata lookup.
	if !superAdmin && (s.acl == nil || s.metadata == nil) {
		return api.FulltextSearchResult{}, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	fetchLimit := page * pageSize * 4
	if fetchLimit < 100 {
		fetchLimit = 100
	}
	if fetchLimit > 500 {
		fetchLimit = 500
	}

	rawRes, err := s.client.Search(ctx, searchindex.Query{
		Text:     q,
		SpaceIDs: spaceIDs,
		Kind:     kind,
		Limit:    fetchLimit,
		Offset:   0,
	})
	if err != nil {
		return api.FulltextSearchResult{}, err
	}
	if len(rawRes.Hits) == 0 {
		return api.FulltextSearchResult{}, nil
	}

	// Group candidate hits by space for batched live metadata + ACL evaluation.
	bySpace := make(map[string][]searchindex.Hit)
	for _, h := range rawRes.Hits {
		if h.SpaceID == "" || h.NodeID == "" {
			continue
		}
		bySpace[h.SpaceID] = append(bySpace[h.SpaceID], h)
	}

	type authMeta struct {
		allowBrowse  bool
		allowPreview bool
	}
	authorized := make(map[string]authMeta, len(rawRes.Hits))

	for sid, spaceHits := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(spaceHits))
		for _, h := range spaceHits {
			if s.metadata == nil {
				continue
			}
			node, nErr := s.metadata.GetNodeDetail(ctx, sid, h.NodeID)
			if nErr != nil || !node.Exists {
				continue
			}
			targets = append(targets, ACLNodeTarget{
				NodeID:      h.NodeID,
				AncestorIDs: node.AncestorIDs,
			})
		}
		if len(targets) == 0 {
			continue
		}
		if superAdmin {
			for _, t := range targets {
				authorized[docID(sid, t.NodeID)] = authMeta{allowBrowse: true, allowPreview: true}
			}
			continue
		}
		decisions, aErr := s.acl.EvaluateBatch(ctx, sid, accountID, false, targets)
		if aErr != nil {
			continue
		}
		for _, t := range targets {
			dec, ok := decisions[t.NodeID]
			if !ok {
				continue
			}
			canBrowse := slices.Contains(dec.Capabilities, "browse")
			if !canBrowse {
				continue
			}
			canPreview := slices.Contains(dec.Capabilities, "preview")
			authorized[docID(sid, t.NodeID)] = authMeta{
				allowBrowse:  true,
				allowPreview: canPreview,
			}
		}
	}

	filtered := make([]api.FulltextHit, 0, len(rawRes.Hits))
	for _, h := range rawRes.Hits {
		am, ok := authorized[docID(h.SpaceID, h.NodeID)]
		if !ok || !am.allowBrowse {
			continue
		}
		snippet := ""
		if am.allowPreview {
			snippet = trimSnippet(h.Snippet, cfg.SnippetLength)
		}
		filtered = append(filtered, api.FulltextHit{
			SpaceID: h.SpaceID,
			NodeID:  h.NodeID,
			Score:   h.Score,
			Snippet: snippet,
		})
	}

	total := int64(len(filtered))
	start := (page - 1) * pageSize
	if start >= len(filtered) {
		return api.FulltextSearchResult{Hits: nil, Total: total}, nil
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	return api.FulltextSearchResult{
		Hits:  filtered[start:end],
		Total: total,
	}, nil
}

func (s *Service) Status(ctx context.Context) (api.EngineStatus, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	out := api.EngineStatus{
		Enabled: cfg.Enabled,
		Driver:  cfg.Driver,
		Status:  "idle",
	}
	if s.client != nil && cfg.Enabled {
		if st, err := s.client.Stats(ctx); err == nil {
			out.Driver = st.Driver
			out.DocCount = st.DocCount
			out.Ready = st.Ready
		}
	}
	if ds, err := s.ds(); err == nil {
		var doc stateDoc
		if found, fErr := ds.Collection(colState).FindOne(ctx, datastore.Eq("key", globalKey), &doc); fErr == nil && found {
			out.LastReindexJob = doc.LastReindexJob
			out.LastReindexAt = doc.LastReindexAt
			out.LastReindexDocs = doc.LastReindexDocs
			if doc.Status != "" {
				out.Status = doc.Status
			}
		}
	}
	return out, nil
}

type nodeJobPayload struct {
	SpaceID string `json:"spaceId"`
	NodeID  string `json:"nodeId"`
}

type reindexJobPayload struct {
	SpaceID string `json:"spaceId,omitempty"`
}

func (s *Service) TriggerReindex(ctx context.Context, spaceID string) (string, int64, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.client == nil {
		return "", 0, api.ErrUnavailable
	}
	spaceID = strings.TrimSpace(spaceID)
	if s.enqueuer != nil {
		raw, _ := json.Marshal(reindexJobPayload{SpaceID: spaceID})
		dedupe := "search.reindex:all"
		if spaceID != "" {
			dedupe = "search.reindex:" + spaceID
		}
		jobID, err := s.enqueuer.Enqueue(ctx, jobs.Request{
			Queue:       jobs.QueueHeavy,
			Kind:        "search.reindex",
			DedupeKey:   dedupe,
			Payload:     raw,
			MaxAttempts: 2,
		})
		if err == nil {
			s.saveState(ctx, stateDoc{
				Key:            globalKey,
				LastReindexJob: jobID,
				LastReindexAt:  clock.Now(s.clock).UnixMilli(),
				Status:         "queued",
			})
			return jobID, 0, nil
		}
	}
	n, err := s.ReindexSync(ctx, spaceID)
	return "", n, err
}

func (s *Service) ReindexSync(ctx context.Context, spaceID string) (int64, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.client == nil || s.metadata == nil {
		return 0, api.ErrUnavailable
	}
	s.saveState(ctx, stateDoc{
		Key:           globalKey,
		LastReindexAt: clock.Now(s.clock).UnixMilli(),
		Status:        "running",
	})
	var spaceIDs []string
	if strings.TrimSpace(spaceID) != "" {
		spaceIDs = []string{strings.TrimSpace(spaceID)}
	} else {
		var err error
		spaceIDs, err = s.metadata.ListActiveSpaceIDs(ctx)
		if err != nil {
			return 0, err
		}
	}
	var indexed int64
	for _, sid := range spaceIDs {
		_ = s.client.DeleteBySpace(ctx, sid)
		cursor := ""
		for {
			nodes, next, err := s.metadata.ListSpaceFileNodes(ctx, sid, cursor, 100)
			if err != nil {
				return indexed, err
			}
			if len(nodes) > 0 {
				batch := make([]searchindex.Document, 0, len(nodes))
				for _, node := range nodes {
					batch = append(batch, s.buildDocument(ctx, cfg, node))
				}
				if err := s.client.IndexBatch(ctx, batch); err != nil {
					return indexed, err
				}
				indexed += int64(len(batch))
			}
			if next == "" {
				break
			}
			cursor = next
		}
	}
	s.saveState(ctx, stateDoc{
		Key:             globalKey,
		LastReindexAt:   clock.Now(s.clock).UnixMilli(),
		LastReindexDocs: indexed,
		Status:          "ready",
	})
	return indexed, nil
}

func (s *Service) IndexNode(ctx context.Context, spaceID, nodeID string) error {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.client == nil || s.metadata == nil {
		return nil
	}
	node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		return err
	}
	if !node.Exists {
		return s.client.Delete(ctx, docID(spaceID, nodeID))
	}
	return s.client.Index(ctx, s.buildDocument(ctx, cfg, node))
}

func (s *Service) DeleteNode(ctx context.Context, spaceID, nodeID string) error {
	if s.client == nil {
		return nil
	}
	return s.client.Delete(ctx, docID(spaceID, nodeID))
}

func (s *Service) DeleteSpace(ctx context.Context, spaceID string) error {
	if s.client == nil {
		return nil
	}
	return s.client.DeleteBySpace(ctx, spaceID)
}

func (s *Service) EnqueueIndexNode(ctx context.Context, spaceID, nodeID string) error {
	if spaceID == "" || nodeID == "" {
		return nil
	}
	if s.enqueuer == nil {
		return s.IndexNode(ctx, spaceID, nodeID)
	}
	raw, _ := json.Marshal(nodeJobPayload{SpaceID: spaceID, NodeID: nodeID})
	_, err := s.enqueuer.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "search.index-node",
		DedupeKey:   "search.index:" + spaceID + ":" + nodeID,
		Payload:     raw,
		MaxAttempts: 3,
	})
	return err
}

func (s *Service) EnqueueDeleteNode(ctx context.Context, spaceID, nodeID string) error {
	if spaceID == "" || nodeID == "" {
		return nil
	}
	if s.enqueuer == nil {
		return s.DeleteNode(ctx, spaceID, nodeID)
	}
	raw, _ := json.Marshal(nodeJobPayload{SpaceID: spaceID, NodeID: nodeID})
	_, err := s.enqueuer.Enqueue(ctx, jobs.Request{
		Queue:       jobs.QueueGeneral,
		Kind:        "search.delete-node",
		DedupeKey:   "search.delete:" + spaceID + ":" + nodeID,
		Payload:     raw,
		MaxAttempts: 3,
	})
	return err
}

func (s *Service) HandleIndexNodeJob(ctx context.Context, payload []byte) error {
	var p nodeJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	return s.IndexNode(ctx, p.SpaceID, p.NodeID)
}

func (s *Service) HandleDeleteNodeJob(ctx context.Context, payload []byte) error {
	var p nodeJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	return s.DeleteNode(ctx, p.SpaceID, p.NodeID)
}

func (s *Service) HandleReindexJob(ctx context.Context, payload []byte) error {
	var p reindexJobPayload
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &p)
	}
	_, err := s.ReindexSync(ctx, p.SpaceID)
	return err
}

func (s *Service) buildDocument(ctx context.Context, cfg cfgpkg.Settings, node NodeDetail) searchindex.Document {
	content := ""
	if node.Kind == "file" && node.BlobHash != "" && s.blobs != nil {
		if raw, _, err := s.blobs.ReadBounded(ctx, node.BlobHash, cfg.MaxExtractBytes); err == nil && len(raw) > 0 {
			if s.extractor != nil {
				if extracted, eErr := s.extractor.ExtractText(ctx, raw, node.MIMEType, node.Name); eErr == nil {
					content = extracted
				}
			} else if isPlainText(node.MIMEType) && utf8.Valid(raw) {
				content = string(raw)
			}
		}
	}
	if len(content) > maxTextLen {
		content = content[:maxTextLen]
	}
	return searchindex.Document{
		ID:        docID(node.SpaceID, node.NodeID),
		SpaceID:   node.SpaceID,
		NodeID:    node.NodeID,
		Kind:      node.Kind,
		Name:      node.Name,
		Tags:      node.Tags,
		MIMEType:  node.MIMEType,
		Content:   content,
		UpdatedAt: node.UpdatedAt,
	}
}

func (s *Service) saveState(ctx context.Context, doc stateDoc) {
	ds, err := s.ds()
	if err != nil {
		return
	}
	upd := datastore.NewUpdate().
		Set("key", globalKey).
		Set("status", doc.Status).
		Set("lastReindexAt", doc.LastReindexAt)
	if doc.LastReindexJob != "" {
		upd = upd.Set("lastReindexJob", doc.LastReindexJob)
	}
	if doc.LastReindexDocs > 0 {
		upd = upd.Set("lastReindexDocs", doc.LastReindexDocs)
	}
	_, _ = ds.Collection(colState).UpdateOne(ctx, datastore.Eq("key", globalKey), upd, datastore.WithUpsert(true))
}

func isPlainText(mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.HasPrefix(mt, "text/") || mt == "application/json" || mt == "application/xml"
}

func trimSnippet(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}
