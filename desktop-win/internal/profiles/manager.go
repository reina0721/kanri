package profiles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

const DefaultProfileID = "default"

var (
	ErrMultiAccountDisabled = errors.New("multi-account profiles are disabled by administrator policy")
	ErrProfileNotFound      = errors.New("profile not found")
	ErrCannotDeleteLast     = errors.New("cannot delete the only remaining profile")
)

// ProfileMeta is persisted in <RootDataDir>/profiles.json (non-secret metadata only).
type ProfileMeta struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	DataDir   string `json:"dataDir"`
	CreatedAt int64  `json:"createdAt"`
}

// ProfileSummary enriches ProfileMeta with live account/tray status from the running Engine.
type ProfileSummary struct {
	ID        string           `json:"id"`
	Label     string           `json:"label"`
	Active    bool             `json:"active"`
	SignedIn  bool             `json:"signedIn"`
	ServerURL string           `json:"serverUrl,omitempty"`
	SiteName  string           `json:"siteName,omitempty"`
	Email     string           `json:"email,omitempty"`
	Nickname  string           `json:"nickname,omitempty"`
	TrayState engine.TrayState `json:"trayState"`
}

type manifestFile struct {
	ActiveProfileID string        `json:"activeProfileId"`
	Profiles        []ProfileMeta `json:"profiles"`
}

// Manager runs isolated concurrent Kanri sync engines for multiple accounts/servers.
type Manager struct {
	rootDir   string
	baseCreds credstore.Store
	cfapi     winint.SyncRootRegistrar
	prompter  winint.HelloPrompter

	mu       sync.RWMutex
	runCtx   context.Context
	activeID string
	metas    []ProfileMeta
	engines  map[string]*engine.Engine
	listeners []func(profileID string, eventName string, payload any)
}

type Options struct {
	RootDataDir   string
	BaseCreds     credstore.Store
	CFAPI         winint.SyncRootRegistrar
	HelloPrompter winint.HelloPrompter
}

func NewManager(opts Options) (*Manager, error) {
	rootDir := strings.TrimSpace(opts.RootDataDir)
	if rootDir == "" {
		rootDir = config.DefaultDataDir()
	}
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return nil, err
	}
	creds := opts.BaseCreds
	if creds == nil {
		creds = credstore.New()
	}
	m := &Manager{
		rootDir:   rootDir,
		baseCreds: creds,
		cfapi:     opts.CFAPI,
		prompter:  opts.HelloPrompter,
		engines:   make(map[string]*engine.Engine),
	}
	if err := m.loadOrMigrateManifest(); err != nil {
		return nil, err
	}
	for _, meta := range m.metas {
		eng, err := m.openEngine(meta)
		if err != nil {
			_ = m.StopAll()
			return nil, err
		}
		m.engines[meta.ID] = eng
	}
	return m, nil
}

func (m *Manager) manifestPath() string {
	return filepath.Join(m.rootDir, "profiles.json")
}

func (m *Manager) loadOrMigrateManifest() error {
	raw, err := os.ReadFile(m.manifestPath())
	if err == nil {
		var mf manifestFile
		if jErr := json.Unmarshal(raw, &mf); jErr == nil && len(mf.Profiles) > 0 {
			m.metas = mf.Profiles
			m.activeID = mf.ActiveProfileID
			if m.findMetaLocked(m.activeID) == nil {
				m.activeID = m.metas[0].ID
			}
			return nil
		}
	}
	// Seamless migration for single-account installations: rootDir hosts the default profile directly.
	m.metas = []ProfileMeta{
		{
			ID:        DefaultProfileID,
			Label:     "Default",
			DataDir:   m.rootDir,
			CreatedAt: time.Now().UnixMilli(),
		},
	}
	m.activeID = DefaultProfileID
	return m.saveManifestLocked()
}

func (m *Manager) saveManifestLocked() error {
	mf := manifestFile{
		ActiveProfileID: m.activeID,
		Profiles:        m.metas,
	}
	raw, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.manifestPath(), raw, 0o600)
}

func (m *Manager) findMetaLocked(id string) *ProfileMeta {
	for i := range m.metas {
		if m.metas[i].ID == id {
			return &m.metas[i]
		}
	}
	return nil
}

func (m *Manager) openEngine(meta ProfileMeta) (*engine.Engine, error) {
	eng, err := engine.New(engine.Options{
		DataDir:       meta.DataDir,
		Creds:         credstore.NewPrefixed(m.baseCreds, meta.ID),
		CFAPI:         m.cfapi,
		HelloPrompter: m.prompter,
	})
	if err != nil {
		return nil, err
	}
	pid := meta.ID
	eng.OnEvent(func(name string, payload any) {
		m.mu.RLock()
		ls := make([]func(string, string, any), len(m.listeners))
		copy(ls, m.listeners)
		m.mu.RUnlock()
		for _, fn := range ls {
			fn(pid, name, payload)
		}
	})
	return eng, nil
}

func (m *Manager) OnEvent(fn func(profileID, eventName string, payload any)) {
	m.mu.Lock()
	m.listeners = append(m.listeners, fn)
	m.mu.Unlock()
}

