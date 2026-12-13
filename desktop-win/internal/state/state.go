package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("state: record not found")

type Account struct {
	ServerURL      string `json:"serverUrl"`
	ClientID       string `json:"clientId"`
	DeviceName     string `json:"deviceName"`
	AccountID      string `json:"accountId"`
	UID            int64  `json:"uid"`
	Username       string `json:"username"`
	Nickname       string `json:"nickname"`
	Email          string `json:"email"`
	SiteName       string `json:"siteName"`
	LastPolicyJSON string `json:"lastPolicyJson,omitempty"`
	UpdatedAt      int64  `json:"updatedAt"`
}

type MountedSpace struct {
	SpaceID      string `json:"spaceId"`
	SpaceName    string `json:"spaceName"`
	LocalPath    string `json:"localPath"`
	RootNodeID    string `json:"rootNodeId,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	SyncMode      string `json:"syncMode"`      // "manual" or "auto"
	HydrationMode string `json:"hydrationMode"` // "full" or "on_demand"
	HeadRevision  int64  `json:"headRevision"`
	ACLEpoch     int64  `json:"aclEpoch"`
	Paused       bool   `json:"paused"`
	LastSyncedAt int64  `json:"lastSyncedAt"`
	LastError    string `json:"lastError,omitempty"`
}

type SyncedNode struct {
	SpaceID      string `json:"spaceId"`
	NodeID       string `json:"nodeId"`
	RelPath      string `json:"relPath"`
	Kind         string `json:"kind"` // "file" or "folder"
	VersionNo    int64  `json:"versionNo"`
	BlobHash     string `json:"blobHash,omitempty"`
	SizeBytes    int64  `json:"sizeBytes"`
	LocalMtimeNs int64  `json:"localMtimeNs"`
	VolumeSerial uint32 `json:"volumeSerial"`
	FileIndexHi  uint32 `json:"fileIndexHi"`
	FileIndexLo  uint32 `json:"fileIndexLo"`
	LastSyncedAt int64  `json:"lastSyncedAt"`
}

type UploadCheckpoint struct {
	SpaceID        string         `json:"spaceId"`
	BlobHash       string         `json:"blobHash"`
	RelPath        string         `json:"relPath"`
	UploadID       string         `json:"uploadId"`
	ChunkSize      int64          `json:"chunkSize"`
	TotalSize      int64          `json:"totalSize"`
	AckedPartsETag map[int]string `json:"ackedPartsEtag"`
	UpdatedAt      int64          `json:"updatedAt"`
}

type OfflineQueueItem struct {
	ID          int64  `json:"id"`
	SpaceID     string `json:"spaceId"`
	PayloadJSON string `json:"payloadJson"`
	Attempts    int    `json:"attempts"`
	NextRetryAt int64  `json:"nextRetryAt"`
	LastError   string `json:"lastError,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

type SyncEvent struct {
	ID          int64  `json:"id"`
	SpaceID     string `json:"spaceId,omitempty"`
	Level       string `json:"level"` // "info", "warn", "error"
	Code        string `json:"code"`
	Message     string `json:"message"`
	DetailsJSON string `json:"detailsJson,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

// DB wraps a pure-Go SQLite WAL database for Kanri Desktop sync state.
type DB struct {
	sql  *sql.DB
	path string
}

func Open(dbPath string) (*DB, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, errors.New("state: dbPath is required")
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)", filepath.ToSlash(dbPath))
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite WAL works best with bounded writer concurrency in a single client process.
	raw.SetMaxOpenConns(1)
	raw.SetMaxIdleConns(1)
	db := &DB{sql: raw, path: dbPath}
	if err := db.migrate(context.Background()); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return db, nil
}

func (d *DB) Path() string { return d.path }

func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

func (d *DB) migrate(ctx context.Context) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS accounts (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	server_url TEXT NOT NULL,
	client_id TEXT NOT NULL,
	device_name TEXT NOT NULL,
	account_id TEXT NOT NULL,
	uid INTEGER NOT NULL DEFAULT 0,
	username TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	site_name TEXT NOT NULL DEFAULT '',
	last_policy_json TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS mounted_spaces (
	space_id TEXT PRIMARY KEY,
	space_name TEXT NOT NULL,
	local_path TEXT NOT NULL UNIQUE,
	root_node_id TEXT NOT NULL DEFAULT '',
	prefix TEXT NOT NULL DEFAULT '',
	sync_mode TEXT NOT NULL DEFAULT 'manual',
	head_revision INTEGER NOT NULL DEFAULT 0,
	acl_epoch INTEGER NOT NULL DEFAULT 0,
	paused INTEGER NOT NULL DEFAULT 0,
	last_synced_at INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS synced_nodes (
	space_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	kind TEXT NOT NULL,
	version_no INTEGER NOT NULL DEFAULT 0,
	blob_hash TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	local_mtime_ns INTEGER NOT NULL DEFAULT 0,
	volume_serial INTEGER NOT NULL DEFAULT 0,
	file_index_hi INTEGER NOT NULL DEFAULT 0,
	file_index_lo INTEGER NOT NULL DEFAULT 0,
	last_synced_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (space_id, rel_path),
	FOREIGN KEY (space_id) REFERENCES mounted_spaces(space_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_synced_nodes_node_id ON synced_nodes(space_id, node_id);
CREATE INDEX IF NOT EXISTS idx_synced_nodes_file_index ON synced_nodes(space_id, volume_serial, file_index_hi, file_index_lo);

CREATE TABLE IF NOT EXISTS upload_checkpoints (
	space_id TEXT NOT NULL,
	blob_hash TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	upload_id TEXT NOT NULL,
	chunk_size INTEGER NOT NULL,
	total_size INTEGER NOT NULL,
	acked_parts_json TEXT NOT NULL DEFAULT '{}',
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (space_id, blob_hash)
);

CREATE TABLE IF NOT EXISTS offline_queue (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	space_id TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	next_retry_at INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_offline_queue_retry ON offline_queue(space_id, next_retry_at);

CREATE TABLE IF NOT EXISTS sync_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	space_id TEXT NOT NULL DEFAULT '',
	level TEXT NOT NULL,
	code TEXT NOT NULL,
	message TEXT NOT NULL,
	details_json TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sync_events_created ON sync_events(created_at DESC);
`
	_, err := d.sql.ExecContext(ctx, ddl)
	if err != nil {
		return err
	}
	// Idempotent migration for On-Demand Cloud Files hydration mode on existing databases.
	_, _ = d.sql.ExecContext(ctx, `ALTER TABLE mounted_spaces ADD COLUMN hydration_mode TEXT NOT NULL DEFAULT 'full'`)
	return nil
}

func (d *DB) SaveAccount(ctx context.Context, acc Account) error {
	if acc.UpdatedAt == 0 {
		acc.UpdatedAt = time.Now().UnixMilli()
	}
	_, err := d.sql.ExecContext(ctx, `
INSERT INTO accounts (id, server_url, client_id, device_name, account_id, uid, username, nickname, email, site_name, last_policy_json, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	server_url = excluded.server_url,
	client_id = excluded.client_id,
	device_name = excluded.device_name,
	account_id = excluded.account_id,
	uid = excluded.uid,
	username = excluded.username,
	nickname = excluded.nickname,
	email = excluded.email,
	site_name = excluded.site_name,
	last_policy_json = excluded.last_policy_json,
	updated_at = excluded.updated_at
`, acc.ServerURL, acc.ClientID, acc.DeviceName, acc.AccountID, acc.UID, acc.Username, acc.Nickname, acc.Email, acc.SiteName, acc.LastPolicyJSON, acc.UpdatedAt)
	return err
}

func (d *DB) GetAccount(ctx context.Context) (Account, error) {
	var acc Account
	err := d.sql.QueryRowContext(ctx, `
SELECT server_url, client_id, device_name, account_id, uid, username, nickname, email, site_name, last_policy_json, updated_at
FROM accounts WHERE id = 1
`).Scan(&acc.ServerURL, &acc.ClientID, &acc.DeviceName, &acc.AccountID, &acc.UID, &acc.Username, &acc.Nickname, &acc.Email, &acc.SiteName, &acc.LastPolicyJSON, &acc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return acc, err
}

func (d *DB) WipeAllData(ctx context.Context) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		"DELETE FROM synced_nodes",
		"DELETE FROM upload_checkpoints",
		"DELETE FROM offline_queue",
		"DELETE FROM mounted_spaces",
		"DELETE FROM accounts",
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) UpsertMountedSpace(ctx context.Context, sp MountedSpace) error {
	paused := 0
	if sp.Paused {
		paused = 1
	}
	hydMode := sp.HydrationMode
	if hydMode != "on_demand" {
		hydMode = "full"
	}
	_, err := d.sql.ExecContext(ctx, `
INSERT INTO mounted_spaces (space_id, space_name, local_path, root_node_id, prefix, sync_mode, hydration_mode, head_revision, acl_epoch, paused, last_synced_at, last_error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(space_id) DO UPDATE SET
	space_name = excluded.space_name,
	local_path = excluded.local_path,
	root_node_id = excluded.root_node_id,
	prefix = excluded.prefix,
	sync_mode = excluded.sync_mode,
	hydration_mode = excluded.hydration_mode,
	head_revision = excluded.head_revision,
	acl_epoch = excluded.acl_epoch,
	paused = excluded.paused,
	last_synced_at = excluded.last_synced_at,
	last_error = excluded.last_error
`, sp.SpaceID, sp.SpaceName, sp.LocalPath, sp.RootNodeID, sp.Prefix, sp.SyncMode, hydMode, sp.HeadRevision, sp.ACLEpoch, paused, sp.LastSyncedAt, sp.LastError)
	return err
}

func (d *DB) ListMountedSpaces(ctx context.Context) ([]MountedSpace, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT space_id, space_name, local_path, root_node_id, prefix, sync_mode, hydration_mode, head_revision, acl_epoch, paused, last_synced_at, last_error
FROM mounted_spaces ORDER BY space_name ASC
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MountedSpace, 0)
	for rows.Next() {
		var sp MountedSpace
		var paused int
		if err := rows.Scan(&sp.SpaceID, &sp.SpaceName, &sp.LocalPath, &sp.RootNodeID, &sp.Prefix, &sp.SyncMode, &sp.HydrationMode, &sp.HeadRevision, &sp.ACLEpoch, &paused, &sp.LastSyncedAt, &sp.LastError); err != nil {
			return nil, err
		}
		if sp.HydrationMode == "" {
			sp.HydrationMode = "full"
		}
		sp.Paused = paused != 0
		out = append(out, sp)
	}
	return out, rows.Err()
}

