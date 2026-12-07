package broker

import (
	"context"
	"strconv"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

const (
	DriverMemory = "memory"
	DriverRedis  = "redis"
	DriverNATS   = "nats"
)

// Settings holds vendor-neutral pub/sub configuration parsed during assembly.
type Settings struct {
	Driver        string
	Addr          string
	Password      string
	DB            int
	ChannelPrefix string
}

// Load reads and validates declared pub/sub configuration keys.
func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}

	driverRaw, _ := s.Lookup("PUBSUB_DRIVER")
	driver := strings.ToLower(strings.TrimSpace(driverRaw))
	if driver == "" {
		driver = DriverMemory
	}
	switch driver {
	case DriverMemory, DriverRedis, DriverNATS:
	default:
		return Settings{}, configport.InvalidField(s, "PUBSUB_DRIVER")
	}

	addrRaw, _ := s.Lookup("PUBSUB_ADDR")
	addr := strings.TrimSpace(addrRaw)
	if strings.ContainsAny(addr, "\x00 \t\r\n") {
		return Settings{}, configport.InvalidField(s, "PUBSUB_ADDR")
	}

	password, _ := s.Lookup("PUBSUB_PASSWORD")
	if strings.ContainsRune(password, '\x00') {
		return Settings{}, configport.InvalidField(s, "PUBSUB_PASSWORD")
	}

	var db int
	if rawDB, ok := s.Lookup("PUBSUB_DB"); ok && strings.TrimSpace(rawDB) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(rawDB))
		if err != nil || parsed < 0 {
			return Settings{}, configport.InvalidField(s, "PUBSUB_DB")
		}
		db = parsed
	}

	prefixRaw, _ := s.Lookup("PUBSUB_CHANNEL_PREFIX")
	prefix := strings.TrimSpace(prefixRaw)
	if strings.ContainsAny(prefix, "\x00 \t\r\n") {
		return Settings{}, configport.InvalidField(s, "PUBSUB_CHANNEL_PREFIX")
	}

	return Settings{
		Driver:        driver,
		Addr:          addr,
		Password:      password,
		DB:            db,
		ChannelPrefix: prefix,
	}, ctx.Err()
}
