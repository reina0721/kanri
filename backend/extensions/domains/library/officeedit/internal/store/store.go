package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/officeedit/internal/config"
)

const (
	OwnerID    = "domains.officeedit"
	colSession = "office_edit_sessions"

	sessionTTL     = 2 * time.Hour
	defaultLockTTL = 60 // minutes

	statusActive    = "active"
	statusSaved     = "saved"
	statusClosed    = "closed"
	statusSaveError = "save_error"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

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
}

type EffectiveNodePolicy = struct {
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
}

type PolicyEvaluator interface {
	EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (EffectiveNodePolicy, error)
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

type SpaceBrief = struct {
	Exists            bool
	SpaceID           string
	Name              string
	WatermarkEnabled  bool
	WatermarkTemplate string
}

type MetadataReader interface {
	GetNodeDetail(ctx context.Context, spaceID, nodeID string) (NodeDetail, error)
	GetSpaceBrief(ctx context.Context, spaceID string) (SpaceBrief, error)
}

type sensitivityLabelIDsReader interface {
	GetNodeSensitivityLabelIDs(ctx context.Context, spaceID, nodeID string) ([]string, error)
}

type SensitivityPolicy = struct {
	LabelID           string
	Key               string
	Name              string
	Color             string
	Rank              int
	ForceWatermark    bool
	ForbidPublicShare bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCidrs      []string
}

type SensitivityResolver interface {
	ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (SensitivityPolicy, error)
}

type RetentionCheckInput = struct {
	SpaceID        string
	NodeID         string
	AncestorIDs    []string
	OwnerAccountID string
	NodeCreatedAt  int64
	Operation      string
	NewTrashDays   int
	ActorIsAdmin   bool
}

type RetentionCheckResult = struct {
	Allowed       bool
	BlockedBy     string
	HoldID        string
	PolicyID      string
	CaseNumber    string
	RetainUntilAt int64
	Reason        string
}

type RetentionGuard interface {
	CheckAllowed(ctx context.Context, in RetentionCheckInput) (RetentionCheckResult, error)
}

type LockCheckResult = struct {
	Allowed       bool
	LockedBy      string
	LockKind      string
	LockExpiresAt int64
}

type LockChecker interface {
	CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (LockCheckResult, error)
}

type LockLease = struct {
	SpaceID   string
	NodeID    string
	HolderID  string
	Kind      string
	ExpiresAt int64
}

type LockCoordinator interface {
	AcquireNodeLock(ctx context.Context, spaceID, nodeID, kind, reason string, ttlMinutes int, accountID string, superAdmin bool) (LockLease, error)
	RenewNodeLock(ctx context.Context, spaceID, nodeID string, ttlMinutes int, accountID string, superAdmin bool) (LockLease, error)
	ReleaseNodeLock(ctx context.Context, spaceID, nodeID string, force bool, accountID string, superAdmin bool) error
}

type BlobInfo = struct {
	SHA256    string
	ObjectKey string
	SizeBytes int64
	MIMEType  string
	CreatedAt int64
}

type BlobStore interface {
	PutBytes(ctx context.Context, data []byte, mimeType, actorID string, now int64) (BlobInfo, error)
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

type BlobGrants interface {
	IssueDownloadGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
}

type rawPreviewGrants interface {
	IssueRawPreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
}

type CommitFileInput = struct {
	SpaceID        string
	NodeID         string
	ParentID       string
	Name           string
	BaseVersionNo  int64
	BlobHash       string
	MIMEType       string
	ChangeNote     string
	Source         string
	ActorAccountID string
	Now            int64
}

type CommitFileResult = struct {
	SpaceID    string
	NodeID     string
	VersionNo  int64
	RevisionNo int64
	BlobHash   string
	SizeBytes  int64
}

type VersionWriter interface {
	CommitFileVersion(ctx context.Context, in CommitFileInput) (CommitFileResult, error)
}

type sessionDoc struct {
	SessionID         string `ds:"sessionId"`
	ProviderID        string `ds:"providerId"`
	CallbackTokenHash string `ds:"callbackTokenHash"`
	DocumentKey       string `ds:"documentKey"`
	SpaceID           string `ds:"spaceId"`
	NodeID            string `ds:"nodeId"`
	ParentID          string `ds:"parentId,omitempty"`
	Filename          string `ds:"filename"`
	MIMEType          string `ds:"mimeType,omitempty"`
	BaseVersionNo     int64  `ds:"baseVersionNo"`
	AccountID         string `ds:"accountId"`
	SuperAdmin        bool   `ds:"superAdmin,omitempty"`
	LockAcquired      bool   `ds:"lockAcquired,omitempty"`
	LockKind          string `ds:"lockKind,omitempty"`
	Status            string `ds:"status"`
	LastVersionNo     int64  `ds:"lastVersionNo,omitempty"`
	CreatedAt         int64  `ds:"createdAt"`
	LastActivityAt    int64  `ds:"lastActivityAt"`
	ExpiresAt         int64  `ds:"expiresAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "library",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colSession},
		Order:       55,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colSession,
			Indexes: []datastore.IndexSpec{
				{Name: "idx_office_edit_token_unique", Keys: []datastore.IndexKey{{Field: "callbackTokenHash"}}, Unique: true},
				{Name: "idx_office_edit_doc_key", Keys: []datastore.IndexKey{{Field: "documentKey"}}},
				{Name: "idx_office_edit_node_status", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "status"}}},
				{Name: "idx_office_edit_expires", Keys: []datastore.IndexKey{{Field: "expiresAt"}}},
			},
		},
	}
}

type Deps struct {
	Handle        datastore.Handle
	Provider      doceditor.Provider
	RuntimeCfg    runtimecfg.Reader
	ACL           ACLEvaluator
	PolicyEval    PolicyEvaluator
	Metadata      MetadataReader
	Sensitivity   SensitivityResolver
	Retention     RetentionGuard
	LockChecker   LockChecker
	LockCoord     LockCoordinator
	Blobs         BlobStore
	BlobGrants    BlobGrants
	VersionWriter VersionWriter
	Events        domainevents.Dispatcher
	Clock         clock.Source
}

type Store struct {
	handle        datastore.Handle
	provider      doceditor.Provider
	runtimeCfg    runtimecfg.Reader
	acl           ACLEvaluator
	policyEval    PolicyEvaluator
	metadata      MetadataReader
	sensitivity   SensitivityResolver
	retention     RetentionGuard
	lockChecker   LockChecker
	lockCoord     LockCoordinator
	blobs         BlobStore
	blobGrants    BlobGrants
	versionWriter VersionWriter
	events        domainevents.Dispatcher
	clock         clock.Source
}

func New(deps Deps) *Store {
	return &Store{
		handle:        deps.Handle,
		provider:      deps.Provider,
		runtimeCfg:    deps.RuntimeCfg,
		acl:           deps.ACL,
		policyEval:    deps.PolicyEval,
		metadata:      deps.Metadata,
		sensitivity:   deps.Sensitivity,
		retention:     deps.Retention,
		lockChecker:   deps.LockChecker,
		lockCoord:     deps.LockCoord,
		blobs:         deps.Blobs,
		blobGrants:    deps.BlobGrants,
		versionWriter: deps.VersionWriter,
		events:        deps.Events,
		clock:         deps.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil || st == nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

func (s *Store) now() time.Time {
	return clock.Now(s.clock)
}

func (s *Store) loadConfig(ctx context.Context) doceditor.RuntimeSettings {
	return cfgpkg.Load(ctx, s.runtimeCfg)
}

func (s *Store) GetPublicOfficeEditorInfo(ctx context.Context) (api.PublicEditorInfo, error) {
	cfg := s.loadConfig(ctx)
	enabled := cfg.Enabled && s.provider != nil && strings.EqualFold(cfg.Provider, s.provider.ProviderID())
	return api.PublicEditorInfo{
		Enabled:         enabled,
		EditableFormats: slices.Clone(cfg.EditableFormats),
		MaxFileSizeMB:   cfg.MaxFileSizeMB,
	}, nil
}

func (s *Store) AdminStatus(ctx context.Context) (api.AdminStatus, error) {
	cfg := s.loadConfig(ctx)
	var health doceditor.HealthSnapshot
	if s.provider != nil {
		health = s.provider.Health(ctx)
	} else {
		health = doceditor.HealthSnapshot{
			ProviderID:     cfg.Provider,
			Configured:     false,
			Healthy:        false,
			CircuitState:   doceditor.CircuitClosed,
			FallbackReason: doceditor.FallbackUnconfigured,
		}
	}
	var activeCount int64
	if st, err := s.ds(); err == nil {
		nowMS := s.now().UnixMilli()
		cnt, cErr := st.Collection(colSession).Count(ctx, datastore.And(
			datastore.Eq("status", statusActive),
			datastore.Gt("expiresAt", nowMS),
		))
		if cErr == nil {
			activeCount = cnt
		}
	}
	return api.AdminStatus{
		Enabled:         cfg.Enabled,
		Provider:        cfg.Provider,
		EditableFormats: slices.Clone(cfg.EditableFormats),
		MaxFileSizeMB:   cfg.MaxFileSizeMB,
		AutoLockMode:    cfg.AutoLockMode,
		ConflictPolicy:  cfg.ConflictPolicy,
		ActiveSessions:  activeCount,
		Health:          health,
	}, nil
}

func (s *Store) AdminProbe(ctx context.Context) (doceditor.ProbeResult, error) {
	cfg := s.loadConfig(ctx)
	if s.provider == nil {
		return doceditor.ProbeResult{
			ProviderID:   cfg.Provider,
			Configured:   false,
			Reachable:    false,
			CircuitState: doceditor.CircuitClosed,
		}, nil
	}
	return s.provider.Probe(ctx), nil
}

func fallback(reason doceditor.FallbackReason, detail string, retryable bool) api.CreateSessionOutcome {
	return api.CreateSessionOutcome{
		Mode:           api.SessionModeReadOnlyFallback,
		FallbackReason: string(reason),
		FallbackDetail: detail,
		Retryable:      retryable,
	}
}

// CreateSession validates permissions, DLP/compliance gates, lock ownership, and
// provider reachability. Any unavailability or edit restriction returns a clean
// SessionModeReadOnlyFallback response rather than failing with 5xx.
func (s *Store) CreateSession(ctx context.Context, spaceID, nodeID, requestOrigin string, actor api.Actor) (api.CreateSessionOutcome, error) {
	spaceID = strings.TrimSpace(spaceID)
	nodeID = strings.TrimSpace(nodeID)
	if spaceID == "" || nodeID == "" || strings.TrimSpace(actor.AccountID) == "" {
		return api.CreateSessionOutcome{}, api.ErrInvalidInput
	}
	if s.metadata == nil {
		return api.CreateSessionOutcome{}, api.ErrUnavailable
	}

	node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		return api.CreateSessionOutcome{}, err
	}
	if !node.Exists || node.Kind != "file" {
		return api.CreateSessionOutcome{}, api.ErrNotFound
	}

	// Verify ACL capabilities: require at least preview to access the node, and edit to open editor.
	canEdit := actor.SuperAdmin
	canDownload := actor.SuperAdmin
	if s.acl != nil {
		dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
			SpaceID:     spaceID,
			NodeID:      nodeID,
			AncestorIDs: node.AncestorIDs,
			AccountID:   actor.AccountID,
			SuperAdmin:  actor.SuperAdmin,
		})
		if err != nil {
			return api.CreateSessionOutcome{}, err
		}
		if dec.TraverseOnly || !slices.Contains(dec.Capabilities, "preview") {
			return api.CreateSessionOutcome{}, api.ErrForbidden
		}
		canEdit = slices.Contains(dec.Capabilities, "edit")
		canDownload = slices.Contains(dec.Capabilities, "download")
	}

	cfg := s.loadConfig(ctx)
	if !cfg.Enabled {
		return fallback(doceditor.FallbackDisabled, "Online Office editing is disabled by administrator", false), nil
	}
	if s.provider == nil {
		return fallback(doceditor.FallbackUnconfigured, "External Office editor provider is not configured", false), nil
	}
	if !strings.EqualFold(cfg.Provider, s.provider.ProviderID()) {
		return fallback(doceditor.FallbackProviderMismatch, "Configured Office editor provider is not available", false), nil
	}
	if !canEdit {
		return fallback(doceditor.FallbackPermissionDenied, "You have read-only access to this document", false), nil
	}
	if !doceditor.SupportsEditableFormat(node.Name, cfg.EditableFormats) {
		return fallback(doceditor.FallbackUnsupportedFormat, "This Office format is only available in read-only preview", false), nil
	}
	maxBytes := int64(cfg.MaxFileSizeMB) * 1024 * 1024
	if maxBytes > 0 && node.SizeBytes > maxBytes {
		return fallback(doceditor.FallbackFileTooLarge, fmt.Sprintf("File exceeds the %d MB online editing limit", cfg.MaxFileSizeMB), false), nil
	}

	// Governance & compliance checks (approval gate, retention/WORM/legal hold, DLP preview-only).
	if s.policyEval != nil {
		pol, pErr := s.policyEval.EffectiveNodePolicy(ctx, spaceID, nodeID, node.AncestorIDs)
		if pErr == nil && pol.ApprovalRequired {
			return fallback(doceditor.FallbackApprovalRequired, "This folder requires approval workflow for edits", false), nil
		}
	}
	if s.retention != nil {
		retRes, rErr := s.retention.CheckAllowed(ctx, RetentionCheckInput{
			SpaceID:      spaceID,
			NodeID:       nodeID,
			AncestorIDs:  node.AncestorIDs,
			Operation:    "overwrite",
			ActorIsAdmin: actor.SuperAdmin,
		})
		if rErr != nil || !retRes.Allowed {
			return fallback(doceditor.FallbackRetentionProtected, "Document is protected by Legal Hold or WORM retention", false), nil
		}
	}
	if s.sensitivity != nil {
		if labelReader, ok := s.metadata.(sensitivityLabelIDsReader); ok {
			if labelIDs, lErr := labelReader.GetNodeSensitivityLabelIDs(ctx, spaceID, nodeID); lErr == nil && len(labelIDs) > 0 {
				if pol, sErr := s.sensitivity.ResolveEffectivePolicy(ctx, labelIDs); sErr == nil && pol.DisableDownload {
					return fallback(doceditor.FallbackDLPRestricted, "Sensitivity policy restricts this document to read-only preview", false), nil
				}
			}
		}
	}
	if !canDownload {
		return fallback(doceditor.FallbackDLPRestricted, "Download-disabled policy restricts this document to read-only preview", false), nil
	}

	// Check existing checkout lock before probing external editor.
	if s.lockChecker != nil {
		chk, lErr := s.lockChecker.CheckWriteAllowed(ctx, spaceID, nodeID, actor.AccountID)
		if lErr == nil && !chk.Allowed {
			res := fallback(doceditor.FallbackLockedByOther, "Document is currently locked by another user", true)
			res.LockedBy = chk.LockedBy
			res.LockKind = chk.LockKind
			return res, nil
		}
	}

	// Provider health check (singleflight + short TTL cache + circuit breaker).
	health := s.provider.Health(ctx)
	if !health.Configured {
		return fallback(doceditor.FallbackUnconfigured, "External Office editor is not configured", false), nil
	}
	if !health.Healthy {
		reason := health.FallbackReason
		if reason == "" {
			if health.CircuitState == doceditor.CircuitOpen {
				reason = doceditor.FallbackCircuitOpen
			} else {
				reason = doceditor.FallbackProviderOffline
			}
		}
		return fallback(reason, "External Office editor is temporarily unreachable; switched to browser read-only preview", true), nil
	}

	// Determine Kanri base URL reachable by the external editor server.
	callbackBase := strings.TrimRight(strings.TrimSpace(cfg.KanriCallbackBaseURL), "/")
	if callbackBase == "" {
		callbackBase = strings.TrimRight(strings.TrimSpace(requestOrigin), "/")
	}
	if callbackBase == "" {
		return fallback(doceditor.FallbackUnconfigured, "Kanri callback base URL is not configured", false), nil
	}

	// Acquire checkout lock if configured.
	lockAcquired := false
	lockKind := ""
	if s.lockCoord != nil && (cfg.AutoLockMode == doceditor.AutoLockExclusive || cfg.AutoLockMode == doceditor.AutoLockAdvisory) {
		lease, lErr := s.lockCoord.AcquireNodeLock(ctx, spaceID, nodeID, cfg.AutoLockMode, "Office online editing", defaultLockTTL, actor.AccountID, actor.SuperAdmin)
		if lErr != nil {
			res := fallback(doceditor.FallbackLockedByOther, "Could not acquire document editing lock", true)
			return res, nil
		}
		lockAcquired = true
		lockKind = lease.Kind
	}

	releaseLockOnError := func() {
		if lockAcquired && s.lockCoord != nil {
			_ = s.lockCoord.ReleaseNodeLock(ctx, spaceID, nodeID, false, actor.AccountID, actor.SuperAdmin)
		}
	}

	// Issue short-lived raw source stream grant for OnlyOffice Document Server to fetch the file.
	if s.blobGrants == nil {
		releaseLockOnError()
		return fallback(doceditor.FallbackUnconfigured, "Blob grant service unavailable", true), nil
	}
	grantInput := StreamGrantInput{
		SHA256:    node.BlobHash,
		Filename:  node.Name,
		MIMEType:  node.MIMEType,
		AccountID: actor.AccountID,
		TTL:       sessionTTL,
	}
	var grant PresignedGrant
	if rawGrants, ok := s.blobGrants.(rawPreviewGrants); ok {
		grant, err = rawGrants.IssueRawPreviewGrant(ctx, grantInput)
	} else {
		grant, err = s.blobGrants.IssueDownloadGrant(ctx, grantInput)
	}
	if err != nil {
		releaseLockOnError()
		return fallback(doceditor.FallbackProviderOffline, "Failed to issue document fetch grant", true), nil
	}
	docFetchURL := joinAbsoluteURL(callbackBase, grant.URL)

	// Mint high-entropy callback token & unique document key.
	sessionID := randomToken(16)
	sessionToken := randomToken(32)
	tokenHash := sha256Hex(sessionToken)
	docKey := buildDocumentKey(nodeID, node.CurrentVersionNo, sessionID)
	callbackURL := fmt.Sprintf("%s/api/v1/office-editor/callback/%s/%s", callbackBase, s.provider.ProviderID(), sessionToken)

	desc, err := s.provider.BuildSession(ctx, doceditor.SessionRequest{
		SessionID:        sessionID,
		DocumentKey:      docKey,
		SpaceID:          spaceID,
		NodeID:           nodeID,
		Filename:         node.Name,
		MIMEType:         node.MIMEType,
		VersionNo:        node.CurrentVersionNo,
		DocumentFetchURL: docFetchURL,
		CallbackURL:      callbackURL,
		UserAccountID:    actor.AccountID,
		UserDisplayName:  actor.DisplayName,
		Locale:           actor.Locale,
		CanDownload:      canDownload,
	})
	if err != nil {
		releaseLockOnError()
		return fallback(doceditor.FallbackProviderOffline, "Failed to build external editor session", true), nil
	}

	nowMS := s.now().UnixMilli()
	expiresAt := s.now().Add(sessionTTL).UnixMilli()
	st, err := s.ds()
	if err != nil {
		releaseLockOnError()
		return fallback(doceditor.FallbackProviderOffline, "Session storage unavailable", true), nil
	}
	if err := st.Collection(colSession).Insert(ctx, sessionDoc{
		SessionID:         sessionID,
		ProviderID:        desc.ProviderID,
		CallbackTokenHash: tokenHash,
		DocumentKey:       desc.DocumentKey,
		SpaceID:           spaceID,
		NodeID:            nodeID,
		ParentID:          node.ParentID,
		Filename:          node.Name,
		MIMEType:          node.MIMEType,
		BaseVersionNo:     node.CurrentVersionNo,
		AccountID:         actor.AccountID,
		SuperAdmin:        actor.SuperAdmin,
		LockAcquired:      lockAcquired,
		LockKind:          lockKind,
		Status:            statusActive,
		LastVersionNo:     node.CurrentVersionNo,
		CreatedAt:         nowMS,
		LastActivityAt:    nowMS,
		ExpiresAt:         expiresAt,
	}); err != nil {
		releaseLockOnError()
		return fallback(doceditor.FallbackProviderOffline, "Failed to persist editor session", true), nil
	}

	return api.CreateSessionOutcome{
		Mode:          api.SessionModeEdit,
		SessionID:     sessionID,
		ProviderID:    desc.ProviderID,
		ScriptURL:     desc.ScriptURL,
		DocumentKey:   desc.DocumentKey,
		EditorConfig:  desc.EditorConfig,
		LockAcquired:  lockAcquired,
		LockKind:      lockKind,
		BaseVersionNo: node.CurrentVersionNo,
		ExpiresAt:     expiresAt,
	}, nil
}

// HandleCallback verifies an external editor webhook callback and commits saved
// versions through spaces.version-writer@1 with conflict-copy protection and lock lifecycle sync.
func (s *Store) HandleCallback(ctx context.Context, providerID, sessionToken string, req doceditor.CallbackHTTPRequest) api.CallbackOutcome {
	ackFail := func() api.CallbackOutcome {
		return api.CallbackOutcome{Accepted: false}
	}
	ackOK := func(action doceditor.CallbackAction) api.CallbackOutcome {
		return api.CallbackOutcome{Accepted: true, Action: string(action)}
	}

	if s.provider == nil || strings.TrimSpace(sessionToken) == "" {
		return ackFail()
	}
	if !strings.EqualFold(strings.TrimSpace(providerID), s.provider.ProviderID()) {
		return ackFail()
	}
	st, err := s.ds()
	if err != nil {
		return ackFail()
	}
	tokenHash := sha256Hex(sessionToken)
	var sess sessionDoc
	found, err := st.Collection(colSession).FindOne(ctx, datastore.Eq("callbackTokenHash", tokenHash), &sess, datastore.WithOnePrimaryRead())
	if err != nil || !found {
		return ackFail()
	}
	nowMS := s.now().UnixMilli()
	if sess.ExpiresAt > 0 && nowMS > sess.ExpiresAt+int64((30*time.Minute)/time.Millisecond) {
		return ackFail()
	}

	evt, err := s.provider.ParseAndVerifyCallback(ctx, req)
	if err != nil {
		return ackFail()
	}
	if evt.DocumentKey != "" && evt.DocumentKey != sess.DocumentKey {
		return ackFail()
	}

	releaseLock := func() {
		if sess.LockAcquired && s.lockCoord != nil {
			_ = s.lockCoord.ReleaseNodeLock(ctx, sess.SpaceID, sess.NodeID, false, sess.AccountID, sess.SuperAdmin)
		}
	}
	renewLock := func() {
		if sess.LockAcquired && s.lockCoord != nil {
			_, _ = s.lockCoord.RenewNodeLock(ctx, sess.SpaceID, sess.NodeID, defaultLockTTL, sess.AccountID, sess.SuperAdmin)
		}
	}

	switch evt.Action {
	case doceditor.CallbackEditing:
		renewLock()
		// Best-effort heartbeat timestamp update; lock renewal and callback ack remain valid if skipped.
		_, _ = st.Collection(colSession).UpdateOne(
			ctx,
			datastore.Eq("sessionId", sess.SessionID),
			datastore.NewUpdate().Set("lastActivityAt", nowMS),
		)
		return ackOK(evt.Action)

	case doceditor.CallbackClosedNoChanges:
		releaseLock()
		// Best-effort session close status update after lock release.
		_, _ = st.Collection(colSession).UpdateOne(
			ctx,
			datastore.Eq("sessionId", sess.SessionID),
			datastore.NewUpdate().Set("status", statusClosed).Set("lastActivityAt", nowMS),
		)
		return ackOK(evt.Action)

	case doceditor.CallbackSaveError:
		releaseLock()
		// Best-effort error status update after lock release.
		_, _ = st.Collection(colSession).UpdateOne(
			ctx,
			datastore.Eq("sessionId", sess.SessionID),
			datastore.NewUpdate().Set("status", statusSaveError).Set("lastActivityAt", nowMS),
		)
		return ackOK(evt.Action)

	case doceditor.CallbackSaveReady, doceditor.CallbackForceSave:
		if strings.TrimSpace(evt.DownloadURL) == "" || s.blobs == nil || s.versionWriter == nil {
			return ackFail()
		}
		cfg := s.loadConfig(ctx)
		maxBytes := int64(cfg.MaxFileSizeMB) * 1024 * 1024
		if maxBytes <= 0 {
			maxBytes = 50 << 20
		}
		data, contentType, err := s.provider.FetchSavedDocument(ctx, evt.DownloadURL, maxBytes)
		if err != nil {
			return ackFail()
		}
		mime := strings.TrimSpace(sess.MIMEType)
		if mime == "" {
			mime = contentType
		}
		blobInfo, err := s.blobs.PutBytes(ctx, data, mime, sess.AccountID, nowMS)
		if err != nil {
			return ackFail()
		}

		changeNote := fmt.Sprintf("Edited via %s", sess.ProviderID)
		if evt.ForceSave {
			changeNote = fmt.Sprintf("Autosaved via %s", sess.ProviderID)
		}
		commitRes, err := s.versionWriter.CommitFileVersion(ctx, CommitFileInput{
			SpaceID:        sess.SpaceID,
			NodeID:         sess.NodeID,
			BaseVersionNo:  sess.BaseVersionNo,
			BlobHash:       blobInfo.SHA256,
			MIMEType:       mime,
			ChangeNote:     changeNote,
			Source:         "office_editor",
			ActorAccountID: sess.AccountID,
			Now:            nowMS,
		})
		if err != nil {
			if isVersionConflictErr(err) && cfg.ConflictPolicy == doceditor.ConflictSaveCopy {
				conflictName := buildConflictCopyName(sess.Filename, s.now())
				copyRes, copyErr := s.versionWriter.CommitFileVersion(ctx, CommitFileInput{
					SpaceID:        sess.SpaceID,
					ParentID:       sess.ParentID,
					Name:           conflictName,
					BlobHash:       blobInfo.SHA256,
					MIMEType:       mime,
					ChangeNote:     "Conflict copy saved from external Office editor",
					Source:         "office_editor_conflict",
					ActorAccountID: sess.AccountID,
					Now:            nowMS,
				})
				if copyErr != nil {
					return ackFail()
				}
				commitRes = copyRes
			} else {
				return ackFail()
			}
		}

		upd := datastore.NewUpdate().
			Set("lastActivityAt", nowMS).
			Set("lastVersionNo", commitRes.VersionNo)
		if evt.Action == doceditor.CallbackForceSave {
			if commitRes.NodeID == sess.NodeID && commitRes.VersionNo > sess.BaseVersionNo {
				upd = upd.Set("baseVersionNo", commitRes.VersionNo)
			}
			renewLock()
		} else {
			upd = upd.Set("status", statusSaved)
			releaseLock()
		}
		// Best-effort session metadata update after immutable file version is already committed.
		_, _ = st.Collection(colSession).UpdateOne(ctx, datastore.Eq("sessionId", sess.SessionID), upd)
		return ackOK(evt.Action)

	default:
		return ackFail()
	}
}

func isVersionConflictErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "version_mismatch") || strings.Contains(msg, "conflict")
}

func buildConflictCopyName(filename string, now time.Time) string {
	ext := path.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	if base == "" {
		base = "document"
	}
	stamp := now.UTC().Format("20060102-150405")
	return fmt.Sprintf("%s (conflict %s)%s", base, stamp, ext)
}

func buildDocumentKey(nodeID string, versionNo int64, sessionID string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", nodeID, versionNo, sessionID)))
	return fmt.Sprintf("kanri_%s_v%d_%s", sanitizeKeyPart(nodeID), versionNo, hex.EncodeToString(h[:6]))
}

func sanitizeKeyPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() == 0 {
		return "doc"
	}
	return b.String()
}

func joinAbsoluteURL(base, rel string) string {
	rel = strings.TrimSpace(rel)
	if strings.HasPrefix(rel, "http://") || strings.HasPrefix(rel, "https://") {
		return rel
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(rel, "/")
}

func randomToken(numBytes int) string {
	buf := make([]byte, numBytes)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
