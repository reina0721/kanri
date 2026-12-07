package pool

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"strconv"
	"time"
)

type Settings struct {
	Idle, IdlePerHost, ConnectionsPerHost int
	Dial, ResponseHeader                  time.Duration
}

func defaults() Settings { return Settings{100, 8, 32, 8 * time.Second, 10 * time.Second} }

func Load(ctx context.Context, section config.Section) (Settings, error) {
	s := defaults()
	if err := ctx.Err(); err != nil {
		return s, err
	}
	for _, opt := range []struct {
		name   string
		target *int
	}{
		{"OUTBOUND_HTTP_IDLE_CONNECTIONS", &s.Idle}, {"OUTBOUND_HTTP_IDLE_PER_HOST", &s.IdlePerHost}, {"OUTBOUND_HTTP_CONNECTIONS_PER_HOST", &s.ConnectionsPerHost},
	} {
		if value, ok := section.Lookup(opt.name); ok {
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 65535 {
				return s, &config.FieldError{Field: opt.name}
			}
			*opt.target = n
		}
	}
	if s.IdlePerHost > s.Idle || s.IdlePerHost > s.ConnectionsPerHost {
		return s, &config.FieldError{Field: "OUTBOUND_HTTP_IDLE_PER_HOST"}
	}
	for _, opt := range []struct {
		name   string
		target *time.Duration
	}{
		{"OUTBOUND_HTTP_DIAL_TIMEOUT", &s.Dial}, {"OUTBOUND_HTTP_HEADER_TIMEOUT", &s.ResponseHeader},
	} {
		if value, ok := section.Lookup(opt.name); ok {
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return s, &config.FieldError{Field: opt.name}
			}
			*opt.target = d
		}
	}
	return s, nil
}
