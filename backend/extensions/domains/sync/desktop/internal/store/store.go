// Package store manages engine-agnostic persistence for desktop sync client registrations,
// short-lived pre-flight sync plans, and atomic sync batch audit history.
package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

const (
	OwnerID = "domains.sync"

	ClientsCollection         = "sync_clients"
	PlansCollection           = "sync_plans"
	BatchesCollection         = "sync_batches"
	OfflineSessionsCollection = "sync_offline_sessions"
)

const seenFlushIntervalMs = 30_000

type seenEntry struct {
	lastFlushed int64
	lastIP      string
}

type Store struct {
	handle datastore.Handle
	seenMu sync.Mutex
	seenAt map[string]seenEntry
}

func New(handle datastore.Handle) *Store {
	return &Store{handle: handle, seenAt: make(map[string]seenEntry)}
}

func (s *Store) shouldFlushSeen(clientID, clientIP string, now int64) bool {
	if s == nil || clientID == "" {
		return true
	}
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if s.seenAt == nil {
		s.seenAt = make(map[string]seenEntry)
	}
	prev, ok := s.seenAt[clientID]
	ip := strings.TrimSpace(clientIP)
	if ok && (ip == "" || prev.lastIP == ip) && now-prev.lastFlushed < seenFlushIntervalMs && now >= prev.lastFlushed {
		return false
	}
	if len(s.seenAt) > 4096 {
		clear(s.seenAt)
	}
	if ip == "" {
		ip = prev.lastIP
	}
	s.seenAt[clientID] = seenEntry{lastFlushed: now, lastIP: ip}
	return true
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, datastore.ErrUnavailable
	}
	return st, nil
}

// Schemas declares all collections and indexes owned exclusively by domains.sync.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ClientsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "ux_sync_clients_clientId",
					Keys:   []datastore.IndexKey{{Field: "clientId"}},
					Unique: true,
				},
				{
					Name: "ix_sync_clients_accountId_lastSeenAt",
					Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "lastSeenAt", Desc: true}},
				},
			},
		},
		{
			Collection: PlansCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "ux_sync_plans_planId",
					Keys:   []datastore.IndexKey{{Field: "planId"}},
					Unique: true,
				},
				{
					Name:        "ttl_sync_plans_expireDate",
					Keys:        []datastore.IndexKey{{Field: "expireDate"}},
					TTL:         true,
					ExpireAfter: 0,
				},
			},
		},
		{
			Collection: BatchesCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "ux_sync_batches_batchId",
					Keys:   []datastore.IndexKey{{Field: "batchId"}},
					Unique: true,
				},
				{
					Name: "ix_sync_batches_spaceId_createdAt",
					Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "createdAt", Desc: true}},
				},
			},
		},
		{
			Collection: OfflineSessionsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "ux_sync_offline_sessionId",
					Keys:   []datastore.IndexKey{{Field: "sessionId"}},
					Unique: true,
				},
				{
					Name: "ix_sync_offline_accountId",
					Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "createdAt", Desc: true}},
				},
				{
					Name: "ix_sync_offline_clientId",
					Keys: []datastore.IndexKey{{Field: "clientId"}},
				},
			},
		},
		{
			Collection: AuthSessionsCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "ux_sync_auth_sessions_sessionId",
					Keys:   []datastore.IndexKey{{Field: "sessionId"}},
					Unique: true,
				},
				{
					Name:        "ttl_sync_auth_sessions_expireDate",
					Keys:        []datastore.IndexKey{{Field: "expireDate"}},
					TTL:         true,
					ExpireAfter: 0,
				},
			},
		},
	}
}

// Descriptor returns the multi-store domain descriptor contributed to storage.descriptors@1.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "sync",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{ClientsCollection, PlansCollection, BatchesCollection, OfflineSessionsCollection, AuthSessionsCollection},
		Order:       48,
	}.WithSchemas(Schemas(), nil)
}

type cursorDoc struct {
	LastRevision int64 `json:"lastRevision"`
	LastACLEpoch int64 `json:"lastAclEpoch"`
	UpdatedAt    int64 `json:"updatedAt"`
}

