package store

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	colSpaces    = "kb_spaces"
	colNodes     = "kb_nodes"
	colVersions  = "kb_node_versions"
	colRevisions = "kb_space_revisions"
	colShares    = "kb_shares"
	colBookmarks = "kb_bookmarks"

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

// --- BSON Documents ---

type spaceDoc struct {
	SpaceID            string `bson:"spaceId"`
	Slug               string `bson:"slug"`
	Name               string `bson:"name"`
	Description        string `bson:"description,omitempty"`
	Icon               string `bson:"icon,omitempty"`
	HeadRevision       int64  `bson:"headRevision"`
	TrashRetentionDays int    `bson:"trashRetentionDays"`
	MaxFileSizeBytes   int64  `bson:"maxFileSizeBytes,omitempty"`
	WatermarkEnabled   bool   `bson:"watermarkEnabled"`
	WatermarkTemplate  string `bson:"watermarkTemplate,omitempty"`
	OwnerAccountID     string `bson:"ownerAccountId"`
	ArchivedAt         *int64 `bson:"archivedAt,omitempty"`
	CreatedAt          int64  `bson:"createdAt"`
	UpdatedAt          int64  `bson:"updatedAt"`
}

type nodeDoc struct {
	NodeID           string   `bson:"nodeId"`
	SpaceID          string   `bson:"spaceId"`
	ParentID         string   `bson:"parentId"`
	AncestorIDs      []string `bson:"ancestorIds"`
	Name             string   `bson:"name"`
	NormalizedName   string   `bson:"normalizedName"`
	Kind             string   `bson:"kind"`
	CurrentVersionNo int64    `bson:"currentVersionNo"`
	BlobHash         string   `bson:"blobHash,omitempty"`
	SizeBytes        int64    `bson:"sizeBytes"`
	MIMEType         string   `bson:"mimeType,omitempty"`
	PreviewKind      string   `bson:"previewKind,omitempty"`
	ETag             string   `bson:"etag,omitempty"`
	Tags             []string `bson:"tags,omitempty"`
	CreatedBy        string   `bson:"createdBy"`
	CreatedAt        int64    `bson:"createdAt"`
	UpdatedBy        string   `bson:"updatedBy"`
	UpdatedAt        int64    `bson:"updatedAt"`
	Active           bool     `bson:"active"`
	DeletedAt        *int64   `bson:"deletedAt,omitempty"`
	DeletedBy        string   `bson:"deletedBy,omitempty"`
	DeleteBatchID    string   `bson:"deleteBatchId,omitempty"`
	OriginalParentID string   `bson:"originalParentId,omitempty"`
	OriginalPath     string   `bson:"originalPath,omitempty"`
}

type versionDoc struct {
	VersionID      string `bson:"versionId"`
	SpaceID        string `bson:"spaceId"`
	NodeID         string `bson:"nodeId"`
	VersionNo      int64  `bson:"versionNo"`
	RevisionNo     int64  `bson:"revisionNo"`
	BlobHash       string `bson:"blobHash"`
	SizeBytes      int64  `bson:"sizeBytes"`
	MIMEType       string `bson:"mimeType"`
	ActorAccountID string `bson:"actorAccountId"`
	Source         string `bson:"source"`
	ChangeNote     string `bson:"changeNote,omitempty"`
	CreatedAt      int64  `bson:"createdAt"`
}

type revisionChangeDoc struct {
	Op          string `bson:"op"`
	NodeID      string `bson:"nodeId"`
	Kind        string `bson:"kind"`
	Path        string `bson:"path"`
	OldPath     string `bson:"oldPath,omitempty"`
	ParentID    string `bson:"parentId"`
	OldParentID string `bson:"oldParentId,omitempty"`
	VersionNo   int64  `bson:"versionNo,omitempty"`
	OldBlobHash string `bson:"oldBlobHash,omitempty"`
	NewBlobHash string `bson:"newBlobHash,omitempty"`
	SizeBytes   int64  `bson:"sizeBytes,omitempty"`
}

type revisionDoc struct {
	SpaceID        string              `bson:"spaceId"`
	RevisionNo     int64               `bson:"revisionNo"`
	ActorAccountID string              `bson:"actorAccountId"`
	Source         string              `bson:"source"`
	ClientID       string              `bson:"clientId,omitempty"`
	Summary        string              `bson:"summary,omitempty"`
	Changes        []revisionChangeDoc `bson:"changes"`
	CreatedAt      int64               `bson:"createdAt"`
}

