package logging

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

const (
	defaultRingCapacity = 3000
	minRingCapacity     = 200
	maxRingCapacity     = 20000
	subscriberBufSize   = 256
	maxDiagMsgBytes     = 512
	maxDiagAttrStrBytes = 1024
	maxDiagAttrs        = 24
)

var sensitiveKeyTokens = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"cookie",
	"authorization",
	"apikey",
	"api_key",
	"private_key",
	"privatekey",
	"passphrase",
	"credential",
	"jwt",
	"totp",
	"recovery_code",
}

var sensitiveValuePrefixes = []string{
	"bearer ",
	"kr_pat_",
	"enc:v1:",
	"-----begin ",
	"basic ",
}

type logSubscriber struct {
	filter telemetry.LogQueryFilter
	ch     chan telemetry.LogEntry
	closed atomic.Bool
}

// RingBuffer stores bounded sanitized diagnostic log records in memory and fans out
// live matches to bounded SSE subscribers without ever blocking the logging hot path.
type RingBuffer struct {
	mu           sync.RWMutex
	entries      []telemetry.LogEntry
	capacity     int
	nextSeq      uint64
	dropped      atomic.Uint64
	subs         map[uint64]*logSubscriber
	nextSubID    uint64
	output       *Output
	baseLevel    slog.Level
	overrideMu   sync.Mutex
	overrideExp  *time.Time
	overrideStop *time.Timer
}

func NewRingBuffer(output *Output, baseLevel slog.Level, capacity int) *RingBuffer {
	capacity = clampCapacity(capacity)
	return &RingBuffer{
		entries:   make([]telemetry.LogEntry, 0, min(capacity, 512)),
		capacity:  capacity,
		subs:      make(map[uint64]*logSubscriber),
		output:    output,
		baseLevel: baseLevel,
	}
}

func clampCapacity(c int) int {
	if c <= 0 {
		return defaultRingCapacity
	}
	if c < minRingCapacity {
		return minRingCapacity
	}
	if c > maxRingCapacity {
		return maxRingCapacity
	}
	return c
}

func (rb *RingBuffer) Append(entry telemetry.LogEntry) {
	if rb == nil {
		return
	}
	rb.mu.Lock()
	rb.nextSeq++
	entry.Seq = rb.nextSeq
	if len(rb.entries) < rb.capacity {
		rb.entries = append(rb.entries, entry)
	} else if rb.capacity > 0 {
		copy(rb.entries, rb.entries[1:])
		rb.entries[len(rb.entries)-1] = entry
	}
	var subs []*logSubscriber
	if len(rb.subs) > 0 {
		subs = make([]*logSubscriber, 0, len(rb.subs))
		for _, s := range rb.subs {
			subs = append(subs, s)
		}
	}
	rb.mu.Unlock()

	for _, sub := range subs {
		if sub.closed.Load() || !matchesFilter(entry, sub.filter) {
			continue
		}
		select {
		case sub.ch <- entry:
		default:
			rb.dropped.Add(1)
		}
	}
}

func (rb *RingBuffer) SetCapacity(capacity int) {
	if rb == nil {
		return
	}
	nextCap := clampCapacity(capacity)
	rb.mu.Lock()
	rb.capacity = nextCap
	if len(rb.entries) > nextCap {
		trimmed := make([]telemetry.LogEntry, nextCap)
		copy(trimmed, rb.entries[len(rb.entries)-nextCap:])
		rb.entries = trimmed
	}
	rb.mu.Unlock()
}

func (rb *RingBuffer) Query(filter telemetry.LogQueryFilter) ([]telemetry.LogEntry, uint64) {
	if rb == nil {
		return nil, 0
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	rb.mu.RLock()
	latest := rb.nextSeq
	matched := make([]telemetry.LogEntry, 0, min(limit, len(rb.entries)))
	// Walk from newest to oldest when no SinceSeq cursor is specified so callers see most recent records,
	// then reverse into chronological order.
	if filter.SinceSeq > 0 {
		for _, e := range rb.entries {
			if e.Seq <= filter.SinceSeq {
				continue
			}
			if matchesFilter(e, filter) {
				matched = append(matched, e)
				if len(matched) >= limit {
					break
				}
			}
		}
	} else {
		for i := len(rb.entries) - 1; i >= 0; i-- {
			e := rb.entries[i]
			if matchesFilter(e, filter) {
				matched = append(matched, e)
				if len(matched) >= limit {
					break
				}
			}
		}
		for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
			matched[i], matched[j] = matched[j], matched[i]
		}
	}
	rb.mu.RUnlock()
	return matched, latest
}