type clientDoc struct {
	ClientID              string               `json:"clientId"`
	AccountID             string               `json:"accountId"`
	InstallationID        string               `json:"installationId,omitempty"`
	DeviceName            string               `json:"deviceName"`
	DeviceKind            string               `json:"deviceKind,omitempty"`
	Platform              string               `json:"platform"`
	OSVersion             string               `json:"osVersion,omitempty"`
	Arch                  string               `json:"arch,omitempty"`
	AppVersion            string               `json:"appVersion"`
	RootPathHint          string               `json:"rootPathHint,omitempty"`
	FSCapabilities        []string             `json:"fsCapabilities,omitempty"`
	SpaceIDs              []string             `json:"spaceIds"`
	Cursors               map[string]cursorDoc `json:"cursors"`
	LastIP                string               `json:"lastIp,omitempty"`
	LastSeenAt            int64                `json:"lastSeenAt"`
	CreatedAt             int64                `json:"createdAt"`
	RevokedAt             *int64               `json:"revokedAt,omitempty"`
	RemoteWipePending     bool                 `json:"remoteWipePending,omitempty"`
	RemoteWipeRequestedAt *int64               `json:"remoteWipeRequestedAt,omitempty"`
}

type planOpDoc struct {
	Op            string `json:"op"`
	Path          string `json:"path"`
	OldPath       string `json:"oldPath,omitempty"`
	NodeID        string `json:"nodeId,omitempty"`
	BaseVersionNo int64  `json:"baseVersionNo,omitempty"`
	BlobHash      string `json:"blobHash,omitempty"`
	SizeBytes     int64  `json:"sizeBytes,omitempty"`
	MIMEType      string `json:"mimeType,omitempty"`
}

type planDoc struct {
	PlanID       string      `json:"planId"`
	SpaceID      string      `json:"spaceId"`
	AccountID    string      `json:"accountId"`
	ClientID     string      `json:"clientId,omitempty"`
	BaseRevision int64       `json:"baseRevision"`
	HeadRevision int64       `json:"headRevision"`
	ACLEpoch     int64       `json:"aclEpoch"`
	Operations   []planOpDoc `json:"operations"`
	MissingCount int         `json:"missingCount"`
	CommittedAt  *int64      `json:"committedAt,omitempty"`
	CreatedAt    int64       `json:"createdAt"`
	ExpiresAt    int64       `json:"expiresAt"`
	ExpireDate   time.Time   `json:"expireDate"`
}

type batchDoc struct {
	BatchID            string `json:"batchId"`
	SpaceID            string `json:"spaceId"`
	ClientID           string `json:"clientId,omitempty"`
	AccountID          string `json:"accountId"`
	RevisionNo         int64  `json:"revisionNo"`
	Summary            string `json:"summary"`
	ConflictPolicy     string `json:"conflictPolicy"`
	AddedCount         int    `json:"addedCount"`
	ModifiedCount      int    `json:"modifiedCount"`
	MovedCount         int    `json:"movedCount"`
	DeletedCount       int    `json:"deletedCount"`
	SkippedCount       int    `json:"skippedCount"`
	CreatedAt          int64  `json:"createdAt"`
	RolledBackAt       *int64 `json:"rolledBackAt,omitempty"`
	RollbackRevisionNo *int64 `json:"rollbackRevisionNo,omitempty"`
}

// newID creates a lexicographically time-ordered unique hex ID (6-byte ms timestamp + 10-byte randomness).
func newID(nowMs int64) string {
	var buf [16]byte
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(max(nowMs, 0)))
	copy(buf[0:6], ts[2:8])
	_, _ = rand.Read(buf[6:])
	return hex.EncodeToString(buf[:])
}

