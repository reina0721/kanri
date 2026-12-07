package assemble

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/setup"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/bind"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Register func(*Scope) error
type LoadConfig func(context.Context, []string) (map[string]string, error)
type SectionLoader func(context.Context, configport.Section) (Register, error)

type ownedSection struct {
	sectionValues
	owner string
	keys  []string
}

func (s ownedSection) InvalidField(field string) error {
	if !slices.Contains(s.keys, field) {
		field = ""
	}
	return configurationError{owner: s.owner, field: field}
}

type sectionValues map[string]string

func (s sectionValues) Lookup(key string) (string, bool) {
	value, ok := s[key]
	return value, ok
}

// Never expose a panic payload from extension or configuration code. The
// caller supplies the owning unit and stage when it reports the error.
func invoke[T any](fn func() (T, error)) (value T, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("extension callback panicked")
		}
	}()
	return fn()
}

type Catalog struct {
	// NewBindings installs per-build generated closures. Actual leaf factories
	// execute only in those closures, after configuration has been loaded.
	NewBindings func(*Catalog)
	Profile     spi.Profile
	Manifests   []spi.Manifest
	Bindings    map[string]Register
	// Each typed loader captures its private snapshot in the returned pure binder.
	Loaders        map[string]func(context.Context) (Register, error)
	SectionLoaders map[string]SectionLoader
	Source         LoadConfig
	Signatures     map[string][]bind.Slot
	Diagnostics    []string
}

type invalidCatalog struct {
	cause   error
	missing []string
}

func (e invalidCatalog) Error() string { return e.cause.Error() }

// MissingSelectedUnits returns only compiled identifiers from a diagnostic
// catalog. It never inspects errors returned by leaf code or configuration.
func MissingSelectedUnits(err error) []string {
	e, _ := err.(invalidCatalog)
	return slices.Clone(e.missing)
}

func checkCatalog(c Catalog, r Resolution) (map[string]map[string]bind.Slot, error) {
	signatures := map[string]map[string]bind.Slot{}
	for _, ids := range [][]string{slices.Sorted(maps.Keys(c.Bindings)), slices.Sorted(maps.Keys(c.Loaders)), slices.Sorted(maps.Keys(c.SectionLoaders)), slices.Sorted(maps.Keys(c.Signatures))} {
		for _, id := range ids {
			if _, ok := r.Units[id]; !ok {
				return nil, fmt.Errorf("binding for unselected unit %s", id)
			}
		}
	}
	var sourceOwner string
	for _, id := range r.Order {
		d := r.Units[id]
		if d.ConfigSource != "" {
			if sourceOwner != "" {
				return nil, fmt.Errorf("units %s and %s both supply the configuration source", sourceOwner, id)
			}
			sourceOwner = id
		}
		direct, section := c.Loaders[id] != nil, c.SectionLoaders[id] != nil
		if direct && section || (d.Load != "") != (direct || section) || (d.Load == "") != (c.Bindings[id] != nil) {
			return nil, fmt.Errorf("unit %s stale or missing registration/configuration symbol", id)
		}
		slots := map[string]bind.Slot{}
		for _, s := range c.Signatures[id] {
			k := key(s.Name, s.Major)
			if _, duplicate := slots[k]; duplicate || s.Type == nil {
				return nil, fmt.Errorf("unit %s invalid or duplicate signature %s", id, k)
			}
			s.Name = physical(id, s.Name)
			slots[k] = s
		}
		for _, cap := range d.Provides {
			k := key(cap.Name, cap.Version.Major)
			if _, ok := slots[k]; !ok {
				return nil, fmt.Errorf("unit %s missing signature for %s", id, k)
			}
		}
		if len(slots) != len(d.Provides) {
			return nil, fmt.Errorf("unit %s has undeclared signatures", id)
		}
		signatures[id] = slots
	}
	if (sourceOwner != "") != (c.Source != nil) {
		return nil, fmt.Errorf("configuration source for unit %q disagrees with its generated binding", sourceOwner)
	}
	return signatures, nil
}

type configurationError struct{ owner, field string }

type profileFailure struct {
	profile string
	cause   error
}

func (e profileFailure) Error() string { return fmt.Sprintf("profile %q: %v", e.profile, e.cause) }
func (e profileFailure) Unwrap() error { return e.cause }

func (e configurationError) Error() string {
	if e.field == "" {
		return fmt.Sprintf("configuration %s could not be loaded", e.owner)
	}
	return fmt.Sprintf("configuration %s: invalid field %s", e.owner, e.field)
}

