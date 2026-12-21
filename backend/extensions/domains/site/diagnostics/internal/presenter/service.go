package presenter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/site/diagnostics/internal/config"
)

var (
	ErrDisabled             = errors.New("diagnostics disabled")
	ErrStreamDisabled       = errors.New("diagnostics live stream disabled")
	ErrTooManyStreams       = errors.New("diagnostics stream concurrency limit reached")
	ErrConsoleDisabled      = errors.New("diagnostics command console disabled")
	ErrMutatingDisabled     = errors.New("diagnostics mutating commands disabled")
	ErrSudoRequired         = errors.New("diagnostics mutating command requires sudo bearer session")
	ErrUnknownCommand       = errors.New("diagnostics command not found")
	ErrInvalidArgument      = errors.New("diagnostics invalid argument")
	ErrLogInspectorMissing  = errors.New("diagnostics log inspector unavailable")
)

var (
	ActionLogLevelChange = audit.Define("diagnostics.logs.level_change")
	ActionCommandExec    = audit.Define("diagnostics.command.exec")
)

type ProbeResult = struct {
	ID        string
	Owner     string
	OK        bool
	LatencyMs int64
	Error     string
}

type ProbeInspector interface {
	Inspect(ctx context.Context) []ProbeResult
}

type RealtimeCounter interface {
	ActiveConnections() int
}

type Options struct {
	Logs        telemetry.LogInspector
	Probes      ProbeInspector
	RuntimeCfg  runtimecfg.Reader
	Audit       audit.Recorder
	Clock       clock.Source
	RealtimeHub RealtimeCounter
}

