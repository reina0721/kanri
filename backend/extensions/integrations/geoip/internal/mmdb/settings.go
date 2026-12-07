package mmdb

import (
	"context"
	"path/filepath"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Settings struct {
	MMDBPath string
}

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	raw, _ := s.Lookup("GEOIP_MMDB_PATH")
	path := strings.TrimSpace(raw)
	if path != "" {
		if strings.ContainsRune(path, '\x00') {
			return Settings{}, configport.InvalidField(s, "GEOIP_MMDB_PATH")
		}
		path = filepath.Clean(path)
	}
	return Settings{MMDBPath: path}, ctx.Err()
}
