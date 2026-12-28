package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maypok86/otter/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"github.com/reina0721/kanri/backend/kernel/host"
	"golang.org/x/sync/singleflight"
)

const spacesMetaInvalidChannel = "spaces:meta-invalidated"

type spaceMetaInvalidMsg struct {
	SpaceID string `json:"spaceId,omitempty"`
}

const (
	OwnerID    = "domains.spaces"
	ACLOwnerID = "domains.acl"

	colSpaces     = "kb_spaces"
	colNodes      = "kb_nodes"
	colVersions   = "kb_node_versions"
	colRevisions  = "kb_space_revisions"
	colShares        = "kb_shares"
	colShareViews    = "kb_share_views"
	colShareReceipts = "kb_share_receipts"
	colBookmarks     = "kb_bookmarks"
	colUserRecent    = "kb_user_recent_nodes"
	colImportJobs    = "kb_import_jobs"

	defaultTrashRetentionDays = 30
	defaultMaxInlineTextBytes = int64(4 << 20) // 4 MiB for online text viewer/editor & diff
	defaultStreamGrantTTL     = 5 * time.Minute

	capBrowse         = "browse"
	capPreview        = "preview"
	capDownload       = "download"
	capCreate         = "create"
	capEdit           = "edit"
	capRenameMove     = "rename_move"
	capDelete         = "delete"
	capHistoryView    = "history_view"
	capHistoryRestore = "history_restore"
	capSyncPush       = "sync_push"
	capShare          = "share"
	capManageACL      = "manage_acl"
)

// Structural interfaces matching sibling leaf ports (zero cross-leaf Go imports!).

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type PresignedGrant = struct {
	URL       string
	Method    string
	Headers   map[string]string
	Token     string
	ExpiresAt int64
}

type StreamGrantInput = struct {
	SHA256        string
	Filename      string
	MIMEType      string
	AccountID     string
	WatermarkText string
	TTL           time.Duration
}

type StreamClaims = struct {
	Action        string
	SHA256        string
	Filename      string
	MIMEType      string
	AccountID     string
	WatermarkText string
	ExpiresAt     int64
}

type BlobStore interface {
	StatBlobs(ctx context.Context, hashes []string) (map[string]BlobInfo, error)
	GetBlob(ctx context.Context, sha256 string) (BlobInfo, bool, error)
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
	ReadBounded(ctx context.Context, sha256 string, maxBytes int64) ([]byte, BlobInfo, error)
}

type BlobGrants interface {
	IssuePreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueDownloadGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	VerifyStreamToken(token string, expectedAction string, now time.Time) (StreamClaims, error)
}

type ACLNodeTarget = struct {
	NodeID      string
	AncestorIDs []string
}

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
	EvaluateBatch(ctx context.Context, spaceID, accountID string, superAdmin bool, targets []ACLNodeTarget) (map[string]ACLDecision, error)
	AccessibleSpaceIDs(ctx context.Context, accountID string) ([]string, error)
	SpaceACLEpoch(ctx context.Context, spaceID string) (int64, error)
}

type ACLLifecycle interface {
	InitSpaceOwner(ctx context.Context, spaceID, ownerAccountID string, now int64) error
	SyncNodeAncestors(ctx context.Context, spaceID string, nodeAncestors map[string][]string, now int64) error
	PurgeNodeRules(ctx context.Context, spaceID string, nodeIDs []string, now int64) error
	PurgeSpaceRules(ctx context.Context, spaceID string) error
}

// --- Persisted Documents ---

type spaceDoc struct {
	SpaceID             string `ds:"spaceId"`
	Slug                string `ds:"slug"`
	Name                string `ds:"name"`
	Description         string `ds:"description,omitempty"`
	Icon                string `ds:"icon,omitempty"`
	SpaceKind           string `ds:"spaceKind,omitempty"`
	Cover               string `ds:"cover,omitempty"`
	HomeAnnouncement    string `ds:"homeAnnouncement,omitempty"`
	DefaultSortMode     string `ds:"defaultSortMode,omitempty"`
	HeadRevision        int64  `ds:"headRevision"`
	TrashRetentionDays  int    `ds:"trashRetentionDays"`
	MaxFileSizeBytes    int64  `ds:"maxFileSizeBytes,omitempty"`
	WatermarkEnabled          bool     `ds:"watermarkEnabled"`
	WatermarkOnDownload       bool     `ds:"watermarkOnDownload,omitempty"`
	WatermarkTemplate         string   `ds:"watermarkTemplate,omitempty"`
	DefaultSensitivityLabelID string   `ds:"defaultSensitivityLabelId,omitempty"`
	UploadIgnorePatterns      string   `ds:"uploadIgnorePatterns,omitempty"`
	UploadIgnorePresets       []string `ds:"uploadIgnorePresets,omitempty"`
	UploadIgnoreEnforced      bool     `ds:"uploadIgnoreEnforced,omitempty"`
	OwnerAccountID            string   `ds:"ownerAccountId"`
	OwnerTeamID               string   `ds:"ownerTeamId,omitempty"`
	CoOwnerTeamIDs            []string `ds:"coOwnerTeamIds,omitempty"`
	QuotaBytes                int64    `ds:"quotaBytes,omitempty"`
	QuotaWarningPercent int    `ds:"quotaWarningPercent,omitempty"`
	LogicalUsedBytes    int64  `ds:"logicalUsedBytes,omitempty"`
	TrashUsedBytes      int64  `ds:"trashUsedBytes,omitempty"`
	HistoryUsedBytes    int64  `ds:"historyUsedBytes,omitempty"`
	UniquePhysicalBytes int64  `ds:"uniquePhysicalBytes,omitempty"`
	UsageReconciledAt   int64  `ds:"usageReconciledAt,omitempty"`
	ArchivedAt          *int64 `ds:"archivedAt,omitempty"`
	CreatedAt           int64  `ds:"createdAt"`
	UpdatedAt           int64  `ds:"updatedAt"`
}

type nodeDoc struct {
	AttachmentApprovalSeq int64    `ds:"attachmentApprovalSeq,omitempty"`
	ShareEpoch            int64    `ds:"shareEpoch,omitempty"`
	NodeID                string   `ds:"nodeId"`
	SpaceID               string   `ds:"spaceId"`
	ParentID              string   `ds:"parentId"`
	AncestorIDs           []string `ds:"ancestorIds"`
	Name                  string   `ds:"name"`
	NormalizedName        string   `ds:"normalizedName"`
	Kind                  string   `ds:"kind"`
	CurrentVersionNo      int64    `ds:"currentVersionNo"`
	BlobHash              string   `ds:"blobHash,omitempty"`
	SizeBytes             int64    `ds:"sizeBytes"`
	MIMEType              string   `ds:"mimeType,omitempty"`
	PreviewKind           string   `ds:"previewKind,omitempty"`
	ETag                  string         `ds:"etag,omitempty"`
	Tags                  []string       `ds:"tags,omitempty"`
	SensitivityLabelID    string         `ds:"sensitivityLabelId,omitempty"`
	OwnerAccountID        string         `ds:"ownerAccountId,omitempty"`
	LifecycleStatus       string         `ds:"lifecycleStatus,omitempty"`
	EffectiveAt           *int64         `ds:"effectiveAt,omitempty"`
	ReviewCycleDays       int            `ds:"reviewCycleDays,omitempty"`
	NextReviewAt          *int64         `ds:"nextReviewAt,omitempty"`
	LastReviewedAt        *int64         `ds:"lastReviewedAt,omitempty"`
	LastReviewedBy        string         `ds:"lastReviewedBy,omitempty"`
	LastReviewRemindedAt  *int64         `ds:"lastReviewRemindedAt,omitempty"`
	CustomProperties      map[string]any `ds:"customProperties,omitempty"`
	CreatedBy             string         `ds:"createdBy"`
	CreatedAt             int64    `ds:"createdAt"`
	UpdatedBy             string   `ds:"updatedBy"`
	UpdatedAt             int64    `ds:"updatedAt"`
	Active                bool     `ds:"active"`
	DeletedAt             *int64   `ds:"deletedAt,omitempty"`
	DeletedBy             string   `ds:"deletedBy,omitempty"`
	DeleteBatchID         string   `ds:"deleteBatchId,omitempty"`
	OriginalParentID      string   `ds:"originalParentId,omitempty"`
	OriginalPath          string   `ds:"originalPath,omitempty"`
	TargetSpaceID         string   `ds:"targetSpaceId,omitempty"`
	TargetNodeID          string   `ds:"targetNodeId,omitempty"`
	SortRank              string   `ds:"sortRank,omitempty"`
	PinnedAt              *int64   `ds:"pinnedAt,omitempty"`
	Icon                  string   `ds:"icon,omitempty"`
	Cover                 string   `ds:"cover,omitempty"`
}

type versionDoc struct {
	VersionID      string `ds:"versionId"`
	SpaceID        string `ds:"spaceId"`
	NodeID         string `ds:"nodeId"`
	VersionNo      int64  `ds:"versionNo"`
	RevisionNo     int64  `ds:"revisionNo"`
	BlobHash       string `ds:"blobHash"`
	SizeBytes      int64  `ds:"sizeBytes"`
	MIMEType       string `ds:"mimeType"`
	ActorAccountID string `ds:"actorAccountId"`
	Source         string `ds:"source"`
	ChangeNote     string `ds:"changeNote,omitempty"`
	CreatedAt      int64  `ds:"createdAt"`
}

type revisionChangeDoc struct {
	Op          string `ds:"op"`
	NodeID      string `ds:"nodeId"`
	Kind        string `ds:"kind"`
	Path        string `ds:"path"`
	OldPath     string `ds:"oldPath,omitempty"`
	ParentID    string `ds:"parentId"`
	OldParentID string `ds:"oldParentId,omitempty"`
	VersionNo   int64  `ds:"versionNo,omitempty"`
	OldBlobHash string `ds:"oldBlobHash,omitempty"`
	NewBlobHash string `ds:"newBlobHash,omitempty"`
	SizeBytes   int64  `ds:"sizeBytes,omitempty"`
}

type revisionDoc struct {
	SpaceID        string              `ds:"spaceId"`
	RevisionNo     int64               `ds:"revisionNo"`
	ActorAccountID string              `ds:"actorAccountId"`
	Source         string              `ds:"source"`
	ClientID       string              `ds:"clientId,omitempty"`
	Summary        string              `ds:"summary,omitempty"`
	Changes        []revisionChangeDoc `ds:"changes"`
	CreatedAt      int64               `ds:"createdAt"`
}

type shareDoc struct {
	CreatedWithOverride bool              `ds:"createdWithOverride,omitempty"`
	RootEpoch           int64             `ds:"rootEpoch,omitempty"`
	Revision            int64             `ds:"revision,omitempty"`
	Attachments         []shareAttachment `ds:"attachments,omitempty"`
	ShareID             string            `ds:"shareId"`
	TokenHash           string            `ds:"tokenHash"`
	TokenCiphertext     string            `ds:"tokenCiphertext,omitempty"`
	SpaceID             string            `ds:"spaceId"`
	NodeID              string            `ds:"nodeId"`
	Mode                string            `ds:"mode"`
	AccessScope         string            `ds:"accessScope"`
	PasswordHash        string            `ds:"passwordHash,omitempty"`
	ExpiresAt           *int64            `ds:"expiresAt,omitempty"`
	MaxViews            int64             `ds:"maxViews,omitempty"`
	ViewCount           int64             `ds:"viewCount"`
	CreatedBy           string            `ds:"createdBy"`
	CreatedAt           int64             `ds:"createdAt"`
	RevokedAt           *int64            `ds:"revokedAt,omitempty"`
}

type bookmarkDoc struct {
	AccountID string `ds:"accountId"`
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	CreatedAt int64  `ds:"createdAt"`
}

