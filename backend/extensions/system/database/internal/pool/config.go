package pool

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/embedded"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/connstring"
)

const (
	ModeMongoDB  = "mongodb"
	ModeEmbedded = "embedded"
)

type Config struct {
	Mode, EmbeddedPath                     string
	URI, Name, Username, Password, AppName string
	TLS                                    *tls.Config
	MaxPoolSize                            uint64
	Timeout                                time.Duration
}

func Parse(ctx context.Context, section configport.Section) (Config, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, err
	}
	values := make(map[string]string)
	for _, name := range []string{"DATABASE_MODE", "DATABASE_EMBEDDED_PATH", "DATABASE_URI", "DATABASE_NAME", "DATABASE_USERNAME", "DATABASE_PASSWORD", "DATABASE_MAX_POOL_SIZE", "DATABASE_TIMEOUT", "DATABASE_TLS_CA_BASE64", "DATABASE_TLS_CERT_BASE64", "DATABASE_TLS_KEY_BASE64"} {
		if v, ok := section.Lookup(name); ok {
			values[name] = v
		}
	}
	mode := strings.ToLower(strings.TrimSpace(values["DATABASE_MODE"]))
	if mode == "" {
		mode = ModeMongoDB
	}
	if mode != ModeMongoDB && mode != ModeEmbedded {
		return Config{}, &configport.FieldError{Field: "DATABASE_MODE"}
	}
	if mode == ModeEmbedded {
		type embeddedSettings struct {
			EmbeddedPath string        `env:"DATABASE_EMBEDDED_PATH,notEmpty"`
			Name         string        `env:"DATABASE_NAME" envDefault:"kanri"`
			MaxPoolSize  uint64        `env:"DATABASE_MAX_POOL_SIZE" envDefault:"100"`
			Timeout      time.Duration `env:"DATABASE_TIMEOUT" envDefault:"8s"`
		}
		input, err := env.ParseAsWithOptions[embeddedSettings](env.Options{Environment: values})
		if err != nil {
			if missing, ok := errors.AsType[env.EmptyVarError](err); ok {
				return Config{}, &configport.FieldError{Field: missing.Key}
			}
			if field, ok := errors.AsType[env.ParseError](err); ok {
				if definition, found := reflect.TypeFor[embeddedSettings]().FieldByName(field.Name); found {
					if key, _, _ := strings.Cut(definition.Tag.Get("env"), ","); key != "" && key != "-" {
						return Config{}, &configport.FieldError{Field: key}
					}
				}
			}
			return Config{}, errors.New("invalid environment configuration")
		}
		if strings.TrimSpace(input.Name) == "" {
			return Config{}, &configport.FieldError{Field: "DATABASE_NAME"}
		}
		if strings.ContainsRune(input.EmbeddedPath, '\x00') {
			return Config{}, &configport.FieldError{Field: "DATABASE_EMBEDDED_PATH"}
		}
		c := Config{
			Mode:         ModeEmbedded,
			EmbeddedPath: strings.TrimSpace(input.EmbeddedPath),
			URI:          embedded.VirtualURI,
			Name:         strings.TrimSpace(input.Name),
			MaxPoolSize:  input.MaxPoolSize,
			Timeout:      input.Timeout,
			AppName:      "Kanri",
		}
		if c.MaxPoolSize == 0 || c.MaxPoolSize > math.MaxUint32 {
			return Config{}, &configport.FieldError{Field: "DATABASE_MAX_POOL_SIZE"}
		}
		if _, err := c.initBudget(); err != nil {
			return Config{}, err
		}
		return c, nil
	}
	type settings struct {
		URI         string        `env:"DATABASE_URI,notEmpty"`
		Name        string        `env:"DATABASE_NAME,notEmpty"`
		Username    string        `env:"DATABASE_USERNAME"`
		Password    string        `env:"DATABASE_PASSWORD"`
		MaxPoolSize uint64        `env:"DATABASE_MAX_POOL_SIZE" envDefault:"100"`
		Timeout     time.Duration `env:"DATABASE_TIMEOUT" envDefault:"8s"`
	}
	input, err := env.ParseAsWithOptions[settings](env.Options{Environment: values})
	if err != nil {
		if missing, ok := errors.AsType[env.EmptyVarError](err); ok {
			return Config{}, &configport.FieldError{Field: missing.Key}
		}
		if field, ok := errors.AsType[env.ParseError](err); ok {
			if definition, found := reflect.TypeFor[settings]().FieldByName(field.Name); found {
				if key, _, _ := strings.Cut(definition.Tag.Get("env"), ","); key != "" && key != "-" {
					return Config{}, &configport.FieldError{Field: key}
				}
			}
		}
		return Config{}, errors.New("invalid environment configuration")
	}
	c := Config{
		Mode: ModeMongoDB,
		URI:  input.URI, Name: input.Name,
		Username: input.Username, Password: input.Password,
		MaxPoolSize: input.MaxPoolSize, Timeout: input.Timeout, AppName: "Kanri",
	}
	if (c.Username == "") != (c.Password == "") {
		if c.Username == "" {
			return Config{}, &configport.FieldError{Field: "DATABASE_USERNAME"}
		}
		return Config{}, &configport.FieldError{Field: "DATABASE_PASSWORD"}
	}
	// SRV parsing resolves DNS. Keep that driver work in resource initialization.
	if !strings.HasPrefix(c.URI, connstring.SchemeMongoDBSRV+"://") {
		if _, err := connstring.ParseAndValidate(c.URI); err != nil {
			return Config{}, &configport.FieldError{Field: "DATABASE_URI"}
		}
	}
	if c.MaxPoolSize == 0 || c.MaxPoolSize > math.MaxUint32 {
		return Config{}, &configport.FieldError{Field: "DATABASE_MAX_POOL_SIZE"}
	}
	if _, err := c.initBudget(); err != nil {
		return Config{}, err
	}
	c.TLS, err = clientTLS(values["DATABASE_TLS_CA_BASE64"], values["DATABASE_TLS_CERT_BASE64"], values["DATABASE_TLS_KEY_BASE64"])
	if err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) initBudget() (time.Duration, error) {
	const multiplier = 3
	if c.Timeout <= 0 || c.Timeout > math.MaxInt64/multiplier {
		return 0, &configport.FieldError{Field: "DATABASE_TIMEOUT"}
	}
	return multiplier * c.Timeout, nil
}