func (rb *RingBuffer) Subscribe(ctx context.Context, filter telemetry.LogQueryFilter) (<-chan telemetry.LogEntry, func()) {
	ch := make(chan telemetry.LogEntry, subscriberBufSize)
	if rb == nil {
		close(ch)
		return ch, func() {}
	}
	sub := &logSubscriber{filter: filter, ch: ch}
	rb.mu.Lock()
	rb.nextSubID++
	id := rb.nextSubID
	rb.subs[id] = sub
	rb.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			sub.closed.Store(true)
			rb.mu.Lock()
			delete(rb.subs, id)
			rb.mu.Unlock()
		})
	}
	if ctx != nil {
		go func() {
			<-ctx.Done()
			cancel()
		}()
	}
	return ch, cancel
}

func (rb *RingBuffer) Stats() telemetry.LogBufferStats {
	if rb == nil {
		return telemetry.LogBufferStats{}
	}
	rb.mu.RLock()
	capVal := rb.capacity
	bufLen := len(rb.entries)
	total := rb.nextSeq
	activeSubs := len(rb.subs)
	rb.mu.RUnlock()

	rb.overrideMu.Lock()
	var expCopy *time.Time
	if rb.overrideExp != nil {
		t := *rb.overrideExp
		expCopy = &t
	}
	rb.overrideMu.Unlock()

	curLvl := rb.baseLevel
	if rb.output != nil {
		curLvl = rb.output.level.Level()
	}
	return telemetry.LogBufferStats{
		Capacity:          capVal,
		Buffered:          bufLen,
		TotalCaptured:     total,
		DroppedEvents:     rb.dropped.Load(),
		ActiveSubscribers: activeSubs,
		CurrentLevel:      levelString(curLvl),
		BaseLevel:         levelString(rb.baseLevel),
		OverrideExpiresAt: expCopy,
	}
}

func (rb *RingBuffer) SetLevelWithTTL(level string, ttl time.Duration) (telemetry.LogBufferStats, error) {
	if rb == nil || rb.output == nil {
		return telemetry.LogBufferStats{}, errors.New("log output unavailable")
	}
	if strings.EqualFold(strings.TrimSpace(level), "reset") {
		return rb.ResetLevel(), nil
	}
	parsed, ok := parseLevel(level)
	if !ok {
		return telemetry.LogBufferStats{}, errors.New("unsupported log level")
	}
	if err := rb.output.SetLevel(parsed); err != nil {
		return telemetry.LogBufferStats{}, err
	}
	rb.overrideMu.Lock()
	if rb.overrideStop != nil {
		rb.overrideStop.Stop()
		rb.overrideStop = nil
	}
	if ttl > 0 {
		exp := time.Now().UTC().Add(ttl)
		rb.overrideExp = &exp
		rb.overrideStop = time.AfterFunc(ttl, func() {
			_ = rb.ResetLevel()
		})
	} else {
		rb.overrideExp = nil
	}
	rb.overrideMu.Unlock()
	return rb.Stats(), nil
}

func (rb *RingBuffer) ResetLevel() telemetry.LogBufferStats {
	if rb == nil || rb.output == nil {
		return telemetry.LogBufferStats{}
	}
	_ = rb.output.SetLevel(rb.baseLevel)
	rb.overrideMu.Lock()
	if rb.overrideStop != nil {
		rb.overrideStop.Stop()
		rb.overrideStop = nil
	}
	rb.overrideExp = nil
	rb.overrideMu.Unlock()
	return rb.Stats()
}