type shareDoc struct {
	ShareID      string `bson:"shareId"`
	TokenHash    string `bson:"tokenHash"`
	SpaceID      string `bson:"spaceId"`
	NodeID       string `bson:"nodeId"`
	Mode         string `bson:"mode"`
	AccessScope  string `bson:"accessScope"`
	PasswordHash string `bson:"passwordHash,omitempty"`
	ExpiresAt    *int64 `bson:"expiresAt,omitempty"`
	MaxViews     int64  `bson:"maxViews,omitempty"`
	ViewCount    int64  `bson:"viewCount"`
	CreatedBy    string `bson:"createdBy"`
	CreatedAt    int64  `bson:"createdAt"`
	RevokedAt    *int64 `bson:"revokedAt,omitempty"`
}

type bookmarkDoc struct {
	AccountID string `bson:"accountId"`
	SpaceID   string `bson:"spaceId"`
	NodeID    string `bson:"nodeId"`
	CreatedAt int64  `bson:"createdAt"`
}

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "spaces",
		Order:    46,
		Suborder: 0,
		Ensure: func(ctx context.Context, conn dbconn.Connection) error {
			db := dbconn.Database(conn)
			if _, err := db.Collection(colSpaces).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "spaceId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true)},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colNodes).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "nodeId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{
					Keys: bson.D{
						{Key: "spaceId", Value: 1},
						{Key: "parentId", Value: 1},
						{Key: "normalizedName", Value: 1},
					},
					Options: options.Index().
						SetName("active_sibling_casefold_unique").
						SetUnique(true).
						SetPartialFilterExpression(bson.M{"active": true}),
				},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "ancestorIds", Value: 1}}},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "deletedAt", Value: 1}}},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "blobHash", Value: 1}}},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colVersions).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "nodeId", Value: 1}, {Key: "versionNo", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "blobHash", Value: 1}}},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colRevisions).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "revisionNo", Value: 1}}, Options: options.Index().SetUnique(true)},
			}); err != nil {
				return err
			}
			if _, err := db.Collection(colShares).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "shareId", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "tokenHash", Value: 1}}, Options: options.Index().SetUnique(true)},
				{Keys: bson.D{{Key: "spaceId", Value: 1}, {Key: "nodeId", Value: 1}}},
			}); err != nil {
				return err
			}
			_, err := db.Collection(colBookmarks).Indexes().CreateMany(ctx, []mongo.IndexModel{
				{Keys: bson.D{{Key: "accountId", Value: 1}, {Key: "spaceId", Value: 1}, {Key: "nodeId", Value: 1}}, Options: options.Index().SetUnique(true)},
			})
			return err
		},
	}
}

// NodeLookupStore is a zero-domain-dependency read-only adapter exposed as spaces.node-lookup@1
// so domains/access/acl can verify node existence and ancestors without creating a cycle.
type NodeLookupStore struct {
	db dbconn.Connection
}

func NewNodeLookup(db dbconn.Connection) *NodeLookupStore {
	return &NodeLookupStore{db: db}
}

