// Package api defines vendor-neutral models and structural SPIs for Kanri's
// ACL-isolated hybrid semantic search and RAG AI knowledge engine.
package api

import (
	"context"
	"errors"
)

var (
	ErrDisabled      = errors.New("ai knowledge assistant is disabled")
	ErrQuotaExceeded = errors.New("daily ai token quota exceeded")
	ErrInvalidInput  = errors.New("invalid ai request")
	ErrLLMFailed     = errors.New("upstream llm or embedding request failed")
	ErrUnavailable   = errors.New("ai service unavailable")
)

type Chunk struct {
	ChunkID     string
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	Title       string
	Path        string
	Content     string
	BlobHash    string
	Embedding   []float32
	UpdatedAt   int64
}

type SearchHit struct {
	SpaceID      string
	NodeID       string
	Title        string
	Path         string
	Snippet      string
	Score        float64
	VectorScore  float64
	KeywordScore float64
}

type Citation struct {
	Index   int
	SpaceID string
	NodeID  string
	Title   string
	Snippet string
	Score   float64
}

type AskResult struct {
	Answer           string
	Citations        []Citation
	PromptTokens     int
	CompletionTokens int
	Model            string
}

type AssistResult struct {
	Action           string
	Result           string
	Tags             []string
	PromptTokens     int
	CompletionTokens int
	Model            string
}

type UsageRecord struct {
	AccountID        string
	Day              string
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	Requests         int64
}

type IndexStats struct {
	TotalChunks      int64
	IndexedDocuments int64
	IndexedSpaces    int64
}

// --- Exported structural SPI for site/runtimeconfig ---

type PublicAIInfo = struct {
	Enabled               bool
	SemanticSearchEnabled bool
	RagEnabled            bool
	EditorAssistEnabled   bool
}

type PublicInfoReader interface {
	GetPublicAIInfo(ctx context.Context) (PublicAIInfo, error)
}

// --- Structural mirrors of sibling leaf SPIs (zero cross-leaf Go imports) ---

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

type ProbeResult struct {
	ChatOK         bool
	ChatError      string
	EmbeddingOK    bool
	EmbeddingError string
	VectorOK       bool
	VectorError    string
	LatencyMs      int64
}

// OutboundDoer executes a vendor-neutral outbound request without importing net/http in domain packages.
type OutboundDoer func(ctx context.Context, method, endpoint string, headers map[string]string, body []byte, allowedCIDRs []string, allowHTTP bool) (status int, respBody []byte, err error)

// Service is the public capability port exposed as ai.service@1.
type Service interface {
	PublicInfoReader
	HybridSearch(ctx context.Context, accountID string, superAdmin bool, query, spaceID string, limit int) ([]SearchHit, error)
	AskRAG(ctx context.Context, accountID string, superAdmin bool, question, spaceID string) (AskResult, error)
	EditorAssist(ctx context.Context, accountID, action, content string) (AssistResult, error)
	EnqueueIndexNode(ctx context.Context, spaceID, nodeID string) error
	EnqueueDeleteNode(ctx context.Context, spaceID, nodeID string) error
	DeleteSpace(ctx context.Context, spaceID string) error
	HandleNodeJob(ctx context.Context, payload []byte, del bool) error
	ReindexAll(ctx context.Context, targetSpaceID string) (int, error)
	Probe(ctx context.Context) ProbeResult
}

type Store interface {
	UpsertNodeChunks(ctx context.Context, spaceID, nodeID string, chunks []Chunk) error
	DeleteNodeChunks(ctx context.Context, spaceID, nodeID string) ([]string, error)
	DeleteSpaceChunks(ctx context.Context, spaceID string) ([]string, error)
	ListAllChunks(ctx context.Context) ([]Chunk, error)
	GetChunksByIDs(ctx context.Context, ids []string) ([]Chunk, error)
	KeywordSearchChunks(ctx context.Context, query, spaceID string, limit int) ([]Chunk, error)
	Stats(ctx context.Context) (IndexStats, error)

	GetUserDailyUsage(ctx context.Context, accountID, day string) (UsageRecord, error)
	AddUsage(ctx context.Context, accountID, day string, promptTokens, completionTokens int64) error
	ListRecentUsage(ctx context.Context, day string, limit int) ([]UsageRecord, error)
}
