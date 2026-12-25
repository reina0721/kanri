package content

import "context"

// ExportedFile represents a human-readable file produced by a cloud-native
// domain extension when a space or folder is exported as a ZIP archive.
type ExportedFile struct {
	RelName string
	Data    []byte
}

// NodeLifecycleHook is contributed by cloud-native domain leaves to passive slot
// "spaces.node-lifecycle-hooks@1" so node copy, cross-space move, trash/restore,
// hard purge, full-text indexing, and readable ZIP export remain unified across
// all cloud-native document types with zero cross-leaf Go imports.
type NodeLifecycleHook struct {
	ID                   string
	PreviewKinds         []string
	Extensions           []string
	CloneNodeData        func(ctx context.Context, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error
	MoveNodeSpace        func(ctx context.Context, srcSpaceID, dstSpaceID, nodeID string, now int64) error
	OnSoftDelete         func(ctx context.Context, spaceID string, nodeIDs []string, now int64) error
	OnRestore            func(ctx context.Context, spaceID string, nodeIDs []string, now int64) error
	PurgeNodes           func(ctx context.Context, spaceID string, nodeIDs []string) error
	ExtractIndexableText func(ctx context.Context, spaceID, nodeID string) (string, error)
	ExportReadableFiles  func(ctx context.Context, spaceID, nodeID, baseName string) ([]ExportedFile, error)
}

// NodeLifecycleHookSink collects passive node lifecycle hooks during assembly.
type NodeLifecycleHookSink interface {
	AddNodeLifecycleHook(NodeLifecycleHook) error
}
