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

type batchMetadataReader interface {
	BatchNodeDetails(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeDetail, error)
}

type indexableNodesReader interface {
	ListSpaceIndexableNodes(ctx context.Context, spaceID, cursor string, limit int, includeFolders bool) ([]NodeDetail, string, error)
}

type nodePathResolver interface {
	ResolveNodePaths(ctx context.Context, spaceID string, nodes []NodeDetail) (map[string]string, error)
}

type updatedByReader interface {
	BatchNodeUpdatedBy(ctx context.Context, spaceID string, nodeIDs []string) (map[string]string, error)
}

type NodeStructuredMeta = struct {
	OwnerAccountID  string
	LifecycleStatus string
	NextReviewAt    int64
	Properties      []string
}

type structuredMetaReader interface {
	BatchNodeStructuredMeta(ctx context.Context, spaceID string, nodeIDs []string) (map[string]NodeStructuredMeta, error)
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
	}.WithSchemas(Schemas(), nil)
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
	return s.SearchFiltered(ctx, query, spaceIDs, kind, api.SearchFilters{}, accountID, superAdmin, page, pageSize)
}

// SearchFiltered runs full-text search with optional multi-facet filters, batched metadata
// lookup (eliminating per-hit N+1 DB queries), and iterative ACL window expansion.
func (s *Service) SearchFiltered(ctx context.Context, query string, spaceIDs []string, kind string, filters api.SearchFilters, accountID string, superAdmin bool, page, pageSize int) (api.FulltextSearchResult, error) {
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
	needed := page * pageSize
	windowSize := pageSize * 4
	if windowSize < 100 {
		windowSize = 100
	}
	if windowSize > 250 {
		windowSize = 250
	}
	maxRounds := cfg.ACLFilterMaxRounds
	if maxRounds < 1 {
		maxRounds = 1
	}

	type authMeta struct {
		allowBrowse  bool
		allowPreview bool
	}

	filtered := make([]api.FulltextHit, 0, needed)
	seen := make(map[string]struct{}, needed*2)
	batchReader, hasBatch := s.metadata.(batchMetadataReader)
	var backendTotal int64
	exhausted := false

	for round := 0; round < maxRounds; round++ {
		rawRes, err := s.client.Search(ctx, searchindex.Query{
			Text:            q,
			SpaceIDs:        spaceIDs,
			Kind:            kind,
			Tags:            filters.Tags,
			MIMEPrefix:      filters.MIMEPrefix,
			UpdatedAfter:    filters.UpdatedAfter,
			UpdatedBefore:   filters.UpdatedBefore,
			UpdatedBy:       filters.UpdatedBy,
			OwnerAccountID:  filters.OwnerAccountID,
			LifecycleStatus: filters.LifecycleStatus,
			ReviewDueBefore: filters.ReviewDueBefore,
			Properties:      filters.Properties,
			MinBytes:        filters.MinBytes,
			MaxBytes:        filters.MaxBytes,
			Limit:           windowSize,
			Offset:          round * windowSize,
		})
		if err != nil {
			return api.FulltextSearchResult{}, err
		}
		backendTotal = rawRes.Total
		if len(rawRes.Hits) == 0 {
			exhausted = true
			break
		}

		bySpace := make(map[string][]searchindex.Hit)
		for _, h := range rawRes.Hits {
			if h.SpaceID == "" || h.NodeID == "" {
				continue
			}
			key := docID(h.SpaceID, h.NodeID)
			if _, dup := seen[key]; dup {
				continue
			}
			bySpace[h.SpaceID] = append(bySpace[h.SpaceID], h)
		}

		authorized := make(map[string]authMeta, len(rawRes.Hits))
		for sid, spaceHits := range bySpace {
			if s.metadata == nil {
				continue
			}
			targets := make([]ACLNodeTarget, 0, len(spaceHits))
			if hasBatch {
				nodeIDs := make([]string, 0, len(spaceHits))
				for _, h := range spaceHits {
					nodeIDs = append(nodeIDs, h.NodeID)
				}
				details, bErr := batchReader.BatchNodeDetails(ctx, sid, nodeIDs)
				if bErr == nil {
					for _, h := range spaceHits {
						if node, ok := details[h.NodeID]; ok && node.Exists {
							targets = append(targets, ACLNodeTarget{
								NodeID:      h.NodeID,
								AncestorIDs: node.AncestorIDs,
							})
						}
					}
				}
			} else {
				for _, h := range spaceHits {
					node, nErr := s.metadata.GetNodeDetail(ctx, sid, h.NodeID)
					if nErr != nil || !node.Exists {
						continue
					}
					targets = append(targets, ACLNodeTarget{
						NodeID:      h.NodeID,
						AncestorIDs: node.AncestorIDs,
					})
				}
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
				if !ok || !slices.Contains(dec.Capabilities, "browse") {
					continue
				}
				authorized[docID(sid, t.NodeID)] = authMeta{
					allowBrowse:  true,
					allowPreview: slices.Contains(dec.Capabilities, "preview"),
				}
			}
		}

		for _, h := range rawRes.Hits {
			key := docID(h.SpaceID, h.NodeID)
			if _, dup := seen[key]; dup {
				continue
			}
			am, ok := authorized[key]
			if !ok || !am.allowBrowse {
				continue
			}
			seen[key] = struct{}{}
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

		if len(rawRes.Hits) < windowSize || int64((round+1)*windowSize) >= backendTotal {
			exhausted = true
			break
		}
		if len(filtered) >= needed+1 {
			break
		}
	}

	total := int64(len(filtered))
	if !exhausted && backendTotal > total {
		// Signal hasMore when additional unexamined backend windows exist.
		total = int64(needed + 1)
	}
	start := (page - 1) * pageSize
	if start >= len(filtered) {
		return api.FulltextSearchResult{Hits: nil, Total: int64(len(filtered))}, nil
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
		st, err := s.client.Stats(ctx)
		if st.Driver != "" {
			out.Driver = st.Driver
		}
		out.LatencyMs = st.LatencyMs
		out.ServerVersion = st.ServerVersion
		if err != nil {
			out.Ready = false
			out.IndexExists = false
			out.HealthMessage = err.Error()
		} else {
			out.DocCount = st.DocCount
			out.Ready = st.Ready
			out.IndexExists = st.IndexExists
			out.HealthMessage = st.HealthMessage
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

// Probe tests connectivity and authentication against candidate or active search
// driver settings without mutating the active search router handle.
func (s *Service) Probe(ctx context.Context, in api.ProbeInput) (api.ProbeResult, error) {
	if s == nil || s.client == nil {
		return api.ProbeResult{}, api.ErrUnavailable
	}
	prober, ok := s.client.(searchindex.Prober)
	if !ok {
		return api.ProbeResult{}, api.ErrUnavailable
	}

	saved := cfgpkg.Load(ctx, s.runtimeCfg)
	cfg := cfgpkg.ToIndexRuntimeSettings(saved)

	candDriver := strings.ToLower(strings.TrimSpace(in.Driver))
	candEndpoint := strings.TrimRight(strings.TrimSpace(in.Endpoint), "/")
	candAPIKey := strings.TrimSpace(in.APIKey)
	candUsername := strings.TrimSpace(in.Username)
	candPassword := strings.TrimSpace(in.Password)
	candIndexName := strings.TrimSpace(in.IndexName)
	candDataDir := strings.TrimSpace(in.DataDir)
	candAnalyzer := strings.ToLower(strings.TrimSpace(in.Analyzer))
	candCIDRs := normalizeCIDRs(in.AllowedInternalCIDRs)

	driverChanged := candDriver != "" && candDriver != saved.Driver
	endpointChanged := candEndpoint != "" && candEndpoint != saved.Endpoint
	inheritSecrets := !driverChanged && !endpointChanged

	if candDriver != "" {
		cfg.Driver = candDriver
	}
	if candEndpoint != "" {
		cfg.Endpoint = candEndpoint
	}
	if candUsername != "" {
		cfg.Username = candUsername
	}
	if candIndexName != "" {
		cfg.IndexName = candIndexName
	}
	if candDataDir != "" {
		cfg.DataDir = candDataDir
	}
	if candAnalyzer != "" {
		cfg.Analyzer = candAnalyzer
	}
	if len(candCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = candCIDRs
	}
	if candAPIKey != "" {
		cfg.APIKey = candAPIKey
	} else if !inheritSecrets {
		cfg.APIKey = ""
	}
	if candPassword != "" {
		cfg.Password = candPassword
	} else if !inheritSecrets {
		cfg.Password = ""
	}

	res, err := prober.Probe(ctx, cfg)
	out := api.ProbeResult{
		Driver:        res.Driver,
		Healthy:       res.Healthy,
		IndexExists:   res.IndexExists,
		DocCount:      res.DocCount,
		ServerVersion: res.ServerVersion,
		LatencyMs:     res.LatencyMs,
		Diagnostic:    res.Message,
	}
	if out.Driver == "" {
		out.Driver = cfg.Driver
	}
	if err != nil {
		out.Healthy = false
		return out, err
	}
	return out, nil
}

func normalizeCIDRs(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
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
	indexableReader, hasIndexable := s.metadata.(indexableNodesReader)
	pathResolver, hasPathResolver := s.metadata.(nodePathResolver)
	ubReader, hasUpdatedBy := s.metadata.(updatedByReader)
	smReader, hasStructuredMeta := s.metadata.(structuredMetaReader)
	for _, sid := range spaceIDs {
		// Best-effort clear before reindexing space documents.
		_ = s.client.DeleteBySpace(ctx, sid)
		cursor := ""
		for {
			var nodes []NodeDetail
			var next string
			var err error
			if hasIndexable {
				nodes, next, err = indexableReader.ListSpaceIndexableNodes(ctx, sid, cursor, 100, cfg.IndexFolders)
			} else {
				nodes, next, err = s.metadata.ListSpaceFileNodes(ctx, sid, cursor, 100)
			}
			if err != nil {
				return indexed, err
			}
			if len(nodes) > 0 {
				var paths map[string]string
				if hasPathResolver {
					paths, _ = pathResolver.ResolveNodePaths(ctx, sid, nodes)
				}
				var updatedBy map[string]string
				var structuredMeta map[string]NodeStructuredMeta
				if hasUpdatedBy || hasStructuredMeta {
					ids := make([]string, 0, len(nodes))
					for _, n := range nodes {
						ids = append(ids, n.NodeID)
					}
					if hasUpdatedBy {
						// Best-effort updatedBy hydration for search facets.
						updatedBy, _ = ubReader.BatchNodeUpdatedBy(ctx, sid, ids)
					}
					if hasStructuredMeta {
						// Best-effort structured metadata hydration for search facets.
						structuredMeta, _ = smReader.BatchNodeStructuredMeta(ctx, sid, ids)
					}
				}
				batch := make([]searchindex.Document, 0, len(nodes))
				for _, node := range nodes {
					batch = append(batch, s.buildDocument(ctx, cfg, node, paths[node.NodeID], updatedBy[node.NodeID], structuredMeta[node.NodeID]))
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
	if !node.Exists || (node.Kind == "folder" && !cfg.IndexFolders) {
		return s.client.Delete(ctx, docID(spaceID, nodeID))
	}
	var nodePath, updBy string
	var sm NodeStructuredMeta
	if pathResolver, ok := s.metadata.(nodePathResolver); ok {
		if paths, pErr := pathResolver.ResolveNodePaths(ctx, spaceID, []NodeDetail{node}); pErr == nil {
			nodePath = paths[node.NodeID]
		}
	}
	if ubReader, ok := s.metadata.(updatedByReader); ok {
		if m, uErr := ubReader.BatchNodeUpdatedBy(ctx, spaceID, []string{node.NodeID}); uErr == nil {
			updBy = m[node.NodeID]
		}
	}
	if smReader, ok := s.metadata.(structuredMetaReader); ok {
		if m, sErr := smReader.BatchNodeStructuredMeta(ctx, spaceID, []string{node.NodeID}); sErr == nil {
			sm = m[node.NodeID]
		}
	}
	return s.client.Index(ctx, s.buildDocument(ctx, cfg, node, nodePath, updBy, sm))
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

func (s *Service) buildDocument(ctx context.Context, cfg cfgpkg.Settings, node NodeDetail, nodePath, updatedBy string, sm NodeStructuredMeta) searchindex.Document {
	content := ""
	if node.Kind == "file" && node.BlobHash != "" && s.blobs != nil {
		if raw, _, err := s.blobs.ReadBounded(ctx, node.BlobHash, cfg.MaxExtractBytes); err == nil && len(raw) > 0 {
			if s.extractor != nil {
				if ocrCap, ok := s.extractor.(docpreview.OCRCapability); ok {
					if res, oErr := ocrCap.ExtractTextWithOCR(ctx, raw, node.MIMEType, node.Name); oErr == nil {
						content = res.Text
					} else if extracted, eErr := s.extractor.ExtractText(ctx, raw, node.MIMEType, node.Name); eErr == nil {
						content = extracted
					}
				} else if extracted, eErr := s.extractor.ExtractText(ctx, raw, node.MIMEType, node.Name); eErr == nil {
					content = extracted
				}
			} else if isPlainText(node.MIMEType) && utf8.Valid(raw) {
				content = string(raw)
			}
		}
	}
	content = truncateUTF8Bytes(content, maxTextLen)
	if nodePath == "" {
		nodePath = "/" + node.Name
	}
	return searchindex.Document{
		ID:              docID(node.SpaceID, node.NodeID),
		SpaceID:         node.SpaceID,
		NodeID:          node.NodeID,
		Kind:            node.Kind,
		Name:            node.Name,
		Path:            nodePath,
		Tags:            node.Tags,
		MIMEType:        node.MIMEType,
		Content:         content,
		UpdatedBy:       updatedBy,
		OwnerAccountID:  sm.OwnerAccountID,
		LifecycleStatus: sm.LifecycleStatus,
		NextReviewAt:    sm.NextReviewAt,
		Properties:      sm.Properties,
		SizeBytes:       node.SizeBytes,
		UpdatedAt:       node.UpdatedAt,
	}
}

// truncateUTF8Bytes trims s to at most maxBytes bytes without ever splitting a multi-byte UTF-8 rune.
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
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
