package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	OwnerID          = "domains.collab"
	colCollabDocs    = "collab_docs"
	colCollabUpdates = "collab_updates"
	colBlobRefs      = "collab_blob_refs"
)

// CollabDocRecord persists authoritative multimodal CRDT room metadata and compacted state.
// Every record uses a deterministic string _id ("spaceId:nodeId") for zero-downtime /storage
// mobility reconciliation and cross-engine SQLite/PostgreSQL/MongoDB parity.
type CollabDocRecord struct {
	ID                string   `ds:"_id"`
	SpaceID           string   `ds:"spaceId"`
	NodeID            string   `ds:"nodeId"`
	Modality          string   `ds:"modality"`
	BaseVersionNo     int64    `ds:"baseVersionNo"`
	BaseBlobHash      string   `ds:"baseBlobHash,omitempty"`
	LastSeq           int64    `ds:"lastSeq"`
	CompactedUpToSeq  int64    `ds:"compactedUpToSeq,omitempty"`
	CompactedStateB64 string   `ds:"compactedStateB64,omitempty"`
	Dirty             bool     `ds:"dirty"`
	ActiveActors      []string `ds:"activeActors,omitempty"`
	LastActorID       string   `ds:"lastActorId,omitempty"`
	LastArchivedAt    int64    `ds:"lastArchivedAt,omitempty"`
	UpdatedAt         int64    `ds:"updatedAt"`
}

// CollabUpdateRecord stores incremental binary Yjs V1 CRDT update WAL entries.
type CollabUpdateRecord struct {
	ID         string `ds:"_id"` // spaceId:nodeId:seq
	SpaceID    string `ds:"spaceId"`
	NodeID     string `ds:"nodeId"`
	Seq        int64  `ds:"seq"`
	ActorID    string `ds:"actorId"`
	PayloadB64 string `ds:"payloadB64"`
	CreatedAt  int64  `ds:"createdAt"`
}

// CollabBlobRefRecord tracks CAS SHA-256 digests embedded inside active collaborative
// docs/canvases/sheets so blobs.gc-sweep never deletes live collaborative assets.
type CollabBlobRefRecord struct {
	ID        string `ds:"_id"` // spaceId:nodeId:sha256
	SpaceID   string `ds:"spaceId"`
	NodeID    string `ds:"nodeId"`
	SHA256    string `ds:"sha256"`
	UpdatedAt int64  `ds:"updatedAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colCollabDocs, colCollabUpdates, colBlobRefs},
		Order:       51,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colCollabDocs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_docs_space_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}, Unique: true},
				{Name: "idx_collab_docs_dirty_updated", Keys: []datastore.IndexKey{{Field: "dirty"}, {Field: "updatedAt"}}},
			},
		},
		{
			Collection: colCollabUpdates,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_collab_updates_space_node_seq", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}, {Field: "seq"}}, Unique: true},
			},
		},
		{
			Collection: colBlobRefs,
			Indexes: []datastore.IndexSpec{
				{Name: "idx_collab_blob_refs_node", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "nodeId"}}},
				{Name: "idx_collab_blob_refs_sha256", Keys: []datastore.IndexKey{{Field: "sha256"}}},
			},
		},
	}
}

func docRecordID(spaceID, nodeID string) string {
	return spaceID + ":" + nodeID
}

func updateRecordID(spaceID, nodeID string, seq int64) string {
	return spaceID + ":" + nodeID + ":" + formatSeq(seq)
}

func blobRefRecordID(spaceID, nodeID, sha string) string {
	return spaceID + ":" + nodeID + ":" + sha
}

// ReferencedBlobHashes scans collab_blob_refs in bounded 500-row _id keyset batches
// for two-phase orphan GC protection (blobs.uses@1).
func ReferencedBlobHashes(ctx context.Context, handle datastore.Handle) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	if handle == nil {
		return out, nil
	}
	st, err := handle.Store()
	if err != nil {
		return nil, err
	}
	const batchSize = 500
	var lastID string
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var filter datastore.Filter = datastore.All()
		if lastID != "" {
			filter = datastore.Gt("_id", lastID)
		}
		rows, err := datastore.FindAll[CollabBlobRefRecord](
			ctx,
			st.Collection(colBlobRefs),
			filter,
			datastore.WithSort(datastore.Asc("_id")),
			datastore.WithLimit(batchSize),
			datastore.WithProjection("_id", "sha256"),
		)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			lastID = row.ID
			h := strings.ToLower(strings.TrimSpace(row.SHA256))
			if len(h) == 64 {
				out[h] = struct{}{}
			}
		}
		if len(rows) < batchSize {
			break
		}
	}
	return out, nil
}