func toClient(d clientDoc) api.SyncClient {
	spaceIDs := d.SpaceIDs
	if spaceIDs == nil {
		spaceIDs = []string{}
	}
	cursors := make(map[string]api.SpaceCursor, len(d.Cursors))
	for k, v := range d.Cursors {
		cursors[k] = api.SpaceCursor{
			LastRevision: v.LastRevision,
			LastACLEpoch: v.LastACLEpoch,
			UpdatedAt:    v.UpdatedAt,
		}
	}
	fsCaps := d.FSCapabilities
	if fsCaps == nil {
		fsCaps = []string{}
	}
	deviceKind := d.DeviceKind
	if deviceKind == "" {
		deviceKind = "desktop"
	}
	return api.SyncClient{
		ClientID:              d.ClientID,
		AccountID:             d.AccountID,
		InstallationID:        d.InstallationID,
		DeviceName:            d.DeviceName,
		DeviceKind:            deviceKind,
		Platform:              d.Platform,
		OSVersion:             d.OSVersion,
		Arch:                  d.Arch,
		AppVersion:            d.AppVersion,
		RootPathHint:          d.RootPathHint,
		FSCapabilities:        fsCaps,
		SpaceIDs:              spaceIDs,
		Cursors:               cursors,
		LastIP:                d.LastIP,
		LastSeenAt:            d.LastSeenAt,
		CreatedAt:             d.CreatedAt,
		RevokedAt:             d.RevokedAt,
		RemoteWipePending:     d.RemoteWipePending,
		RemoteWipeRequestedAt: d.RemoteWipeRequestedAt,
	}
}

func toBatch(d batchDoc) api.SyncBatchRecord {
	return api.SyncBatchRecord{
		BatchID:            d.BatchID,
		SpaceID:            d.SpaceID,
		ClientID:           d.ClientID,
		AccountID:          d.AccountID,
		RevisionNo:         d.RevisionNo,
		Summary:            d.Summary,
		ConflictPolicy:     d.ConflictPolicy,
		AddedCount:         d.AddedCount,
		ModifiedCount:      d.ModifiedCount,
		MovedCount:         d.MovedCount,
		DeletedCount:       d.DeletedCount,
		SkippedCount:       d.SkippedCount,
		CreatedAt:          d.CreatedAt,
		RolledBackAt:       d.RolledBackAt,
		RollbackRevisionNo: d.RollbackRevisionNo,
	}
}

func cleanStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func cursorToMap(c cursorDoc) map[string]any {
	return map[string]any{
		"lastRevision": c.LastRevision,
		"lastAclEpoch": c.LastACLEpoch,
		"updatedAt":    c.UpdatedAt,
	}
}

