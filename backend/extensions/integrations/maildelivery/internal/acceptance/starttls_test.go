package acceptance

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/delivery"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type quitMode string

const (
	replyQuit         quitMode = "normal delivery"
	dropQuit          quitMode = "disconnect after DATA accepted"
	expireQuit        quitMode = "channel budget expires after DATA accepted"
	rejectRecipient   quitMode = "negative recipient reply"
	rejectAuth        quitMode = "negative AUTH reply"
	rejectDataCommand quitMode = "negative DATA command reply"
	rejectFinal       quitMode = "negative final DATA reply"
	deferFinal        quitMode = "temporary final DATA reply"
	dropFinal         quitMode = "lost final DATA reply"
	expireFinal       quitMode = "deadline awaiting final DATA reply"
	malformedFinal    quitMode = "unparseable final DATA reply"
)

func TestVerificationOverStartTLS(t *testing.T) {
	for _, mode := range []quitMode{replyQuit, dropQuit, expireQuit} {
		t.Run(string(mode), func(t *testing.T) { sendVerificationOverStartTLS(t, mode) })
	}
}

func sendVerificationOverStartTLS(t *testing.T, mode quitMode) {
	certServer := httptest.NewTLSServer(http.NotFoundHandler())
	defer certServer.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certServer.Certificate())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		// The first connection fails before DATA; the next logical call recovers.
		rejected, err := listener.Accept()
		if err == nil {
			_, err = io.WriteString(rejected, "554 unavailable\r\n")
			rejected.Close()
		}
		if err == nil {
			err = receiveTestMail(listener, certServer.TLS, mode, func(user, password string) bool { return user == "test" && password == "test" }, nil)
		}
		done <- err
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	recorder := &smtpRecorder{}
	gate := &mailGate{}
	if mode == expireQuit {
		gate.budget = time.Second
	}
	mailer := delivery.NewGated(smtpconfig.Settings{Host: host, Port: port, Username: "test", Password: "test", From: "Kanri <sender@example.test>"}, recorder, gate)
	mailer.TLS.RootCAs = roots
	subject := "Kanri · ログインの確認"
	body := "<p lang=\"ja\">次のコードを入力して、Kanri にログインしてください。</p><b>003964</b>"
	cause := operation.Info{Owner: "verification", Name: "send", CorrelationID: operation.NewCorrelationID()}
	if err = mailer.Send(operation.With(t.Context(), cause), "tester@example.test", subject, body); err == nil {
		t.Fatal("a rejected SMTP greeting reported success or retried delivery")
	}
	recorder.check(t, 1, "error")
	if err = mailer.Send(operation.With(t.Context(), cause), "tester@example.test", subject, body); err != nil {
		t.Fatal(err)
	}
	recorder.check(t, 2, "ok")
	if recorder.source != cause {
		t.Fatal("SMTP lost caller context")
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if err = mailer.Send(context.Background(), "a@example.test\r\nBcc: x@example.test", subject, body); err == nil {
		t.Fatal("invalid recipient accepted")
	}
	recorder.check(t, 3, "error")
	if !slices.Equal(gate.failed, []bool{true, false}) || gate.expired != (mode == expireQuit) {
		t.Fatal("channel outcome differs from SMTP delivery, or invalid input used a permit")
	}
}

func receiveTestMail(listener net.Listener, cfg *tls.Config, mode quitMode, authenticate func(user, password string) bool, accepted func()) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(8 * time.Second))
	proto := textproto.NewConn(conn)
	proto.PrintfLine("220 test ESMTP")
	ehlo, err := proto.ReadLine()
	if err != nil || !strings.HasPrefix(ehlo, "EHLO ") {
		return fmt.Errorf("expected EHLO: %s", ehlo)
	}
	proto.PrintfLine("250-test\r\n250 STARTTLS")
	start, err := proto.ReadLine()
	if err != nil || start != "STARTTLS" {
		return fmt.Errorf("expected STARTTLS: %s", start)
	}
	proto.PrintfLine("220 ready")
	secure := tls.Server(conn, cfg.Clone())
	if err = secure.Handshake(); err != nil {
		return err
	}
	proto = textproto.NewConn(secure)
	line, err := proto.ReadLine()
	if err != nil || !strings.HasPrefix(line, "EHLO ") {
		return errors.New("missing encrypted EHLO")
	}
	if err := proto.PrintfLine("250-test\r\n250 AUTH PLAIN"); err != nil {
		return err
	}
	line, err = proto.ReadLine()
	encoded, ok := strings.CutPrefix(line, "AUTH PLAIN ")
	if err != nil || !ok {
		return errors.New("missing encrypted PLAIN authentication")
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	fields := strings.Split(string(decoded), "\x00")
	if err != nil || len(fields) != 3 || fields[0] != "" {
		return errors.New("invalid PLAIN exchange")
	}
	if !authenticate(fields[1], fields[2]) {
		return proto.PrintfLine("535 5.7.8 invalid credentials")
	}
	if err := proto.PrintfLine("235 authenticated"); err != nil {
		return err
	}
	for _, step := range [][2]string{{"MAIL FROM:<sender@example.test>", "250 ok"}, {"RCPT TO:<tester@example.test>", "250 ok"}, {"DATA", "354 continue"}} {
		line, e := proto.ReadLine()
		if e != nil || !strings.HasPrefix(line, step[0]) {
			return fmt.Errorf("unexpected command for %s", step[0])
		}
		if mode == rejectRecipient && strings.HasPrefix(step[0], "RCPT TO:") || mode == rejectDataCommand && step[0] == "DATA" {
			return proto.PrintfLine("550 test-note-sentinel")
		}
		proto.PrintfLine("%s", step[1])
	}
	msg, err := mail.ReadMessage(bufio.NewReader(proto.DotReader()))
	if err != nil {
		return err
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || !strings.HasPrefix(subject, "Kanri") {
		return fmt.Errorf("invalid subject")
	}
	content, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || !strings.Contains(string(content), "003964") {
		return fmt.Errorf("missing verification code")
	}
	if accepted != nil {
		accepted()
	}
	switch mode {
	case rejectFinal:
		return proto.PrintfLine("554 5.7.1 test-note-sentinel")
	case deferFinal:
		return proto.PrintfLine("451 4.2.1 test-note-sentinel")
	case dropFinal:
		return nil
	case malformedFinal:
		return proto.PrintfLine("malformed test-note-sentinel 550")
	case expireFinal:
		_, err := proto.ReadLine()
		if !errors.Is(err, io.EOF) {
			return errors.New("expected deadline to close unacknowledged DATA")
		}
		return nil
	}
	proto.PrintfLine("250 queued")
	if line, e := proto.ReadLine(); e != nil || line != "QUIT" {
		return fmt.Errorf("expected QUIT")
	}
	switch mode {
	case dropQuit:
		return nil
	case expireQuit:
		// DATA is already acknowledged. Leave QUIT unanswered until the channel
		// deadline closes the connection without another delivery attempt.
		if _, err := proto.ReadLine(); err != io.EOF {
			return fmt.Errorf("expected client to close on its channel deadline, got %v", err)
		}
		return nil
	}
	return proto.PrintfLine("221 bye")
}
