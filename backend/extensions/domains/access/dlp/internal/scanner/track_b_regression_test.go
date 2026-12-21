package scanner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

func startFakeClamd(t *testing.T, handler func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() }) // Close fake clamd listener.
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }() // Close fake clamd connection.
				handler(conn)
			}(c)
		}
	}()
	return "tcp://" + ln.Addr().String()
}

func TestClamAVDirectProtocolProbeScanAndTimeout(t *testing.T) {
	ep := startFakeClamd(t, func(c net.Conn) {
		br := bufio.NewReader(c)
		cmd, err := br.ReadString('\n')
		if err != nil {
			return
		}
		switch strings.TrimSpace(cmd) {
		case "nPING":
			_, _ = io.WriteString(c, "PONG\n") // Fake clamd reply.
		case "nVERSION":
			_, _ = io.WriteString(c, "ClamAV 1.4.0/test\n") // Fake clamd reply.
		case "nINSTREAM":
			var body bytes.Buffer
			for {
				var hdr [4]byte
				if _, err := io.ReadFull(br, hdr[:]); err != nil {
					return
				}
				n := binary.BigEndian.Uint32(hdr[:])
				if n == 0 {
					break
				}
				chunk := make([]byte, n)
				if _, err := io.ReadFull(br, chunk); err != nil {
					return
				}
				body.Write(chunk)
			}
			if bytes.Contains(body.Bytes(), []byte("EICAR")) {
				_, _ = io.WriteString(c, "stream: Win.Test.EICAR_HDB-1 FOUND\n") // Fake clamd reply.
			} else {
				_, _ = io.WriteString(c, "stream: OK\n") // Fake clamd reply.
			}
		}
	})

	probe := ProbeAntivirus(context.Background(), policy.Settings{
		AVProvider:       "clamav",
		AVEndpoint:       ep,
		AVTimeoutSeconds: 5,
	})
	if !probe.OK || !strings.Contains(probe.Version, "ClamAV 1.4.0") {
		t.Fatalf("ProbeAntivirus = %+v", probe)
	}

	infected, sig, err := scanClamAV(context.Background(), ep, 5*time.Second, strings.NewReader("clean file"))
	if err != nil || infected || sig != "" {
		t.Fatalf("clean scan = (%v, %q, %v)", infected, sig, err)
	}
	infected, sig, err = scanClamAV(context.Background(), ep, 5*time.Second, strings.NewReader("contains EICAR signature"))
	if err != nil || !infected || sig != "Win.Test.EICAR_HDB-1" {
		t.Fatalf("infected scan = (%v, %q, %v)", infected, sig, err)
	}

	// Hanging server must abort cleanly when context expires (no goroutine leak).
	hangEP := startFakeClamd(t, func(c net.Conn) {
		buf := make([]byte, 16)
		_, _ = c.Read(buf) // Hold open until client cancels and closes socket.
		time.Sleep(5 * time.Second)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := clamAVPing(ctx, hangEP, 2*time.Second); err == nil {
		t.Fatalf("expected error on hanging clamd timeout")
	}
}
