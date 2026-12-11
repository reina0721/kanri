package mongodriver

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

var _ datastore.EngineStatser = (*Store)(nil)

// EngineStats queries MongoDB dbStats for logical data, storage allocation, and index footprint.
func (s *Store) EngineStats(ctx context.Context) (datastore.EngineStats, error) {
	s.mu.RLock()
	closed := s.closed
	db := s.db
	s.mu.RUnlock()
	if closed || db == nil {
		return datastore.EngineStats{}, datastore.ErrUnavailable
	}
	var raw struct {
		DataSize    int64 `bson:"dataSize"`
		StorageSize int64 `bson:"storageSize"`
		IndexSize   int64 `bson:"indexSize"`
		TotalSize   int64 `bson:"totalSize"`
	}
	if err := db.RunCommand(ctx, bson.D{{Key: "dbStats", Value: 1}, {Key: "scale", Value: 1}}).Decode(&raw); err != nil {
		return datastore.EngineStats{Driver: DriverName, Supported: false}, err
	}
	total := raw.TotalSize
	if total <= 0 {
		total = raw.StorageSize + raw.IndexSize
	}
	return datastore.EngineStats{
		Driver:     DriverName,
		TotalBytes: total,
		DataBytes:  raw.DataSize,
		IndexBytes: raw.IndexSize,
		Supported:  true,
	}, nil
}
