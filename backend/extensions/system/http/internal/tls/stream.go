package tls

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

const (
	DefaultRealtimeHost              = "127.0.0.1"
	DefaultRealtimeTLSMode           = "proxy"
	DefaultRealtimeDrainGraceSeconds = 15
	maxRealtimeDrainGraceSeconds     = 3600
)

// StreamSettings configures the optional long-lived streaming HTTP listener.
// An empty Address disables the listener cleanly.
type StreamSettings struct {
	Address     string
	TLSMode     string
	Certificate *tls.Certificate
	DrainGrace  time.Duration
}

// LoadStream parses configuration keys declared for system.http.stream.
func LoadStream(ctx context.Context, section config.Section) (StreamSettings, error) {
	if err := ctx.Err(); err != nil {
		return StreamSettings{}, err
	}
	value := func(key, fallback string) string {
		if v, ok := section.Lookup(key); ok {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		}
		return fallback
	}

	host := value("REALTIME_LISTEN_HOST", DefaultRealtimeHost)
	portRaw := value("REALTIME_LISTEN_PORT", "")
	mode := value("REALTIME_TLS_MODE", DefaultRealtimeTLSMode)
	if mode != "proxy" && mode != "direct" {
		return StreamSettings{}, &config.FieldError{Field: "REALTIME_TLS_MODE"}
	}

	graceSeconds := int64(DefaultRealtimeDrainGraceSeconds)
	if rawGrace := value("REALTIME_DRAIN_GRACE_SECONDS", ""); rawGrace != "" {
		parsed, err := strconv.ParseInt(rawGrace, 10, 32)
		if err != nil || parsed < 1 || parsed > maxRealtimeDrainGraceSeconds {
			return StreamSettings{}, &config.FieldError{Field: "REALTIME_DRAIN_GRACE_SECONDS"}
		}
		graceSeconds = parsed
	}

	settings := StreamSettings{
		TLSMode:    mode,
		DrainGrace: time.Duration(graceSeconds) * time.Second,
	}

	cert, _ := section.Lookup("REALTIME_SSL_CERT")
	key, _ := section.Lookup("REALTIME_SSL_KEY")
	if cert != "" || key != "" {
		if key == "" {
			return StreamSettings{}, &config.FieldError{Field: "REALTIME_SSL_KEY"}
		}
		if cert == "" {
			return StreamSettings{}, &config.FieldError{Field: "REALTIME_SSL_CERT"}
		}
		pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
		if err != nil {
			return StreamSettings{}, &config.FieldError{Field: "REALTIME_SSL_CERT"}
		}
		settings.Certificate = &pair
	}

	if portRaw == "" {
		return settings, ctx.Err()
	}
	port, err := strconv.ParseInt(portRaw, 10, 32)
	if err != nil || port < 1 || port > 65535 {
		return StreamSettings{}, &config.FieldError{Field: "REALTIME_LISTEN_PORT"}
	}
	settings.Address = net.JoinHostPort(host, strconv.FormatInt(port, 10))
	return settings, ctx.Err()
}