func (l *NodeLookupStore) LookupSpace(ctx context.Context, spaceID string) (bool, error) {
	err := dbconn.Database(l.db).Collection(colSpaces, options.Collection().SetReadPreference(readpref.Primary())).
		FindOne(ctx, bson.M{"spaceId": spaceID}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return err == nil, err
}

func (l *NodeLookupStore) LookupNode(ctx context.Context, spaceID, nodeID string) (api.NodeMeta, error) {
	var doc nodeDoc
	err := dbconn.Database(l.db).Collection(colNodes, options.Collection().SetReadPreference(readpref.Primary())).
		FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "deletedAt": bson.M{"$exists": false}},
			options.FindOne().SetProjection(bson.M{"spaceId": 1, "nodeId": 1, "kind": 1, "ancestorIds": 1})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.NodeMeta{Exists: false}, nil
	}
	if err != nil {
		return api.NodeMeta{}, err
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

type Store struct {
	db           dbconn.Connection
	tx           transaction.Transactor
	blobs        BlobStore
	blobGrants   BlobGrants
	acl          ACLEvaluator
	aclLifecycle ACLLifecycle
	realtime     realtime.Publisher
	clock        clock.Source
}

func New(db dbconn.Connection, tx transaction.Transactor, blobs BlobStore, blobGrants BlobGrants, acl ACLEvaluator, aclLifecycle ACLLifecycle, rt realtime.Publisher, clk clock.Source) *Store {
	return &Store{
		db:           db,
		tx:           tx,
		blobs:        blobs,
		blobGrants:   blobGrants,
		acl:          acl,
		aclLifecycle: aclLifecycle,
		realtime:     rt,
		clock:        clk,
	}
}

func (s *Store) LookupSpace(ctx context.Context, spaceID string) (bool, error) {
	return NewNodeLookup(s.db).LookupSpace(ctx, spaceID)
}

func (s *Store) LookupNode(ctx context.Context, spaceID, nodeID string) (api.NodeMeta, error) {
	return NewNodeLookup(s.db).LookupNode(ctx, spaceID, nodeID)
}

func (s *Store) spacesCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colSpaces, options.Collection().SetReadPreference(readpref.Primary()))
}
func (s *Store) nodesCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colNodes, options.Collection().SetReadPreference(readpref.Primary()))
}
func (s *Store) versionsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colVersions, options.Collection().SetReadPreference(readpref.Primary()))
}
func (s *Store) revisionsCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colRevisions, options.Collection().SetReadPreference(readpref.Primary()))
}
func (s *Store) sharesCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colShares, options.Collection().SetReadPreference(readpref.Primary()))
}
func (s *Store) bookmarksCol() *mongo.Collection {
	return dbconn.Database(s.db).Collection(colBookmarks, options.Collection().SetReadPreference(readpref.Primary()))
}

func toSpace(d spaceDoc, epoch int64, caps []string) api.Space {
	if caps == nil {
		caps = []string{}
	}
	return api.Space{
		SpaceID:            d.SpaceID,
		Slug:               d.Slug,
		Name:               d.Name,
		Description:        d.Description,
		Icon:               d.Icon,
		HeadRevision:       d.HeadRevision,
		ACLEpoch:           epoch,
		TrashRetentionDays: d.TrashRetentionDays,
		MaxFileSizeBytes:   d.MaxFileSizeBytes,
		WatermarkEnabled:   d.WatermarkEnabled,
		WatermarkTemplate:  d.WatermarkTemplate,
		OwnerAccountID:     d.OwnerAccountID,
		ArchivedAt:         d.ArchivedAt,
		CreatedAt:          d.CreatedAt,
		UpdatedAt:          d.UpdatedAt,
		EffectiveCaps:      caps,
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
		ETag:             d.ETag,
		Tags:             tags,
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

func (s *Store) publishSpaceUpdated(ctx context.Context, spaceID string, revisionNo int64, source string) {
	if s.realtime == nil {
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"spaceId":      spaceID,
		"headRevision": revisionNo,
		"source":       source,
	})
	_ = realtime.PublishRoom(ctx, s.realtime, "space:"+spaceID, "space.updated", payload)
}

func (s *Store) loadActiveSpace(ctx context.Context, spaceID string) (spaceDoc, error) {
	var d spaceDoc
	err := s.spacesCol().FindOne(ctx, bson.M{"spaceId": spaceID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return spaceDoc{}, api.ErrNotFound
	}
	return d, err
}

func (s *Store) loadActiveNode(ctx context.Context, spaceID, nodeID string) (nodeDoc, error) {
	var d nodeDoc
	err := s.nodesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "nodeId": nodeID, "deletedAt": bson.M{"$exists": false}}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nodeDoc{}, api.ErrNotFound
	}
	return d, err
}