// Schemas declares all collections and indexes owned by domains.spaces.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colSpaces,
			Indexes: []datastore.IndexSpec{
				{Name: "spaceId_unique", Keys: []datastore.IndexKey{{Field: "spaceId"}}, Unique: true},
				{Name: "slug_unique", Keys: []datastore.IndexKey{{Field: "slug"}}, Unique: true},
				{Name: "idx_spaces_owner", Keys: []datastore.IndexKey{{Field: "ownerAccountId"}, {Field: "archivedAt"}}},
				{Name: "idx_spaces_owner_team", Keys: []datastore.IndexKey{{Field: "ownerTeamId"}, {Field: "archivedAt"}}},
				{Name: "idx_spaces_co_owner_teams", Keys: []datastore.IndexKey{{Field: "coOwnerTeamIds"}}, Multikey: true},
			},
		},
		{
			Collection: colNodes,
			Indexes: []datastore.IndexSpec{
				{Name: "nodeId_unique", Keys: []datastore.IndexKey{{Field: "nodeId"}}, Unique: true},
				{
					Name: "active_sibling_casefold_unique",
					Keys: []datastore.IndexKey{
						{Field: "spaceId"},
						{Field: "parentId"},
						{Field: "normalizedName"},
					},
					Unique:        true,
					PartialFilter: datastore.Eq("active", true),
				},
				{Name: "ancestor_ids", Keys: []datastore.IndexKey{{Field: "ancestorIds"}}, Multikey: true},
				{Name: "space_deleted", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "deletedAt"}}},
				{Name: "space_blob", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "blobHash"}}},
				{Name: "idx_nodes_review_due", Keys: []datastore.IndexKey{{Field: "ownerAccountId"}, {Field: "nextReviewAt"}}},
				{Name: "idx_nodes_lifecycle", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "lifecycleStatus"}}},
				{Name: "idx_nodes_sensitivity", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "sensitivityLabelId"}}},
			},
		},
		{
			Collection: colVersions,
			Indexes: []datastore.IndexSpec{
				{Name: "node_version_unique", Keys: []datastore.IndexKey{{Field: "nodeId"}, {Field: "versionNo"}}, Unique: true},
				{Name: "space_blob", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "blobHash"}}},
			},
		},
		{
			Collection: colRevisions,
			Indexes: []datastore.IndexSpec{
				{Name: "space_revision_unique", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "revisionNo"}}, Unique: true},
			},
		},
		{
			Collection: colShares,
			Indexes: []datastore.IndexSpec{
				{Name: "shareId_unique", Keys: []datastore.IndexKey{{Field: "shareId"}}, Unique: true},
				{Name: "tokenHash_unique", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
				{Name: "space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
				{Name: "idx_shares_scope_revoked", Keys: []datastore.IndexKey{{Field: "accessScope"}, {Field: "revokedAt"}}},
				{Name: "idx_shares_created_by", Keys: []datastore.IndexKey{{Field: "createdBy"}, {Field: "createdAt", Desc: true}}},
			},
		},
		{
			Collection: colShareViews,
			Indexes: []datastore.IndexSpec{
				{Name: "view_id_unique", Keys: []datastore.IndexKey{{Field: "viewId"}}, Unique: true},
				{Name: "ttl_share_view", Keys: []datastore.IndexKey{{Field: "expireDate"}}, TTL: true},
			},
		},
		{
			Collection: colShareReceipts,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_share_receipt_account_share", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "shareId"}}, Unique: true},
				{Name: "idx_share_receipt_account_accessed", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "lastAccessedAt", Desc: true}}},
			},
		},
		{
			Collection: colBookmarks,
			Indexes: []datastore.IndexSpec{
				{Name: "account_space_node_unique", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
			},
		},
		{
			Collection: colUserRecent,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_user_recent_account_space_node", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "idx_user_recent_account_accessed", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "accessedAt", Desc: true}}},
			},
		},
		{
			Collection: colImportJobs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_import_job_id", Keys: []datastore.IndexKey{{Field: "importId"}}, Unique: true},
				{Name: "idx_import_jobs_space_created", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_import_jobs_status", Keys: []datastore.IndexKey{{Field: "status"}}},
			},
		},
		{
			Collection: colNodeLinks,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_node_link_id", Keys: []datastore.IndexKey{{Field: "linkId"}}, Unique: true},
				{Name: "idx_node_links_target", Keys: []datastore.IndexKey{{Field: "targetSpaceId"}, {Field: "targetNodeId"}}},
				{Name: "idx_node_links_source", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "sourceNodeId"}}},
			},
		},
		{
			Collection: colDocTemplates,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_doc_template_id", Keys: []datastore.IndexKey{{Field: "templateId"}}, Unique: true},
				{Name: "idx_doc_template_scope_space", Keys: []datastore.IndexKey{{Field: "scope"}, {Field: "spaceId"}}},
			},
		},
		{
			Collection: colSpaceBlueprints,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_space_blueprint_id", Keys: []datastore.IndexKey{{Field: "blueprintId"}}, Unique: true},
			},
		},
		{
			Collection: colPropertySchemas,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_property_schema_space", Keys: []datastore.IndexKey{{Field: "spaceId"}}, Unique: true},
			},
		},
		{
			Collection: colCapacitySnaps,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_capacity_snapshot_date", Keys: []datastore.IndexKey{{Field: "date"}}, Unique: true},
			},
		},
		{
			Collection: colDailyNodeMetrics,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_daily_node_metric_key", Keys: []datastore.IndexKey{{Field: "bucketKey"}}, Unique: true},
				{Name: "idx_daily_node_metric_date_space", Keys: []datastore.IndexKey{{Field: "date"}, {Field: "spaceId"}}},
			},
		},
	}
}

// Descriptor registers domains.spaces on the default Data datastore role.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{
			colSpaces, colNodes, colVersions, colRevisions, colShares, colShareViews, colShareReceipts, colBookmarks,
			colUserRecent, colImportJobs,
			colNodeLinks, colDocTemplates, colSpaceBlueprints, colPropertySchemas, colCapacitySnaps, colDailyNodeMetrics,
		},
		TxPartners: []string{ACLOwnerID},
		Order:      46,
	}.WithSchemas(Schemas(), nil)
}

// NodeLookupStore is a zero-domain-dependency read-only adapter exposed as spaces.node-lookup@1
// so domains/access/acl can verify node existence and ancestors without creating a cycle.
type NodeLookupStore struct {
	handle datastore.Handle
}

func NewNodeLookup(handle datastore.Handle) *NodeLookupStore {
	return &NodeLookupStore{handle: handle}
}

func (l *NodeLookupStore) store() (datastore.Store, error) {
	if l == nil || l.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return l.handle.Store()
}

func (l *NodeLookupStore) LookupSpace(ctx context.Context, spaceID string) (bool, error) {
	st, err := l.store()
	if err != nil {
		return false, err
	}
	var doc struct {
		SpaceID string `json:"spaceId"`
	}
	return st.Collection(colSpaces).FindOne(ctx, datastore.Eq("spaceId", spaceID), &doc, datastore.WithOnePrimaryRead())
}

func (l *NodeLookupStore) LookupSpaceMeta(ctx context.Context, spaceID string) (api.SpaceMeta, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return api.SpaceMeta{Exists: false}, nil
	}
	st, err := l.store()
	if err != nil {
		return api.SpaceMeta{}, err
	}
	var doc struct {
		SpaceID        string `ds:"spaceId"`
		Slug           string `ds:"slug"`
		Name           string `ds:"name"`
		OwnerAccountID string `ds:"ownerAccountId"`
		OwnerTeamID    string `ds:"ownerTeamId"`
	}
	found, err := st.Collection(colSpaces).FindOne(
		ctx,
		datastore.Eq("spaceId", spaceID),
		&doc,
		datastore.WithOnePrimaryRead(),
		datastore.WithOneProjection("spaceId", "slug", "name", "ownerAccountId", "ownerTeamId"),
	)
	if err != nil {
		return api.SpaceMeta{}, err
	}
	if !found {
		return api.SpaceMeta{Exists: false}, nil
	}
	return api.SpaceMeta{
		Exists:         true,
		SpaceID:        doc.SpaceID,
		Slug:           doc.Slug,
		Name:           doc.Name,
		OwnerAccountID: doc.OwnerAccountID,
		OwnerTeamID:    doc.OwnerTeamID,
	}, nil
}

func (l *NodeLookupStore) BatchSpaceNames(ctx context.Context, spaceIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(spaceIDs))
	uniq := make([]string, 0, len(spaceIDs))
	seen := make(map[string]struct{}, len(spaceIDs))
	for _, id := range spaceIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return out, nil
	}
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		SpaceID string `ds:"spaceId"`
		Name    string `ds:"name"`
	}](
		ctx,
		st.Collection(colSpaces),
		datastore.In("spaceId", uniq...),
		datastore.WithPrimaryRead(),
		datastore.WithProjection("spaceId", "name"),
	)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.SpaceID != "" {
			out[r.SpaceID] = r.Name
		}
	}
	return out, nil
}

func (l *NodeLookupStore) BatchSpaceHeadRevisions(ctx context.Context, spaceIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(spaceIDs))
	uniq := make([]string, 0, len(spaceIDs))
	seen := make(map[string]struct{}, len(spaceIDs))
	for _, id := range spaceIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 {
		return out, nil
	}
	st, err := l.store()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		SpaceID      string `ds:"spaceId"`
		HeadRevision int64  `ds:"headRevision"`
	}](
		ctx,
		st.Collection(colSpaces),
		datastore.In("spaceId", uniq...),
		datastore.WithPrimaryRead(),
		datastore.WithProjection("spaceId", "headRevision"),
	)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.SpaceID != "" {
			out[r.SpaceID] = r.HeadRevision
		}
	}
	return out, nil
}

func (l *NodeLookupStore) LookupNode(ctx context.Context, spaceID, nodeID string) (api.NodeMeta, error) {
	st, err := l.store()
	if err != nil {
		return api.NodeMeta{}, err
	}
	var doc nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Exists("deletedAt", false),
		),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.NodeMeta{}, err
	}
	if !found {
		return api.NodeMeta{Exists: false}, nil
	}
	anc := doc.AncestorIDs
	if anc == nil {
		anc = []string{}
	}
	return api.NodeMeta{
		Exists:      true,
		SpaceID:     doc.SpaceID,
		NodeID:      doc.NodeID,
		Kind:        doc.Kind,
		AncestorIDs: anc,
	}, nil
}

type idempotencyReceipt struct {
	PayloadSHA256 string
	Node          api.Node
}

type spaceUpdateMeta struct {
	versionNo int64
	blobHash  string
	updatedAt int64
	updatedBy string
}

type Store struct {
	sharePolicy      SharePolicyReader
	shareGrants      ShareGrants
	shareAccounts    ShareAccounts
	sharePermissions SharePermissions
	router           datastore.Router
	handle           datastore.Handle
	blobs            BlobStore
	blobGrants       BlobGrants
	acl              ACLEvaluator
	aclLifecycle     ACLLifecycle
	realtime         realtime.Publisher
	clock            clock.Source
	policyEval       ACLPolicyEvaluator
	dlp              DLPEvaluator
	sensitivity      SensitivityResolver
	teams            TeamsMembership
	runtimeCfg       runtimecfg.Reader
	events           domainevents.Dispatcher
	locks            LocksChecker
	search           FulltextSearchProvider
	retention        RetentionGuard
	previewConv      docpreview.Converter
	previewSvc       SharePreviewService
	docEngine        docpreview.Engine
	notifications    NotificationsDispatcher
	enqueuer         jobs.Enqueuer
	cipher           secrets.EnvelopeCipher
	lifecycleHooks   *NodeLifecycleHooks
	spaceCache       hotcache.Namespace
	broker           realtime.Broker
	metricsBuf       *metricsBuffer
	zipKeyOnce       sync.Once
	zipHMACKey       []byte
	idempGroup       singleflight.Group
	idempOnce        sync.Once
	idempCache       *otter.Cache[string, idempotencyReceipt]
}

const (
	idempCacheMaxSize = 4096
	idempCacheTTL     = 15 * time.Minute
)

func (s *Store) ensureIdempCache() *otter.Cache[string, idempotencyReceipt] {
	s.idempOnce.Do(func() {
		if s.idempCache != nil {
			return
		}
		c, err := otter.New(&otter.Options[string, idempotencyReceipt]{
			MaximumSize: idempCacheMaxSize,
			ExpiryCalculator: otter.ExpiryWritingFunc(func(_ otter.Entry[string, idempotencyReceipt]) time.Duration {
				return idempCacheTTL
			}),
		})
		if err == nil {
			s.idempCache = c
		}
	})
	return s.idempCache
}

// PurgeCaches evicts cached space metadata on live store rebinding.
func (s *Store) PurgeCaches() {
	if s != nil && s.spaceCache != nil {
		s.spaceCache.Purge()
	}
	if s != nil && s.idempCache != nil {
		s.idempCache.InvalidateAll()
	}
}