func (d *DB) GetMountedSpace(ctx context.Context, spaceID string) (MountedSpace, error) {
	var sp MountedSpace
	var paused int
	err := d.sql.QueryRowContext(ctx, `
SELECT space_id, space_name, local_path, root_node_id, prefix, sync_mode, hydration_mode, head_revision, acl_epoch, paused, last_synced_at, last_error
FROM mounted_spaces WHERE space_id = ?
`, spaceID).Scan(&sp.SpaceID, &sp.SpaceName, &sp.LocalPath, &sp.RootNodeID, &sp.Prefix, &sp.SyncMode, &sp.HydrationMode, &sp.HeadRevision, &sp.ACLEpoch, &paused, &sp.LastSyncedAt, &sp.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return MountedSpace{}, ErrNotFound
	}
	if sp.HydrationMode == "" {
		sp.HydrationMode = "full"
	}
	sp.Paused = paused != 0
	return sp, err
}

func (d *DB) SetSpaceHydrationMode(ctx context.Context, spaceID, mode string) error {
	if mode != "on_demand" {
		mode = "full"
	}
	_, err := d.sql.ExecContext(ctx, "UPDATE mounted_spaces SET hydration_mode = ? WHERE space_id = ?", mode, spaceID)
	return err
}

func (d *DB) DeleteMountedSpace(ctx context.Context, spaceID string) error {
	_, err := d.sql.ExecContext(ctx, "DELETE FROM mounted_spaces WHERE space_id = ?", spaceID)
	return err
}

