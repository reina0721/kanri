// Package spi defines versioned, transport-independent extension declarations.
package spi

const (
	// Format is the profile format and the original positional manifest format.
	Format = 1
	// NamedFormat declares the Go endpoints for each registration binding.
	NamedFormat = 2
)

func SupportedManifestFormat(format int) bool {
	return format == Format || format == NamedFormat
}

type Manifest struct {
	Format  int           `json:"format"`
	ID      string        `json:"id"`
	Version Version       `json:"version"`
	SPI     Span          `json:"spi"`
	Units   []Declaration `json:"units"`
}

type Profile struct {
	Format    int               `json:"format"`
	ID        string            `json:"id"`
	Selected  []string          `json:"selected"`
	Providers map[string]string `json:"providers,omitempty"`
}

type Declaration struct {
	ID              string         `json:"id"`
	Register        string         `json:"register"`
	Load            string         `json:"load,omitempty"`
	ConfigSource    string         `json:"configSource,omitempty"`
	UnitSink        string         `json:"unitSink,omitempty" manifestMin:"2"`
	Settings        string         `json:"settings,omitempty" manifestMin:"2"`
	LoadMode        string         `json:"loadMode,omitempty" manifestMin:"2"`
	Provides        []Capability   `json:"provides,omitempty"`
	Requires        []Need         `json:"requires,omitempty"`
	Contributes     []Contribution `json:"contributes,omitempty"`
	Accepts         []Contribution `json:"accepts,omitempty"`
	After           []string       `json:"after,omitempty"`
	AfterIfSelected []string       `json:"afterIfSelected,omitempty"`
	Config          []string       `json:"config,omitempty"`
}

type Capability struct {
	Name    string  `json:"name"`
	Version Version `json:"version"`
	From    string  `json:"from,omitempty" manifestMin:"2"`
}

type Need struct {
	Name     string `json:"name"`
	Range    Span   `json:"range"`
	Optional bool   `json:"optional,omitempty"`
	Fallback string `json:"fallback,omitempty"`
	To       string `json:"to,omitempty" manifestMin:"2"`
}

// Contribution names a versioned collection slot. IDs, when declared, are
// the exact local item IDs expected from this contributor.
type Contribution struct {
	Slot  string   `json:"slot"`
	Major uint16   `json:"major"`
	IDs   []string `json:"ids,omitempty"`
	// Cardinality bounds a named receiver to one declared item ("1" or
	// "0..1"). An omitted bound accepts multiple contributors.
	Cardinality string `json:"cardinality,omitempty" manifestMin:"2"`
	// AfterContributors on the accepting unit delays its lifecycle until all
	// selected contributors are ready. Passive preparations leave it false.
	AfterContributors bool `json:"afterContributors,omitempty"`
	// Factory constructs the receiver at binding time. Method accepts its
	// typed items and Identity extracts an item's stable submission ID.
	Factory  string `json:"factory,omitempty"`
	Method   string `json:"method,omitempty"`
	Identity string `json:"identity,omitempty"`
	// OwnedMethod optionally receives the submitting unit ID before the item.
	// Method remains the operation exposed to the contributor.
	OwnedMethod string `json:"ownedMethod,omitempty"`
	To          string `json:"to,omitempty" manifestMin:"2"`
}
