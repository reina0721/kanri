package router

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/go-chi/chi/v5"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/system/http/internal/negotiation"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Routes struct {
	items  []transport.Route
	owners map[string]string
}
type Layers struct {
	items  []transport.Layer
	owners map[string]string
}
type ErrorHandlers struct {
	handler transport.FallbackErrorHandler
	set     bool
}

func (*Routes) RouteID(r transport.Route) string                           { return r.ID }
func (*Layers) LayerID(l transport.Layer) string                           { return l.ID }
func (*ErrorHandlers) ErrorHandlerID(h transport.FallbackErrorHandler) string { return h.ID }

func (e *ErrorHandlers) AddErrorHandler(h transport.FallbackErrorHandler) error {
	if h.ID == "" || h.Handle == nil {
		return errors.New("incomplete error handler contribution")
	}
	if e.set {
		return fmt.Errorf("duplicate error handler %q conflicts with %q", h.ID, e.handler.ID)
	}
	e.handler = h
	e.set = true
	return nil
}

func (r *Routes) AddRoute(v transport.Route) error {
	return r.AddOwnedRoute(v.OperationOwner, v)
}

func (r *Routes) AddOwnedRoute(owner string, v transport.Route) error {
	v.Method = strings.ToUpper(v.Method)
	if owner == "" || v.Handle == nil || !strings.HasPrefix(v.Path, "/") || v.Method == "" || strings.TrimSpace(v.OperationOwner) == "" || strings.TrimSpace(v.OperationName) == "" || v.ID == "" {
		return fmt.Errorf("invalid route %q %q owned by %q", v.Method, v.Path, owner)
	}
	for _, other := range r.items {
		if other.ID == v.ID || other.Method == v.Method && other.Path == v.Path {
			return fmt.Errorf("route %s %s is owned by both %q and %q", v.Method, v.Path, r.owners[other.ID], owner)
		}
	}
	r.items = append(r.items, v)
	if r.owners == nil {
		r.owners = make(map[string]string)
	}
	r.owners[v.ID] = owner
	return nil
}

func (l *Layers) AddLayer(v transport.Layer) error {
	return l.AddOwnedLayer(v.ID, v)
}

func (l *Layers) AddOwnedLayer(owner string, v transport.Layer) error {
	if owner == "" || v.ID == "" || v.Wrap == nil {
		return errors.New("incomplete middleware contribution")
	}
	for _, other := range l.items {
		if other.ID == v.ID || other.Order == v.Order {
			return fmt.Errorf("middleware %q of %q at %d conflicts with %q of %q at %d", other.ID, l.owners[other.ID], other.Order, v.ID, owner, v.Order)
		}
	}
	l.items = append(l.items, v)
	if l.owners == nil {
		l.owners = make(map[string]string)
	}
	l.owners[v.ID] = owner
	return nil
}

// Operations returns the startup declarations that can become request log metadata.
func (routes *Routes) Operations() []operation.Info {
	ops := make([]operation.Info, 0, len(routes.items)+3)
	for _, r := range routes.items {
		ops = append(ops, operation.Info{Owner: r.OperationOwner, Name: r.OperationName})
	}
	for _, name := range []string{"unmatched", "method negotiation", "listener"} {
		ops = append(ops, operation.Info{Owner: "system.http.accept", Name: name})
	}
	ops = append(ops, operation.Info{Owner: "system.http.metrics", Name: "listener"})
	return ops
}

// Build checks both the submitted declarations and chi's compiled patterns.
func (routes *Routes) Build(layers *Layers) (*chi.Mux, error) {
	return routes.BuildWithErrors(layers, nil)
}

