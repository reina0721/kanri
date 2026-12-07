package dependency

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Policy struct {
	Timeout     time.Duration
	MaxInFlight int
	Failures    uint32
	OpenFor     time.Duration
}

// LoadPolicy parses one declared dependency policy JSON field.
func LoadPolicy(s config.Section, key string) (Policy, error) {
	raw, ok := s.Lookup(key)
	if !ok || raw == "" {
		return Policy{}, nil
	}
	p, valid := parsePolicy(raw)
	if !valid {
		return Policy{}, &config.FieldError{Field: key}
	}
	return p, nil
}

// Read the four exact fields once each. Standard JSON struct decoding would
// silently accept repeated or case-folded keys, changing the deployed policy.
func parsePolicy(raw string) (p Policy, valid bool) {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return p, false
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return p, false
		}
		seen[key] = true
		value, err := d.Token()
		if err != nil {
			return p, false
		}
		switch key {
		case "timeout", "openFor":
			str, ok := value.(string)
			duration, err := time.ParseDuration(str)
			if !ok || err != nil || duration < 0 {
				return p, false
			}
			if key == "timeout" {
				p.Timeout = duration
			} else {
				p.OpenFor = duration
			}
		case "maxInFlight", "failures":
			number, ok := value.(json.Number)
			n, err := strconv.ParseUint(string(number), 10, 31)
			if !ok || err != nil {
				return p, false
			}
			if key == "failures" {
				p.Failures = uint32(n)
			} else {
				p.MaxInFlight = int(n)
			}
		default:
			return p, false
		}
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') {
		return p, false
	}
	_, err = d.Token()
	return p, err == io.EOF && (p.Failures == 0) == (p.OpenFor == 0)
}