func (s *Store) RegisterClient(ctx context.Context, in api.RegisterClientInput) (api.SyncClient, error) {
	deviceName := strings.TrimSpace(in.DeviceName)
	if in.AccountID == "" || deviceName == "" || len(deviceName) > 120 {
		return api.SyncClient{}, api.ErrInvalidInput
	}
	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if platform == "" {
		platform = "windows"
	}
	deviceKind := strings.ToLower(strings.TrimSpace(in.DeviceKind))
	if deviceKind == "" {
		if platform == "ios" || platform == "android" {
			deviceKind = "mobile"
		} else {
			deviceKind = "desktop"
		}
	}
	osVersion := strings.TrimSpace(in.OSVersion)
	arch := strings.TrimSpace(in.Arch)
	fsCaps := cleanStrings(in.FSCapabilities)
	appVersion := strings.TrimSpace(in.AppVersion)
	if appVersion == "" {
		appVersion = "0.1.0"
	}
	spaceIDs := cleanStrings(in.SpaceIDs)
	lastIP := strings.TrimSpace(in.LastIP)

	st, err := s.store()
	if err != nil {
		return api.SyncClient{}, err
	}
	col := st.Collection(ClientsCollection)

	clientID := strings.TrimSpace(in.ClientID)
	installationID := strings.TrimSpace(in.InstallationID)
	if len(installationID) > 128 {
		return api.SyncClient{}, api.ErrInvalidInput
	}
	updateExisting := func(existing clientDoc) (api.SyncClient, error) {
		effSpaceIDs := spaceIDs
		if len(effSpaceIDs) == 0 && len(existing.SpaceIDs) > 0 {
			effSpaceIDs = existing.SpaceIDs
		}
		effInstallID := installationID
		if effInstallID == "" {
			effInstallID = existing.InstallationID
		}
		upd := datastore.NewUpdate().
			Set("deviceName", deviceName).
			Set("deviceKind", deviceKind).
			Set("platform", platform).
			Set("osVersion", osVersion).
			Set("arch", arch).
			Set("appVersion", appVersion).
			Set("rootPathHint", strings.TrimSpace(in.RootPathHint)).
			Set("fsCapabilities", fsCaps).
			Set("spaceIds", effSpaceIDs).
			Set("lastIp", lastIP).
			Set("lastSeenAt", in.Now)
		if effInstallID != "" {
			upd = upd.Set("installationId", effInstallID)
		}
		if _, err := col.UpdateOne(ctx, datastore.And(datastore.Eq("clientId", existing.ClientID), datastore.Eq("accountId", in.AccountID)), upd); err != nil {
			return api.SyncClient{}, err
		}
		existing.InstallationID = effInstallID
		existing.DeviceName = deviceName
		existing.DeviceKind = deviceKind
		existing.Platform = platform
		existing.OSVersion = osVersion
		existing.Arch = arch
		existing.AppVersion = appVersion
		existing.RootPathHint = strings.TrimSpace(in.RootPathHint)
		existing.FSCapabilities = fsCaps
		existing.SpaceIDs = effSpaceIDs
		existing.LastIP = lastIP
		existing.LastSeenAt = in.Now
		return toClient(existing), nil
	}
	if clientID != "" {
		var existing clientDoc
		found, err := col.FindOne(ctx, datastore.Eq("clientId", clientID), &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return api.SyncClient{}, err
		}
		if found {
			if existing.AccountID != in.AccountID {
				return api.SyncClient{}, api.ErrForbidden
			}
			if existing.RevokedAt != nil {
				// Re-authenticating with a fresh token after a prior device revocation must mint
				// a new active clientId instead of permanently locking out the desktop client.
				clientID = ""
			} else {
				return updateExisting(existing)
			}
		}
	}
	if clientID == "" && installationID != "" {
		var existing clientDoc
		found, err := col.FindOne(
			ctx,
			datastore.And(
				datastore.Eq("accountId", in.AccountID),
				datastore.Eq("installationId", installationID),
				datastore.Exists("revokedAt", false),
			),
			&existing,
			datastore.WithOnePrimaryRead(),
		)
		if err != nil {
			return api.SyncClient{}, err
		}
		if found {
			return updateExisting(existing)
		}
	}

	if clientID == "" {
		clientID = "cli_" + newID(in.Now)
	}
	doc := clientDoc{
		ClientID:       clientID,
		AccountID:      in.AccountID,
		InstallationID: installationID,
		DeviceName:     deviceName,
		DeviceKind:     deviceKind,
		Platform:       platform,
		OSVersion:      osVersion,
		Arch:           arch,
		AppVersion:     appVersion,
		RootPathHint:   strings.TrimSpace(in.RootPathHint),
		FSCapabilities: fsCaps,
		SpaceIDs:       spaceIDs,
		Cursors:        map[string]cursorDoc{},
		LastIP:         lastIP,
		LastSeenAt:     in.Now,
		CreatedAt:      in.Now,
	}
	if err := col.Insert(ctx, doc); err != nil {
		return api.SyncClient{}, err
	}
	return toClient(doc), nil
}

func (s *Store) ListClientsForAccount(ctx context.Context, accountID string, includeRevoked bool) ([]api.SyncClient, error) {
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	filter := datastore.Eq("accountId", accountID)
	if !includeRevoked {
		filter = datastore.And(filter, datastore.Exists("revokedAt", false))
	}
	docs, err := datastore.FindAll[clientDoc](ctx, st.Collection(ClientsCollection), filter, datastore.WithSort(datastore.Desc("lastSeenAt")))
	if err != nil {
		return nil, err
	}
	out := make([]api.SyncClient, 0, len(docs))
	for _, d := range docs {
		out = append(out, toClient(d))
	}
	return out, nil
}

func (s *Store) CountClients(ctx context.Context) (int64, error) {
	st, err := s.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(ClientsCollection).Count(ctx, datastore.Exists("revokedAt", false))
}

func (s *Store) AdminListClients(ctx context.Context, accountID string, includeRevoked bool, page, pageSize int) ([]api.SyncClient, int64, error) {
	return s.SearchAdminClients(ctx, api.AdminClientFilter{
		AccountID:      accountID,
		IncludeRevoked: includeRevoked,
		Page:           page,
		PageSize:       pageSize,
	})
}

