package store

import (
	"context"
	"strconv"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

// Settings holds vendor-neutral remote L2 cache configuration.
type Settings struct {
	Addr      string
	Password  string
	DB        int
	KeyPrefix string
}

// Load reads and validates declared remote cache configuration keys.
func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}

	addrRaw, _ := s.Lookup("CACHESTORE_ADDR")
	addr := strings.TrimSpace(addrRaw)
	if strings.ContainsAny(addr, "\x00 \t\r\n") {
		return Settings{}, configport.InvalidField(s, "CACHESTORE_ADDR")
	}

	password, _ := s.Lookup("CACHESTORE_PASSWORD")
	if strings.ContainsRune(password, '\x00') {
		return Settings{}, configport.InvalidField(s, "CACHESTORE_PASSWORD")
	}

	var db int
	if rawDB, ok := s.Lookup("CACHESTORE_DB"); ok && strings.TrimSpace(rawDB) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(rawDB))
		if err != nil || parsed < 0 {
			return Settings{}, configport.InvalidField(s, "CACHESTORE_DB")
		}
		db = parsed
	}

	prefixRaw, _ := s.Lookup("CACHESTORE_KEY_PREFIX")
	prefix := strings.TrimSpace(prefixRaw)
	if strings.ContainsAny(prefix, "\x00 \t\r\n") {
		return Settings{}, configport.InvalidField(s, "CACHESTORE_KEY_PREFIX")
	}

	return Settings{
		Addr:      addr,
		Password:  password,
		DB:        db,
		KeyPrefix: prefix,
	}, ctx.Err()
}