func (s *Store) buildNodePath(ctx context.Context, spaceID string, n nodeDoc) string {
	if len(n.AncestorIDs) == 0 {
		return n.Name
	}
	cur, err := s.nodesCol().Find(ctx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": n.AncestorIDs}}, options.Find().SetProjection(bson.M{"nodeId": 1, "name": 1}))
	if err != nil {
		return n.Name
	}
	defer cur.Close(ctx)
	names := make(map[string]string, len(n.AncestorIDs))
	for cur.Next(ctx) {
		var row struct {
			NodeID string `bson:"nodeId"`
			Name   string `bson:"name"`
		}
		if cur.Decode(&row) == nil {
			names[row.NodeID] = row.Name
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

// --- Space CRUD ---

func (s *Store) ListSpaces(ctx context.Context, actor api.Actor, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	filter := bson.M{}
	if !includeArchived {
		filter["archivedAt"] = bson.M{"$exists": false}
	}
	if !actor.SuperAdmin {
		ids, err := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []api.Space{}, 0, nil
		}
		filter["spaceId"] = bson.M{"$in": ids}
	}
	total, err := s.spacesCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := s.spacesCol().Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "spaceId", Value: 1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.Space, 0, pageSize)
	for cur.Next(ctx) {
		var d spaceDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		dec, _ := s.evalNode(ctx, d.SpaceID, "", nil, actor)
		ep, _ := s.acl.SpaceACLEpoch(ctx, d.SpaceID)
		out = append(out, toSpace(d, ep, dec.Capabilities))
	}
	return out, total, cur.Err()
}

func (s *Store) AdminListSpaces(ctx context.Context, includeArchived bool, page, pageSize int) ([]api.Space, int64, error) {
	filter := bson.M{}
	if !includeArchived {
		filter["archivedAt"] = bson.M{"$exists": false}
	}
	total, err := s.spacesCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	skip := int64((page - 1) * pageSize)
	cur, err := s.spacesCol().Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "spaceId", Value: -1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.Space, 0, pageSize)
	for cur.Next(ctx) {
		var d spaceDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		ep, _ := s.acl.SpaceACLEpoch(ctx, d.SpaceID)
		out = append(out, toSpace(d, ep, nil))
	}
	return out, total, cur.Err()
}

func (s *Store) CreateSpace(ctx context.Context, in api.CreateSpaceInput) (api.Space, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.Space{}, api.ErrForbidden
	}
	slug := spaces.NormalizeSlug(in.Slug)
	name := strings.TrimSpace(in.Name)
	if !spaces.ValidSlug(slug) || !spaces.ValidSpaceName(name) {
		return api.Space{}, api.ErrInvalidInput
	}
	retention := in.TrashRetentionDays
	if retention <= 0 {
		retention = defaultTrashRetentionDays
	}
	if retention > 3650 {
		return api.Space{}, api.ErrInvalidInput
	}
	spaceID, err := spaces.NewID(time.UnixMilli(in.Now))
	if err != nil {
		return api.Space{}, err
	}
	doc := spaceDoc{
		SpaceID:            spaceID,
		Slug:               slug,
		Name:               name,
		Description:        strings.TrimSpace(in.Description),
		Icon:               strings.TrimSpace(in.Icon),
		HeadRevision:       0,
		TrashRetentionDays: retention,
		MaxFileSizeBytes:   in.MaxFileSizeBytes,
		WatermarkEnabled:   in.WatermarkEnabled,
		WatermarkTemplate:  strings.TrimSpace(in.WatermarkTemplate),
		OwnerAccountID:     in.Actor.AccountID,
		CreatedAt:          in.Now,
		UpdatedAt:          in.Now,
	}
	err = s.tx.Within(ctx, func(txCtx context.Context) error {
		if _, err := s.spacesCol().InsertOne(txCtx, doc); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return api.ErrSlugTaken
			}
			return err
		}
		return s.aclLifecycle.InitSpaceOwner(txCtx, spaceID, in.Actor.AccountID, in.Now)
	})
	if err != nil {
		return api.Space{}, err
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, spaceID)
	dec, _ := s.evalNode(ctx, spaceID, "", nil, in.Actor)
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
		ids, accErr := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
		if accErr != nil || !slices.Contains(ids, spaceID) {
			return api.Space{}, api.ErrNotFound
		}
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, spaceID)
	return toSpace(doc, ep, dec.Capabilities), nil
}