type CommandDescriptor struct {
	Name        string `json:"name"`
	Usage       string `json:"usage"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Mutating    bool   `json:"mutating"`
}

type CommandResult struct {
	Command    string `json:"command"`
	OK         bool   `json:"ok"`
	Output     string `json:"output"`
	Data       any    `json:"data,omitempty"`
	DurationMs int64  `json:"durationMs"`
	ExecutedAt string `json:"executedAt"`
}

type BundleRequest struct {
	IncludeLogs    *bool  `json:"includeLogs,omitempty"`
	IncludeProbes  *bool  `json:"includeProbes,omitempty"`
	IncludeRuntime *bool  `json:"includeRuntime,omitempty"`
	MinLevel       string `json:"minLevel,omitempty"`
	Format         string `json:"format,omitempty"` // "markdown" | "json"
}

type BundleResponse struct {
	GeneratedAt string         `json:"generatedAt"`
	Format      string         `json:"format"`
	Markdown    string         `json:"markdown"`
	Snapshot    map[string]any `json:"snapshot"`
}

type Service struct {
	logs          telemetry.LogInspector
	probes        ProbeInspector
	runtimeCfg    runtimecfg.Reader
	audit         audit.Recorder
	clock         clock.Source
	realtimeHub   RealtimeCounter
	startedAt     time.Time
	activeStreams atomic.Int32
}

func New(opts Options) *Service {
	return &Service{
		logs:        opts.Logs,
		probes:      opts.Probes,
		runtimeCfg:  opts.RuntimeCfg,
		audit:       opts.Audit,
		clock:       opts.Clock,
		realtimeHub: opts.RealtimeHub,
		startedAt:   clock.Now(opts.Clock).UTC(),
	}
}

func (s *Service) Policy(ctx context.Context) cfgpkg.Policy {
	p := cfgpkg.Load(ctx, s.runtimeCfg)
	if s.logs != nil {
		s.logs.SetCapacity(p.RingBufferCapacity)
	}
	return p
}

func (s *Service) QueryLogs(ctx context.Context, filter telemetry.LogQueryFilter) ([]telemetry.LogEntry, uint64, telemetry.LogBufferStats, error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return nil, 0, telemetry.LogBufferStats{}, ErrDisabled
	}
	if s.logs == nil {
		return nil, 0, telemetry.LogBufferStats{}, ErrLogInspectorMissing
	}
	entries, latest := s.logs.Query(filter)
	if entries == nil {
		entries = []telemetry.LogEntry{}
	}
	return entries, latest, s.logs.Stats(), nil
}

func (s *Service) SubscribeLogs(ctx context.Context, filter telemetry.LogQueryFilter) (<-chan telemetry.LogEntry, func(), error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return nil, nil, ErrDisabled
	}
	if !p.LiveStreamEnabled {
		return nil, nil, ErrStreamDisabled
	}
	if s.logs == nil {
		return nil, nil, ErrLogInspectorMissing
	}
	cur := s.activeStreams.Add(1)
	if int(cur) > p.MaxConcurrentStreams {
		s.activeStreams.Add(-1)
		return nil, nil, ErrTooManyStreams
	}
	ch, unsub := s.logs.Subscribe(ctx, filter)
	var released atomic.Bool
	release := func() {
		if released.CompareAndSwap(false, true) {
			unsub()
			s.activeStreams.Add(-1)
		}
	}
	return ch, release, nil
}

func (s *Service) GetLogStats(ctx context.Context) (telemetry.LogBufferStats, error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return telemetry.LogBufferStats{}, ErrDisabled
	}
	if s.logs == nil {
		return telemetry.LogBufferStats{}, ErrLogInspectorMissing
	}
	return s.logs.Stats(), nil
}

func (s *Service) SetLogLevel(ctx context.Context, principal access.Principal, level string, ttlSeconds int) (telemetry.LogBufferStats, error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return telemetry.LogBufferStats{}, ErrDisabled
	}
	if s.logs == nil {
		return telemetry.LogBufferStats{}, ErrLogInspectorMissing
	}
	cleanLvl := strings.ToLower(strings.TrimSpace(level))
	if cleanLvl == "" {
		return telemetry.LogBufferStats{}, ErrInvalidArgument
	}
	if cleanLvl == "reset" {
		stats := s.logs.ResetLevel()
		_ = audit.Emit(ctx, s.audit, audit.Event{
			Action:  ActionLogLevelChange,
			Actor:   audit.UUID(principal.AccountID),
			Object:  audit.Ref("log_level", "reset"),
			Outcome: audit.Succeeded,
		})
		return stats, nil
	}
	maxSec := p.MaxLevelOverrideMinutes * 60
	if ttlSeconds <= 0 {
		ttlSeconds = min(900, maxSec)
	}
	if ttlSeconds > maxSec {
		ttlSeconds = maxSec
	}
	stats, err := s.logs.SetLevelWithTTL(cleanLvl, time.Duration(ttlSeconds)*time.Second)
	if err != nil {
		return telemetry.LogBufferStats{}, ErrInvalidArgument
	}
	_ = audit.Emit(ctx, s.audit, audit.Event{
		Action:  ActionLogLevelChange,
		Actor:   audit.UUID(principal.AccountID),
		Object:  audit.Ref("log_level", cleanLvl),
		Outcome: audit.Succeeded,
	})
	return stats, nil
}

func (s *Service) ListCommands() []CommandDescriptor {
	return []CommandDescriptor{
		{Name: "help", Usage: "help", Description: "List all allowlisted built-in diagnostic commands", Category: "general"},
		{Name: "runtime-stats", Usage: "runtime-stats", Description: "Inspect Go runtime memory, heap, GC pauses, goroutines, and process uptime", Category: "runtime"},
		{Name: "health", Usage: "health", Description: "Run all registered subsystem health probes and report latencies", Category: "health"},
		{Name: "probes", Usage: "probes", Description: "Alias for health 鈥?show per-probe latency and error status", Category: "health"},
		{Name: "logs stats", Usage: "logs stats", Description: "Show in-memory log ring buffer utilization, active SSE streams, and current level", Category: "logs"},
		{Name: "logs tail", Usage: "logs tail [limit] [level]", Description: "Show recent sanitized runtime log entries (default limit 30)", Category: "logs"},
		{Name: "logs errors", Usage: "logs errors [limit]", Description: "Show recent WARN and ERROR log entries (default limit 30)", Category: "logs"},
		{Name: "logs search", Usage: "logs search <keyword>", Description: "Search buffered runtime logs by keyword or correlationId", Category: "logs"},
		{Name: "logs level", Usage: "logs level <debug|info|warn|error|reset> [seconds]", Description: "Temporarily override runtime log verbosity (requires mutating commands enabled + Sudo)", Category: "logs", Mutating: true},
		{Name: "realtime stats", Usage: "realtime stats", Description: "Show active WebSocket/SSE connections on this node", Category: "realtime"},
		{Name: "config", Usage: "config", Description: "Show active system.diagnostics runtime policy", Category: "config"},
		{Name: "bundle", Usage: "bundle [minLevel]", Description: "Generate a sanitized Markdown AI/Agent diagnostic bundle", Category: "diagnostics"},
	}
}

func (s *Service) ExecCommand(ctx context.Context, principal access.Principal, rawCommand string, elevatedBearer bool) (CommandResult, error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return CommandResult{}, ErrDisabled
	}
	if !p.CommandConsoleEnabled {
		return CommandResult{}, ErrConsoleDisabled
	}
	trimmed := strings.TrimSpace(rawCommand)
	if trimmed == "" || len(trimmed) > 512 {
		return CommandResult{}, ErrInvalidArgument
	}
	tokens := strings.Fields(trimmed)
	start := time.Now()
	nowStr := clock.Now(s.clock).UTC().Format(time.RFC3339)

	emitAudit := func(cmdName string, ok bool) {
		outcome := audit.Succeeded
		if !ok {
			outcome = audit.Failed
		}
		_ = audit.Emit(ctx, s.audit, audit.Event{
			Action:  ActionCommandExec,
			Actor:   audit.UUID(principal.AccountID),
			Object:  audit.Ref("diag_cmd", cmdName),
			Outcome: outcome,
		})
	}

	cmd := strings.ToLower(tokens[0])
	switch cmd {
	case "help", "?":
		cmds := s.ListCommands()
		var sb strings.Builder
		sb.WriteString("Available allowlisted diagnostic commands (zero OS shell):\n")
		for _, c := range cmds {
			tag := ""
			if c.Mutating {
				tag = " [mutating, sudo]"
			}
			fmt.Fprintf(&sb, "  %-42s %s%s\n", c.Usage, c.Description, tag)
		}
		emitAudit("help", true)
		return CommandResult{Command: trimmed, OK: true, Output: sb.String(), Data: cmds, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

	case "runtime-stats", "runtime", "stats":
		snap := s.collectRuntimeSnapshot()
		out := fmt.Sprintf(
			"Host: %s (%s/%s)\nGo: %s | CPUs: %d | Goroutines: %d | Uptime: %s\nMemory: HeapAlloc=%.2f MiB | HeapSys=%.2f MiB | HeapInuse=%.2f MiB | NumGC=%d",
			snap["hostname"], snap["os"], snap["arch"],
			snap["goVersion"], snap["numCpu"], snap["goroutines"], snap["uptime"],
			snap["heapAllocMb"], snap["heapSysMb"], snap["heapInuseMb"], snap["numGc"],
		)
		emitAudit("runtime-stats", true)
		return CommandResult{Command: trimmed, OK: true, Output: out, Data: snap, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

	case "health", "probes":
		probes := s.collectProbes(ctx)
		var sb strings.Builder
		allOK := true
		for _, pr := range probes {
			status := "OK"
			if !pr.OK {
				status = "FAIL"
				allOK = false
			}
			if pr.Error != "" {
				fmt.Fprintf(&sb, "[%s] %-28s (%4dms)  err=%s\n", status, pr.ID, pr.LatencyMs, pr.Error)
			} else {
				fmt.Fprintf(&sb, "[%s] %-28s (%4dms)\n", status, pr.ID, pr.LatencyMs)
			}
		}
		if len(probes) == 0 {
			sb.WriteString("No health probes registered on this node.\n")
		}
		emitAudit("health", allOK)
		return CommandResult{Command: trimmed, OK: allOK, Output: sb.String(), Data: probes, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

	case "realtime":
		conns := 0
		if s.realtimeHub != nil {
			conns = s.realtimeHub.ActiveConnections()
		}
		data := map[string]any{"activeConnections": conns}
		emitAudit("realtime-stats", true)
		return CommandResult{
			Command:    trimmed,
			OK:         true,
			Output:     fmt.Sprintf("Active realtime connections on this node: %d", conns),
			Data:       data,
			DurationMs: time.Since(start).Milliseconds(),
			ExecutedAt: nowStr,
		}, nil

	case "config":
		b, _ := json.MarshalIndent(p, "", "  ")
		emitAudit("config", true)
		return CommandResult{Command: trimmed, OK: true, Output: string(b), Data: p, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

	case "bundle":
		minLvl := "WARN"
		if len(tokens) >= 2 {
			minLvl = tokens[1]
		}
		bundle, err := s.GenerateBundle(ctx, BundleRequest{MinLevel: minLvl, Format: "markdown"})
		if err != nil {
			emitAudit("bundle", false)
			return CommandResult{}, err
		}
		emitAudit("bundle", true)
		return CommandResult{Command: trimmed, OK: true, Output: bundle.Markdown, Data: bundle.Snapshot, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

	case "logs":
		if s.logs == nil {
			return CommandResult{}, ErrLogInspectorMissing
		}
		sub := "tail"
		if len(tokens) >= 2 {
			sub = strings.ToLower(tokens[1])
		}
		switch sub {
		case "stats":
			st := s.logs.Stats()
			out := fmt.Sprintf("Level: %s (base: %s) | Buffered: %d/%d | TotalCaptured: %d | Dropped: %d | ActiveStreams: %d",
				st.CurrentLevel, st.BaseLevel, st.Buffered, st.Capacity, st.TotalCaptured, st.DroppedEvents, st.ActiveSubscribers)
			emitAudit("logs-stats", true)
			return CommandResult{Command: trimmed, OK: true, Output: out, Data: st, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil

		case "tail", "errors":
			limit := 30
			minLvl := ""
			if sub == "errors" {
				minLvl = "WARN"
			}
			if len(tokens) >= 3 {
				if n, err := strconv.Atoi(tokens[2]); err == nil && n > 0 {
					limit = min(n, 500)
				} else if sub == "tail" {
					minLvl = tokens[2]
				}
			}
			if len(tokens) >= 4 && sub == "tail" {
				minLvl = tokens[3]
			}
			entries, _ := s.logs.Query(telemetry.LogQueryFilter{MinLevel: minLvl, Limit: limit})
			emitAudit("logs-"+sub, true)
			return CommandResult{
				Command:    trimmed,
				OK:         true,
				Output:     formatLogLines(entries),
				Data:       entries,
				DurationMs: time.Since(start).Milliseconds(),
				ExecutedAt: nowStr,
			}, nil

		case "search":
			if len(tokens) < 3 {
				return CommandResult{}, ErrInvalidArgument
			}
			q := strings.Join(tokens[2:], " ")
			entries, _ := s.logs.Query(telemetry.LogQueryFilter{Query: q, Limit: 100})
			emitAudit("logs-search", true)
			return CommandResult{
				Command:    trimmed,
				OK:         true,
				Output:     formatLogLines(entries),
				Data:       entries,
				DurationMs: time.Since(start).Milliseconds(),
				ExecutedAt: nowStr,
			}, nil

		case "level":
			if !p.AllowMutatingCommands {
				return CommandResult{}, ErrMutatingDisabled
			}
			if !elevatedBearer {
				return CommandResult{}, ErrSudoRequired
			}
			if len(tokens) < 3 {
				return CommandResult{}, ErrInvalidArgument
			}
			ttlSec := 0
			if len(tokens) >= 4 {
				if n, err := strconv.Atoi(tokens[3]); err == nil && n > 0 {
					ttlSec = n
				}
			}
			st, err := s.SetLogLevel(ctx, principal, tokens[2], ttlSec)
			if err != nil {
				emitAudit("logs-level", false)
				return CommandResult{}, err
			}
			out := fmt.Sprintf("Log level set to %s (base: %s)", st.CurrentLevel, st.BaseLevel)
			if st.OverrideExpiresAt != nil {
				out += fmt.Sprintf(", auto-resets at %s", st.OverrideExpiresAt.Format(time.RFC3339))
			}
			emitAudit("logs-level", true)
			return CommandResult{Command: trimmed, OK: true, Output: out, Data: st, DurationMs: time.Since(start).Milliseconds(), ExecutedAt: nowStr}, nil
		default:
			return CommandResult{}, ErrUnknownCommand
		}
	default:
		return CommandResult{}, ErrUnknownCommand
	}
}

func (s *Service) GenerateBundle(ctx context.Context, req BundleRequest) (BundleResponse, error) {
	p := s.Policy(ctx)
	if !p.Enabled {
		return BundleResponse{}, ErrDisabled
	}
	incLogs := req.IncludeLogs == nil || *req.IncludeLogs
	incProbes := req.IncludeProbes == nil || *req.IncludeProbes
	incRuntime := req.IncludeRuntime == nil || *req.IncludeRuntime
	minLvl := strings.TrimSpace(req.MinLevel)
	if minLvl == "" {
		minLvl = "WARN"
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "json" {
		format = "markdown"
	}

	now := clock.Now(s.clock).UTC()
	snapshot := map[string]any{
		"generatedAt": now.Format(time.RFC3339),
	}

	var md strings.Builder
	fmt.Fprintf(&md, "# Kanri Diagnostic Bundle\n\n- **Generated At**: `%s`\n", now.Format(time.RFC3339))

	if incRuntime {
		rt := s.collectRuntimeSnapshot()
		snapshot["runtime"] = rt
		fmt.Fprintf(&md, "\n## Runtime & Process\n\n- Host: `%s` (%s/%s)\n- Go: `%s` 路 CPUs: `%d` 路 Goroutines: `%d` 路 Uptime: `%s`\n- Heap: `%.2f MiB` alloc / `%.2f MiB` inuse 路 GC Cycles: `%d`\n",
			rt["hostname"], rt["os"], rt["arch"], rt["goVersion"], rt["numCpu"], rt["goroutines"], rt["uptime"],
			rt["heapAllocMb"], rt["heapInuseMb"], rt["numGc"])
		if s.realtimeHub != nil {
			conns := s.realtimeHub.ActiveConnections()
			snapshot["realtimeConnections"] = conns
			fmt.Fprintf(&md, "- Active Realtime Connections: `%d`\n", conns)
		}
	}

	if incProbes {
		probes := s.collectProbes(ctx)
		snapshot["probes"] = probes
		md.WriteString("\n## Subsystem Health Probes\n\n| Probe | Status | Latency (ms) | Error |\n| :--- | :--- | ---: | :--- |\n")
		for _, pr := range probes {
			st := "OK"
			if !pr.OK {
				st = "FAIL"
			}
			fmt.Fprintf(&md, "| `%s` | %s | %d | %s |\n", pr.ID, st, pr.LatencyMs, pr.Error)
		}
	}

	if incLogs && s.logs != nil {
		entries, _ := s.logs.Query(telemetry.LogQueryFilter{
			MinLevel: minLvl,
			Limit:    p.BundleMaxLogEntries,
		})
		stats := s.logs.Stats()
		snapshot["logStats"] = stats
		snapshot["logs"] = entries
		fmt.Fprintf(&md, "\n## Recent Logs (Level >= %s, %d entries)\n\n", strings.ToUpper(minLvl), len(entries))
		if len(entries) == 0 {
			md.WriteString("_No matching log entries in buffer._\n")
		} else {
			md.WriteString("```text\n")
			md.WriteString(formatLogLines(entries))
			md.WriteString("```\n")
		}
	}

	return BundleResponse{
		GeneratedAt: now.Format(time.RFC3339),
		Format:      format,
		Markdown:    md.String(),
		Snapshot:    snapshot,
	}, nil
}

