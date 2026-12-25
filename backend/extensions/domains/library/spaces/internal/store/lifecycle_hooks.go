package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/content"
)

// NodeLifecycleHooks collects passive spaces.node-lifecycle-hooks@1 contributions
// before sealing during assembly.
type NodeLifecycleHooks struct {
	mu     sync.Mutex
	sealed bool
	order  []string
	byID   map[string]content.NodeLifecycleHook
}

func NewNodeLifecycleHooks() *NodeLifecycleHooks {
	return &NodeLifecycleHooks{byID: map[string]content.NodeLifecycleHook{}}
}

func NodeLifecycleHookID(h content.NodeLifecycleHook) string {
	return strings.TrimSpace(h.ID)
}

func (r *NodeLifecycleHooks) NodeLifecycleHookID(h content.NodeLifecycleHook) string {
	return NodeLifecycleHookID(h)
}

func (r *NodeLifecycleHooks) AddNodeLifecycleHook(h content.NodeLifecycleHook) error {
	if r == nil {
		return errors.New("nil node lifecycle hooks registry")
	}
	id := NodeLifecycleHookID(h)
	if id == "" {
		return errors.New("node lifecycle hook requires non-empty ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed {
		return errors.New("node lifecycle hooks registry is already sealed")
	}
	if r.byID == nil {
		r.byID = map[string]content.NodeLifecycleHook{}
	}
	if _, dup := r.byID[id]; dup {
		return errors.New("duplicate node lifecycle hook id: " + id)
	}
	h.ID = id
	r.byID[id] = h
	r.order = append(r.order, id)
	return nil
}

func (r *NodeLifecycleHooks) Seal() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sealed = true
}

func (r *NodeLifecycleHooks) snapshot() []content.NodeLifecycleHook {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]content.NodeLifecycleHook, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.byID[id])
	}
	return out
}

func hookMatchesNode(h content.NodeLifecycleHook, previewKind, name string) bool {
	if len(h.PreviewKinds) == 0 && len(h.Extensions) == 0 {
		return true
	}
	pk := strings.ToLower(strings.TrimSpace(previewKind))
	if pk != "" {
		for _, want := range h.PreviewKinds {
			if strings.ToLower(strings.TrimSpace(want)) == pk {
				return true
			}
		}
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	if ext != "" {
		for _, want := range h.Extensions {
			if strings.ToLower(strings.TrimSpace(want)) == ext {
				return true
			}
		}
	}
	return false
}

func (r *NodeLifecycleHooks) CloneNodeData(ctx context.Context, previewKind, name, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID string, now int64) error {
	for _, h := range r.snapshot() {
		if h.CloneNodeData == nil || !hookMatchesNode(h, previewKind, name) {
			continue
		}
		if err := h.CloneNodeData(ctx, srcSpaceID, srcNodeID, dstSpaceID, dstNodeID, actorAccountID, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *NodeLifecycleHooks) MoveNodeSpace(ctx context.Context, previewKind, name, srcSpaceID, dstSpaceID, nodeID string, now int64) error {
	for _, h := range r.snapshot() {
		if h.MoveNodeSpace == nil || !hookMatchesNode(h, previewKind, name) {
			continue
		}
		if err := h.MoveNodeSpace(ctx, srcSpaceID, dstSpaceID, nodeID, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *NodeLifecycleHooks) OnSoftDelete(ctx context.Context, spaceID string, nodeIDs []string, now int64) {
	if len(nodeIDs) == 0 {
		return
	}
	ids := slices.Clone(nodeIDs)
	for _, h := range r.snapshot() {
		if h.OnSoftDelete != nil {
			_ = h.OnSoftDelete(ctx, spaceID, ids, now)
		}
	}
}

func (r *NodeLifecycleHooks) OnRestore(ctx context.Context, spaceID string, nodeIDs []string, now int64) {
	if len(nodeIDs) == 0 {
		return
	}
	ids := slices.Clone(nodeIDs)
	for _, h := range r.snapshot() {
		if h.OnRestore != nil {
			_ = h.OnRestore(ctx, spaceID, ids, now)
		}
	}
}

func (r *NodeLifecycleHooks) PurgeNodes(ctx context.Context, spaceID string, nodeIDs []string) {
	if len(nodeIDs) == 0 {
		return
	}
	ids := slices.Clone(nodeIDs)
	for _, h := range r.snapshot() {
		if h.PurgeNodes != nil {
			_ = h.PurgeNodes(ctx, spaceID, ids)
		}
	}
}

func (r *NodeLifecycleHooks) ExtractIndexableText(ctx context.Context, previewKind, name, spaceID, nodeID string) (string, error) {
	var parts []string
	for _, h := range r.snapshot() {
		if h.ExtractIndexableText == nil || !hookMatchesNode(h, previewKind, name) {
			continue
		}
		txt, err := h.ExtractIndexableText(ctx, spaceID, nodeID)
		if err != nil {
			return "", err
		}
		if trimmed := strings.TrimSpace(txt); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

func (r *NodeLifecycleHooks) ExportReadableFiles(ctx context.Context, previewKind, name, spaceID, nodeID, baseName string) ([]content.ExportedFile, error) {
	for _, h := range r.snapshot() {
		if h.ExportReadableFiles == nil || !hookMatchesNode(h, previewKind, name) {
			continue
		}
		files, err := h.ExportReadableFiles(ctx, spaceID, nodeID, baseName)
		if err != nil {
			return nil, err
		}
		if len(files) > 0 {
			return files, nil
		}
	}
	return nil, nil
}