// Unit subscribes to cross-node space metadata invalidation events and runs the
// 30s coalesced analytics metrics flusher with graceful shutdown drain.
func (s *Store) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, tasks host.TaskScope) error {
			if tasks != nil && s.metricsBuf != nil {
				tasks.Go("spaces-metrics-flush", false, func(tctx context.Context) error {
					ticker := time.NewTicker(30 * time.Second)
					defer ticker.Stop()
					for {
						select {
						case <-tctx.Done():
							flushCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
							s.flushNodeMetrics(flushCtx)
							cancel()
							return nil
						case <-ticker.C:
							s.flushNodeMetrics(tctx)
						}
					}
				})
			}
			if s.broker == nil {
				return nil
			}
			unsub, err := s.broker.Subscribe(ctx, spacesMetaInvalidChannel, func(_ context.Context, payload []byte) {
				if s.spaceCache == nil {
					return
				}
				var msg spaceMetaInvalidMsg
				if err := json.Unmarshal(payload, &msg); err != nil || msg.SpaceID == "" {
					s.spaceCache.Purge()
					return
				}
				s.spaceCache.Delete(msg.SpaceID)
			})
			if err != nil {
				return err
			}
			return res.Defer("spaces-meta-cache-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (s *Store) invalidateSpaceMeta(spaceID string) {
	if s == nil {
		return
	}
	if s.spaceCache != nil {
		if spaceID == "" {
			s.spaceCache.Purge()
		} else {
			s.spaceCache.Delete(spaceID)
		}
	}
	if s.broker != nil {
		if raw, err := json.Marshal(spaceMetaInvalidMsg{SpaceID: spaceID}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node space metadata invalidation; local cache is already evicted.
			_ = s.broker.Publish(pubCtx, spacesMetaInvalidChannel, raw)
			cancel()
		}
	}
}

func nodeNameCacheKey(spaceID, nodeID string) string {
	return "nn:" + spaceID + ":" + nodeID
}

func (s *Store) cacheNodeName(ctx context.Context, spaceID, nodeID, name string, expectedEpoch uint64) {
	if s == nil || s.spaceCache == nil || spaceID == "" || nodeID == "" || name == "" {
		return
	}
	hotcache.SetIfEpoch(ctx, s.spaceCache, nodeNameCacheKey(spaceID, nodeID), hotcache.Entry{
		Value: name,
		TTL:   120 * time.Second,
	}, expectedEpoch)
}

func (s *Store) invalidateNodeName(spaceID, nodeID string) {
	if s == nil || spaceID == "" || nodeID == "" {
		return
	}
	s.invalidateSpaceMeta(nodeNameCacheKey(spaceID, nodeID))
}

func New(router datastore.Router, blobs BlobStore, blobGrants BlobGrants, acl ACLEvaluator, aclLifecycle ACLLifecycle, rt realtime.Publisher, clk clock.Source) *Store {
	var handle datastore.Handle
	if router != nil {
		handle = router.For(OwnerID)
	}
	return &Store{
		router:       router,
		handle:       handle,
		blobs:        blobs,
		blobGrants:   blobGrants,
		acl:          acl,
		aclLifecycle: aclLifecycle,
		realtime:     rt,
		clock:        clk,
		metricsBuf:   newMetricsBuffer(),
	}
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.handle.Store()
}

// runWithACLLifecycle executes spaceTx and aclHook atomically in a single native ACID
// transaction when domains.spaces and domains.acl share one physical datastore, or runs
// spaceTx locally followed by aclHook (and optional compensate on failure) when split.
func runWithACLLifecycle(
	ctx context.Context,
	router datastore.Router,
	handle datastore.Handle,
	aclLifecycle ACLLifecycle,
	spaceTx func(txCtx context.Context, st datastore.Store) error,
	aclHook func(hookCtx context.Context) error,
	compensate func(compCtx context.Context, st datastore.Store) error,
) error {
	if router == nil || handle == nil {
		return datastore.ErrUnavailable
	}
	if aclLifecycle == nil || aclHook == nil {
		st, err := handle.Store()
		if err != nil {
			return err
		}
		return st.WithinTx(ctx, func(txCtx context.Context) error {
			return spaceTx(txCtx, st)
		})
	}
	if router.SameStore(OwnerID, ACLOwnerID) {
		err := router.WithinCoLocatedTx(ctx, []string{OwnerID, ACLOwnerID}, func(txCtx context.Context) error {
			st, stErr := handle.Store()
			if stErr != nil {
				return stErr
			}
			if err := spaceTx(txCtx, st); err != nil {
				return err
			}
			return aclHook(txCtx)
		})
		if !errors.Is(err, datastore.ErrCrossStoreTx) {
			return err
		}
		// Live topology rebinding occurred between SameStore and WithinCoLocatedTx; fall back to split path.
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	if err := st.WithinTx(ctx, func(txCtx context.Context) error {
		return spaceTx(txCtx, st)
	}); err != nil {
		return err
	}
	if err := aclHook(ctx); err != nil {
		if compensate != nil {
			_ = compensate(ctx, st)
		}
		return err
	}
	return nil
}

func (s *Store) withACLLifecycle(
	ctx context.Context,
	spaceTx func(txCtx context.Context, st datastore.Store) error,
	aclHook func(hookCtx context.Context) error,
	compensate func(compCtx context.Context, st datastore.Store) error,
) error {
	return runWithACLLifecycle(ctx, s.router, s.handle, s.aclLifecycle, spaceTx, aclHook, compensate)
}

func (s *Store) LookupSpace(ctx context.Context, spaceID string) (bool, error) {
	return NewNodeLookup(s.handle).LookupSpace(ctx, spaceID)
}

func (s *Store) LookupNode(ctx context.Context, spaceID, nodeID string) (api.NodeMeta, error) {
	return NewNodeLookup(s.handle).LookupNode(ctx, spaceID, nodeID)
}

func toSpace(d spaceDoc, epoch int64, caps []string) api.Space {
	if caps == nil {
		caps = []string{}
	}
	warnPct := d.QuotaWarningPercent
	if warnPct <= 0 {
		warnPct = 80
	}
	spaceKind := d.SpaceKind
	if spaceKind == "" {
		spaceKind = api.SpaceKindTeam
	}
	sortMode := d.DefaultSortMode
	if sortMode == "" {
		sortMode = api.SortModeManual
	}
	return api.Space{
		SpaceID:             d.SpaceID,
		Slug:                d.Slug,
		Name:                d.Name,
		Description:         d.Description,
		Icon:                d.Icon,
		SpaceKind:           spaceKind,
		Cover:               d.Cover,
		HomeAnnouncement:    d.HomeAnnouncement,
		DefaultSortMode:     sortMode,
		HeadRevision:        d.HeadRevision,
		ACLEpoch:            epoch,
		TrashRetentionDays:  d.TrashRetentionDays,
		MaxFileSizeBytes:    d.MaxFileSizeBytes,
		WatermarkEnabled:          d.WatermarkEnabled,
		WatermarkOnDownload:       d.WatermarkOnDownload,
		WatermarkTemplate:         spaces.NormalizeWatermarkTemplate(d.WatermarkTemplate),
		DefaultSensitivityLabelID: d.DefaultSensitivityLabelID,
		UploadIgnorePatterns:      d.UploadIgnorePatterns,
		UploadIgnorePresets:       slices.Clone(d.UploadIgnorePresets),
		UploadIgnoreEnforced:      d.UploadIgnoreEnforced,
		OwnerAccountID:            d.OwnerAccountID,
		OwnerTeamID:               d.OwnerTeamID,
		CoOwnerTeamIDs:            slices.Clone(d.CoOwnerTeamIDs),
		QuotaBytes:                d.QuotaBytes,
		QuotaWarningPercent: warnPct,
		LogicalUsedBytes:    max(d.LogicalUsedBytes, 0),
		TrashUsedBytes:      max(d.TrashUsedBytes, 0),
		HistoryUsedBytes:    max(d.HistoryUsedBytes, 0),
		UniquePhysicalBytes: max(d.UniquePhysicalBytes, 0),
		UsageReconciledAt:   d.UsageReconciledAt,
		ArchivedAt:          d.ArchivedAt,
		CreatedAt:           d.CreatedAt,
		UpdatedAt:           d.UpdatedAt,
		EffectiveCaps:       caps,
	}
}

func toNode(d nodeDoc, dec ACLDecision) api.Node {
	anc := d.AncestorIDs
	if anc == nil {
		anc = []string{}
	}
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	caps := dec.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return api.Node{
		NodeID:           d.NodeID,
		SpaceID:          d.SpaceID,
		ParentID:         d.ParentID,
		AncestorIDs:      anc,
		Name:             d.Name,
		Kind:             d.Kind,
		CurrentVersionNo: d.CurrentVersionNo,
		BlobHash:         d.BlobHash,
		SizeBytes:        d.SizeBytes,
		MIMEType:         d.MIMEType,
		PreviewKind:      d.PreviewKind,
		ETag:               d.ETag,
		Tags:               tags,
		SensitivityLabelID: d.SensitivityLabelID,
		OwnerAccountID:     d.OwnerAccountID,
		LifecycleStatus:  d.LifecycleStatus,
		EffectiveAt:      d.EffectiveAt,
		ReviewCycleDays:  d.ReviewCycleDays,
		NextReviewAt:     d.NextReviewAt,
		LastReviewedAt:   d.LastReviewedAt,
		LastReviewedBy:   d.LastReviewedBy,
		CustomProperties: d.CustomProperties,
		CreatedBy:        d.CreatedBy,
		CreatedAt:        d.CreatedAt,
		UpdatedBy:        d.UpdatedBy,
		UpdatedAt:        d.UpdatedAt,
		DeletedAt:        d.DeletedAt,
		DeletedBy:        d.DeletedBy,
		OriginalParentID: d.OriginalParentID,
		OriginalPath:     d.OriginalPath,
		TraverseOnly:     dec.TraverseOnly,
		EffectiveCaps:    caps,
		TargetSpaceID:    d.TargetSpaceID,
		TargetNodeID:     d.TargetNodeID,
		SortRank:         d.SortRank,
		PinnedAt:         d.PinnedAt,
		Icon:             d.Icon,
		Cover:            d.Cover,
	}
}

func hasCap(dec ACLDecision, cap string) bool {
	return slices.Contains(dec.Capabilities, cap)
}

func (s *Store) evalNode(ctx context.Context, spaceID, nodeID string, ancestors []string, actor api.Actor) (ACLDecision, error) {
	return s.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:     spaceID,
		NodeID:      nodeID,
		AncestorIDs: ancestors,
		AccountID:   actor.AccountID,
		SuperAdmin:  actor.SuperAdmin,
	})
}

func (s *Store) requireVisibleAndCap(ctx context.Context, spaceID, nodeID string, ancestors []string, actor api.Actor, requiredCap string) (ACLDecision, error) {
	dec, err := s.evalNode(ctx, spaceID, nodeID, ancestors, actor)
	if err != nil {
		return ACLDecision{}, err
	}
	if !hasCap(dec, requiredCap) {
		if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
			return dec, api.ErrNotFound
		}
		return dec, api.ErrForbidden
	}
	return dec, nil
}

func (s *Store) publishSpaceUpdated(ctx context.Context, spaceID string, revisionNo int64, source, actorAccountID, nodeID string, meta ...spaceUpdateMeta) {
	if s.realtime == nil {
		return
	}
	msg := map[string]any{
		"spaceId":      spaceID,
		"headRevision": revisionNo,
		"source":       source,
	}
	if actorAccountID != "" {
		msg["actorAccountId"] = actorAccountID
	}
	if nodeID != "" {
		msg["nodeId"] = nodeID
	}
	if len(meta) > 0 {
		m := meta[0]
		if m.versionNo > 0 {
			msg["versionNo"] = m.versionNo
		}
		if m.blobHash != "" {
			msg["blobHash"] = m.blobHash
		}
		if m.updatedAt > 0 {
			msg["updatedAt"] = time.UnixMilli(m.updatedAt).UTC().Format(time.RFC3339)
		}
		if m.updatedBy != "" {
			msg["updatedBy"] = m.updatedBy
		}
	}
	payload, _ := json.Marshal(msg)
	_ = realtime.PublishRoom(ctx, s.realtime, "space:"+spaceID, "space.updated", payload)
	if s.broker != nil && nodeID != "" && source != "collab_auto" && source != "collab_milestone" {
		_ = s.broker.Publish(ctx, "collab:external-version:v1", payload)
	}
}

func (s *Store) loadActiveSpace(ctx context.Context, spaceID string) (spaceDoc, error) {
	if spaceID == "" {
		return spaceDoc{}, api.ErrNotFound
	}
	load := func(loadCtx context.Context) (spaceDoc, error) {
		st, err := s.store()
		if err != nil {
			return spaceDoc{}, err
		}
		var d spaceDoc
		found, err := st.Collection(colSpaces).FindOne(loadCtx, datastore.Eq("spaceId", spaceID), &d, datastore.WithOnePrimaryRead())
		if err != nil {
			return spaceDoc{}, err
		}
		if !found {
			return spaceDoc{}, api.ErrNotFound
		}
		return d, nil
	}
	if s.spaceCache == nil {
		return load(ctx)
	}
	return hotcache.GetOrLoad(ctx, s.spaceCache, spaceID, load)
}

func (s *Store) loadActiveNode(ctx context.Context, spaceID, nodeID string) (nodeDoc, error) {
	st, err := s.store()
	if err != nil {
		return nodeDoc{}, err
	}
	var d nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return nodeDoc{}, err
	}
	if !found {
		return nodeDoc{}, api.ErrNotFound
	}
	return d, nil
}

func (s *Store) buildNodePath(ctx context.Context, spaceID string, n nodeDoc) string {
	if len(n.AncestorIDs) == 0 {
		return n.Name
	}
	fresh := hotcache.IsFreshRead(ctx)
	names := make(map[string]string, len(n.AncestorIDs))
	missing := make([]string, 0, len(n.AncestorIDs))
	for _, id := range n.AncestorIDs {
		if s.spaceCache != nil && !fresh {
			if raw, ok := s.spaceCache.Get(ctx, nodeNameCacheKey(spaceID, id)); ok {
				if nm, cast := raw.(string); cast {
					names[id] = nm
					continue
				}
			}
		}
		missing = append(missing, id)
	}
	if len(missing) > 0 {
		cacheEpoch := hotcache.Epoch(s.spaceCache)
		st, err := s.store()
		if err != nil {
			return n.Name
		}
		rows, err := datastore.FindAll[struct {
			NodeID string `json:"nodeId"`
			Name   string `json:"name"`
		}](
			ctx,
			st.Collection(colNodes),
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.In("nodeId", missing...),
				datastore.Exists("deletedAt", false),
			),
			datastore.WithProjection("nodeId", "name"),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return n.Name
		}
		for _, row := range rows {
			names[row.NodeID] = row.Name
			s.cacheNodeName(ctx, spaceID, row.NodeID, row.Name, cacheEpoch)
		}
	}
	parts := make([]string, 0, len(n.AncestorIDs)+1)
	for _, id := range n.AncestorIDs {
		if nm, ok := names[id]; ok {
			parts = append(parts, nm)
		}
	}
	parts = append(parts, n.Name)
	return strings.Join(parts, "/")
}

