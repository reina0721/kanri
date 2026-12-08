package probes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/probes/internal"
)

type check struct {
	transport.Probe
	owner string
}
type Checks struct{ items []check }

func NewChecks() *Checks                         { return &Checks{} }
func (*Checks) ProbeID(p transport.Probe) string { return p.ID }
func (c *Checks) AddProbe(p transport.Probe) error {
	return c.AddOwnedProbe(p.ID, p)
}
func (c *Checks) AddOwnedProbe(owner string, p transport.Probe) error {
	if owner == "" || strings.TrimSpace(p.ID) == "" || p.Check == nil {
		return errors.New("incomplete readiness probe")
	}
	n, found := slices.BinarySearchFunc(c.items, p.ID, func(v check, id string) int { return strings.Compare(v.ID, id) })
	if found {
		return fmt.Errorf("readiness probe %q owned by both %q and %q", p.ID, c.items[n].owner, owner)
	}
	c.items = slices.Insert(c.items, n, check{p, owner})
	return nil
}
func (c *Checks) check(ctx context.Context) error {
	for _, p := range c.items {
		if err := p.Check(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ProbeResult is an unnamed struct alias returned via probes.inspector@1.
type ProbeResult = struct {
	ID        string
	Owner     string
	OK        bool
	LatencyMs int64
	Error     string
}

// Inspector exposes per-probe readiness evaluation results without altering /healthz or /readyz.
type Inspector interface {
	Inspect(ctx context.Context) []ProbeResult
}

func (c *Checks) Inspect(ctx context.Context) []ProbeResult {
	if c == nil || len(c.items) == 0 {
		return []ProbeResult{}
	}
	out := make([]ProbeResult, 0, len(c.items))
	for _, p := range c.items {
		start := time.Now()
		err := p.Check(ctx)
		res := ProbeResult{
			ID:        p.ID,
			Owner:     p.owner,
			OK:        err == nil,
			LatencyMs: time.Since(start).Milliseconds(),
		}
		if err != nil {
			res.Error = err.Error()
		}
		out = append(out, res)
	}
	return out
}

type Settings struct{ RequireHostReady bool }

func Load(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	raw, ok := section.Lookup("PROBES_REQUIRE_HOST_READY")
	if !ok {
		return Settings{}, nil
	}
	strict, err := strconv.ParseBool(raw)
	if err != nil {
		return Settings{}, &config.FieldError{Field: "PROBES_REQUIRE_HOST_READY"}
	}
	return Settings{RequireHostReady: strict}, nil
}

// WriterInputs is selected when the product requires a writable data store.
type WriterInputs struct {
	Probes   transport.Probes
	Writable func(context.Context) error
}

func RequireWriter(in WriterInputs) error {
	if in.Writable == nil {
		return errors.New("missing storage write-readiness check")
	}
	return in.Probes.AddProbe(transport.Probe{ID: "storage.write", Check: in.Writable})
}

type HTTPInputs struct {
	Units    spi.UnitSink
	Settings Settings
	Routes   transport.Routes
	Checks   *Checks
	Observer telemetry.Observer
}

func BindHTTP(in HTTPInputs) (result Inspector, err error) {
	state, err := internal.AttachReadiness(in.Units, in.Checks.check, in.Settings.RequireHostReady, in.Observer)
	if err != nil {
		return nil, err
	}
	if err := registerRoutes(in.Routes, state.Check); err != nil {
		return nil, err
	}
	return in.Checks, nil
}

func Bind(units spi.UnitSink, cfg Settings, out transport.Routes, checks *Checks, observer telemetry.Observer) error {
	_, err := BindHTTP(HTTPInputs{
		Units:    units,
		Settings: cfg,
		Routes:   out,
		Checks:   checks,
		Observer: observer,
	})
	return err
}

// RegisterHTTP preserves dependency-only semantics for callers that supply their own lifecycle.
func RegisterHTTP(out transport.Routes, checks *Checks) error {
	return registerRoutes(out, checks.check)
}

func registerRoutes(out transport.Routes, check func(context.Context) error) error {
	for _, r := range []struct {
		path   string
		handle http.HandlerFunc
	}{{"/healthz", internal.Live}, {"/readyz", internal.Ready(check)}} {
		name := "GET " + r.path
		handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			transport.MarkProbe(req.Context())
			r.handle(w, req)
		})
		if err := out.AddRoute(transport.Route{ID: name, Method: "GET", Path: r.path, OperationOwner: "probes", OperationName: name, Handle: handler}); err != nil {
			return err
		}
	}
	return nil
}