func (d *DB) UpdateSpaceCursor(ctx context.Context, spaceID string, headRev, aclEpoch int64, lastErr string) error {
	now := time.Now().UnixMilli()
	_, err := d.sql.ExecContext(ctx, `
UPDATE mounted_spaces SET head_revision = ?, acl_epoch = ?, last_synced_at = ?, last_error = ?
WHERE space_id = ?
`, headRev, aclEpoch, now, lastErr, spaceID)
	return err
}

func (d *DB) SetSpacePaused(ctx context.Context, spaceID string, paused bool) error {
	v := 0
	if paused {
		v = 1
	}
	_, err := d.sql.ExecContext(ctx, "UPDATE mounted_spaces SET paused = ? WHERE space_id = ?", v, spaceID)
	return err
}

func (d *DB) SetSpaceMode(ctx context.Context, spaceID, mode string) error {
	_, err := d.sql.ExecContext(ctx, "UPDATE mounted_spaces SET sync_mode = ? WHERE space_id = ?", mode, spaceID)
	return err
}

func (d *DB) UpsertSyncedNode(ctx context.Context, n SyncedNode) error {
	if n.LastSyncedAt == 0 {
		n.LastSyncedAt = time.Now().UnixMilli()
	}
	_, err := d.sql.ExecContext(ctx, `
INSERT INTO synced_nodes (space_id, node_id, rel_path, kind, version_no, blob_hash, size_bytes, local_mtime_ns, volume_serial, file_index_hi, file_index_lo, last_synced_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(space_id, rel_path) DO UPDATE SET
	node_id = excluded.node_id,
	kind = excluded.kind,
	version_no = excluded.version_no,
	blob_hash = excluded.blob_hash,
	size_bytes = excluded.size_bytes,
	local_mtime_ns = excluded.local_mtime_ns,
	volume_serial = excluded.volume_serial,
	file_index_hi = excluded.file_index_hi,
	file_index_lo = excluded.file_index_lo,
	last_synced_at = excluded.last_synced_at
`, n.SpaceID, n.NodeID, n.RelPath, n.Kind, n.VersionNo, n.BlobHash, n.SizeBytes, n.LocalMtimeNs, n.VolumeSerial, n.FileIndexHi, n.FileIndexLo, n.LastSyncedAt)
	return err
}