func (s *Store) spaceNodeCounts(ctx context.Context, st datastore.Store, docs []spaceDoc) map[string][2]int64 {
	counts := make(map[string][2]int64, len(docs))
	if len(docs) == 0 {
		return counts
	}
	missing := make([]string, 0, len(docs))
	revBySpace := make(map[string]int64, len(docs))
	cacheEpoch := hotcache.Epoch(s.spaceCache)
	for _, d := range docs {
		revBySpace[d.SpaceID] = d.HeadRevision
		if s.spaceCache != nil {
			key := fmt.Sprintf("cnt:%s:%d", d.SpaceID, d.HeadRevision)
			if raw, ok := s.spaceCache.Get(ctx, key); ok {
				if c, ok2 := raw.([2]int64); ok2 {
					counts[d.SpaceID] = c
					continue
				}
			}
		}
		missing = append(missing, d.SpaceID)
	}
	if len(missing) == 0 {
		return counts
	}
	buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
		Collection: colNodes,
		Filter: datastore.And(
			datastore.In("spaceId", missing...),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		GroupFields: []string{"spaceId", "kind"},
	})
	if err != nil {
		return counts
	}
	for _, id := range missing {
		counts[id] = [2]int64{0, 0}
	}
	for _, b := range buckets {
		sid := b.Keys["spaceId"]
		c := counts[sid]
		if b.Keys["kind"] == api.NodeKindFolder {
			c[1] += b.Count
		} else {
			c[0] += b.Count
		}
		counts[sid] = c
	}
	if s.spaceCache != nil {
		for _, id := range missing {
			key := fmt.Sprintf("cnt:%s:%d", id, revBySpace[id])
			hotcache.SetIfEpoch(ctx, s.spaceCache, key, hotcache.Entry{Value: counts[id], TTL: 120 * time.Second}, cacheEpoch)
		}
	}
	return counts
}

func (s *Store) batchACLEpochs(ctx context.Context, spaceIDs []string) map[string]int64 {
	if s.acl == nil || len(spaceIDs) == 0 {
		return nil
	}
	if b, ok := s.acl.(batchACLEpochs); ok {
		if m, err := b.SpaceACLEpochs(ctx, spaceIDs); err == nil {
			return m
		}
	}
	out := make(map[string]int64, len(spaceIDs))
	for _, id := range spaceIDs {
		ep, _ := s.acl.SpaceACLEpoch(ctx, id)
		out[id] = ep
	}
	return out
}

// --- Space CRUD ---

func (s *Store) ownerTeamImplicitManageEnabled(ctx context.Context) bool {
	if s.runtimeCfg == nil {
		return true
	}
	cfg, _, err := runtimecfg.Load(ctx, s.runtimeCfg, "access.acl", struct {
		OwnerTeamManagerImplicitManage bool `json:"ownerTeamManagerImplicitManage"`
	}{OwnerTeamManagerImplicitManage: true})
	if err != nil {
		return true
	}
	return cfg.OwnerTeamManagerImplicitManage
}

func (s *Store) ListSpaces(ctx context.Context, actor api.Actor, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	var filters []datastore.Filter
	if !includeArchived {
		filters = append(filters, datastore.Exists("archivedAt", false))
	}
	// Never leak other users' personal Drive spaces in ListSpaces (even for SuperAdmin).
	filters = append(filters, datastore.Or(
		datastore.Ne("spaceKind", api.SpaceKindPersonal),
		datastore.Eq("ownerAccountId", actor.AccountID),
	))
	if !actor.SuperAdmin {
		ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []api.Space{}, 0, nil
		}
		filters = append(filters, datastore.In("spaceId", ids...))
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.And(filters...)
	skip := int64((page - 1) * pageSize)
	var total int64
	var docs []spaceDoc
	cacheEpoch := hotcache.Epoch(s.spaceCache)
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colSpaces, filter, &total),
		datastore.FindAllOp(colSpaces, filter, &docs,
			datastore.WithSort(datastore.Asc("name"), datastore.Asc("spaceId")),
			datastore.WithSkip(skip),
			datastore.WithLimit(int64(pageSize)),
			datastore.WithPrimaryRead(),
		),
	}); err != nil {
		return nil, 0, err
	}
	spaceIDs := make([]string, 0, len(docs))
	for _, d := range docs {
		spaceIDs = append(spaceIDs, d.SpaceID)
		if s.spaceCache != nil {
			hotcache.SetIfEpoch(ctx, s.spaceCache, d.SpaceID, hotcache.Entry{Value: d}, cacheEpoch)
		}
	}
	counts := s.spaceNodeCounts(ctx, st, docs)
	epochs := s.batchACLEpochs(ctx, spaceIDs)
	out := make([]api.Space, 0, len(docs))
	for _, d := range docs {
		dec, _ := s.evalNode(ctx, d.SpaceID, "", nil, actor)
		sp := toSpace(d, epochs[d.SpaceID], dec.Capabilities)
		if c, ok := counts[d.SpaceID]; ok {
			sp.FileCount = c[0]
			sp.FolderCount = c[1]
		}
		out = append(out, sp)
	}
	s.enrichSpacesGovernance(ctx, out)
	return out, total, nil
}

func (s *Store) AdminListSpaces(ctx context.Context, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	return s.AdminListSpacesFiltered(ctx, "", includeArchived, page, pageSize)
}

func (s *Store) AdminListSpacesFiltered(ctx context.Context, query string, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	status := "active"
	if includeArchived {
		status = "all"
	}
	return s.AdminListSpacesByFilter(ctx, api.AdminSpaceFilter{
		Query:  query,
		Status: status,
	}, page, pageSize)
}

func (s *Store) CreateSpace(ctx context.Context, in api.CreateSpaceInput) (api.Space, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Space{}, api.ErrForbidden
	}
	if !in.Actor.SuperAdmin && !in.BypassUserQuota && in.Actor.AccountID != "" {
		cfg := cfgpkg.Load(ctx, s.runtimeCfg)
		if cfg.MaxSpacesPerUser > 0 {
			st, err := s.store()
			if err != nil {
				return api.Space{}, err
			}
			owned, err := st.Collection(colSpaces).Count(ctx, datastore.And(
				datastore.Eq("ownerAccountId", in.Actor.AccountID),
				datastore.Eq("archivedAt", nil),
			))
			if err != nil {
				return api.Space{}, err
			}
			if owned >= int64(cfg.MaxSpacesPerUser) {
				return api.Space{}, api.ErrUserSpaceQuotaExceeded
			}
		}
	}
	slug := spaces.NormalizeSlug(in.Slug)
	name := strings.TrimSpace(in.Name)
	if !spaces.ValidSlug(slug) || !spaces.ValidSpaceName(name) {
		return api.Space{}, api.ErrInvalidInput
	}
	// Apply optional blueprint defaults prior to inserting the space document.
	var appliedBP spaceBlueprintDoc
	var hasBP bool
	if strings.TrimSpace(in.BlueprintID) != "" {
		bp, found, bpErr := s.loadBlueprint(ctx, in.BlueprintID)
		if bpErr != nil {
			return api.Space{}, bpErr
		}
		if !found {
			return api.Space{}, api.ErrNotFound
		}
		appliedBP = bp
		hasBP = true
		if in.TrashRetentionDays <= 0 && bp.DefaultTrashRetentionDays > 0 {
			in.TrashRetentionDays = bp.DefaultTrashRetentionDays
		}
		if in.QuotaBytes <= 0 && bp.DefaultQuotaBytes > 0 {
			in.QuotaBytes = bp.DefaultQuotaBytes
		}
		if !in.WatermarkEnabled && bp.DefaultWatermarkEnabled {
			in.WatermarkEnabled = true
		}
		if !in.WatermarkOnDownload && bp.DefaultWatermarkOnDownload {
			in.WatermarkOnDownload = true
		}
		if strings.TrimSpace(in.WatermarkTemplate) == "" && bp.DefaultWatermarkTemplate != "" {
			in.WatermarkTemplate = bp.DefaultWatermarkTemplate
		}
		if strings.TrimSpace(in.Icon) == "" && bp.Icon != "" {
			in.Icon = bp.Icon
		}
	}
	retention := in.TrashRetentionDays
	if retention <= 0 {
		retention = defaultTrashRetentionDays
	}
	if retention > 3650 {
		return api.Space{}, api.ErrInvalidInput
	}
	if in.QuotaBytes < 0 {
		return api.Space{}, api.ErrInvalidInput
	}
	warnPct := in.QuotaWarningPercent
	if warnPct == 0 {
		warnPct = 80
	}
	if warnPct < 1 || warnPct > 100 {
		return api.Space{}, api.ErrInvalidInput
	}
	ownerTeamID := strings.TrimSpace(in.OwnerTeamID)
	coOwnerTeamIDs := make([]string, 0, len(in.CoOwnerTeamIDs))
	for _, raw := range in.CoOwnerTeamIDs {
		tid := strings.TrimSpace(raw)
		if tid != "" && tid != ownerTeamID && !slices.Contains(coOwnerTeamIDs, tid) {
			coOwnerTeamIDs = append(coOwnerTeamIDs, tid)
		}
	}
	allRefTeams := combineStewardTeamIDs(ownerTeamID, coOwnerTeamIDs)
	for _, g := range in.SharedTeamGrants {
		if tid := strings.TrimSpace(g.TeamID); tid != "" && !slices.Contains(allRefTeams, tid) {
			allRefTeams = append(allRefTeams, tid)
		}
	}
	if err := s.validateReferencedTeams(ctx, allRefTeams); err != nil {
		return api.Space{}, err
	}
	spaceID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Space{}, err
	}
	cleanIgnorePatterns, ok := spaces.ValidateUploadIgnorePatterns(in.UploadIgnorePatterns)
	if !ok {
		return api.Space{}, api.ErrInvalidInput
	}
	cleanIgnorePresets, ok := spaces.SanitizeUploadIgnorePresets(in.UploadIgnorePresets)
	if !ok {
		return api.Space{}, api.ErrInvalidInput
	}
	doc := spaceDoc{
		SpaceID:                   spaceID,
		Slug:                      slug,
		Name:                      name,
		Description:               strings.TrimSpace(in.Description),
		Icon:                      strings.TrimSpace(in.Icon),
		HeadRevision:              0,
		TrashRetentionDays:        retention,
		MaxFileSizeBytes:          in.MaxFileSizeBytes,
		WatermarkEnabled:          in.WatermarkEnabled,
		WatermarkOnDownload:       in.WatermarkOnDownload,
		WatermarkTemplate:         spaces.NormalizeWatermarkTemplate(in.WatermarkTemplate),
		DefaultSensitivityLabelID: strings.TrimSpace(in.DefaultSensitivityLabelID),
		UploadIgnorePatterns:      cleanIgnorePatterns,
		UploadIgnorePresets:       cleanIgnorePresets,
		UploadIgnoreEnforced:      in.UploadIgnoreEnforced,
		OwnerAccountID:            in.Actor.AccountID,
		OwnerTeamID:               ownerTeamID,
		CoOwnerTeamIDs:            coOwnerTeamIDs,
		QuotaBytes:                in.QuotaBytes,
		QuotaWarningPercent:       warnPct,
		CreatedAt:                 in.Now,
		UpdatedAt:                 in.Now,
	}
	stewardTeamIDs := combineStewardTeamIDs(doc.OwnerTeamID, doc.CoOwnerTeamIDs)
	pubPreset := strings.TrimSpace(in.PublicAccessPreset)
	if pubPreset == "" {
		pubPreset = cfgpkg.Load(ctx, s.runtimeCfg).DefaultPublicAccessPreset
	}
	err = s.withACLLifecycle(
		ctx,
		func(txCtx context.Context, st datastore.Store) error {
			if err := st.Collection(colSpaces).Insert(txCtx, doc); err != nil {
				if errors.Is(err, datastore.ErrDuplicateKey) {
					return api.ErrSlugTaken
				}
				return err
			}
			return nil
		},
		func(hookCtx context.Context) error {
			if err := s.aclLifecycle.InitSpaceOwner(hookCtx, spaceID, in.Actor.AccountID, in.Now); err != nil {
				return err
			}
			if govInit, ok := s.aclLifecycle.(aclSpaceGovernanceInitializer); ok {
				grants := make([]InitialTeamGrant, 0, len(in.SharedTeamGrants))
				for _, g := range in.SharedTeamGrants {
					grants = append(grants, InitialTeamGrant{
						TeamID:          g.TeamID,
						PresetKey:       g.PresetKey,
						TeamRoleScope:   g.TeamRoleScope,
						IncludeSubteams: g.IncludeSubteams,
					})
				}
				return govInit.InitSpaceGovernanceRules(hookCtx, SpaceGovernanceInitInput{
					SpaceID:            spaceID,
					StewardTeamIDs:     stewardTeamIDs,
					MemberPreset:       in.OwnerTeamMemberPreset,
					PublicAccessPreset: pubPreset,
					SharedTeamGrants:   grants,
					ActorAccountID:     in.Actor.AccountID,
					Now:                in.Now,
				})
			}
			if doc.OwnerTeamID != "" {
				if deptInit, ok := s.aclLifecycle.(aclDepartmentSpaceInitializer); ok {
					return deptInit.InitDepartmentSpaceRules(hookCtx, spaceID, doc.OwnerTeamID, in.OwnerTeamMemberPreset, in.Actor.AccountID, in.Now)
				}
			}
			return nil
		},
		func(compCtx context.Context, st datastore.Store) error {
			_, err := st.Collection(colSpaces).DeleteOne(compCtx, datastore.Eq("spaceId", spaceID))
			return err
		},
	)
	if err != nil {
		return api.Space{}, err
	}
	if hasBP {
		s.scaffoldSpaceFromBlueprint(ctx, spaceID, name, appliedBP, in.Actor, in.Now)
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, spaceID)
	dec, _ := s.evalNode(ctx, spaceID, "", nil, in.Actor)
	s.emitDomainEvent(ctx, "space.created", spaceID, "", in.Actor.AccountID, map[string]any{"slug": slug, "name": name})
	return toSpace(doc, ep, dec.Capabilities), nil
}

