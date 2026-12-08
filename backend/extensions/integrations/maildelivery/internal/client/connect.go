package client

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"time"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	mail "github.com/wneessen/go-mail"
)

const Timeout = 15 * time.Second

func New(ctx context.Context, c smtpconfig.Settings, port int, tlsConfig *tls.Config) (*mail.Client, error) {
	// go-mail's dial context ends after authentication. Keep cancellation active through DATA and QUIT.
	dial := func(dialCtx context.Context, network, address string) (net.Conn, error) {
		conn, err := new(net.Dialer).DialContext(dialCtx, network, address)
		if err == nil {
			context.AfterFunc(ctx, func() {
				// Best-effort abort of blocked SMTP socket when caller context cancels.
				_ = conn.Close()
			})
		}
		return conn, err
	}
	timeout := Timeout
	if c.TimeoutSeconds > 0 {
		timeout = time.Duration(c.TimeoutSeconds) * time.Second
	}
	opts := []mail.Option{
		mail.WithPort(port),
		mail.WithTimeout(timeout),
		mail.WithHELO("localhost"),
		mail.WithoutNoop(),
		mail.WithoutRset(),
		mail.WithDialContextFunc(dial),
	}
	switch strings.ToLower(strings.TrimSpace(c.TLSMode)) {
	case "implicit":
		opts = append(opts, mail.WithSSL(), mail.WithTLSConfig(tlsConfig))
	case "opportunistic":
		opts = append(opts, mail.WithTLSPolicy(mail.TLSOpportunistic), mail.WithTLSConfig(tlsConfig))
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory), mail.WithTLSConfig(tlsConfig))
	}
	if c.Username != "" || !c.AllowUnauthenticated {
		opts = append(opts,
			mail.WithSMTPAuth(mail.SMTPAuthPlain),
			mail.WithUsername(c.Username),
			mail.WithPassword(c.Password),
		)
	}
	return mail.NewClient(c.Host, opts...)
}