// ConfigurationLocation exposes only the selected names checked by Build.
// It never formats or inspects an extension's original error.
func ConfigurationLocation(err error) (owner, field string, ok bool) {
	if failure, scoped := err.(profileFailure); scoped {
		err = failure.cause
	}
	location, ok := err.(configurationError)
	return location.owner, location.field, ok
}

// configurationFailure exposes a declared field and owner, never a raw value.
func configurationFailure(owner string, keys []string, err error) (safe error) {
	// Is, As and Unwrap may be supplied by the extension that returned err.
	defer func() {
		if recover() != nil {
			safe = configurationError{owner: owner}
		}
	}()
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("configuration %s: %w", owner, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("configuration %s: %w", owner, context.DeadlineExceeded)
	}
	if field, ok := errors.AsType[*configport.FieldError](err); ok && field != nil && slices.Contains(keys, field.Field) {
		return configurationError{owner: owner, field: field.Field}
	}
	return configurationError{owner: owner}
}

// Build validates all selected declarations and generated signatures, loads
// configuration, then performs pure bindings. It never starts the host.
func Build(ctx context.Context, c Catalog, load LoadConfig) (host.Plan, error) {
	return BuildWithCoordinator(ctx, c, load, nil)
}

// SetupSubset returns a shallow copy of c narrowed to the given selected unit IDs
// so two-phase Setup Mode boots only the stateless setup sub-graph from the same
// generated catalog without requiring a separate release profile.
func SetupSubset(c Catalog, selected []string) Catalog {
	allowed := make(map[string]bool, len(selected))
	for _, id := range selected {
		allowed[id] = true
	}
	prune := func(target *Catalog) {
		for k := range target.Bindings {
			if !allowed[k] {
				delete(target.Bindings, k)
			}
		}
		for k := range target.Loaders {
			if !allowed[k] {
				delete(target.Loaders, k)
			}
		}
		for k := range target.SectionLoaders {
			if !allowed[k] {
				delete(target.SectionLoaders, k)
			}
		}
		for k := range target.Signatures {
			if !allowed[k] {
				delete(target.Signatures, k)
			}
		}
	}
	sub := c
	sub.Profile = c.Profile
	sub.Profile.Selected = slices.Clone(selected)
	sub.Bindings = maps.Clone(c.Bindings)
	sub.Loaders = maps.Clone(c.Loaders)
	sub.SectionLoaders = maps.Clone(c.SectionLoaders)
	prune(&sub)
	origNewBindings := c.NewBindings
	sub.NewBindings = func(target *Catalog) {
		if origNewBindings != nil {
			origNewBindings(target)
		}
		prune(target)
	}
	prunedSigs := make(map[string][]bind.Slot, len(selected))
	for k, v := range c.Signatures {
		if allowed[k] {
			prunedSigs[k] = v
		}
	}
	sub.Signatures = prunedSigs
	return sub
}

// BuildWithCoordinator behaves like Build and, when coord is non-nil and
// system.bootstrap.coordinator is selected, injects that process-local coordinator
// instance instead of the default read-only Running Mode coordinator.
func BuildWithCoordinator(ctx context.Context, c Catalog, load LoadConfig, coord *setup.Coordinator) (host.Plan, error) {
	if len(c.Diagnostics) > 0 {
		declared := make(map[string]bool)
		for _, m := range c.Manifests {
			for _, u := range m.Units {
				declared[u.ID] = true
			}
		}
		var missing []string
		for _, id := range c.Profile.Selected {
			if !declared[id] && len(id) > 0 && len(id) <= 128 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-._") == "" {
				missing = append(missing, id)
			}
		}
		return host.Plan{}, invalidCatalog{fmt.Errorf("profile %q: %s", c.Profile.ID, strings.Join(c.Diagnostics, "; ")), missing}
	}
	r, err := Resolve(c.Profile, c.Manifests)
	if err != nil {
		return host.Plan{}, err
	}
	if c.NewBindings != nil {
		c.Bindings = maps.Clone(c.Bindings)
		c.Loaders = maps.Clone(c.Loaders)
		c.SectionLoaders = maps.Clone(c.SectionLoaders)
		if c.Bindings == nil {
			c.Bindings = map[string]Register{}
		}
		if c.Loaders == nil {
			c.Loaders = map[string]func(context.Context) (Register, error){}
		}
		if _, err := invoke(func() (struct{}, error) { c.NewBindings(&c); return struct{}{}, nil }); err != nil {
			return host.Plan{}, fmt.Errorf("profile %q install bindings: %w", c.Profile.ID, err)
		}
	}
	if coord != nil {
		if _, selected := r.Units["system.bootstrap.coordinator"]; selected {
			c.Bindings = maps.Clone(c.Bindings)
			if c.Bindings == nil {
				c.Bindings = map[string]Register{}
			}
			c.Bindings["system.bootstrap.coordinator"] = func(s *Scope) error {
				return Provide(s, "setup.coordinator", 1, coord)
			}
		}
	}
	plan, err := build(ctx, c, r, load)
	if err != nil {
		return host.Plan{}, profileFailure{c.Profile.ID, err}
	}
	return plan, nil
}