func (s *Store) GetSpace(ctx context.Context, spaceID string, actor api.Actor) (api.Space, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.Space{}, api.ErrForbidden
	}
	doc, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	dec, err := s.evalNode(ctx, spaceID, "", nil, actor)
	if err != nil {
		return api.Space{}, err
	}
	if !hasCap(dec, capBrowse) {
		ids, accErr := s.accessibleSpaceIDs(ctx, actor.AccountID)
		if accErr != nil || !slices.Contains(ids, spaceID) {
			return api.Space{}, api.ErrNotFound
		}
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, spaceID)
	sp := toSpace(doc, ep, dec.Capabilities)
	if st, stErr := s.store(); stErr == nil {
		if c, ok := s.spaceNodeCounts(ctx, st, []spaceDoc{doc})[spaceID]; ok {
			sp.FileCount = c[0]
			sp.FolderCount = c[1]
		}
	}
	single := []api.Space{sp}
	s.enrichSpacesGovernance(ctx, single)
	return single[0], nil
}

func (s *Store) UpdateSpace(ctx context.Context, in api.UpdateSpaceInput) (api.Space, error) {
	curSpace, err := s.loadActiveSpace(ctx, in.SpaceID)
	if err != nil {
		return api.Space{}, err
	}
	if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, "", nil, in.Actor, capManageACL); err != nil {
		return api.Space{}, err
	}
	upd := datastore.NewUpdate().Set("updatedAt", in.Now)
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if !spaces.ValidSpaceName(n) {
			return api.Space{}, api.ErrInvalidInput
		}
		upd = upd.Set("name", n)
	}
	if in.Description != nil {
		upd = upd.Set("description", strings.TrimSpace(*in.Description))
	}
	if in.Icon != nil {
		upd = upd.Set("icon", strings.TrimSpace(*in.Icon))
	}
	if in.Cover != nil {
		upd = upd.Set("cover", strings.TrimSpace(*in.Cover))
	}
	if in.HomeAnnouncement != nil {
		upd = upd.Set("homeAnnouncement", strings.TrimSpace(*in.HomeAnnouncement))
	}
	if in.DefaultSortMode != nil {
		mode := strings.TrimSpace(*in.DefaultSortMode)
		if mode != api.SortModeManual && mode != api.SortModeName && mode != api.SortModeUpdated {
			return api.Space{}, api.ErrInvalidInput
		}
		upd = upd.Set("defaultSortMode", mode)
	}
	if in.TrashRetentionDays != nil {
		if *in.TrashRetentionDays < 1 || *in.TrashRetentionDays > 3650 {
			return api.Space{}, api.ErrInvalidInput
		}
		if *in.TrashRetentionDays < curSpace.TrashRetentionDays {
			if err := s.checkRetention(ctx, in.SpaceID, "", nil, curSpace.OwnerAccountID, curSpace.CreatedAt, "trash_policy", in.Actor.SuperAdmin); err != nil {
				return api.Space{}, err
			}
		}
		upd = upd.Set("trashRetentionDays", *in.TrashRetentionDays)
	}
	if in.MaxFileSizeBytes != nil {
		if *in.MaxFileSizeBytes < 0 {
			return api.Space{}, api.ErrInvalidInput
		}
		upd = upd.Set("maxFileSizeBytes", *in.MaxFileSizeBytes)
	}
	if in.WatermarkEnabled != nil {
		upd = upd.Set("watermarkEnabled", *in.WatermarkEnabled)
	}
	if in.WatermarkOnDownload != nil {
		upd = upd.Set("watermarkOnDownload", *in.WatermarkOnDownload)
	}
	if in.WatermarkTemplate != nil {
		upd = upd.Set("watermarkTemplate", spaces.NormalizeWatermarkTemplate(*in.WatermarkTemplate))
	}
	if in.DefaultSensitivityLabelID != nil {
		lbl := strings.TrimSpace(*in.DefaultSensitivityLabelID)
		if lbl == "" {
			upd = upd.Unset("defaultSensitivityLabelId")
		} else {
			upd = upd.Set("defaultSensitivityLabelId", lbl)
		}
	}
	if in.UploadIgnorePatterns != nil {
		cleanPatterns, valid := spaces.ValidateUploadIgnorePatterns(*in.UploadIgnorePatterns)
		if !valid {
			return api.Space{}, api.ErrInvalidInput
		}
		if strings.TrimSpace(cleanPatterns) == "" {
			upd = upd.Unset("uploadIgnorePatterns")
		} else {
			upd = upd.Set("uploadIgnorePatterns", cleanPatterns)
		}
	}
	if in.HasUploadIgnorePresets {
		cleanPresets, valid := spaces.SanitizeUploadIgnorePresets(in.UploadIgnorePresets)
		if !valid {
			return api.Space{}, api.ErrInvalidInput
		}
		if len(cleanPresets) == 0 {
			upd = upd.Unset("uploadIgnorePresets")
		} else {
			upd = upd.Set("uploadIgnorePresets", cleanPresets)
		}
	}
	if in.UploadIgnoreEnforced != nil {
		upd = upd.Set("uploadIgnoreEnforced", *in.UploadIgnoreEnforced)
	}
	oldStewards := combineStewardTeamIDs(curSpace.OwnerTeamID, curSpace.CoOwnerTeamIDs)
	nextOwnerTeamID := curSpace.OwnerTeamID
	nextCoOwnerTeamIDs := slices.Clone(curSpace.CoOwnerTeamIDs)
	stewardsChanged := false
	if in.OwnerTeamID != nil {
		nextOwnerTeamID = strings.TrimSpace(*in.OwnerTeamID)
		upd = upd.Set("ownerTeamId", nextOwnerTeamID)
		if nextOwnerTeamID != curSpace.OwnerTeamID {
			stewardsChanged = true
		}
	}
	if in.HasCoOwnerTeamIDs {
		cleaned := make([]string, 0, len(in.CoOwnerTeamIDs))
		for _, raw := range in.CoOwnerTeamIDs {
			tid := strings.TrimSpace(raw)
			if tid != "" && tid != nextOwnerTeamID && !slices.Contains(cleaned, tid) {
				cleaned = append(cleaned, tid)
			}
		}
		nextCoOwnerTeamIDs = cleaned
		if len(cleaned) == 0 {
			upd = upd.Unset("coOwnerTeamIds")
		} else {
			upd = upd.Set("coOwnerTeamIds", cleaned)
		}
		if !slices.Equal(cleaned, curSpace.CoOwnerTeamIDs) {
			stewardsChanged = true
		}
	} else if in.OwnerTeamID != nil && nextOwnerTeamID != "" && slices.Contains(nextCoOwnerTeamIDs, nextOwnerTeamID) {
		cleaned := make([]string, 0, len(nextCoOwnerTeamIDs))
		for _, id := range nextCoOwnerTeamIDs {
			if id != nextOwnerTeamID {
				cleaned = append(cleaned, id)
			}
		}
		nextCoOwnerTeamIDs = cleaned
		if len(cleaned) == 0 {
			upd = upd.Unset("coOwnerTeamIds")
		} else {
			upd = upd.Set("coOwnerTeamIds", cleaned)
		}
	}
	newStewards := combineStewardTeamIDs(nextOwnerTeamID, nextCoOwnerTeamIDs)
	if stewardsChanged {
		if err := s.validateReferencedTeams(ctx, newStewards); err != nil {
			return api.Space{}, err
		}
	}
	if in.QuotaBytes != nil {
		if *in.QuotaBytes < 0 {
			return api.Space{}, api.ErrInvalidInput
		}
		upd = upd.Set("quotaBytes", *in.QuotaBytes)
	}
	if in.QuotaWarningPercent != nil {
		if *in.QuotaWarningPercent < 1 || *in.QuotaWarningPercent > 100 {
			return api.Space{}, api.ErrInvalidInput
		}
		upd = upd.Set("quotaWarningPercent", *in.QuotaWarningPercent)
	}
	var updated spaceDoc
	var aclHook func(context.Context) error
	if stewardsChanged {
		if govSync, ok := s.aclLifecycle.(aclSpaceGovernanceInitializer); ok {
			aclHook = func(hookCtx context.Context) error {
				return govSync.SyncSpaceStewardRules(hookCtx, in.SpaceID, oldStewards, newStewards, in.OwnerTeamMemberPreset, in.SyncDepartmentACL, in.Actor.AccountID, in.Now)
			}
		}
	}
	err = s.withACLLifecycle(
		ctx,
		func(txCtx context.Context, st datastore.Store) error {
			found, uErr := st.Collection(colSpaces).FindOneAndUpdate(
				txCtx,
				datastore.Eq("spaceId", in.SpaceID),
				upd,
				&updated,
				datastore.WithReturnAfter(true),
			)
			if uErr != nil {
				return uErr
			}
			if !found {
				return api.ErrNotFound
			}
			return nil
		},
		aclHook,
		nil,
	)
	if err != nil {
		return api.Space{}, err
	}
	s.invalidateSpaceMeta(in.SpaceID)
	ep, _ := s.acl.SpaceACLEpoch(ctx, in.SpaceID)
	dec, _ := s.evalNode(ctx, in.SpaceID, "", nil, in.Actor)
	single := []api.Space{toSpace(updated, ep, dec.Capabilities)}
	s.enrichSpacesGovernance(ctx, single)
	return single[0], nil
}

func (s *Store) ArchiveSpace(ctx context.Context, spaceID string, actor api.Actor, now int64) error {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
		return err
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(colSpaces).UpdateOne(
		ctx,
		datastore.Eq("spaceId", spaceID),
		datastore.NewUpdate().Set("archivedAt", now).Set("updatedAt", now),
	)
	if err == nil {
		s.invalidateSpaceMeta(spaceID)
		s.emitDomainEvent(ctx, "space.archived", spaceID, "", actor.AccountID, nil)
	}
	return err
}

func (s *Store) UnarchiveSpace(ctx context.Context, spaceID string, actor api.Actor, now int64) (api.Space, error) {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return api.Space{}, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
		return api.Space{}, err
	}
	st, err := s.store()
	if err != nil {
		return api.Space{}, err
	}
	var updated spaceDoc
	found, err := st.Collection(colSpaces).FindOneAndUpdate(
		ctx,
		datastore.Eq("spaceId", spaceID),
		datastore.NewUpdate().Unset("archivedAt").Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Space{}, err
	}
	if !found {
		return api.Space{}, api.ErrNotFound
	}
	s.invalidateSpaceMeta(spaceID)
	ep, _ := s.acl.SpaceACLEpoch(ctx, spaceID)
	dec, _ := s.evalNode(ctx, spaceID, "", nil, actor)
	sp := toSpace(updated, ep, dec.Capabilities)
	if c, ok := s.spaceNodeCounts(ctx, st, []spaceDoc{updated})[spaceID]; ok {
		sp.FileCount = c[0]
		sp.FolderCount = c[1]
	}
	s.emitDomainEvent(ctx, "space.unarchived", spaceID, "", actor.AccountID, nil)
	return sp, nil
}

// --- Tree Browsing, Preview/Download Isolation, Search & Bookmarks ---

func (s *Store) resolvePathToParent(ctx context.Context, st datastore.Store, spaceID, relPath string) (nodeDoc, bool, error) {
	segs, ok := spaces.SplitRelPath(relPath)
	if !ok {
		return nodeDoc{}, false, api.ErrInvalidName
	}
	parentID := ""
	var cur nodeDoc
	col := st.Collection(colNodes)
	// rtt-guard:bounded path traversal bounded by URL path depth
	for _, seg := range segs {
		_, norm, valid := spaces.ValidateNodeName(seg)
		if !valid {
			return nodeDoc{}, false, api.ErrInvalidName
		}
		found, err := col.FindOne(
			ctx,
			datastore.And(
				datastore.Eq("spaceId", spaceID),
				datastore.Eq("parentId", parentID),
				datastore.Eq("normalizedName", norm),
				datastore.Eq("active", true),
				datastore.Exists("deletedAt", false),
			),
			&cur,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return nodeDoc{}, false, err
		}
		if !found {
			return nodeDoc{}, false, nil
		}
		parentID = cur.NodeID
	}
	return cur, true, nil
}

