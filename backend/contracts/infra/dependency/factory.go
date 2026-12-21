package dependency

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// Descriptor belongs to the selected adapter. The metrics exporter may retain a
// previous operation label for its already-deployed dashboards.
type Descriptor struct{ Purpose string }

const MaxOperations = 64

func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 48 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	return strings.IndexFunc(name, func(c rune) bool { return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' }) < 0
}

// NormalizeScopedName produces a ValidName-compliant dependency purpose from a fixed
// lowercase prefix (e.g. "storage.objects.") and a dynamic store ID (which may contain
// underscores or exceed 48 combined chars).
func NormalizeScopedName(prefix, id string) string {
	var b strings.Builder
	b.Grow(len(prefix) + len(id))
	b.WriteString(prefix)
	raw := strings.ToLower(strings.TrimSpace(id))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-':
			b.WriteByte(c)
		default:
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) <= 48 && ValidName(out) {
		return out
	}
	sum := sha256.Sum256([]byte(prefix + raw))
	suffix := "-" + hex.EncodeToString(sum[:4])
	maxHead := 48 - len(suffix)
	if len(out) > maxHead {
		out = strings.TrimRight(out[:maxHead], "-.")
	}
	out += suffix
	if !ValidName(out) {
		return "dep." + hex.EncodeToString(sum[:8])
	}
	return out
}

type Factory interface {
	Open(Descriptor, Policy) (Gate, error)
}

// ReusableFactory is an optional extension implemented by factories that allow dynamic
// multi-store drivers to reuse an existing gate across store re-opens, topology reloads,
// and transient inventory/migration/backup handles without hitting duplicate errors.
type ReusableFactory interface {
	OpenOrReuse(Descriptor, Policy) (Gate, error)
}

func Open(f Factory, d Descriptor, p Policy) (Gate, error) {
	if f != nil {
		return f.Open(d, p)
	}
	if p != (Policy{}) {
		return nil, errors.New("configured dependency budget requires a gate provider")
	}
	return nil, nil
}

// OpenReusable opens a dependency gate or reuses an already-registered gate for the
// same purpose when the underlying factory supports reuse.
func OpenReusable(f Factory, d Descriptor, p Policy) (Gate, error) {
	if f != nil {
		if rf, ok := f.(ReusableFactory); ok {
			return rf.OpenOrReuse(d, p)
		}
		return f.Open(d, p)
	}
	if p != (Policy{}) {
		return nil, errors.New("configured dependency budget requires a gate provider")
	}
	return nil, nil
}