func (s *Store) UpdateSpace(ctx context.Context, in api.UpdateSpaceInput) (api.Space, error) {
	if _, err := s.loadActiveSpace(ctx, in.SpaceID); err != nil {
		return api.Space{}, err
	}
	if _, err := s.requireVisibleAndCap(ctx, in.SpaceID, "", nil, in.Actor, capManageACL); err != nil {
		return api.Space{}, err
	}
	set := bson.M{"updatedAt": in.Now}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if !spaces.ValidSpaceName(n) {
			return api.Space{}, api.ErrInvalidInput
		}
		set["name"] = n
	}
	if in.Description != nil {
		set["description"] = strings.TrimSpace(*in.Description)
	}
	if in.Icon != nil {
		set["icon"] = strings.TrimSpace(*in.Icon)
	}
	if in.TrashRetentionDays != nil {
		if *in.TrashRetentionDays < 1 || *in.TrashRetentionDays > 3650 {
			return api.Space{}, api.ErrInvalidInput
		}
		set["trashRetentionDays"] = *in.TrashRetentionDays
	}
	if in.MaxFileSizeBytes != nil {
		if *in.MaxFileSizeBytes < 0 {
			return api.Space{}, api.ErrInvalidInput
		}
		set["maxFileSizeBytes"] = *in.MaxFileSizeBytes
	}
	if in.WatermarkEnabled != nil {
		set["watermarkEnabled"] = *in.WatermarkEnabled
	}
	if in.WatermarkTemplate != nil {
		set["watermarkTemplate"] = strings.TrimSpace(*in.WatermarkTemplate)
	}
	var updated spaceDoc
	if err := s.spacesCol().FindOneAndUpdate(ctx, bson.M{"spaceId": in.SpaceID}, bson.M{"$set": set}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&updated); err != nil {
		return api.Space{}, err
	}
	ep, _ := s.acl.SpaceACLEpoch(ctx, in.SpaceID)
	dec, _ := s.evalNode(ctx, in.SpaceID, "", nil, in.Actor)
	return toSpace(updated, ep, dec.Capabilities), nil
}

func (s *Store) ArchiveSpace(ctx context.Context, spaceID string, actor api.Actor, now int64) error {
	if _, err := s.loadActiveSpace(ctx, spaceID); err != nil {
		return err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, "", nil, actor, capManageACL); err != nil {
		return err
	}
	_, err := s.spacesCol().UpdateOne(ctx, bson.M{"spaceId": spaceID}, bson.M{
		"$set": bson.M{"archivedAt": now, "updatedAt": now},
	})
	return err
}

// --- Tree Browsing, Preview/Download Isolation, Search & Bookmarks ---