func (s *Store) ListTree(ctx context.Context, spaceID, parentID, relPath string, actor api.Actor, page, pageSize int) ([]api.Node, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return nil, 0, err
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	targetParentID := strings.TrimSpace(parentID)
	if targetParentID == "" && strings.TrimSpace(relPath) != "" {
		foundNode, found, err := s.resolvePathToParent(ctx, st, spaceID, relPath)
		if err != nil {
			return nil, 0, err
		}
		if !found {
			return nil, 0, api.ErrNotFound
		}
		if !canHostChildNodes(foundNode) {
			return nil, 0, api.ErrNotAFolder
		}
		targetParentID = foundNode.NodeID
	}
	// Check visibility of target parent directory (allow either browse OR traverseOnly!).
	if targetParentID != "" {
		parent, err := s.loadActiveNode(ctx, spaceID, targetParentID)
		if err != nil {
			return nil, 0, err
		}
		if !canHostChildNodes(parent) {
			return nil, 0, api.ErrNotAFolder
		}
		pDec, err := s.evalNode(ctx, spaceID, parent.NodeID, parent.AncestorIDs, actor)
		if err != nil {
			return nil, 0, err
		}
		if !hasCap(pDec, capBrowse) && !pDec.TraverseOnly {
			return nil, 0, api.ErrNotFound
		}
	} else if !actor.SuperAdmin {
		ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil || !slices.Contains(ids, spaceID) {
			return nil, 0, api.ErrNotFound
		}
	}

	all, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("parentId", targetParentID),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		datastore.WithSort(datastore.Desc("kind"), datastore.Asc("normalizedName")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	targets := make([]ACLNodeTarget, 0, len(all))
	for _, d := range all {
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	decisions, err := s.acl.EvaluateBatch(ctx, spaceID, actor.AccountID, actor.SuperAdmin, targets)
	if err != nil {
		return nil, 0, err
	}
	visible := make([]api.Node, 0, len(all))
	for _, d := range all {
		dec := decisions[d.NodeID]
		if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
			continue
		}
		visible = append(visible, toNode(d, dec))
	}
	sortTreeNodes(visible)
	total := int64(len(visible))
	start := (page - 1) * pageSize
	if start >= len(visible) {
		return []api.Node{}, total, nil
	}
	end := min(start+pageSize, len(visible))
	pageNodes := visible[start:end]
	s.hydrateShortcuts(ctx, st, actor, pageNodes)
	s.hydrateHasChildren(ctx, st, spaceID, pageNodes)
	return pageNodes, total, nil
}

func (s *Store) GetNode(ctx context.Context, spaceID, nodeID string, actor api.Actor) (api.Node, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return api.Node{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.Node{}, err
	}
	dec, err := s.evalNode(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor)
	if err != nil {
		return api.Node{}, err
	}
	if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
		return api.Node{}, api.ErrNotFound
	}
	out := toNode(doc, dec)
	if st, stErr := s.store(); stErr == nil {
		slice := []api.Node{out}
		s.hydrateShortcuts(ctx, st, actor, slice)
		s.hydrateHasChildren(ctx, st, spaceID, slice)
		out = slice[0]
	}
	return out, nil
}

func (s *Store) GetBreadcrumbs(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.Breadcrumb, error) {
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return nil, err
	}
	dec, err := s.evalNode(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor)
	if err != nil {
		return nil, err
	}
	if !hasCap(dec, capBrowse) && !dec.TraverseOnly {
		return nil, api.ErrNotFound
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	ids := append(slices.Clone(doc.AncestorIDs), doc.NodeID)
	docs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("nodeId", ids...)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]nodeDoc, len(docs))
	targets := make([]ACLNodeTarget, 0, len(docs))
	for _, d := range docs {
		byID[d.NodeID] = d
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	decisions, err := s.acl.EvaluateBatch(ctx, spaceID, actor.AccountID, actor.SuperAdmin, targets)
	if err != nil {
		return nil, err
	}
	out := make([]api.Breadcrumb, 0, len(ids))
	for _, id := range ids {
		d, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, api.Breadcrumb{
			NodeID:       d.NodeID,
			Name:         d.Name,
			TraverseOnly: decisions[d.NodeID].TraverseOnly,
		})
	}
	return out, nil
}

func (s *Store) resolveFileBlob(ctx context.Context, doc nodeDoc, versionNo *int64, actor api.Actor, dec ACLDecision) (string, int64, string, int64, error) {
	if versionNo == nil || *versionNo <= 0 || *versionNo == doc.CurrentVersionNo {
		return doc.BlobHash, doc.SizeBytes, doc.MIMEType, doc.CurrentVersionNo, nil
	}
	if !hasCap(dec, capHistoryView) {
		return "", 0, "", 0, api.ErrForbidden
	}
	st, err := s.store()
	if err != nil {
		return "", 0, "", 0, err
	}
	var v versionDoc
	found, err := st.Collection(colVersions).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", doc.SpaceID),
			datastore.Eq("nodeId", doc.NodeID),
			datastore.Eq("versionNo", *versionNo),
		),
		&v,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return "", 0, "", 0, err
	}
	if !found {
		return "", 0, "", 0, api.ErrNotFound
	}
	return v.BlobHash, v.SizeBytes, v.MIMEType, v.VersionNo, nil
}

func (s *Store) streamGrantTTL(ctx context.Context) time.Duration {
	return loadStreamGrantTTL(ctx, s.runtimeCfg)
}

func (s *Store) maxInlineTextBytes(ctx context.Context) int64 {
	return cfgpkg.Load(ctx, s.runtimeCfg).MaxInlineTextBytes
}

func (s *Store) officeClientPreviewPolicy(ctx context.Context) (viewerMode, watermarkDeliveryMode string) {
	def := struct {
		OfficeClientViewerMode string `json:"officeClientViewerMode"`
		WatermarkDeliveryMode  string `json:"watermarkDeliveryMode"`
	}{
		OfficeClientViewerMode: docpreview.ClientViewerAlwaysWithOverlay,
		WatermarkDeliveryMode:  docpreview.WatermarkDeliveryTiered,
	}
	if s == nil || s.runtimeCfg == nil {
		return def.OfficeClientViewerMode, def.WatermarkDeliveryMode
	}
	cfg, _, err := runtimecfg.Load(ctx, s.runtimeCfg, "preview.renderer", def)
	if err != nil {
		return def.OfficeClientViewerMode, def.WatermarkDeliveryMode
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.OfficeClientViewerMode))
	switch mode {
	case docpreview.ClientViewerDisabled, docpreview.ClientViewerDownloadAllowedOnly, docpreview.ClientViewerAlwaysWithOverlay:
	default:
		mode = docpreview.ClientViewerAlwaysWithOverlay
	}
	wmMode := strings.ToLower(strings.TrimSpace(cfg.WatermarkDeliveryMode))
	switch wmMode {
	case docpreview.WatermarkDeliveryTiered, docpreview.WatermarkDeliveryServerAlways:
	default:
		wmMode = docpreview.WatermarkDeliveryTiered
	}
	return mode, wmMode
}

func (s *Store) officeClientViewerMode(ctx context.Context) string {
	mode, _ := s.officeClientPreviewPolicy(ctx)
	return mode
}

func (s *Store) CreatePreviewSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor api.Actor) (api.PreviewSession, error) {
	return s.CreatePreviewSessionWithPurpose(ctx, spaceID, nodeID, versionNo, "view", actor)
}

func (s *Store) CreatePreviewSessionWithPurpose(ctx context.Context, spaceID, nodeID string, versionNo *int64, purpose string, actor api.Actor) (api.PreviewSession, error) {
	if !actor.ScopeAllowed("files:preview") {
		return api.PreviewSession{}, api.ErrForbidden
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.PreviewSession{}, err
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.PreviewSession{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.PreviewSession{}, api.ErrNotAFile
	}
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capPreview)
	if err != nil {
		return api.PreviewSession{}, err
	}
	sensPol, labelIDs, err := s.resolveNodeSensitivityWithLabels(ctx, sp, doc)
	if err != nil {
		return api.PreviewSession{}, err
	}
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.PreviewSession{}, err
	}
	wmEnabled := sp.WatermarkEnabled || sensPol.ForceWatermark
	wm := s.watermarkText(sp, doc.Name, actor, sensPol.ForceWatermark)
	canDownload := hasCap(dec, capDownload) && !sensPol.DisableDownload
	forceRaster := false
	if s.sensitivity != nil && len(labelIDs) > 0 {
		if rp, ok := s.sensitivity.(rasterSensitivityResolver); ok {
			if reqRaster, rErr := rp.RequiresRasterPreview(ctx, labelIDs); rErr == nil && reqRaster {
				forceRaster = true
			}
		}
	}
	allowClientWM := canDownload && !sensPol.ForceWatermark && !forceRaster
	grantIn := StreamGrantInput{
		SHA256:        hash,
		Filename:      doc.Name,
		MIMEType:      mime,
		AccountID:     actor.AccountID,
		WatermarkText: wm,
		TTL:           s.streamGrantTTL(ctx),
	}
	var grant PresignedGrant
	if allowClientWM {
		if rg, ok := s.blobGrants.(rawPreviewGrants); ok {
			grant, err = rg.IssueTieredPreviewGrant(ctx, grantIn)
		} else {
			grant, err = s.blobGrants.IssuePreviewGrant(ctx, grantIn)
		}
	} else {
		grant, err = s.blobGrants.IssuePreviewGrant(ctx, grantIn)
	}
	if err != nil {
		return api.PreviewSession{}, err
	}
	mintRawStream := false
	if doc.PreviewKind == "office" {
		clientMode, wmDeliveryMode := s.officeClientPreviewPolicy(ctx)
		serverBurnRequired := wmEnabled && wmDeliveryMode == docpreview.WatermarkDeliveryServerAlways
		switch clientMode {
		case docpreview.ClientViewerDisabled:
			mintRawStream = false
		case docpreview.ClientViewerAlwaysWithOverlay:
			mintRawStream = !forceRaster
		default: // download_allowed_only
			mintRawStream = allowClientWM && !serverBurnRequired
		}
	}
	rawStreamURL := ""
	if mintRawStream {
		if rg, ok := s.blobGrants.(rawPreviewGrants); ok {
			if rawGrant, rErr := rg.IssueRawPreviewGrant(ctx, grantIn); rErr == nil {
				rawStreamURL = rawGrant.URL
			}
		}
	}
	if !strings.EqualFold(strings.TrimSpace(purpose), "embed") {
		s.trackNodeMetric(spaceID, doc.NodeID, 1, 0, 0)
	}
	return api.PreviewSession{
		NodeID:           doc.NodeID,
		VersionNo:        ver,
		Filename:         doc.Name,
		MIMEType:         mime,
		PreviewKind:      doc.PreviewKind,
		SizeBytes:        size,
		StreamURL:        grant.URL,
		RawStreamURL:     rawStreamURL,
		ExpiresAt:        grant.ExpiresAt,
		WatermarkEnabled: wmEnabled,
		WatermarkText:    wm,
		CanDownload:      canDownload,
	}, nil
}

func (s *Store) ReadTextContent(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor api.Actor) (api.TextContent, error) {
	if !actor.ScopeAllowed("files:preview") {
		return api.TextContent{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.TextContent{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.TextContent{}, api.ErrNotAFile
	}
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capPreview)
	if err != nil {
		return api.TextContent{}, err
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.TextContent{}, err
	}
	sensPol, err := s.resolveNodeSensitivity(ctx, sp, doc)
	if err != nil {
		return api.TextContent{}, err
	}
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.TextContent{}, err
	}
	maxBytes := s.maxInlineTextBytes(ctx)
	if maxBytes > 0 && size > maxBytes {
		return api.TextContent{}, api.ErrContentTooLarge
	}
	data, _, err := s.blobs.ReadBounded(ctx, hash, maxBytes)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return api.TextContent{}, err
		}
		lowerErr := strings.ToLower(err.Error())
		if strings.Contains(lowerErr, "exceeds") || strings.Contains(lowerErr, "too large") {
			return api.TextContent{}, api.ErrContentTooLarge
		}
		return api.TextContent{}, err
	}
	s.trackNodeMetric(spaceID, doc.NodeID, 1, 0, 0)
	wmEnabled := sp.WatermarkEnabled || sensPol.ForceWatermark
	return api.TextContent{
		WatermarkEnabled: wmEnabled,
		WatermarkText:    s.watermarkText(sp, doc.Name, actor, sensPol.ForceWatermark),
		NodeID:           doc.NodeID,
		VersionNo:        ver,
		Name:             doc.Name,
		MIMEType:         mime,
		PreviewKind:      doc.PreviewKind,
		SizeBytes:        size,
		Content:          string(data),
		CanEdit:          hasCap(dec, capEdit),
		CanDownload:      hasCap(dec, capDownload) && !sensPol.DisableDownload,
	}, nil
}