func (m *Manager) StartAll(ctx context.Context) error {
	m.mu.Lock()
	m.runCtx = ctx
	list := make([]*engine.Engine, 0, len(m.engines))
	for _, eng := range m.engines {
		list = append(list, eng)
	}
	m.mu.Unlock()

	for _, eng := range list {
		if err := eng.Start(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) StopAll() error {
	m.mu.Lock()
	list := make([]*engine.Engine, 0, len(m.engines))
	for _, eng := range m.engines {
		list = append(list, eng)
	}
	m.mu.Unlock()

	var firstErr error
	for _, eng := range list {
		if err := eng.Stop(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) ActiveEngine() *engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if eng, ok := m.engines[m.activeID]; ok {
		return eng
	}
	for _, eng := range m.engines {
		return eng
	}
	return nil
}

func (m *Manager) ActiveProfileID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeID
}

func (m *Manager) AllEngines() []*engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*engine.Engine, 0, len(m.engines))
	for _, meta := range m.metas {
		if eng, ok := m.engines[meta.ID]; ok {
			out = append(out, eng)
		}
	}
	return out
}

func (m *Manager) ListProfiles(ctx context.Context) []ProfileSummary {
	m.mu.RLock()
	metas := append([]ProfileMeta(nil), m.metas...)
	activeID := m.activeID
	engs := make(map[string]*engine.Engine, len(m.engines))
	for k, v := range m.engines {
		engs[k] = v
	}
	m.mu.RUnlock()

	out := make([]ProfileSummary, 0, len(metas))
	for _, meta := range metas {
		item := ProfileSummary{
			ID:        meta.ID,
			Label:     meta.Label,
			Active:    meta.ID == activeID,
			TrayState: engine.TrayStateSignedOut,
		}
		if eng, ok := engs[meta.ID]; ok {
			snap := eng.Snapshot(ctx)
			item.SignedIn = snap.SignedIn
			item.TrayState = snap.TrayState
			if snap.Account != nil {
				item.ServerURL = snap.Account.ServerURL
				item.SiteName = snap.Account.SiteName
				item.Email = snap.Account.Email
				item.Nickname = snap.Account.Nickname
			}
		}
		out = append(out, item)
	}
	return out
}

func (m *Manager) CreateProfile(ctx context.Context, label string) (ProfileSummary, error) {
	// Respect Admin Console allowMultiAccount policy from active profile.
	if active := m.ActiveEngine(); active != nil && !active.Config().Effective().EffectiveMultiAccountAllowed {
		return ProfileSummary{}, ErrMultiAccountDisabled
	}
	var rb [6]byte
	_, _ = rand.Read(rb[:])
	id := "p_" + hex.EncodeToString(rb[:])
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = fmt.Sprintf("Account %d", len(m.metas)+1)
	}
	dataDir := filepath.Join(m.rootDir, "profiles", id)
	meta := ProfileMeta{
		ID:        id,
		Label:     cleanLabel,
		DataDir:   dataDir,
		CreatedAt: time.Now().UnixMilli(),
	}
	eng, err := m.openEngine(meta)
	if err != nil {
		return ProfileSummary{}, err
	}

	m.mu.Lock()
	runCtx := m.runCtx
	m.metas = append(m.metas, meta)
	m.engines[id] = eng
	m.activeID = id
	saveErr := m.saveManifestLocked()
	m.mu.Unlock()
	if saveErr != nil {
		_ = eng.Stop()
		return ProfileSummary{}, saveErr
	}
	if runCtx != nil {
		_ = eng.Start(runCtx)
	}
	return ProfileSummary{
		ID:        meta.ID,
		Label:     meta.Label,
		Active:    true,
		TrayState: engine.TrayStateSignedOut,
	}, nil
}

func (m *Manager) SwitchProfile(profileID string) (*engine.Engine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	eng, ok := m.engines[profileID]
	if !ok {
		return nil, ErrProfileNotFound
	}
	m.activeID = profileID
	if err := m.saveManifestLocked(); err != nil {
		return nil, err
	}
	return eng, nil
}

func (m *Manager) DeleteProfile(ctx context.Context, profileID string) error {
	m.mu.Lock()
	if len(m.metas) <= 1 {
		m.mu.Unlock()
		return ErrCannotDeleteLast
	}
	eng, ok := m.engines[profileID]
	if !ok {
		m.mu.Unlock()
		return ErrProfileNotFound
	}
	var targetDir string
	nextMetas := make([]ProfileMeta, 0, len(m.metas)-1)
	for _, meta := range m.metas {
		if meta.ID == profileID {
			targetDir = meta.DataDir
			continue
		}
		nextMetas = append(nextMetas, meta)
	}
	delete(m.engines, profileID)
	m.metas = nextMetas
	if m.activeID == profileID {
		m.activeID = m.metas[0].ID
	}
	_ = m.saveManifestLocked()
	m.mu.Unlock()

	_ = eng.Logout(ctx, false)
	_ = eng.Stop()
	if targetDir != "" && targetDir != m.rootDir {
		_ = os.RemoveAll(targetDir)
	}
	return nil
}

// AggregatedTrayState combines tray states across all concurrently running profiles
// with strict priority: attention > syncing > pending > synced > signed_out.
func (m *Manager) AggregatedTrayState(ctx context.Context) engine.TrayState {
	engs := m.AllEngines()
	best := engine.TrayStateSignedOut
	rank := func(st engine.TrayState) int {
		switch st {
		case engine.TrayStateAttention:
			return 4
		case engine.TrayStateSyncing:
			return 3
		case engine.TrayStatePending:
			return 2
		case engine.TrayStateSynced:
			return 1
		default:
			return 0
		}
	}
	for _, eng := range engs {
		st := eng.Snapshot(ctx).TrayState
		if rank(st) > rank(best) {
			best = st
		}
	}
	return best
}
