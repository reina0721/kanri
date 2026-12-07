package dependency

import (
	"errors"
	"sync"

	port "github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/system/dependency/internal/channel"
)

type factory struct {
	mu       sync.Mutex
	names    map[string]bool
	observer telemetry.Observer
}

type Inputs struct{ Observer telemetry.Observer }

func Register(in Inputs) (available port.Factory, err error) {
	return &factory{names: make(map[string]bool), observer: in.Observer}, nil
}

func (f *factory) Open(d port.Descriptor, p port.Policy) (port.Gate, error) {
	if p.Timeout < 0 || p.OpenFor < 0 || p.MaxInFlight < 0 || (p.Failures == 0) != (p.OpenFor == 0) {
		return nil, errors.New("invalid dependency budget")
	}
	if !port.ValidName(d.Purpose) {
		return nil, errors.New("invalid dependency operation")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.names[d.Purpose] || len(f.names) >= port.MaxOperations {
		return nil, errors.New("duplicate dependency operation or capacity exceeded")
	}
	if r, ok := f.observer.(interface{ RegisterDependency(string) error }); ok {
		if err := r.RegisterDependency(d.Purpose); err != nil {
			return nil, err
		}
	}
	f.names[d.Purpose] = true
	return channel.New(d.Purpose, p, f.observer), nil
}