func (c Config) endpointError() error {
	return &configport.FieldError{Field: "DATABASE_URI"}
}

func clientTLS(ca, crt, key string) (*tls.Config, error) {
	if ca == "" && crt == "" && key == "" {
		return nil, nil
	}
	decode := func(field, value string) ([]byte, error) {
		if value != "" {
			if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
				return decoded, nil
			}
		}
		return nil, &configport.FieldError{Field: field}
	}
	caPEM, err := decode("DATABASE_TLS_CA_BASE64", ca)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, &configport.FieldError{Field: "DATABASE_TLS_CA_BASE64"}
	}
	certPEM, err := decode("DATABASE_TLS_CERT_BASE64", crt)
	if err != nil {
		return nil, err
	}
	keyPEM, err := decode("DATABASE_TLS_KEY_BASE64", key)
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		// X509KeyPair matches the first certificate in the chain to the private key.
		for block, rest := pem.Decode(certPEM); block != nil; block, rest = pem.Decode(rest) {
			if block.Type == "CERTIFICATE" {
				if _, parseErr := x509.ParseCertificate(block.Bytes); parseErr == nil {
					return nil, &configport.FieldError{Field: "DATABASE_TLS_KEY_BASE64"}
				}
				break
			}
		}
		return nil, &configport.FieldError{Field: "DATABASE_TLS_CERT_BASE64"}
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, Certificates: []tls.Certificate{pair}}, nil
}
