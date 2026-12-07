package worker

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/robfig/cron/v3"
)

type queueKindKey struct {
	queue string
	kind  string
}

// Handlers collects passive jobs.handlers@1 contributions before binding seals them.
type Handlers struct {
	mu      sync.Mutex
	sealed  bool
	byID    map[string]jobs.HandlerSpec
	byRoute map[queueKindKey]string
}

// NewHandlers constructs an empty handler slot receiver.
func NewHandlers() *Handlers {
	return &Handlers{}
}

// HandlerID returns the stable contribution identity required by the slot contract.
func (*Handlers) HandlerID(spec jobs.HandlerSpec) string {
	return spec.ID
}

// AddHandler validates and registers a job handler contribution before sealing.
func (h *Handlers) AddHandler(spec jobs.HandlerSpec) error {
	if h == nil {
		return errors.New("nil job handlers registry")
	}
	id := strings.TrimSpace(spec.ID)
	q := strings.TrimSpace(spec.Queue)
	kind := strings.TrimSpace(spec.Kind)
	if id == "" || q == "" || kind == "" || spec.Handle == nil || spec.Lease < 0 {
		return errors.New("invalid job handler specification")
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sealed {
		return errors.New("job handlers registry is already sealed")
	}
	if h.byID == nil {
		h.byID = make(map[string]jobs.HandlerSpec)
		h.byRoute = make(map[queueKindKey]string)
	}
	if _, dup := h.byID[id]; dup {
		return errors.New("duplicate job handler id")
	}
	route := queueKindKey{queue: q, kind: kind}
	if _, dup := h.byRoute[route]; dup {
		return errors.New("duplicate job handler for queue and kind")
	}
	spec.ID = id
	spec.Queue = q
	spec.Kind = kind
	h.byID[id] = spec
	h.byRoute[route] = id
	return nil
}

// SealForQueue seals the registry and returns handlers matching targetQueue keyed by kind.
func (h *Handlers) SealForQueue(targetQueue string) map[string]jobs.HandlerSpec {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sealed = true
	out := make(map[string]jobs.HandlerSpec)
	for _, id := range slices.Sorted(maps.Keys(h.byID)) {
		spec := h.byID[id]
		if spec.Queue == targetQueue {
			out[spec.Kind] = spec
		}
	}
	h.byID = nil
	h.byRoute = nil
	return out
}

// Schedules collects passive jobs.schedules@1 contributions before binding seals them.
type Schedules struct {
	mu     sync.Mutex
	sealed bool
	byID   map[string]jobs.ScheduleSpec
}

// NewSchedules constructs an empty schedule slot receiver.
func NewSchedules() *Schedules {
	return &Schedules{}
}

// ScheduleID returns the stable contribution identity required by the slot contract.
func (*Schedules) ScheduleID(spec jobs.ScheduleSpec) string {
	return spec.ID
}

// AddSchedule validates and registers a recurring schedule contribution before sealing.
func (s *Schedules) AddSchedule(spec jobs.ScheduleSpec) error {
	if s == nil {
		return errors.New("nil job schedules registry")
	}
	id := strings.TrimSpace(spec.ID)
	q := strings.TrimSpace(spec.Queue)
	kind := strings.TrimSpace(spec.Kind)
	cronExpr := strings.TrimSpace(spec.CronExpr)
	if id == "" || kind == "" {
		return errors.New("invalid job schedule specification")
	}
	if cronExpr != "" {
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			return fmt.Errorf("invalid cron schedule %q: %w", cronExpr, err)
		}
	} else if spec.Interval < time.Millisecond {
		return errors.New("invalid job schedule specification")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealed {
		return errors.New("job schedules registry is already sealed")
	}
	if s.byID == nil {
		s.byID = make(map[string]jobs.ScheduleSpec)
	}
	if _, dup := s.byID[id]; dup {
		return errors.New("duplicate job schedule id")
	}
	spec.ID = id
	spec.Queue = q
	spec.Kind = kind
	spec.CronExpr = cronExpr
	spec.Payload = slices.Clone(spec.Payload)
	s.byID[id] = spec
	return nil
}

// Seal freezes the schedule registry and returns all schedules in deterministic ID order.
func (s *Schedules) Seal() []jobs.ScheduleSpec {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sealed = true
	out := make([]jobs.ScheduleSpec, 0, len(s.byID))
	for _, id := range slices.Sorted(maps.Keys(s.byID)) {
		out = append(out, s.byID[id])
	}
	s.byID = nil
	return out
}
