package delivery

import (
	"context"
	"crypto/tls"
	"errors"
	"net/textproto"
	"strconv"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/client"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/message"
	mail "github.com/wneessen/go-mail"
)

// DynamicSettingsResolver loads hot-reloaded mail settings at send time.
type DynamicSettingsResolver func(ctx context.Context) (smtpconfig.DynamicOverlay, bool, error)

type Mailer struct {
	settings        smtpconfig.Settings
	TLS             *tls.Config
	observer        telemetry.Observer
	gate            dependency.Gate
	dynamicResolver DynamicSettingsResolver
}

func New(c smtpconfig.Settings) *Mailer {
	return &Mailer{settings: c, TLS: &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}}
}

func (m *Mailer) SetDynamicResolver(fn DynamicSettingsResolver) {
	m.dynamicResolver = fn
}

func NewObserved(c smtpconfig.Settings, observer telemetry.Observer) *Mailer {
	return NewGated(c, observer, nil)
}

func NewGated(c smtpconfig.Settings, observer telemetry.Observer, gate dependency.Gate) *Mailer {
	m := New(c)
	m.observer = observer
	m.gate = gate
	return m
}

var errObservedDelivery = errors.New("SMTP delivery failed")

var (
	errDisabled   = errors.New("mail delivery is disabled by runtime configuration")
	errIncomplete = errors.New("SMTP configuration is incomplete")
)

// Ready reports whether the effective settings permit an SMTP delivery attempt.
func (m *Mailer) Ready(ctx context.Context) (bool, error) {
	_, _, err := m.resolve(ctx)
	if errors.Is(err, errDisabled) || errors.Is(err, errIncomplete) {
		return false, nil
	}
	return err == nil, err
}

func (m *Mailer) resolve(ctx context.Context) (smtpconfig.Settings, int, error) {
	c := m.settings
	if m.dynamicResolver != nil {
		overlay, ok, err := m.dynamicResolver(ctx)
		if err != nil {
			return c, 0, err
		}
		if ok {
			if !overlay.Enabled {
				return c, 0, errDisabled
			}
			if overlay.Host != "" {
				c.Host = overlay.Host
			}
			if overlay.Port > 0 {
				c.Port = strconv.Itoa(overlay.Port)
			}
			if overlay.TLSMode != "" {
				c.TLSMode = overlay.TLSMode
			}
			if overlay.Username != "" {
				c.Username = overlay.Username
			}
			if overlay.Password != "" {
				c.Password = overlay.Password
			}
			if overlay.FromAddress != "" {
				c.From = overlay.FromAddress
			}
			if overlay.FromName != "" {
				c.FromName = overlay.FromName
			}
			if overlay.TimeoutSeconds > 0 {
				c.TimeoutSeconds = overlay.TimeoutSeconds
			}
			if overlay.Host != "" && overlay.FromAddress != "" && overlay.Username == "" && overlay.Password == "" {
				c.AllowUnauthenticated = true
			}
		}
	}
	port, err := strconv.Atoi(c.Port)
	if err != nil || port <= 0 || port > 65535 || c.Host == "" || c.From == "" || (!c.AllowUnauthenticated && (c.Username == "" || c.Password == "")) {
		return c, 0, errIncomplete
	}
	return c, port, nil
}

func (m *Mailer) Send(ctx context.Context, to, subject, html string) error {
	_, err := m.Submit(ctx, to, subject, html)
	return err
}

func (m *Mailer) Submit(ctx context.Context, to, subject, html string) (result string, err error) {
	return m.SubmitMultipart(ctx, to, subject, "", html)
}

func (m *Mailer) SubmitMultipart(ctx context.Context, to, subject, text, html string) (result string, err error) {
	caller := ctx
	var finish func(bool)
	var attempted bool
	var cancel context.CancelFunc
	defer func() {
		// Observe the actual operation result before releasing its deadline.
		if cancel != nil {
			cancel()
		}
		if finish != nil {
			finish(attempted && err != nil && caller.Err() == nil)
		}
	}()
	if m.observer != nil {
		var end func(error)
		ctx, end = m.observer.Start(ctx, "mail.delivery")
		started := time.Now()
		defer func() {
			// Preserve the real result for the sender. An accepted DATA remains
			// successful even if the caller disconnects while waiting for QUIT.
			status := "ok"
			var failure error
			if err != nil {
				switch ctx.Err() {
				case context.Canceled:
					status, failure = "canceled", context.Canceled
				case context.DeadlineExceeded:
					status, failure = "timeout", context.DeadlineExceeded
				default:
					status, failure = "error", errObservedDelivery
				}
			}
			m.observer.Record(ctx, telemetry.Sample{Signal: "mail.delivery", Operation: "send", Outcome: status, Duration: time.Since(started)})
			end(failure)
		}()
	}
	c, port, err := m.resolve(ctx)
	if err != nil {
		return "pre_send", err
	}
	msg, err := message.Render(c.From, to, subject, text, html)
	if err != nil {
		return "pre_send", err
	}
	work, release, err := dependency.Begin(ctx, m.gate)
	if err != nil {
		return "pre_send", err
	}
	finish = release
	// The outer cleanup owns the timer so observation sees the delivery outcome
	// before cancellation, including when client construction fails.
	timeout := client.Timeout
	if c.TimeoutSeconds > 0 {
		timeout = time.Duration(c.TimeoutSeconds) * time.Second
	}
	deliveryCtx, stop := context.WithTimeout(work, timeout)
	ctx, cancel = deliveryCtx, stop
	tlsCfg := m.TLS.Clone()
	if tlsCfg == nil {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if tlsCfg.ServerName == "" || tlsCfg.ServerName == m.settings.Host {
		tlsCfg.ServerName = c.Host
	}
	cSMTP, err := client.New(ctx, c, port, tlsCfg)
	if err != nil {
		return "pre_send", err
	}
	attempted = true
	err = cSMTP.DialAndSendWithContext(ctx, msg)
	if msg.IsDelivered() {
		return "accepted", nil // A failed QUIT cannot invalidate a code already accepted by DATA.
	}
	return failedStage(msg, err), err
}

// Each invocation builds one message and passes it once to go-mail. The
// message's own failure is independent of a subsequent QUIT error joined by
// DialAndSendWithContext. A QUIT response cannot decide the DATA outcome.
func failedStage(msg *mail.Msg, err error) string {
	if err == nil {
		return "unknown"
	}
	var stage *mail.SendError
	if msg.HasSendError() && !errors.As(msg.SendError(), &stage) {
		return "unknown"
	}
	if stage == nil {
		// No per-message send was attempted. The dial/hello/TLS/auth phase or
		// the initial connection check failed before sendSingleMsg ran.
		if errors.As(err, &stage) {
			if stage.Reason == mail.ErrConnCheck {
				return "pre_send"
			}
			return "unknown"
		}
		var reply *textproto.Error
		if errors.As(err, &reply) && negative(reply.Code) {
			return "rejected"
		}
		return "pre_send"
	}
	switch stage.Reason {
	case mail.ErrSMTPMailFrom, mail.ErrSMTPRcptTo, mail.ErrSMTPData:
		if negative(stage.ErrorCode()) {
			return "rejected"
		}
		return "pre_send" // the message body has not been submitted
	case mail.ErrConnCheck, mail.ErrGetSender, mail.ErrGetRcpts, mail.ErrNoUnencoded:
		return "pre_send"
	case mail.ErrSMTPDataClose:
		if negative(stage.ErrorCode()) {
			return "rejected"
		}
	}
	return "unknown"
}

func negative(code int) bool { return code >= 400 && code < 600 }