func (s *Store) SearchAdminClients(ctx context.Context, f api.AdminClientFilter) ([]api.SyncClient, int64, error) {
	page := f.Page
	if page <= 0 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	var filters []datastore.Filter
	if aid := strings.TrimSpace(f.AccountID); aid != "" {
		filters = append(filters, datastore.Eq("accountId", aid))
	}
	if !f.IncludeRevoked {
		filters = append(filters, datastore.Exists("revokedAt", false))
	}
	if plat := strings.ToLower(strings.TrimSpace(f.Platform)); plat != "" {
		filters = append(filters, datastore.Eq("platform", plat))
	}
	if kind := strings.ToLower(strings.TrimSpace(f.DeviceKind)); kind != "" {
		filters = append(filters, datastore.Eq("deviceKind", kind))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		filters = append(filters, datastore.Or(
			datastore.ContainsFold("deviceName", q),
			datastore.ContainsFold("platform", q),
			datastore.ContainsFold("osVersion", q),
			datastore.ContainsFold("lastIp", q),
			datastore.ContainsFold("clientId", q),
			datastore.ContainsFold("accountId", q),
			datastore.ContainsFold("appVersion", q),
		))
	}
	filter := datastore.And(filters...)

	col := st.Collection(ClientsCollection)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[clientDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("lastSeenAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.SyncClient, 0, len(docs))
	for _, d := range docs {
		out = append(out, toClient(d))
	}
	return out, total, nil
}

func (s *Store) VerifyActiveClient(ctx context.Context, clientID, accountID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	col := st.Collection(ClientsCollection)
	var d clientDoc
	found, err := col.FindOne(ctx, datastore.Eq("clientId", clientID), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrNotFound
	}
	if d.AccountID != accountID {
		return api.ErrForbidden
	}
	if d.RevokedAt != nil {
		return api.ErrClientRevoked
	}
	if s.shouldFlushSeen(clientID, "", now) {
		_, _ = col.UpdateOne(ctx, datastore.Eq("clientId", clientID), datastore.NewUpdate().Set("lastSeenAt", now))
	}
	return nil
}

func (s *Store) UpdateClientCursor(ctx context.Context, clientID, accountID, spaceID string, lastRevision, lastACLEpoch, now int64) (api.SyncClient, error) {
	if strings.TrimSpace(spaceID) == "" || lastRevision < 0 || lastACLEpoch < 0 {
		return api.SyncClient{}, api.ErrInvalidInput
	}
	st, err := s.store()
	if err != nil {
		return api.SyncClient{}, err
	}
	col := st.Collection(ClientsCollection)
	var d clientDoc
	found, err := col.FindOne(ctx, datastore.Eq("clientId", clientID), &d, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.SyncClient{}, err
	}
	if !found {
		return api.SyncClient{}, api.ErrNotFound
	}
	if d.AccountID != accountID {
		return api.SyncClient{}, api.ErrForbidden
	}
	if d.RevokedAt != nil {
		return api.SyncClient{}, api.ErrClientRevoked
	}
	c := cursorDoc{
		LastRevision: lastRevision,
		LastACLEpoch: lastACLEpoch,
		UpdatedAt:    now,
	}
	if d.Cursors == nil {
		d.Cursors = make(map[string]cursorDoc)
	}
	d.Cursors[spaceID] = c
	if !slices.Contains(d.SpaceIDs, spaceID) {
		d.SpaceIDs = append(d.SpaceIDs, spaceID)
	}
	d.LastSeenAt = now

	upd := datastore.NewUpdate().Set("lastSeenAt", now).AddToSet("spaceIds", spaceID)
	cursorField := "cursors." + spaceID
	if datastore.ValidateFieldPath(cursorField) == nil {
		upd = upd.Set(cursorField, cursorToMap(c))
	} else {
		encodedCursors := make(map[string]any, len(d.Cursors))
		for k, v := range d.Cursors {
			encodedCursors[k] = cursorToMap(v)
		}
		upd = upd.Set("cursors", encodedCursors)
	}
	if _, err := col.UpdateOne(ctx, datastore.Eq("clientId", clientID), upd); err != nil {
		return api.SyncClient{}, err
	}
	return toClient(d), nil
}

func (s *Store) RevokeClient(ctx context.Context, clientID, callerAccountID string, allowAny bool, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	filter := datastore.Eq("clientId", clientID)
	if !allowAny {
		filter = datastore.And(filter, datastore.Eq("accountId", callerAccountID))
	}
	matched, err := st.Collection(ClientsCollection).UpdateOne(ctx, filter, datastore.NewUpdate().Set("revokedAt", now))
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	_, _ = st.Collection(OfflineSessionsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("clientId", clientID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	return nil
}

func (s *Store) RevokeAllClientsForAccount(ctx context.Context, accountID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	_, _ = st.Collection(OfflineSessionsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("accountId", accountID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	_, err = st.Collection(ClientsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("accountId", accountID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	return err
}

func (s *Store) WipeAllClientsForAccount(ctx context.Context, accountID string, remoteWipe bool, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	_, _ = st.Collection(OfflineSessionsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("accountId", accountID), datastore.Exists("revokedAt", false)),
		datastore.NewUpdate().Set("revokedAt", now),
	)
	upd := datastore.NewUpdate().Set("revokedAt", now)
	if remoteWipe {
		upd = upd.Set("remoteWipePending", true).Set("remoteWipeRequestedAt", now)
	}
	_, err = st.Collection(ClientsCollection).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("accountId", accountID), datastore.Exists("revokedAt", false)),
		upd,
	)
	return err
}

// PurgeAccountClients physically deletes desktop sync client and offline session records for accountID.
func (s *Store) PurgeAccountClients(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	st, err := s.store()
	if err != nil {
		return err
	}
	if _, err := st.Collection(OfflineSessionsCollection).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return err
	}
	if _, err := st.Collection(ClientsCollection).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return err
	}
	return nil
}

func (s *Store) SavePlan(ctx context.Context, plan api.SyncPlanRecord) (api.SyncPlanRecord, error) {
	if plan.PlanID == "" {
		plan.PlanID = "pln_" + newID(plan.CreatedAt)
	}
	if plan.ExpiresAt <= plan.CreatedAt {
		plan.ExpiresAt = plan.CreatedAt + int64(time.Hour/time.Millisecond)
	}
	st, err := s.store()
	if err != nil {
		return api.SyncPlanRecord{}, err
	}
	ops := make([]planOpDoc, len(plan.Operations))
	for i, op := range plan.Operations {
		ops[i] = planOpDoc{
			Op:            op.Op,
			Path:          op.Path,
			OldPath:       op.OldPath,
			NodeID:        op.NodeID,
			BaseVersionNo: op.BaseVersionNo,
			BlobHash:      op.BlobHash,
			SizeBytes:     op.SizeBytes,
			MIMEType:      op.MIMEType,
		}
	}
	doc := planDoc{
		PlanID:       plan.PlanID,
		SpaceID:      plan.SpaceID,
		AccountID:    plan.AccountID,
		ClientID:     plan.ClientID,
		BaseRevision: plan.BaseRevision,
		HeadRevision: plan.HeadRevision,
		ACLEpoch:     plan.ACLEpoch,
		Operations:   ops,
		MissingCount: plan.MissingCount,
		CreatedAt:    plan.CreatedAt,
		ExpiresAt:    plan.ExpiresAt,
		ExpireDate:   time.UnixMilli(plan.ExpiresAt).UTC(),
	}
	if err := st.Collection(PlansCollection).Insert(ctx, doc); err != nil {
		return api.SyncPlanRecord{}, err
	}
	return plan, nil
}

func (s *Store) GetPlan(ctx context.Context, spaceID, planID, accountID string, now int64) (api.SyncPlanRecord, error) {
	st, err := s.store()
	if err != nil {
		return api.SyncPlanRecord{}, err
	}
	var d planDoc
	found, err := st.Collection(PlansCollection).FindOne(
		ctx,
		datastore.And(datastore.Eq("planId", planID), datastore.Eq("spaceId", spaceID)),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.SyncPlanRecord{}, err
	}
	if !found {
		return api.SyncPlanRecord{}, api.ErrNotFound
	}
	if d.AccountID != accountID {
		return api.SyncPlanRecord{}, api.ErrForbidden
	}
	if d.CommittedAt != nil || d.ExpiresAt <= now {
		return api.SyncPlanRecord{}, api.ErrPlanExpired
	}
	ops := make([]api.SyncPushOp, len(d.Operations))
	for i, op := range d.Operations {
		ops[i] = api.SyncPushOp{
			Op:            op.Op,
			Path:          op.Path,
			OldPath:       op.OldPath,
			NodeID:        op.NodeID,
			BaseVersionNo: op.BaseVersionNo,
			BlobHash:      op.BlobHash,
			SizeBytes:     op.SizeBytes,
			MIMEType:      op.MIMEType,
		}
	}
	return api.SyncPlanRecord{
		PlanID:       d.PlanID,
		SpaceID:      d.SpaceID,
		AccountID:    d.AccountID,
		ClientID:     d.ClientID,
		BaseRevision: d.BaseRevision,
		HeadRevision: d.HeadRevision,
		ACLEpoch:     d.ACLEpoch,
		Operations:   ops,
		MissingCount: d.MissingCount,
		CommittedAt:  d.CommittedAt,
		CreatedAt:    d.CreatedAt,
		ExpiresAt:    d.ExpiresAt,
	}, nil
}

func (s *Store) MarkPlanCommitted(ctx context.Context, planID string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(PlansCollection).UpdateOne(ctx, datastore.Eq("planId", planID), datastore.NewUpdate().Set("committedAt", now))
	return err
}

func (s *Store) RecordBatch(ctx context.Context, batch api.SyncBatchRecord) (api.SyncBatchRecord, error) {
	if batch.BatchID == "" {
		batch.BatchID = "bat_" + newID(batch.CreatedAt)
	}
	st, err := s.store()
	if err != nil {
		return api.SyncBatchRecord{}, err
	}
	doc := batchDoc{
		BatchID:        batch.BatchID,
		SpaceID:        batch.SpaceID,
		ClientID:       batch.ClientID,
		AccountID:      batch.AccountID,
		RevisionNo:     batch.RevisionNo,
		Summary:        batch.Summary,
		ConflictPolicy: batch.ConflictPolicy,
		AddedCount:     batch.AddedCount,
		ModifiedCount:  batch.ModifiedCount,
		MovedCount:     batch.MovedCount,
		DeletedCount:   batch.DeletedCount,
		SkippedCount:   batch.SkippedCount,
		CreatedAt:      batch.CreatedAt,
	}
	if err := st.Collection(BatchesCollection).Insert(ctx, doc); err != nil {
		return api.SyncBatchRecord{}, err
	}
	return batch, nil
}

func (s *Store) ListBatches(ctx context.Context, spaceID string, page, pageSize int) ([]api.SyncBatchRecord, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	st, err := s.store()
	if err != nil {
		return nil, 0, err
	}
	col := st.Collection(BatchesCollection)
	filter := datastore.Eq("spaceId", spaceID)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	docs, err := datastore.FindAll[batchDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.SyncBatchRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toBatch(d))
	}
	return out, total, nil
}

func (s *Store) GetBatch(ctx context.Context, spaceID, batchID string) (api.SyncBatchRecord, error) {
	st, err := s.store()
	if err != nil {
		return api.SyncBatchRecord{}, err
	}
	var d batchDoc
	found, err := st.Collection(BatchesCollection).FindOne(
		ctx,
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("batchId", batchID)),
		&d,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return api.SyncBatchRecord{}, err
	}
	if !found {
		return api.SyncBatchRecord{}, api.ErrNotFound
	}
	return toBatch(d), nil
}

func (s *Store) MarkBatchRolledBack(ctx context.Context, spaceID, batchID string, rollbackRevNo, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	matched, err := st.Collection(BatchesCollection).UpdateOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("batchId", batchID),
			datastore.Exists("rolledBackAt", false),
		),
		datastore.NewUpdate().Set("rolledBackAt", now).Set("rollbackRevisionNo", rollbackRevNo),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrAlreadyRolled
	}
	return nil
}
