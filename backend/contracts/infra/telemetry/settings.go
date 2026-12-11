package telemetry

import "context"

// TraceRuntimeSettings holds Console-editable dynamic tracing policy overrides
// supplied to system.observability via passive slot "observability.settings-provider@1".
type TraceRuntimeSettings struct {
	Enabled           bool     `json:"enabled"`
	SampleRatio       float64  `json:"sampleRatio"`
	EnabledSpanGroups []string `json:"enabledSpanGroups"`
}

// DefaultTraceRuntimeSettings returns default dynamic tracing settings.
func DefaultTraceRuntimeSettings() TraceRuntimeSettings {
	return TraceRuntimeSettings{
		Enabled:           true,
		SampleRatio:       0.1,
		EnabledSpanGroups: []string{"http", "database", "mail", "jobs", "storage", "search", "preview", "outbox"},
	}
}

// SettingsProvider supplies dynamic observability settings without inverting quadrant dependencies.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (TraceRuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive observability settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