func (s *Service) collectRuntimeSnapshot() map[string]any {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	hostname, _ := os.Hostname()
	uptime := clock.Now(s.clock).UTC().Sub(s.startedAt).Round(time.Second)
	return map[string]any{
		"hostname":    hostname,
		"pid":         os.Getpid(),
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"goVersion":   runtime.Version(),
		"numCpu":      runtime.NumCPU(),
		"goroutines":  runtime.NumGoroutine(),
		"uptime":      uptime.String(),
		"uptimeSec":   int64(uptime.Seconds()),
		"heapAllocMb": float64(ms.HeapAlloc) / (1024 * 1024),
		"heapInuseMb": float64(ms.HeapInuse) / (1024 * 1024),
		"heapSysMb":   float64(ms.HeapSys) / (1024 * 1024),
		"numGc":       ms.NumGC,
	}
}

func (s *Service) collectProbes(ctx context.Context) []ProbeResult {
	if s.probes == nil {
		return nil
	}
	return s.probes.Inspect(ctx)
}

func formatLogLines(entries []telemetry.LogEntry) string {
	if len(entries) == 0 {
		return "(no matching log entries)\n"
	}
	var sb strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&sb, "#%d %s [%-5s] [%s] %s",
			e.Seq,
			e.Time.UTC().Format("15:04:05.000"),
			e.Level,
			e.Category,
			e.Message,
		)
		if e.Operation != "" {
			fmt.Fprintf(&sb, " op=%q", e.Operation)
		}
		if e.CorrelationID != "" {
			fmt.Fprintf(&sb, " corr=%s", e.CorrelationID)
		}
		if len(e.Attrs) > 0 {
			if raw, err := json.Marshal(e.Attrs); err == nil {
				fmt.Fprintf(&sb, " %s", string(raw))
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}
