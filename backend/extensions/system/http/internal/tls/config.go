package tls

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type Settings struct {
	Address, TLSMode string
	Certificate      *tls.Certificate
}

func Load(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	value := func(key, fallback string) string {
		if v, ok := section.Lookup(key); ok && v != "" {
			return v
		}
		return fallback
	}
	environment := value("SERVER_ENV", "dev")
	mode := value("SERVER_TLS_MODE", "direct")
	port, err := strconv.ParseInt(value("SERVER_PORT", "30000"), 10, 32)
	if err != nil || port < 1 || port > 65535 {
		return Settings{}, &config.FieldError{Field: "SERVER_PORT"}
	}
	settings := Settings{Address: net.JoinHostPort(value("SERVER_HOST", ""), strconv.FormatInt(port, 10)), TLSMode: mode}
	if mode != "direct" && mode != "proxy" {
		return Settings{}, &config.FieldError{Field: "SERVER_TLS_MODE"}
	}
	cert, key := value("SSL_CERT", ""), value("SSL_KEY", "")
	if cert != "" || key != "" {
		pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
		if err != nil {
			return Settings{}, &config.FieldError{Field: "SSL_CERT"}
		}
		settings.Certificate = &pair
	}
	if mode == "direct" && environment != "dev" && settings.Certificate == nil {
		return Settings{}, &config.FieldError{Field: "SSL_CERT"}
	}
	return settings, nil
}
