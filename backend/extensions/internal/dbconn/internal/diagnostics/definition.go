package diagnostics

import "regexp"

// Sort is zero for an equality predicate, or +1/-1 for a query sort key.
type Key struct {
	Name string
	Sort int
}

type Index struct {
	ID, Collection string
	Keys           []Key
	// Fields requests type counts for additional stored fields used by the owner.
	Fields []string
	Unique bool
	// Legacy identifies a historical definition that the current setup does not install.
	Legacy bool
}

var (
	indexID        = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	collectionName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	fieldName      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
)

func (i Index) Valid() bool {
	if len(i.ID) > 128 || len(i.Collection) > 120 || !indexID.MatchString(i.ID) || !collectionName.MatchString(i.Collection) || len(i.Keys) == 0 || len(i.Keys) > 32 {
		return false
	}
	seen := map[string]bool{}
	sorting := false
	for _, k := range i.Keys {
		if len(k.Name) > 128 || !fieldName.MatchString(k.Name) || seen[k.Name] || k.Sort < -1 || k.Sort > 1 || (sorting && k.Sort == 0) {
			return false
		}
		seen[k.Name] = true
		sorting = sorting || k.Sort != 0
	}
	if len(i.Fields) > 32 {
		return false
	}
	for _, name := range i.Fields {
		if len(name) > 128 || !fieldName.MatchString(name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func Equal(fields ...string) []Key {
	keys := make([]Key, len(fields))
	for i, name := range fields {
		keys[i] = Key{Name: name}
	}
	return keys
}
