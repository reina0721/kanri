package deployment

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

// ResourceBindings accepts a JSON object of logical names to physical IDs.
func ResourceBindings(s config.Section) (map[string]string, error) {
	raw, ok := s.Lookup("SECRET_RESOURCE_BINDINGS")
	if !ok || raw == "" {
		return map[string]string{}, nil
	}
	entries, valid := resourceMap(raw)
	if !valid {
		return nil, &config.FieldError{Field: "SECRET_RESOURCE_BINDINGS"}
	}
	return entries, nil
}
func resourceMap(raw string) (map[string]string, bool) {
	d := json.NewDecoder(strings.NewReader(raw))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return nil, false
	}
	values := map[string]string{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || name == "" {
			return nil, false
		}
		if _, duplicate := values[name]; duplicate {
			return nil, false
		}
		token, err := d.Token()
		value, ok := token.(string)
		if err != nil || !ok {
			return nil, false
		}
		values[name] = value
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return nil, false
	}
	_, err = d.Token()
	return values, err == io.EOF
}