func (s *Store) resolvePathToParent(ctx context.Context, spaceID, relPath string) (nodeDoc, bool, error) {
	segs, ok := spaces.SplitRelPath(relPath)
	if !ok {
		return nodeDoc{}, false, api.ErrInvalidName
	}
	parentID := ""
	var cur nodeDoc
	for _, seg := range segs {
		_, norm, valid := spaces.ValidateNodeName(seg)
		if !valid {
			return nodeDoc{}, false, api.ErrInvalidName
		}
		err := s.nodesCol().FindOne(ctx, bson.M{
			"spaceId":        spaceID,
			"parentId":       parentID,
			"normalizedName": norm,
			"deletedAt":      bson.M{"$exists": false},
		}).Decode(&cur)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nodeDoc{}, false, nil
		}
		if err != nil {
			return nodeDoc{}, false, err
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
	targetParentID := strings.TrimSpace(parentID)
	if targetParentID == "" && strings.TrimSpace(relPath) != "" {
		foundNode, found, err := s.resolvePathToParent(ctx, spaceID, relPath)
		if err != nil {
			return nil, 0, err
		}
		if !found {
			return nil, 0, api.ErrNotFound
		}
		if foundNode.Kind != api.NodeKindFolder {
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
		if parent.Kind != api.NodeKindFolder {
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
		ids, err := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil || !slices.Contains(ids, spaceID) {
			return nil, 0, api.ErrNotFound
		}
	}

	cur, err := s.nodesCol().Find(ctx, bson.M{
		"spaceId":   spaceID,
		"parentId":  targetParentID,
		"deletedAt": bson.M{"$exists": false},
	}, options.Find().SetSort(bson.D{{Key: "kind", Value: -1}, {Key: "normalizedName", Value: 1}}))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var all []nodeDoc
	targets := make([]ACLNodeTarget, 0)
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		all = append(all, d)
		targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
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
		// Never leak blob metadata on traverseOnly folder shells.
		visible = append(visible, toNode(d, dec))
	}
	total := int64(len(visible))
	start := (page - 1) * pageSize
	if start >= len(visible) {
		return []api.Node{}, total, nil
	}
	end := min(start+pageSize, len(visible))
	return visible[start:end], total, nil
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
	return toNode(doc, dec), nil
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
	ids := append(slices.Clone(doc.AncestorIDs), doc.NodeID)
	cur, err := s.nodesCol().Find(ctx, bson.M{"spaceId": spaceID, "nodeId": bson.M{"$in": ids}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	byID := make(map[string]nodeDoc, len(ids))
	targets := make([]ACLNodeTarget, 0, len(ids))
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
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
	var v versionDoc
	err := s.versionsCol().FindOne(ctx, bson.M{"spaceId": doc.SpaceID, "nodeId": doc.NodeID, "versionNo": *versionNo}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", 0, "", 0, api.ErrNotFound
	}
	if err != nil {
		return "", 0, "", 0, err
	}
	return v.BlobHash, v.SizeBytes, v.MIMEType, v.VersionNo, nil
}

func (s *Store) CreatePreviewSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor api.Actor) (api.PreviewSession, error) {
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
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.PreviewSession{}, err
	}
	wm := ""
	if sp.WatermarkEnabled {
		wm = actor.Watermark
		if wm == "" {
			wm = actor.AccountID
		}
	}
	grant, err := s.blobGrants.IssuePreviewGrant(ctx, StreamGrantInput{
		SHA256:        hash,
		Filename:      doc.Name,
		MIMEType:      mime,
		AccountID:     actor.AccountID,
		WatermarkText: wm,
		TTL:           defaultStreamGrantTTL,
	})
	if err != nil {
		return api.PreviewSession{}, err
	}
	return api.PreviewSession{
		NodeID:           doc.NodeID,
		VersionNo:        ver,
		Filename:         doc.Name,
		MIMEType:         mime,
		PreviewKind:      doc.PreviewKind,
		SizeBytes:        size,
		StreamURL:        grant.URL,
		ExpiresAt:        grant.ExpiresAt,
		WatermarkEnabled: sp.WatermarkEnabled,
		WatermarkText:    wm,
		CanDownload:      hasCap(dec, capDownload),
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
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.TextContent{}, err
	}
	data, _, err := s.blobs.ReadBounded(ctx, hash, defaultMaxInlineTextBytes)
	if err != nil {
		return api.TextContent{}, api.ErrContentTooLarge
	}
	return api.TextContent{
		NodeID:      doc.NodeID,
		VersionNo:   ver,
		Name:        doc.Name,
		MIMEType:    mime,
		PreviewKind: doc.PreviewKind,
		SizeBytes:   size,
		Content:     string(data),
		CanEdit:     hasCap(dec, capEdit),
		CanDownload: hasCap(dec, capDownload),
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
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.DownloadSession{}, err
	}
	grant, err := s.blobGrants.IssueDownloadGrant(ctx, StreamGrantInput{
		SHA256:    hash,
		Filename:  doc.Name,
		MIMEType:  mime,
		AccountID: actor.AccountID,
		TTL:       defaultStreamGrantTTL,
	})
	if err != nil {
		return api.DownloadSession{}, err
	}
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
	if !actor.ScopeAllowed("spaces:read") {
		return nil, 0, api.ErrForbidden
	}
	kw := strings.TrimSpace(query)
	if kw == "" || len(kw) > 128 {
		return nil, 0, api.ErrInvalidInput
	}
	var allowedSpaces []string
	if spaceID != "" {
		allowedSpaces = []string{spaceID}
	} else if !actor.SuperAdmin {
		ids, err := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			return []api.Node{}, 0, nil
		}
		allowedSpaces = ids
	}
	esc := regexp.QuoteMeta(kw)
	rx := bson.M{"$regex": esc, "$options": "i"}
	filter := bson.M{
		"deletedAt": bson.M{"$exists": false},
		"$or": bson.A{
			bson.M{"name": rx},
			bson.M{"tags": rx},
		},
	}
	if len(allowedSpaces) > 0 {
		filter["spaceId"] = bson.M{"$in": allowedSpaces}
	}
	if kind == api.NodeKindFile || kind == api.NodeKindFolder {
		filter["kind"] = kind
	}
	cur, err := s.nodesCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "updatedAt", Value: -1}}).SetLimit(500))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	bySpace := make(map[string][]nodeDoc)
	var ordered []nodeDoc
	for cur.Next(ctx) {
		var d nodeDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
		ordered = append(ordered, d)
	}
	if err := cur.Err(); err != nil {
		return nil, 0, err
	}
	decisions := make(map[string]ACLDecision, len(ordered))
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		for _, d := range list {
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
		}
		m, err := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets)
		if err != nil {
			return nil, 0, err
		}
		for k, v := range m {
			decisions[k] = v
		}
	}
	visible := make([]api.Node, 0, len(ordered))
	for _, d := range ordered {
		dec := decisions[d.NodeID]
		if !hasCap(dec, capBrowse) {
			continue
		}
		visible = append(visible, toNode(d, dec))
	}
	total := int64(len(visible))
	start := (page - 1) * pageSize
	if start >= len(visible) {
		return []api.Node{}, total, nil
	}
	end := min(start+pageSize, len(visible))
	return visible[start:end], total, nil
}