// BuildWithErrors installs optional router-level 404/405/501 handling alongside routes and layers.
func (routes *Routes) BuildWithErrors(layers *Layers, errHandlers *ErrorHandlers) (*chi.Mux, error) {
	mux := chi.NewRouter()
	mux.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			info, _ := operation.From(r.Context())
			info.Owner, info.Name = "system.http.accept", "unmatched"
			info.CorrelationID = operation.NewCorrelationID()
			reqCtx := transport.BeginRequest(r.Context(), info)
			tw := wrapServerTimingWriter(w, reqCtx, r)
			next.ServeHTTP(tw, r.WithContext(reqCtx))
		})
	})
	var perRouteLayers []transport.Layer
	if layers != nil {
		ordered := slices.Clone(layers.items)
		slices.SortFunc(ordered, func(a, b transport.Layer) int { return cmp.Compare(a.Order, b.Order) })
		for _, l := range ordered {
			if l.SkipStreaming {
				perRouteLayers = append(perRouteLayers, l)
				continue
			}
			mux.Use(l.Wrap)
		}
	}
	owners := make(map[string]string, len(routes.items))
	for _, r := range routes.items {
		key := r.Method + " " + r.Path
		var bound http.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			r.Handle.ServeHTTP(w, req.WithContext(transport.Dispatch(req.Context(), r.OperationOwner, r.OperationName)))
		})
		if r.Streaming {
			next := bound
			bound = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				rc := http.NewResponseController(w)
				_ = rc.SetReadDeadline(time.Time{})
				_ = rc.SetWriteDeadline(time.Time{})
				next.ServeHTTP(w, req)
			})
		} else {
			for i := len(perRouteLayers) - 1; i >= 0; i-- {
				bound = perRouteLayers[i].Wrap(bound)
			}
		}
		if r.TimeoutMode == transport.HandlerTimeout {
			next := bound
			bound = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(transport.InheritRequestBudget(req.Context())))
			})
		}
		if err := mountRoute(mux, r.Method, r.Path, bound); err != nil {
			return nil, fmt.Errorf("route %s owned by %q: %w", key, routes.owners[r.ID], err)
		}
		owners[key] = routes.owners[r.ID]
	}
	if err := checkMountedRoutes(mux, owners); err != nil {
		return nil, err
	}
	var fallback func(http.ResponseWriter, *http.Request, int, []string)
	if errHandlers != nil && errHandlers.set {
		fallback = errHandlers.handler.Handle
		mux.NotFound(func(w http.ResponseWriter, r *http.Request) {
			fallback(w, r, http.StatusNotFound, nil)
		})
	}
	negotiation.Install(mux, routes.items, fallback)
	return mux, nil
}

// suppressServerTiming returns true for unauthenticated auth/credential routes so
// exact DB RTT counts cannot act as an account-existence or 2FA-enrollment oracle.
func suppressServerTiming(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return false
	}
	return strings.HasPrefix(r.URL.Path, "/api/v1/auth/")
}

func wrapServerTimingWriter(w http.ResponseWriter, reqCtx context.Context, r *http.Request) http.ResponseWriter {
	if suppressServerTiming(r) {
		return w
	}
	var wroteHeader bool
	emit := func() {
		if wroteHeader {
			return
		}
		wroteHeader = true
		rtts, dur := transport.DatastoreRTTStats(reqCtx)
		durMs := float64(dur) / float64(time.Millisecond)
		w.Header().Add("Server-Timing", fmt.Sprintf(`db;dur=%.2f;desc="rtts=%d"`, durMs, rtts))
	}
	return httpsnoop.Wrap(w, httpsnoop.Hooks{
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(code int) {
				if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
					next(code)
					return
				}
				if wroteHeader {
					return
				}
				emit()
				next(code)
			}
		},
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(p []byte) (int, error) {
				emit()
				return next(p)
			}
		},
		WriteString: func(next httpsnoop.WriteStringFunc) httpsnoop.WriteStringFunc {
			return func(s string) (int, error) {
				emit()
				return next(s)
			}
		},
		ReadFrom: func(next httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(src io.Reader) (int64, error) {
				emit()
				return next(src)
			}
		},
	})
}
