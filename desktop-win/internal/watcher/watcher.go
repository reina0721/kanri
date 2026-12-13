package watcher

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/reina0721/kanri/desktop-win/internal/ignore"
	"github.com/reina0721/kanri/desktop-win/internal/winpath"
)

// Event represents a normalized local filesystem change inside a mounted space.
type Event struct {
	SpaceID string
	RelPath string
	Op      fsnotify.Op
	At      time.Time
}

// EchoSuppressor tracks engine-initiated disk writes so fsnotify callbacks do not bounce
// right back into upload scans.
type EchoSuppressor struct {
	mu      sync.Mutex
	entries map[string]time.Time
}

func NewEchoSuppressor() *EchoSuppressor {
	return &EchoSuppressor{entries: make(map[string]time.Time)}
}

func (e *EchoSuppressor) Suppress(spaceID, relPath string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = 3 * time.Second
	}
	key := suppressKey(spaceID, relPath)
	e.mu.Lock()
	e.entries[key] = time.Now().Add(ttl)
	e.mu.Unlock()
}

func (e *EchoSuppressor) IsSuppressed(spaceID, relPath string) bool {
	key := suppressKey(spaceID, relPath)
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	exp, ok := e.entries[key]
	if !ok {
		return false
	}
	if now.After(exp) {
		delete(e.entries, key)
		return false
	}
	return true
}

func (e *EchoSuppressor) GC() {
	now := time.Now()
	e.mu.Lock()
	for k, exp := range e.entries {
		if now.After(exp) {
			delete(e.entries, k)
		}
	}
	e.mu.Unlock()
}

func suppressKey(spaceID, relPath string) string {
	return spaceID + "\x00" + strings.ToLower(winpath.NormalizeRelPath(relPath))
}

// SpaceWatcher recursively monitors a mounted space folder using fsnotify (ReadDirectoryChangesW on Windows).
type SpaceWatcher struct {
	spaceID    string
	rootDir    string
	matcher    *ignore.Matcher
	suppressor *EchoSuppressor
	onChange   func(Event)

	mu      sync.Mutex
	fsw     *fsnotify.Watcher
	watched map[string]struct{}
	cancel  context.CancelFunc
}

func NewSpaceWatcher(spaceID, rootDir string, matcher *ignore.Matcher, suppressor *EchoSuppressor, onChange func(Event)) (*SpaceWatcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	sw := &SpaceWatcher{
		spaceID:    spaceID,
		rootDir:    filepath.Clean(rootDir),
		matcher:    matcher,
		suppressor: suppressor,
		onChange:   onChange,
		fsw:        fsw,
		watched:    make(map[string]struct{}),
	}
	if err := sw.addRecursive(sw.rootDir); err != nil {
		_ = fsw.Close()
		return nil, err
	}
	return sw, nil
}

func (sw *SpaceWatcher) UpdateMatcher(m *ignore.Matcher) {
	sw.mu.Lock()
	sw.matcher = m
	sw.mu.Unlock()
}

func (sw *SpaceWatcher) Start(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)
	sw.mu.Lock()
	sw.cancel = cancel
	sw.mu.Unlock()
	go sw.loop(runCtx)
}

func (sw *SpaceWatcher) Close() error {
	sw.mu.Lock()
	cancel := sw.cancel
	fsw := sw.fsw
	sw.fsw = nil
	sw.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if fsw != nil {
		return fsw.Close()
	}
	return nil
}

func (sw *SpaceWatcher) addRecursive(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(sw.rootDir, p)
		if rErr != nil {
			return nil
		}
		if rel != "." {
			normRel := winpath.NormalizeRelPath(rel)
			if sw.isIgnored(normRel, true) {
				return filepath.SkipDir
			}
		}
		sw.mu.Lock()
		defer sw.mu.Unlock()
		if sw.fsw == nil {
			return filepath.SkipAll
		}
		clean := filepath.Clean(p)
		if _, exists := sw.watched[clean]; !exists {
			if addErr := sw.fsw.Add(clean); addErr == nil {
				sw.watched[clean] = struct{}{}
			}
		}
		return nil
	})
}

func (sw *SpaceWatcher) isIgnored(normRel string, isDir bool) bool {
	sw.mu.Lock()
	m := sw.matcher
	sw.mu.Unlock()
	if m == nil {
		return false
	}
	return m.Match(normRel, isDir)
}

func (sw *SpaceWatcher) loop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if sw.suppressor != nil {
				sw.suppressor.GC()
			}
		case ev, ok := <-sw.fsw.Events:
			if !ok {
				return
			}
			rel, err := filepath.Rel(sw.rootDir, ev.Name)
			if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
				continue
			}
			normRel := winpath.NormalizeRelPath(rel)
			if normRel == "" {
				continue
			}

			isDir := false
			if info, statErr := os.Stat(ev.Name); statErr == nil && info.IsDir() {
				isDir = true
				if ev.Has(fsnotify.Create) {
					_ = sw.addRecursive(ev.Name)
				}
			}
			if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
				sw.mu.Lock()
				delete(sw.watched, filepath.Clean(ev.Name))
				sw.mu.Unlock()
			}

			if sw.isIgnored(normRel, isDir) {
				continue
			}
			if sw.suppressor != nil && sw.suppressor.IsSuppressed(sw.spaceID, normRel) {
				continue
			}
			if sw.onChange != nil {
				sw.onChange(Event{
					SpaceID: sw.spaceID,
					RelPath: normRel,
					Op:      ev.Op,
					At:      time.Now(),
				})
			}
		case _, ok := <-sw.fsw.Errors:
			if !ok {
				return
			}
		}
	}
}