func build(ctx context.Context, c Catalog, r Resolution, load LoadConfig) (host.Plan, error) {
	signatures, err := checkCatalog(c, r)
	if err != nil {
		return host.Plan{}, err
	}
	registry := bind.NewScope()
	sealed := false
	defer func() {
		if !sealed {
			_ = registry.Seal()
		}
	}()
	views := map[string]*Scope{}
	defer func() {
		for _, s := range views {
			s.finish()
		}
	}()
	keySet := map[string]bool{}
	for _, id := range r.Order {
		d := r.Units[id]
		var provided, required []bind.Slot
		for _, cap := range d.Provides {
			provided = append(provided, signatures[id][key(cap.Name, cap.Version.Major)])
		}
		for _, need := range d.Requires {
			k := key(need.Name, need.Range.Major)
			if provider := r.Providers[id][k]; provider != "" {
				required = append(required, signatures[provider][k])
			}
		}
		writer, reader, err := registry.For(id, provided, required)
		if err != nil {
			return host.Plan{}, err
		}
		views[id] = &Scope{state: &bindingState{owner: id, decl: d, providers: r.Providers[id], items: map[string]map[string]bool{}, reader: reader, writer: writer}}
		if d.Load == "" || c.SectionLoaders[id] != nil {
			for _, k := range d.Config {
				keySet[k] = true
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return host.Plan{}, err
	}
	var values map[string]string
	if len(keySet) > 0 {
		keys := slices.Sorted(maps.Keys(keySet))
		if load == nil {
			load = c.Source
		}
		if load == nil {
			return host.Plan{}, fmt.Errorf("configuration loader missing for selected fields %v", keys)
		}
		values, err = invoke(func() (map[string]string, error) { return load(ctx, slices.Clone(keys)) })
		if err != nil {
			return host.Plan{}, configurationFailure(c.Profile.ID, keys, err)
		}
	}
	bindings := make(map[string]Register, len(r.Order))
	for _, id := range r.Order {
		if err := ctx.Err(); err != nil {
			return host.Plan{}, err
		}
		d := r.Units[id]
		section := sectionValues{}
		for _, k := range d.Config {
			if value, ok := values[k]; ok {
				section[k] = value
			}
		}
		if d.Load != "" {
			prepared, err := invoke(func() (Register, error) {
				if typed := c.SectionLoaders[id]; typed != nil {
					return typed(ctx, ownedSection{sectionValues: section, owner: id, keys: d.Config})
				}
				return c.Loaders[id](ctx)
			})
			if err != nil {
				return host.Plan{}, configurationFailure(id, d.Config, err)
			}
			if prepared == nil {
				return host.Plan{}, fmt.Errorf("configuration %s returned a nil registration", id)
			}
			bindings[id] = prepared
		} else {
			bindings[id] = c.Bindings[id]
			views[id].state.config = section
		}
	}
	plan := host.Plan{Edges: slices.Clone(r.Edges)}
	for _, id := range r.Order {
		if err := ctx.Err(); err != nil {
			return host.Plan{}, err
		}
		s := views[id]
		if _, err := invoke(func() (struct{}, error) { return struct{}{}, bindings[id](s) }); err != nil {
			if failure, ok := err.(configurationError); ok {
				return host.Plan{}, failure
			}
			return host.Plan{}, fmt.Errorf("register unit %s: %w", id, err)
		}
		unit, err := s.finish()
		delete(views, id)
		if err != nil {
			return host.Plan{}, err
		}
		if err := registry.Finish(id); err != nil {
			return host.Plan{}, err
		}
		plan.Units = append(plan.Units, unit)
	}
	if err := ctx.Err(); err != nil {
		return host.Plan{}, err
	}
	if err := registry.Seal(); err != nil {
		return host.Plan{}, err
	}
	sealed = true
	return plan, nil
}