func (s *Store) CreateDownloadSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor api.Actor) (api.DownloadSession, error) {
	if !actor.ScopeAllowed("files:download") {
		return api.DownloadSession{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.DownloadSession{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.DownloadSession{}, api.ErrNotAFile
	}
	// STRICT: requires capDownload (preview-only users are explicitly denied with 403!).
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capDownload)
	if err != nil {
		return api.DownloadSession{}, err
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.DownloadSession{}, err
	}
	sensPol, err := s.resolveNodeSensitivity(ctx, sp, doc)
	if err != nil {
		return api.DownloadSession{}, err
	}
	var effPolicy EffectiveNodePolicy
	if s.policyEval != nil {
		if p, e := s.policyEval.EffectiveNodePolicy(ctx, spaceID, doc.NodeID, doc.AncestorIDs); e == nil {
			effPolicy = p
		}
	}
	if err := s.checkDownloadPolicyWithSensitivity(ctx, doc, actor, effPolicy, sensPol); err != nil {
		return api.DownloadSession{}, err
	}
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.DownloadSession{}, err
	}
	dlWatermark := ""
	if (sp.WatermarkEnabled && sp.WatermarkOnDownload) || sensPol.ForceWatermark {
		dlWatermark = s.watermarkText(sp, doc.Name, actor, sensPol.ForceWatermark)
	}
	grantInput := StreamGrantInput{
		SHA256:        hash,
		Filename:      doc.Name,
		MIMEType:      mime,
		AccountID:     actor.AccountID,
		WatermarkText: dlWatermark,
		TTL:           s.streamGrantTTL(ctx),
	}
	allowedCIDRs := intersectAllowedCIDRs(effPolicy.AllowedCIDRs, sensPol.AllowedCidrs)
	var grant PresignedGrant
	if len(allowedCIDRs) > 0 {
		if cidrsSigner, ok := s.blobGrants.(blobGrantsWithCIDRs); ok {
			grant, err = cidrsSigner.IssueDownloadGrantWithCIDRs(ctx, grantInput, allowedCIDRs)
		} else {
			grant, err = s.blobGrants.IssueDownloadGrant(ctx, grantInput)
		}
	} else {
		grant, err = s.blobGrants.IssueDownloadGrant(ctx, grantInput)
	}
	if err != nil {
		return api.DownloadSession{}, err
	}
	s.trackNodeMetric(spaceID, doc.NodeID, 0, 1, 0)
	return api.DownloadSession{
		NodeID:      doc.NodeID,
		VersionNo:   ver,
		Filename:    doc.Name,
		MIMEType:    mime,
		SHA256:      hash,
		SizeBytes:   size,
		DownloadURL: grant.URL,
		ExpiresAt:   grant.ExpiresAt,
	}, nil
}

func (s *Store) SearchNodes(ctx context.Context, spaceID, query, kind string, actor api.Actor, page, pageSize int) ([]api.Node, int64, error) {
	return s.SearchNodesFiltered(ctx, spaceID, query, kind, api.SearchFilters{}, actor, page, pageSize)
}

func hasAnySearchFacet(f api.SearchFilters) bool {
	return len(f.Tags) > 0 ||
		strings.TrimSpace(f.MIMEPrefix) != "" ||
		f.UpdatedAfter > 0 ||
		f.UpdatedBefore > 0 ||
		strings.TrimSpace(f.UpdatedBy) != "" ||
		strings.TrimSpace(f.OwnerAccountID) != "" ||
		strings.TrimSpace(f.LifecycleStatus) != "" ||
		f.ReviewDueBefore > 0 ||
		len(f.Properties) > 0 ||
		f.MinBytes > 0 ||
		f.MaxBytes > 0
}

func (s *Store) SearchNodesFiltered(ctx context.Context, spaceID, query, kind string, filters api.SearchFilters, actor api.Actor, page, pageSize int) ([]api.Node, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	kw := strings.TrimSpace(query)
	if (kw == "" && !hasAnySearchFacet(filters)) || len(kw) > 128 {
		return nil, 0, api.ErrInvalidInput
	}
	var allowedSpaces []string
	if spaceID != "" {
		allowedSpaces = []string{spaceID}
	} else if !actor.SuperAdmin {
		ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []api.Node{}, 0, nil
		}
		allowedSpaces = ids
	}
	if s.search != nil && kw != "" {
		var ftRes FulltextSearchResult
		var ftErr error
		if fp, ok := s.search.(fulltextFilteredProvider); ok {
			ftRes, ftErr = fp.SearchFiltered(ctx, kw, allowedSpaces, kind, SearchFilters{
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
			}, actor.AccountID, actor.SuperAdmin, page, pageSize)
		} else {
			ftRes, ftErr = s.search.Search(ctx, kw, allowedSpaces, kind, actor.AccountID, actor.SuperAdmin, page, pageSize)
		}
		if ftErr == nil && len(ftRes.Hits) > 0 {
			st, err := s.store()
			if err != nil {
				return nil, 0, err
			}
			hitNodeIDs := make([]string, 0, len(ftRes.Hits))
			for _, h := range ftRes.Hits {
				hitNodeIDs = append(hitNodeIDs, h.NodeID)
			}
			docs, err := datastore.FindAll[nodeDoc](
				ctx,
				st.Collection(colNodes),
				datastore.And(datastore.In("nodeId", hitNodeIDs...), datastore.Exists("deletedAt", false)),
				datastore.WithPrimaryRead(),
			)
			if err == nil {
				byID := make(map[string]nodeDoc, len(docs))
				bySpace := make(map[string][]nodeDoc)
				for _, d := range docs {
					byID[d.NodeID] = d
					bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
				}
				decisions := make(map[string]ACLDecision, len(docs))
				resolvedPaths := make(map[string]string, len(docs))
				lookup := NewNodeLookup(s.handle)
				for sid, list := range bySpace {
					targets := make([]ACLNodeTarget, 0, len(list))
					details := make([]api.NodeDetail, 0, len(list))
					for _, d := range list {
						targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
						details = append(details, toNodeDetail(d))
					}
					if m, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets); eErr == nil {
						for k, v := range m {
							decisions[k] = v
						}
					}
					if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
						for k, v := range pMap {
							resolvedPaths[k] = v
						}
					}
				}
				visible := make([]api.Node, 0, len(ftRes.Hits))
				for _, hit := range ftRes.Hits {
					d, ok := byID[hit.NodeID]
					if !ok {
						continue
					}
					dec := decisions[d.NodeID]
					if !hasCap(dec, capBrowse) {
						continue
					}
					n := toNode(d, dec)
					n.Score = hit.Score
					n.Path = resolvedPaths[d.NodeID]
					if hasCap(dec, capPreview) {
						n.Snippet = hit.Snippet
					}
					visible = append(visible, n)
				}
				if len(visible) > 0 {
					return visible, ftRes.Total, nil
				}
			}
		}
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	dsFilters := []datastore.Filter{
		datastore.Exists("deletedAt", false),
	}
	if kw != "" {
		dsFilters = append(dsFilters, datastore.Or(
			datastore.ContainsFold("name", kw),
			datastore.ArrayContains("tags", kw),
		))
	}
	if len(allowedSpaces) > 0 {
		dsFilters = append(dsFilters, datastore.In("spaceId", allowedSpaces...))
	}
	if kind == api.NodeKindFile || kind == api.NodeKindFolder {
		dsFilters = append(dsFilters, datastore.Eq("kind", kind))
	}
	for _, tag := range filters.Tags {
		if t := strings.TrimSpace(tag); t != "" {
			dsFilters = append(dsFilters, datastore.ArrayContains("tags", t))
		}
	}
	if ub := strings.TrimSpace(filters.UpdatedBy); ub != "" {
		dsFilters = append(dsFilters, datastore.Eq("updatedBy", ub))
	}
	if own := strings.TrimSpace(filters.OwnerAccountID); own != "" {
		dsFilters = append(dsFilters, datastore.Eq("ownerAccountId", own))
	}
	if ls := normalizeLifecycleStatus(filters.LifecycleStatus); ls != "" {
		dsFilters = append(dsFilters, datastore.Eq("lifecycleStatus", ls))
	}
	if filters.ReviewDueBefore > 0 {
		dsFilters = append(dsFilters, datastore.Gt("nextReviewAt", int64(0)), datastore.Lte("nextReviewAt", filters.ReviewDueBefore))
	}
	if filters.UpdatedAfter > 0 {
		dsFilters = append(dsFilters, datastore.Gte("updatedAt", filters.UpdatedAfter))
	}
	if filters.UpdatedBefore > 0 {
		dsFilters = append(dsFilters, datastore.Lte("updatedAt", filters.UpdatedBefore))
	}
	if filters.MinBytes > 0 {
		dsFilters = append(dsFilters, datastore.Gte("sizeBytes", filters.MinBytes))
	}
	if filters.MaxBytes > 0 {
		dsFilters = append(dsFilters, datastore.Lte("sizeBytes", filters.MaxBytes))
	}
	ordered, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(dsFilters...),
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithLimit(500),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	mimePrefix := strings.ToLower(strings.TrimSpace(filters.MIMEPrefix))
	if mimePrefix != "" || len(filters.Properties) > 0 {
		matched := ordered[:0]
		for _, d := range ordered {
			if mimePrefix != "" && !strings.HasPrefix(strings.ToLower(d.MIMEType), mimePrefix) {
				continue
			}
			if !matchesPropertyFilters(d.CustomProperties, filters.Properties) {
				continue
			}
			matched = append(matched, d)
		}
		ordered = matched
	}
	bySpace := make(map[string][]nodeDoc)
	for _, d := range ordered {
		bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
	}
	decisions := make(map[string]ACLDecision, len(ordered))
	resolvedPaths := make(map[string]string, len(ordered))
	lookup := NewNodeLookup(s.handle)
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		details := make([]api.NodeDetail, 0, len(list))
		for _, d := range list {
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
			details = append(details, toNodeDetail(d))
		}
		m, err := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets)
		if err != nil {
			return nil, 0, err
		}
		for k, v := range m {
			decisions[k] = v
		}
		if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
			for k, v := range pMap {
				resolvedPaths[k] = v
			}
		}
	}
	visible := make([]api.Node, 0, len(ordered))
	for _, d := range ordered {
		dec := decisions[d.NodeID]
		if !hasCap(dec, capBrowse) {
			continue
		}
		n := toNode(d, dec)
		n.Path = resolvedPaths[d.NodeID]
		visible = append(visible, n)
	}
	total := int64(len(visible))
	start := (page - 1) * pageSize
	if start >= len(visible) {
		return []api.Node{}, total, nil
	}
	end := min(start+pageSize, len(visible))
	return visible[start:end], total, nil
}

