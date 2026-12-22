// Package doceditor defines the vendor-neutral contract between Kanri domain
// orchestration (domains/library/officeedit) and external online document
// editor integrations (such as OnlyOffice Document Server).
package doceditor

import (
	"context"
	"path"
	"slices"
	"strings"
)

// FallbackReason enumerates structured read-only fallback reasons returned by
// session creation so clients always degrade smoothly to browser-side preview.
type FallbackReason string

const (
	FallbackDisabled           FallbackReason = "disabled"
	FallbackUnconfigured       FallbackReason = "unconfigured"
	FallbackProviderOffline    FallbackReason = "provider_offline"
	FallbackCircuitOpen        FallbackReason = "circuit_open"
	FallbackUnsupportedFormat  FallbackReason = "unsupported_format"
	FallbackFileTooLarge       FallbackReason = "file_too_large"
	FallbackPermissionDenied   FallbackReason = "permission_denied"
	FallbackLockedByOther      FallbackReason = "locked_by_other"
	FallbackApprovalRequired   FallbackReason = "approval_required"
	FallbackRetentionProtected FallbackReason = "retention_protected"
	FallbackDLPRestricted      FallbackReason = "dlp_restricted"
	FallbackProviderMismatch   FallbackReason = "provider_mismatch"
)

// CallbackAction normalizes vendor-specific webhook statuses into domain actions.
type CallbackAction string

const (
	CallbackEditing         CallbackAction = "editing"
	CallbackSaveReady       CallbackAction = "save_ready"
	CallbackForceSave       CallbackAction = "force_save"
	CallbackClosedNoChanges CallbackAction = "closed_no_changes"
	CallbackSaveError       CallbackAction = "save_error"
)

// CircuitState reports the health / circuit breaker state of an external editor node.
type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitHalfOpen CircuitState = "half_open"
	CircuitOpen     CircuitState = "open"
)

// AutoLockMode controls automatic checkout lock orchestration during online editing.
const (
	AutoLockExclusive = "exclusive"
	AutoLockAdvisory  = "advisory"
	AutoLockNone      = "none"
)

// ConflictPolicy controls writeback behavior when a newer file version was
// committed concurrently while the external editing session was active.
const (
	ConflictSaveCopy = "save_conflict_copy"
	ConflictReject   = "reject"
)

// DefaultEditableFormats lists the OOXML Office formats supported for safe
// round-trip online editing without lossy legacy binary re-encoding.
var DefaultEditableFormats = []string{"docx", "xlsx", "pptx"}

// RuntimeSettings carries hot-reloaded configuration from domains/library/officeedit
// (namespace office.editor) to external editor providers via doceditor.settings-provider@1.
type RuntimeSettings struct {
	Enabled                 bool
	Provider                string
	ServerURL               string
	PublicURL               string
	JWTSecret               string
	JWTHeader               string
	KanriCallbackBaseURL    string
	AllowedInternalCIDRs    []string
	RequestTimeoutSeconds   int
	HealthCacheTTLSeconds   int
	MaxFileSizeMB           int
	EditableFormats         []string
	AutoLockMode            string
	ConflictPolicy          string
	CircuitFailureThreshold int
	CircuitCooldownSeconds  int
}

// SettingsProvider is contributed by domain config owners so editor providers
// observe live runtimecfg edits without importing any domain package.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink receives doceditor.settings-provider@1 contributions.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}

// HealthSnapshot reports cached reachability and circuit breaker status.
type HealthSnapshot struct {
	ProviderID     string       `json:"providerId"`
	Configured     bool         `json:"configured"`
	Healthy        bool         `json:"healthy"`
	CircuitState   CircuitState `json:"circuitState"`
	LatencyMS      int64        `json:"latencyMs,omitempty"`
	LastError      string       `json:"lastError,omitempty"`
	CheckedAtUnix  int64        `json:"checkedAtUnix,omitempty"`
	FallbackReason FallbackReason
}

// ProbeResult reports the live result of an active administrator health probe.
type ProbeResult struct {
	ProviderID   string       `json:"providerId"`
	Configured   bool         `json:"configured"`
	Reachable    bool         `json:"reachable"`
	CircuitState CircuitState `json:"circuitState"`
	LatencyMS    int64        `json:"latencyMs"`
	StatusCode   int          `json:"statusCode,omitempty"`
	Message      string       `json:"message,omitempty"`
}

// SessionRequest carries all domain-authorized inputs needed by a provider to
// produce a signed browser mount descriptor.
type SessionRequest struct {
	SessionID        string
	DocumentKey      string
	SpaceID          string
	NodeID           string
	Filename         string
	MIMEType         string
	VersionNo        int64
	DocumentFetchURL string
	CallbackURL      string
	UserAccountID    string
	UserDisplayName  string
	Locale           string
	CanDownload      bool
}

// SessionDescriptor is the vendor-agnostic editor mount payload returned to Web.
type SessionDescriptor struct {
	ProviderID   string         `json:"providerId"`
	ScriptURL    string         `json:"scriptUrl"`
	DocumentKey  string         `json:"documentKey"`
	EditorConfig map[string]any `json:"editorConfig"`
}

// CallbackHTTPRequest wraps raw HTTP headers and body delivered by the external
// editor callback so signature verification stays encapsulated inside the provider.
type CallbackHTTPRequest struct {
	Headers map[string]string
	Body    []byte
}

// CallbackEvent is the verified, normalized domain event extracted from a callback.
type CallbackEvent struct {
	Action       CallbackAction
	RawStatus    int
	DocumentKey  string
	DownloadURL  string
	FileType     string
	ActorUserIDs []string
	ForceSave    bool
}

// Provider is the pluggable external online editor contract ("doceditor.provider@1").
type Provider interface {
	ProviderID() string
	Health(ctx context.Context) HealthSnapshot
	Probe(ctx context.Context) ProbeResult
	BuildSession(ctx context.Context, req SessionRequest) (SessionDescriptor, error)
	ParseAndVerifyCallback(ctx context.Context, req CallbackHTTPRequest) (CallbackEvent, error)
	FormatCallbackAck(ok bool, errMsg string) (statusCode int, contentType string, body []byte)
	FetchSavedDocument(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, string, error)
}

// NormalizeExt returns the lowercase extension without leading dot.
func NormalizeExt(filename string) string {
	ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(path.Ext(filename))), ".")
	return ext
}

// DocumentTypeForExt maps an Office extension to the canonical editor document group.
func DocumentTypeForExt(ext string) string {
	switch strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".") {
	case "docx", "docm", "dotx", "doc", "odt", "rtf":
		return "word"
	case "xlsx", "xlsm", "xltx", "xls", "ods":
		return "cell"
	case "pptx", "pptm", "ppsx", "potx", "ppt", "odp":
		return "slide"
	default:
		return ""
	}
}

// SupportsEditableFormat reports whether filename's extension is allowed for online editing.
func SupportsEditableFormat(filename string, allowed []string) bool {
	ext := NormalizeExt(filename)
	if ext == "" || DocumentTypeForExt(ext) == "" {
		return false
	}
	list := allowed
	if len(list) == 0 {
		list = DefaultEditableFormats
	}
	for _, item := range list {
		if strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item)), ".") == ext {
			return true
		}
	}
	return false
}

// NormalizeEditableFormats cleans and deduplicates an allowed-formats list.
func NormalizeEditableFormats(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if ext == "" || DocumentTypeForExt(ext) == "" {
			continue
		}
		if !slices.Contains(out, ext) {
			out = append(out, ext)
		}
	}
	if len(out) == 0 {
		return slices.Clone(DefaultEditableFormats)
	}
	return out
}