func parseLevel(raw string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return slog.LevelInfo, false
	}
}

func levelString(l slog.Level) string {
	switch {
	case l <= slog.LevelDebug:
		return "DEBUG"
	case l < slog.LevelWarn:
		return "INFO"
	case l < slog.LevelError:
		return "WARN"
	default:
		return "ERROR"
	}
}

func levelRank(s string) int {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "DEBUG":
		return 0
	case "INFO":
		return 1
	case "WARN", "WARNING":
		return 2
	case "ERROR":
		return 3
	default:
		return -1
	}
}

func matchesFilter(e telemetry.LogEntry, f telemetry.LogQueryFilter) bool {
	if f.MinLevel != "" {
		want := levelRank(f.MinLevel)
		if want >= 0 && levelRank(e.Level) < want {
			return false
		}
	}
	if f.Category != "" && !strings.EqualFold(e.Category, f.Category) {
		return false
	}
	if f.Operation != "" && !strings.Contains(strings.ToLower(e.Operation), strings.ToLower(f.Operation)) {
		return false
	}
	if f.CorrelationID != "" && !strings.EqualFold(e.CorrelationID, strings.TrimSpace(f.CorrelationID)) {
		return false
	}
	if f.TraceID != "" && !strings.EqualFold(e.TraceID, strings.TrimSpace(f.TraceID)) {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		if strings.Contains(strings.ToLower(e.Message), q) ||
			strings.Contains(strings.ToLower(e.Category), q) ||
			strings.Contains(strings.ToLower(e.Operation), q) ||
			strings.Contains(strings.ToLower(e.Owner), q) ||
			strings.Contains(strings.ToLower(e.CorrelationID), q) {
			return true
		}
		for k, v := range e.Attrs {
			if strings.Contains(strings.ToLower(k), q) {
				return true
			}
			if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), q) {
				return true
			}
		}
		return false
	}
	return true
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	for _, tok := range sensitiveKeyTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func sanitizeStringValue(raw string, maxBytes int) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	lower := strings.ToLower(cleaned)
	for _, pfx := range sensitiveValuePrefixes {
		if strings.Contains(lower, pfx) {
			return "[REDACTED]"
		}
	}
	if len(cleaned) > maxBytes {
		return cleaned[:maxBytes] + "…"
	}
	return strings.Clone(cleaned)
}

func collectSafeDiagnosticAttrs(attrs []slog.Attr, rec slog.Record) map[string]any {
	out := make(map[string]any, 8)
	budget := maxDiagAttrs
	var visit func(a slog.Attr, depth int)
	visit = func(a slog.Attr, depth int) {
		if budget <= 0 || depth > 3 {
			return
		}
		v := a.Value
		if a.Key == "" && v.Kind() == slog.KindGroup {
			for _, sub := range v.Group() {
				visit(sub, depth+1)
			}
			return
		}
		key := sanitizeStringValue(a.Key, 64)
		if key == "" {
			return
		}
		if isSensitiveKey(key) {
			out[key] = "[REDACTED]"
			budget--
			return
		}
		// Never resolve LogValuer or call arbitrary KindAny methods (zero side-effect safety).
		switch v.Kind() {
		case slog.KindString:
			out[key] = sanitizeStringValue(v.String(), maxDiagAttrStrBytes)
			budget--
		case slog.KindInt64:
			out[key] = v.Int64()
			budget--
		case slog.KindUint64:
			out[key] = strconv.FormatUint(v.Uint64(), 10)
			budget--
		case slog.KindFloat64:
			out[key] = v.Float64()
			budget--
		case slog.KindBool:
			out[key] = v.Bool()
			budget--
		case slog.KindDuration:
			out[key] = v.Duration().String()
			budget--
		case slog.KindTime:
			out[key] = v.Time().UTC().Format(time.RFC3339Nano)
			budget--
		}
	}
	for _, a := range attrs {
		visit(a, 0)
	}
	rec.Attrs(func(a slog.Attr) bool {
		visit(a, 0)
		return budget > 0
	})
	if len(out) == 0 {
		return nil
	}
	return out
}
