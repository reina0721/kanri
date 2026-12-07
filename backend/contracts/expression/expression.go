// Package expression defines the values exchanged by resource owners and renderers.
package expression

// Source describes one authored layout. HTML selects contextual HTML escaping.
type Source struct {
	Body string
	HTML bool
	// Static renders once per message during compilation using only authored fields.
	Static bool
}

type Key struct{ Locale, Name string }

type Definition struct {
	Programs   map[string]Source
	Messages   map[Key]map[string]string
	Parameters []string
}

// Resource defers opening owner-local embedded data until initialization.
type Resource struct {
	ID   string
	Load func() (Definition, error)
}

type View interface {
	Render(locale, name, program string, params map[string]string) (string, error)
}

type Renderer interface {
	Scope(id string) (View, error)
}
