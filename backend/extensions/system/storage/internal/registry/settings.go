package registry

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

// SettingsProviders collects passive storage.SettingsProvider contributions from
// "storage.settings-provider@1" via the acyclic system.storage.policy unit.
type SettingsProviders struct {
	mu    sync.RWMutex
	items []storage.SettingsProvider
}

func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{}
}

func (*SettingsProviders) SettingsProviderID(item storage.SettingsProvider) string {
	return item.ID
}

func (p *SettingsProviders) AddSettingsProvider(item storage.SettingsProvider) error {
	if strings.TrimSpace(item.ID) == "" || item.Load == nil {
		return errors.New("storage settings provider requires ID and Load func")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.items {
		if p.items[i].ID == item.ID {
			p.items[i] = item
			return nil
		}
	}
	p.items = append(p.items, item)
	return nil
}

func (p *SettingsProviders) Load(ctx context.Context) storage.RuntimeSettings {
	out := storage.DefaultRuntimeSettings()
	if p == nil {
		return out
	}
	p.mu.RLock()
	snapshot := append([]storage.SettingsProvider(nil), p.items...)
	p.mu.RUnlock()

	for _, prov := range snapshot {
		loaded, ok, err := prov.Load(ctx)
		if err != nil || !ok {
			continue
		}
		if loaded.Telemetry.DefaultSoftBudgetBytes >= 0 {
			out.Telemetry.DefaultSoftBudgetBytes = loaded.Telemetry.DefaultSoftBudgetBytes
		}
		if loaded.Telemetry.WarnThresholdPct > 0 && loaded.Telemetry.WarnThresholdPct <= 100 {
			out.Telemetry.WarnThresholdPct = loaded.Telemetry.WarnThresholdPct
		}
		if loaded.Telemetry.CritThresholdPct > 0 && loaded.Telemetry.CritThresholdPct <= 100 {
			out.Telemetry.CritThresholdPct = loaded.Telemetry.CritThresholdPct
		}
		if loaded.Telemetry.InventoryScanIntervalHours > 0 {
			out.Telemetry.InventoryScanIntervalHours = loaded.Telemetry.InventoryScanIntervalHours
		}
		if loaded.Telemetry.OrphanGraceHours > 0 {
			out.Telemetry.OrphanGraceHours = loaded.Telemetry.OrphanGraceHours
		}
		if loaded.Telemetry.LiveWindowSeconds > 0 {
			out.Telemetry.LiveWindowSeconds = loaded.Telemetry.LiveWindowSeconds
		}
		if loaded.Mobility.DefaultMaxMBps > 0 {
			out.Mobility.DefaultMaxMBps = loaded.Mobility.DefaultMaxMBps
		}
		if loaded.Mobility.DefaultMaxIOPS > 0 {
			out.Mobility.DefaultMaxIOPS = loaded.Mobility.DefaultMaxIOPS
		}
		if loaded.Mobility.DefaultConcurrency > 0 {
			out.Mobility.DefaultConcurrency = loaded.Mobility.DefaultConcurrency
		}
		if loaded.Mobility.SourceDBRTTBackoffMs > 0 {
			out.Mobility.SourceDBRTTBackoffMs = loaded.Mobility.SourceDBRTTBackoffMs
		}
		if loaded.Mobility.CacheDrainGraceSeconds >= 0 {
			out.Mobility.CacheDrainGraceSeconds = loaded.Mobility.CacheDrainGraceSeconds
		}
		if loaded.Mobility.PubSubBridgeSeconds >= 0 {
			out.Mobility.PubSubBridgeSeconds = loaded.Mobility.PubSubBridgeSeconds
		}
		if loaded.Mobility.BitrotScrubIntervalDays > 0 {
			out.Mobility.BitrotScrubIntervalDays = loaded.Mobility.BitrotScrubIntervalDays
		}
		if loaded.Mobility.MaxConcurrentJobs > 0 {
			out.Mobility.MaxConcurrentJobs = loaded.Mobility.MaxConcurrentJobs
		}
	}
	return out
}