func (s *Store) ListBookmarks(ctx context.Context, actor api.Actor) ([]api.Bookmark, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[bookmarkDoc](
		ctx,
		st.Collection(colBookmarks),
		datastore.Eq("accountId", actor.AccountID),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(100),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(docs) == 0 {
		return []api.Bookmark{}, err
	}
	nodeIDs := make([]string, 0, len(docs))
	spaceIDs := make([]string, 0, len(docs))
	for _, d := range docs {
		nodeIDs = append(nodeIDs, d.NodeID)
		if !slices.Contains(spaceIDs, d.SpaceID) {
			spaceIDs = append(spaceIDs, d.SpaceID)
		}
	}
	nodeDocs, err := datastore.FindAll[nodeDoc](
		ctx,
		st.Collection(colNodes),
		datastore.And(datastore.In("nodeId", nodeIDs...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	nodes := make(map[string]nodeDoc, len(nodeDocs))
	for _, n := range nodeDocs {
		nodes[n.NodeID] = n
	}
	spaceNames := make(map[string]string, len(spaceIDs))
	if len(spaceIDs) > 0 {
		if spDocs, spErr := datastore.FindAll[spaceDoc](
			ctx,
			st.Collection(colSpaces),
			datastore.In("spaceId", spaceIDs...),
		); spErr == nil {
			for _, sp := range spDocs {
				spaceNames[sp.SpaceID] = sp.Name
			}
		}
	}
	out := make([]api.Bookmark, 0, len(docs))
	for _, b := range docs {
		n, ok := nodes[b.NodeID]
		if !ok {
			continue
		}
		dec, err := s.evalNode(ctx, n.SpaceID, n.NodeID, n.AncestorIDs, actor)
		if err != nil || !hasCap(dec, capBrowse) {
			continue
		}
		out = append(out, api.Bookmark{
			AccountID: b.AccountID,
			SpaceID:   b.SpaceID,
			SpaceName: spaceNames[b.SpaceID],
			NodeID:    b.NodeID,
			NodeName:  n.Name,
			NodeKind:  n.Kind,
			CreatedAt: b.CreatedAt,
		})
	}
	return out, nil
}

func (s *Store) ListRecentActivity(ctx context.Context, actor api.Actor, limit int) ([]api.RecentActivityItem, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	filters := []datastore.Filter{datastore.Exists("archivedAt", false)}
	if !actor.SuperAdmin {
		ids, err := s.accessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return []api.RecentActivityItem{}, nil
		}
		filters = append(filters, datastore.In("spaceId", ids...))
	}
	type spaceLite struct {
		SpaceID string `ds:"spaceId" json:"spaceId"`
		Name    string `ds:"name" json:"name"`
	}
	spacesLite, err := datastore.FindAll[spaceLite](
		ctx,
		st.Collection(colSpaces),
		datastore.And(filters...),
		datastore.WithLimit(100),
		datastore.WithProjection("spaceId", "name"),
	)
	if err != nil {
		return nil, err
	}
	if len(spacesLite) == 0 {
		return []api.RecentActivityItem{}, nil
	}
	allowedSpaceIDs := make([]string, 0, len(spacesLite))
	spaceNames := make(map[string]string, len(spacesLite))
	for _, sp := range spacesLite {
		if !actor.SuperAdmin {
			dec, _ := s.evalNode(ctx, sp.SpaceID, "", nil, actor)
			if !hasCap(dec, capBrowse) {
				continue
			}
		}
		allowedSpaceIDs = append(allowedSpaceIDs, sp.SpaceID)
		spaceNames[sp.SpaceID] = sp.Name
	}
	if len(allowedSpaceIDs) == 0 {
		return []api.RecentActivityItem{}, nil
	}
	docs, err := datastore.FindAll[revisionDoc](
		ctx,
		st.Collection(colRevisions),
		datastore.In("spaceId", allowedSpaceIDs...),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.RecentActivityItem, 0, len(docs))
	for _, r := range docs {
		item := api.RecentActivityItem{
			SpaceID:        r.SpaceID,
			SpaceName:      spaceNames[r.SpaceID],
			RevisionNo:     r.RevisionNo,
			ActorAccountID: r.ActorAccountID,
			Source:         r.Source,
			Summary:        r.Summary,
			CreatedAt:      r.CreatedAt,
		}
		if len(r.Changes) > 0 {
			first := r.Changes[0]
			item.NodeID = first.NodeID
			item.Op = first.Op
			p := strings.TrimSpace(first.Path)
			if p == "" {
				p = strings.TrimSpace(first.OldPath)
			}
			if p != "" {
				item.NodeName = path.Base(p)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) AddBookmark(ctx context.Context, accountID, spaceID, nodeID string, actor api.Actor, now int64) error {
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capBrowse); err != nil {
		return err
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(colBookmarks).UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
		),
		datastore.NewUpdate().
			SetOnInsert("accountId", accountID).
			SetOnInsert("spaceId", spaceID).
			SetOnInsert("nodeId", nodeID).
			SetOnInsert("createdAt", now),
		datastore.WithUpsert(true),
	)
	return err
}

func (s *Store) RemoveBookmark(ctx context.Context, accountID, spaceID, nodeID string) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(colBookmarks).DeleteOne(
		ctx,
		datastore.And(
			datastore.Eq("accountId", accountID),
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", nodeID),
		),
	)
	return err
}

type maintenanceOps struct {
	router        datastore.Router
	handle        datastore.Handle
	aclLifecycle  ACLLifecycle
	broker        realtime.Broker
	retention     RetentionGuard
	runtimeCfg    runtimecfg.Reader
	notifications NotificationsDispatcher
	blobs         BlobStore
	events        domainevents.Dispatcher
	clock         clock.Source
}

func NewMaintenanceOps(router datastore.Router, aclLifecycle ACLLifecycle) api.MaintenanceOps {
	return NewMaintenanceOpsWithBroker(router, aclLifecycle, nil)
}

func NewMaintenanceOpsWithBroker(router datastore.Router, aclLifecycle ACLLifecycle, broker realtime.Broker) api.MaintenanceOps {
	var handle datastore.Handle
	if router != nil {
		handle = router.For(OwnerID)
	}
	return &maintenanceOps{router: router, handle: handle, aclLifecycle: aclLifecycle, broker: broker}
}

func NewMaintenanceOpsFull(router datastore.Router, aclLifecycle ACLLifecycle, broker realtime.Broker, retention RetentionGuard, runtimeCfg runtimecfg.Reader, notifications NotificationsDispatcher, blobs BlobStore) api.MaintenanceOps {
	return NewMaintenanceOpsWithEvents(router, aclLifecycle, broker, retention, runtimeCfg, notifications, blobs, nil, nil)
}

func NewMaintenanceOpsWithEvents(router datastore.Router, aclLifecycle ACLLifecycle, broker realtime.Broker, retention RetentionGuard, runtimeCfg runtimecfg.Reader, notifications NotificationsDispatcher, blobs BlobStore, events domainevents.Dispatcher, clk clock.Source) api.MaintenanceOps {
	var handle datastore.Handle
	if router != nil {
		handle = router.For(OwnerID)
	}
	return &maintenanceOps{
		router:        router,
		handle:        handle,
		aclLifecycle:  aclLifecycle,
		broker:        broker,
		retention:     retention,
		runtimeCfg:    runtimeCfg,
		notifications: notifications,
		blobs:         blobs,
		events:        events,
		clock:         clk,
	}
}

func (m *maintenanceOps) broadcastMetaPurge() {
	if m == nil || m.broker == nil {
		return
	}
	if raw, err := json.Marshal(spaceMetaInvalidMsg{SpaceID: ""}); err == nil {
		pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		// Best-effort cluster space metadata purge after maintenance usage mutation.
		_ = m.broker.Publish(pubCtx, spacesMetaInvalidChannel, raw)
		cancel()
	}
}

func (m *maintenanceOps) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	if m == nil || m.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	st, err := m.handle.Store()
	if err != nil {
		return nil, err
	}
	return ReferencedBlobHashes(ctx, st)
}

func (m *maintenanceOps) PurgeExpiredTrash(ctx context.Context, now int64) (int64, error) {
	if m == nil || m.router == nil || m.handle == nil {
		return 0, datastore.ErrUnavailable
	}
	n, err := PurgeExpiredTrashWithRetention(ctx, m.router, m.handle, m.aclLifecycle, m.retention, now)
	if err == nil && n > 0 {
		m.broadcastMetaPurge()
	}
	return n, err
}

func (m *maintenanceOps) ReconcileAllUsage(ctx context.Context, now int64) (int64, error) {
	if m == nil || m.handle == nil {
		return 0, datastore.ErrUnavailable
	}
	n, err := ReconcileAllUsage(ctx, m.handle, now)
	if err == nil {
		if n > 0 {
			m.broadcastMetaPurge()
		}
		// Refresh today's capacity snapshot bucket after usage reconciliation.
		_, _ = m.RecordCapacitySnapshot(ctx, now)
	}
	return n, err
}

func (m *maintenanceOps) SendReviewReminders(ctx context.Context, now int64) (int64, error) {
	return SendReviewReminders(ctx, m.handle, m.runtimeCfg, m.notifications, now)
}

func (m *maintenanceOps) RecordCapacitySnapshot(ctx context.Context, now int64) (api.StorageCapacitySnapshot, error) {
	if m == nil || m.handle == nil {
		return api.StorageCapacitySnapshot{}, datastore.ErrUnavailable
	}
	st, err := m.handle.Store()
	if err != nil {
		return api.StorageCapacitySnapshot{}, err
	}
	docs, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.All())
	if err != nil {
		return api.StorageCapacitySnapshot{}, err
	}
	usage := api.GlobalStorageUsage{TotalSpaces: int64(len(docs))}
	for _, d := range docs {
		usage.LogicalUsedBytes += max(d.LogicalUsedBytes, 0)
		usage.TrashUsedBytes += max(d.TrashUsedBytes, 0)
		usage.HistoryUsedBytes += max(d.HistoryUsedBytes, 0)
	}
	if statsProv, ok := m.blobs.(blobPhysicalStatsProvider); ok {
		if phys, pErr := statsProv.GlobalPhysicalStats(ctx); pErr == nil {
			usage.UniquePhysicalBytes = phys.UniquePhysicalBytes
			usage.BlobCount = phys.BlobCount
		}
	}
	return recordCapacitySnapshotRaw(ctx, m.handle, m.runtimeCfg, usage, now)
}

// CleanupAccountPersonalData removes user-private bookmarks, recent-node history, and share
// receipts when an account is anonymized or hard-deleted, while preserving shared enterprise
// spaces, documents, versions, and comments intact.
func CleanupAccountPersonalData(ctx context.Context, handle datastore.Handle, accountID string) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || handle == nil {
		return nil
	}
	st, err := handle.Store()
	if err != nil {
		return err
	}
	filter := datastore.Eq("accountId", accountID)
	return st.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := st.Collection(colBookmarks).DeleteMany(txCtx, filter); err != nil {
			return err
		}
		if _, err := st.Collection(colUserRecent).DeleteMany(txCtx, filter); err != nil {
			return err
		}
		if _, err := st.Collection(colShareReceipts).DeleteMany(txCtx, filter); err != nil {
			return err
		}
		return nil
	})
}

// RevokeAccountShares revokes all active external/internal share links created by accountID.
func RevokeAccountShares(ctx context.Context, handle datastore.Handle, accountID string, now int64) (int64, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || handle == nil {
		return 0, nil
	}
	st, err := handle.Store()
	if err != nil {
		return 0, err
	}
	return st.Collection(colShares).UpdateMany(
		ctx,
		datastore.And(
			datastore.Eq("createdBy", accountID),
			datastore.Or(datastore.Eq("revokedAt", nil), datastore.Exists("revokedAt", false)),
		),
		datastore.NewUpdate().Set("revokedAt", now),
	)
}

// InspectAccountSpacesImpact counts spaces owned, active nodes owned, and active shares created by accountID.
func InspectAccountSpacesImpact(ctx context.Context, handle datastore.Handle, accountID string, now int64) (ownedSpaces, ownedNodes, activeShares int64, err error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || handle == nil {
		return 0, 0, 0, nil
	}
	st, err := handle.Store()
	if err != nil {
		return 0, 0, 0, err
	}
	ownedSpaces, err = st.Collection(colSpaces).Count(ctx, datastore.Eq("ownerAccountId", accountID))
	if err != nil {
		return 0, 0, 0, err
	}
	ownedNodes, err = st.Collection(colNodes).Count(ctx, datastore.And(
		datastore.Eq("ownerAccountId", accountID),
		datastore.Eq("active", true),
	))
	if err != nil {
		return 0, 0, 0, err
	}
	activeShares, err = st.Collection(colShares).Count(ctx, datastore.And(
		datastore.Eq("createdBy", accountID),
		datastore.Or(datastore.Eq("revokedAt", nil), datastore.Exists("revokedAt", false)),
		datastore.Or(datastore.Eq("expiresAt", nil), datastore.Exists("expiresAt", false), datastore.Gt("expiresAt", now)),
	))
	if err != nil {
		return 0, 0, 0, err
	}
	return ownedSpaces, ownedNodes, activeShares, nil
}

type aclOwnerTransferrer interface {
	TransferSpaceOwner(ctx context.Context, spaceID, fromAccountID, toAccountID, keepPreviousAs, actorID string, now int64) error
}

// TransferSpaceOwnership reassigns a single space's ownerAccountId and updates space-level ACL
// ownership atomically (co-located tx when shared datastore, compensating fallback when split)
// and invalidates cached space metadata immediately.
func (s *Store) TransferSpaceOwnership(ctx context.Context, spaceID, targetAccountID, keepPreviousAs, actorID string, now int64) (api.Space, string, error) {
	spaceID = strings.TrimSpace(spaceID)
	targetAccountID = strings.TrimSpace(targetAccountID)
	if spaceID == "" || targetAccountID == "" {
		return api.Space{}, "", api.ErrInvalidInput
	}
	switch strings.ToLower(strings.TrimSpace(keepPreviousAs)) {
	case "", "editor", "viewer", "none":
	default:
		return api.Space{}, "", api.ErrInvalidInput
	}
	if s.shareAccounts != nil {
		statuses, sErr := s.shareAccounts.BatchStatusByAccountIDs(ctx, []string{targetAccountID})
		if sErr == nil {
			st, found := statuses[targetAccountID]
			if !found || !accountStatusIsActive(classifyAccountStatus(st, found)) {
				return api.Space{}, "", api.ErrTargetAccountInactive
			}
		}
	}
	var prevOwner string
	var updated spaceDoc
	err := s.withACLLifecycle(
		ctx,
		func(txCtx context.Context, st datastore.Store) error {
			col := st.Collection(colSpaces)
			var existing spaceDoc
			found, err := col.FindOne(txCtx, datastore.Eq("spaceId", spaceID), &existing, datastore.WithOnePrimaryRead())
			if err != nil {
				return err
			}
			if !found {
				return api.ErrNotFound
			}
			prevOwner = existing.OwnerAccountID
			found, err = col.FindOneAndUpdate(
				txCtx,
				datastore.Eq("spaceId", spaceID),
				datastore.NewUpdate().Set("ownerAccountId", targetAccountID).Set("updatedAt", now),
				&updated,
				datastore.WithReturnAfter(true),
			)
			if err != nil {
				return err
			}
			if !found {
				return api.ErrNotFound
			}
			return nil
		},
		func(hookCtx context.Context) error {
			if tr, ok := s.aclLifecycle.(aclOwnerTransferrer); ok {
				return tr.TransferSpaceOwner(hookCtx, spaceID, prevOwner, targetAccountID, keepPreviousAs, actorID, now)
			}
			return s.aclLifecycle.InitSpaceOwner(hookCtx, spaceID, targetAccountID, now)
		},
		func(compCtx context.Context, st datastore.Store) error {
			_, err := st.Collection(colSpaces).UpdateOne(
				compCtx,
				datastore.Eq("spaceId", spaceID),
				datastore.NewUpdate().Set("ownerAccountId", prevOwner),
			)
			return err
		},
	)
	if err != nil {
		return api.Space{}, prevOwner, err
	}
	s.invalidateSpaceMeta(spaceID)
	return toSpace(updated, 0, nil), prevOwner, nil
}

// TransferAccountOwnedAssets transfers all spaces (and optionally active nodes) owned by fromAccountID to targetAccountID.
func (s *Store) TransferAccountOwnedAssets(ctx context.Context, fromAccountID, targetAccountID, keepPreviousAs string, includeNodes bool, actorID string, now int64) (transferredSpaces, transferredNodes int64, spaceIDs []string, err error) {
	return s.TransferAccountOwnedAssetsWithScope(ctx, fromAccountID, targetAccountID, keepPreviousAs, "all", includeNodes, actorID, now)
}