func (s *Store) ListBookmarks(ctx context.Context, accountID string) ([]api.Bookmark, error) {
	cur, err := s.bookmarksCol().Find(ctx, bson.M{"accountId": accountID}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(100))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var docs []bookmarkDoc
	nodeIDs := make([]string, 0)
	for cur.Next(ctx) {
		var d bookmarkDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		docs = append(docs, d)
		nodeIDs = append(nodeIDs, d.NodeID)
	}
	if err := cur.Err(); err != nil || len(docs) == 0 {
		return []api.Bookmark{}, err
	}
	ncur, err := s.nodesCol().Find(ctx, bson.M{"nodeId": bson.M{"$in": nodeIDs}, "deletedAt": bson.M{"$exists": false}})
	if err != nil {
		return nil, err
	}
	defer ncur.Close(ctx)
	nodes := make(map[string]nodeDoc, len(nodeIDs))
	for ncur.Next(ctx) {
		var n nodeDoc
		if ncur.Decode(&n) == nil {
			nodes[n.NodeID] = n
		}
	}
	out := make([]api.Bookmark, 0, len(docs))
	for _, b := range docs {
		n, ok := nodes[b.NodeID]
		if !ok {
			continue
		}
		dec, err := s.evalNode(ctx, n.SpaceID, n.NodeID, n.AncestorIDs, api.Actor{AccountID: accountID})
		if err != nil || !hasCap(dec, capBrowse) {
			continue
		}
		out = append(out, api.Bookmark{
			AccountID: b.AccountID,
			SpaceID:   b.SpaceID,
			NodeID:    b.NodeID,
			NodeName:  n.Name,
			NodeKind:  n.Kind,
			CreatedAt: b.CreatedAt,
		})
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
	_, err = s.bookmarksCol().UpdateOne(
		ctx,
		bson.M{"accountId": accountID, "spaceId": spaceID, "nodeId": nodeID},
		bson.M{"$setOnInsert": bookmarkDoc{AccountID: accountID, SpaceID: spaceID, NodeID: nodeID, CreatedAt: now}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

func (s *Store) RemoveBookmark(ctx context.Context, accountID, spaceID, nodeID string) error {
	_, err := s.bookmarksCol().DeleteOne(ctx, bson.M{"accountId": accountID, "spaceId": spaceID, "nodeId": nodeID})
	return err
}

type maintenanceOps struct {
	conn         dbconn.Connection
	aclLifecycle ACLLifecycle
}

func NewMaintenanceOps(conn dbconn.Connection, aclLifecycle ACLLifecycle) api.MaintenanceOps {
	return &maintenanceOps{conn: conn, aclLifecycle: aclLifecycle}
}

func (m *maintenanceOps) ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	return ReferencedBlobHashes(ctx, dbconn.Database(m.conn))
}

func (m *maintenanceOps) PurgeExpiredTrash(ctx context.Context, now int64) (int64, error) {
	return PurgeExpiredTrash(ctx, dbconn.Database(m.conn), m.aclLifecycle, now)
}
