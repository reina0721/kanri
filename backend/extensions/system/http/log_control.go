package http

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

// PrivateControl contains an explicitly configured, loopback-only mTLS listener.
type PrivateControl struct {
	address     string
	cert        *tls.Certificate
	authorities *x509.CertPool
}

func LoadLogControl(ctx context.Context, s config.Section) (PrivateControl, error) {
	if err := ctx.Err(); err != nil {
		return PrivateControl{}, err
	}
	address, _ := s.Lookup("LOG_CONTROL_LISTEN")
	cert, _ := s.Lookup("LOG_CONTROL_SERVER_CERT")
	key, _ := s.Lookup("LOG_CONTROL_SERVER_KEY")
	ca, _ := s.Lookup("LOG_CONTROL_CLIENT_CA")
	if address == "" && cert == "" && key == "" && ca == "" {
		return PrivateControl{}, nil
	}
	a, err := netip.ParseAddrPort(address)
	if err != nil || !a.Addr().IsLoopback() || a.Addr().Zone() != "" {
		return PrivateControl{}, &config.FieldError{Field: "LOG_CONTROL_LISTEN"}
	}
	if key == "" {
		return PrivateControl{}, &config.FieldError{Field: "LOG_CONTROL_SERVER_KEY"}
	}
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		return PrivateControl{}, &config.FieldError{Field: "LOG_CONTROL_SERVER_CERT"}
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(ca)) {
		return PrivateControl{}, &config.FieldError{Field: "LOG_CONTROL_CLIENT_CA"}
	}
	return PrivateControl{a.String(), &pair, pool}, nil
}

type LevelControl interface {
	Change(context.Context, audit.Reference, string, time.Duration) error
}

type ControlInputs struct {
	Units    spi.UnitSink
	Settings PrivateControl
	Logger   *slog.Logger
	Control  LevelControl
}

func RegisterLogControl(in ControlInputs) error {
	const owner = "system.http.log-control"
	if in.Settings.address == "" {
		return in.Units.Add(host.Unit{ID: owner})
	}
	if in.Control == nil || in.Logger == nil {
		return errors.New("missing log control capability")
	}
	if provider, ok := in.Control.(interface{ Available() bool }); ok && !provider.Available() {
		return errors.New("selected logger has no audited level control")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /level/{level}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		level := r.PathValue("level")
		value := r.URL.Query().Get("seconds")
		seconds, err := strconv.ParseInt(value, 10, 32)
		switch level {
		case "debug", "info", "warn", "error":
			if err != nil || seconds < 1 || seconds > 3600 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		case "reset":
			if value != "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			seconds = 0
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		actor := audit.Ref("operator", string(r.TLS.VerifiedChains[0][0].Raw))
		if err = in.Control.Change(r.Context(), actor, level, time.Duration(seconds)*time.Second); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return registerHTTPListener(in.Units, Settings{Address: in.Settings.address, TLSMode: "direct", Certificate: in.Settings.cert}, mux, in.Logger, owner, nil, in.Settings.authorities)
}

type Commands struct{ command audit.LevelCommand }

func NewCommands() *Commands                         { return &Commands{} }
func (*Commands) Identity(audit.LevelCommand) string { return "level" }
func (c *Commands) AddCommand(cmd audit.LevelCommand) error {
	if cmd == nil || c.command != nil {
		return errors.New("missing or duplicate log command")
	}
	c.command = cmd
	return nil
}

type ListenerInputs struct {
	Units    spi.UnitSink
	Settings PrivateControl
	Logger   *slog.Logger
	Commands *Commands
}

func BindLogListener(in ListenerInputs) error {
	var control LevelControl
	if in.Commands != nil {
		control = in.Commands.command
	}
	return RegisterLogControl(ControlInputs{Units: in.Units, Settings: in.Settings, Logger: in.Logger, Control: control})
}
