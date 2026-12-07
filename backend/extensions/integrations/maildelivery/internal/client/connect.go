package client

import (
	"context"
	"crypto/tls"
	"net"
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
			context.AfterFunc(ctx, func() { conn.Close() })
		}
		return conn, err
	}
	return mail.NewClient(c.Host, mail.WithPort(port), mail.WithTimeout(Timeout), mail.WithHELO("localhost"),
		mail.WithTLSPolicy(mail.TLSMandatory), mail.WithTLSConfig(tlsConfig), mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(c.Username), mail.WithPassword(c.Password), mail.WithoutNoop(), mail.WithoutRset(), mail.WithDialContextFunc(dial))
}