func (d *DB) ReplaceSyncedNodes(ctx context.Context, spaceID string, nodes []SyncedNode) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM synced_nodes WHERE space_id = ?", spaceID); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO synced_nodes (space_id, node_id, rel_path, kind, version_no, blob_hash, size_bytes, local_mtime_ns, volume_serial, file_index_hi, file_index_lo, last_synced_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	for _, n := range nodes {
		ts := n.LastSyncedAt
		if ts == 0 {
			ts = now
		}
		if _, err := stmt.ExecContext(ctx, spaceID, n.NodeID, n.RelPath, n.Kind, n.VersionNo, n.BlobHash, n.SizeBytes, n.LocalMtimeNs, n.VolumeSerial, n.FileIndexHi, n.FileIndexLo, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) ListSyncedNodes(ctx context.Context, spaceID string) ([]SyncedNode, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT space_id, node_id, rel_path, kind, version_no, blob_hash, size_bytes, local_mtime_ns, volume_serial, file_index_hi, file_index_lo, last_synced_at
FROM synced_nodes WHERE space_id = ? ORDER BY rel_path ASC
`, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SyncedNode, 0)
	for rows.Next() {
		var n SyncedNode
		if err := rows.Scan(&n.SpaceID, &n.NodeID, &n.RelPath, &n.Kind, &n.VersionNo, &n.BlobHash, &n.SizeBytes, &n.LocalMtimeNs, &n.VolumeSerial, &n.FileIndexHi, &n.FileIndexLo, &n.LastSyncedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (d *DB) GetSyncedNodeByRelPath(ctx context.Context, spaceID, relPath string) (SyncedNode, error) {
	var n SyncedNode
	err := d.sql.QueryRowContext(ctx, `
SELECT space_id, node_id, rel_path, kind, version_no, blob_hash, size_bytes, local_mtime_ns, volume_serial, file_index_hi, file_index_lo, last_synced_at
FROM synced_nodes WHERE space_id = ? AND rel_path = ?
`, spaceID, relPath).Scan(&n.SpaceID, &n.NodeID, &n.RelPath, &n.Kind, &n.VersionNo, &n.BlobHash, &n.SizeBytes, &n.LocalMtimeNs, &n.VolumeSerial, &n.FileIndexHi, &n.FileIndexLo, &n.LastSyncedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SyncedNode{}, ErrNotFound
	}
	return n, err
}

func (d *DB) DeleteSyncedNode(ctx context.Context, spaceID, relPath string) error {
	_, err := d.sql.ExecContext(ctx, "DELETE FROM synced_nodes WHERE space_id = ? AND rel_path = ?", spaceID, relPath)
	return err
}

func (d *DB) DeleteSyncedNodeByID(ctx context.Context, spaceID, nodeID string) error {
	_, err := d.sql.ExecContext(ctx, "DELETE FROM synced_nodes WHERE space_id = ? AND node_id = ?", spaceID, nodeID)
	return err
}

func (d *DB) SaveUploadCheckpoint(ctx context.Context, cp UploadCheckpoint) error {
	if cp.AckedPartsETag == nil {
		cp.AckedPartsETag = map[int]string{}
	}
	raw, err := json.Marshal(cp.AckedPartsETag)
	if err != nil {
		return err
	}
	if cp.UpdatedAt == 0 {
		cp.UpdatedAt = time.Now().UnixMilli()
	}
	_, err = d.sql.ExecContext(ctx, `
INSERT INTO upload_checkpoints (space_id, blob_hash, rel_path, upload_id, chunk_size, total_size, acked_parts_json, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(space_id, blob_hash) DO UPDATE SET
	rel_path = excluded.rel_path,
	upload_id = excluded.upload_id,
	chunk_size = excluded.chunk_size,
	total_size = excluded.total_size,
	acked_parts_json = excluded.acked_parts_json,
	updated_at = excluded.updated_at
`, cp.SpaceID, cp.BlobHash, cp.RelPath, cp.UploadID, cp.ChunkSize, cp.TotalSize, string(raw), cp.UpdatedAt)
	return err
}

func (d *DB) GetUploadCheckpoint(ctx context.Context, spaceID, blobHash string) (UploadCheckpoint, error) {
	var cp UploadCheckpoint
	var ackedRaw string
	err := d.sql.QueryRowContext(ctx, `
SELECT space_id, blob_hash, rel_path, upload_id, chunk_size, total_size, acked_parts_json, updated_at
FROM upload_checkpoints WHERE space_id = ? AND blob_hash = ?
`, spaceID, blobHash).Scan(&cp.SpaceID, &cp.BlobHash, &cp.RelPath, &cp.UploadID, &cp.ChunkSize, &cp.TotalSize, &ackedRaw, &cp.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return UploadCheckpoint{}, ErrNotFound
	}
	if err != nil {
		return UploadCheckpoint{}, err
	}
	cp.AckedPartsETag = map[int]string{}
	_ = json.Unmarshal([]byte(ackedRaw), &cp.AckedPartsETag)
	return cp, nil
}

func (d *DB) DeleteUploadCheckpoint(ctx context.Context, spaceID, blobHash string) error {
	_, err := d.sql.ExecContext(ctx, "DELETE FROM upload_checkpoints WHERE space_id = ? AND blob_hash = ?", spaceID, blobHash)
	return err
}

func (d *DB) EnqueueOffline(ctx context.Context, spaceID, payloadJSON string, nextRetryAt int64) (int64, error) {
	now := time.Now().UnixMilli()
	res, err := d.sql.ExecContext(ctx, `
INSERT INTO offline_queue (space_id, payload_json, attempts, next_retry_at, last_error, created_at)
VALUES (?, ?, 0, ?, '', ?)
`, spaceID, payloadJSON, nextRetryAt, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *DB) ListDueOffline(ctx context.Context, spaceID string, nowMs int64, limit int) ([]OfflineQueueItem, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.sql.QueryContext(ctx, `
SELECT id, space_id, payload_json, attempts, next_retry_at, last_error, created_at
FROM offline_queue WHERE space_id = ? AND next_retry_at <= ?
ORDER BY id ASC LIMIT ?
`, spaceID, nowMs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OfflineQueueItem, 0)
	for rows.Next() {
		var it OfflineQueueItem
		if err := rows.Scan(&it.ID, &it.SpaceID, &it.PayloadJSON, &it.Attempts, &it.NextRetryAt, &it.LastError, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (d *DB) MarkOfflineRetry(ctx context.Context, id int64, attempts int, nextRetryAt int64, lastErr string) error {
	_, err := d.sql.ExecContext(ctx, `
UPDATE offline_queue SET attempts = ?, next_retry_at = ?, last_error = ? WHERE id = ?
`, attempts, nextRetryAt, lastErr, id)
	return err
}

func (d *DB) DeleteOffline(ctx context.Context, id int64) error {
	_, err := d.sql.ExecContext(ctx, "DELETE FROM offline_queue WHERE id = ?", id)
	return err
}

func (d *DB) CountOffline(ctx context.Context) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM offline_queue").Scan(&n)
	return n, err
}

func (d *DB) AppendEvent(ctx context.Context, ev SyncEvent) error {
	if ev.CreatedAt == 0 {
		ev.CreatedAt = time.Now().UnixMilli()
	}
	_, err := d.sql.ExecContext(ctx, `
INSERT INTO sync_events (space_id, level, code, message, details_json, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, ev.SpaceID, ev.Level, ev.Code, ev.Message, ev.DetailsJSON, ev.CreatedAt)
	if err != nil {
		return err
	}
	// Cap local event history to last 500 entries to prevent unbounded WAL growth.
	_, _ = d.sql.ExecContext(ctx, `
DELETE FROM sync_events WHERE id NOT IN (SELECT id FROM sync_events ORDER BY id DESC LIMIT 500)
`)
	return nil
}

func (d *DB) ListEvents(ctx context.Context, limit int) ([]SyncEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := d.sql.QueryContext(ctx, `
SELECT id, space_id, level, code, message, details_json, created_at
FROM sync_events ORDER BY id DESC LIMIT ?
`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SyncEvent, 0)
	for rows.Next() {
		var ev SyncEvent
		if err := rows.Scan(&ev.ID, &ev.SpaceID, &ev.Level, &ev.Code, &ev.Message, &ev.DetailsJSON, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
