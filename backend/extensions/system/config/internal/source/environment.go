package source

import (
	"maps"
	"strings"

	"github.com/caarlos0/env/v11"
)

// Match the original Windows treatment of exported keys. An explicitly empty
// environment value also overrides the dotenv value of the same key.
func merge(file map[string]string, pairs []string, windows bool) map[string]string {
	if file == nil {
		file = make(map[string]string)
	}
	exported := env.ToMap(pairs)
	if windows {
		for k, v := range exported {
			file[strings.ToUpper(k)] = v
		}
	}
	maps.Copy(file, exported)
	return file
}
