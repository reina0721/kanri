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
	gates    map[string]*channel.Gate
	observer telemetry.Observer
}

type Inputs struct{ Observer telemetry.Observer }

func Register(in Inputs) (available port.Factory, err error) {
	return &factory{
		names:    make(map[string]bool),
		gates:    make(map[string]*channel.Gate),
		observer: in.Observer,
	}, nil
}

func validateOpen(d port.Descriptor, p port.Policy) error {
	if p.Timeout < 0 || p.OpenFor < 0 || p.MaxInFlight < 0 || (p.Failures == 0) != (p.OpenFor == 0) {
		return errors.New("invalid dependency budget")
	}
	if !port.ValidName(d.Purpose) {
		return errors.New("invalid dependency operation")
	}
	return nil
}

func (f *factory) Open(d port.Descriptor, p port.Policy) (port.Gate, error) {
	if err := validateOpen(d, p); err != nil {
		return nil, err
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
	gate := channel.New(d.Purpose, p, f.observer)
	f.names[d.Purpose] = true
	f.gates[d.Purpose] = gate
	return gate, nil
}

func (f *factory) OpenOrReuse(d port.Descriptor, p port.Policy) (port.Gate, error) {
	if err := validateOpen(d, p); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.gates[d.Purpose]; ok && existing != nil {
		return existing, nil
	}
	if len(f.names) >= port.MaxOperations {
		return nil, errors.New("duplicate dependency operation or capacity exceeded")
	}
	if r, ok := f.observer.(interface{ RegisterDependency(string) error }); ok {
		if err := r.RegisterDependency(d.Purpose); err != nil {
			return nil, err
		}
	}
	gate := channel.New(d.Purpose, p, f.observer)
	f.names[d.Purpose] = true
	f.gates[d.Purpose] = gate
	return gate, nil
}
