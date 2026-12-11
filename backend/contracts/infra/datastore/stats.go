package datastore

import "context"

// EngineStats summarizes storage footprint and connection pool metrics reported by a physical datastore.
type EngineStats struct {
	Driver          string           `json:"driver"`
	TotalBytes      int64            `json:"totalBytes"`
	DataBytes       int64            `json:"dataBytes,omitempty"`
	IndexBytes      int64            `json:"indexBytes,omitempty"`
	WALBytes        int64            `json:"walBytes,omitempty"`
	ActiveConns     int              `json:"activeConns,omitempty"`
	IdleConns       int              `json:"idleConns,omitempty"`
	MaxConns        int              `json:"maxConns,omitempty"`
	CollectionBytes map[string]int64 `json:"collectionBytes,omitempty"`
	Supported       bool             `json:"supported"`
}

// EngineStatser is an optional interface implemented by physical datastore drivers
// to expose engine-native storage footprint and connection telemetry.
type EngineStatser interface {
	EngineStats(ctx context.Context) (EngineStats, error)
}

// SnapshotCopier is an optional interface implemented by single-file embedded datastore
// drivers to create a consistent online point-in-time snapshot without stopping readers.
type SnapshotCopier interface {
	CopySnapshotTo(ctx context.Context, destPath string) error
}

// AsEngineStatser locates an optional EngineStatser through wrapper layers implementing Unwrap().
func AsEngineStatser(s Store) (EngineStatser, bool) {
	for s != nil {
		if es, ok := s.(EngineStatser); ok {
			return es, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}

// AsSnapshotCopier locates an optional SnapshotCopier through wrapper layers implementing Unwrap().
func AsSnapshotCopier(s Store) (SnapshotCopier, bool) {
	for s != nil {
		if sc, ok := s.(SnapshotCopier); ok {
			return sc, true
		}
		u, ok := s.(interface{ Unwrap() Store })
		if !ok {
			break
		}
		s = u.Unwrap()
	}
	return nil, false
}
