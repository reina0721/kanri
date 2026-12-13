package scanner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

type fakeCfg struct{ values map[string]any }

func (f fakeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	b, err := json.Marshal(f.values)
	return b, 1, true, err
}

func TestContentDLPChecksumAndSecrets(t *testing.T) {
	// Valid ISO 7064 CN ID: 11010519491231002X
	if !ValidateCNID("11010519491231002X") {
		t.Fatalf("expected valid CN ID to pass checksum")
	}
	// Negative control: altered check digit must fail checksum (no false positive!)
	if ValidateCNID("110105194912310021") {
		t.Fatalf("expected invalid CN ID checksum to be rejected")
	}
	// Valid Luhn card vs invalid Luhn card
	if !ValidateLuhn("4111111111111111") {
		t.Fatalf("expected valid Luhn card to pass")
	}
	if ValidateLuhn("4111111111111112") {
		t.Fatalf("expected invalid Luhn card to fail")
	}

	cfg := policy.Settings{
		ContentScanEnabled:        true,
		ContentScanMode:           "block",
		ContentScanBuiltinPII:     true,
		ContentScanBuiltinSecrets: true,
		ContentScanCustomRules: []api.CustomContentRule{
			{Name: "project_codename", Pattern: `SECRET-PROJECT-\d{4}`, Severity: "high", Action: "quarantine"},
		},
	}

	act, findings := ScanTextContent(cfg, "Employee ID: 11010519491231002X and AWS key AKIAIOSFODNN7EXAMPLE")
	if act != ingestion.ActionBlock || len(findings) < 2 {
		t.Fatalf("expected block with >=2 findings, got action=%s findings=%+v", act, findings)
	}
	// Ensure raw sensitive data is NEVER leaked in finding snippets!
	for _, f := range findings {
		if strings.Contains(f.Snippet, "11010519491231002X") || strings.Contains(f.Snippet, "AKIAIOSFODNN7EXAMPLE") {
			t.Fatalf("raw sensitive token leaked in finding snippet: %+v", f)
		}
	}

	// Clean document passes cleanly
	actClean, findingsClean := ScanTextContent(cfg, "Welcome to Kanri enterprise engineering documentation.")
	if actClean != ingestion.ActionAllow || len(findingsClean) != 0 {
		t.Fatalf("expected allow for clean text, got action=%s findings=%+v", actClean, findingsClean)
	}
}

func TestAntivirusClamAVStreamAndFailClosedNegativeControl(t *testing.T) {
	// Start mock ClamAV INSTREAM TCP server responding FOUND on EICAR test string
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer func() { _ = ln.Close() }()

	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				r := bufio.NewReader(c)
				cmd, _ := r.ReadString('\n')
				if strings.Contains(cmd, "PING") {
					_, _ = c.Write([]byte("PONG\n"))
					return
				}
				if strings.Contains(cmd, "INSTREAM") {
					var body bytes.Buffer
					for {
						var sz uint32
						if binary.Read(r, binary.BigEndian, &sz) != nil || sz == 0 {
							break
						}
						chunk := make([]byte, sz)
						_, _ = io.ReadFull(r, chunk)
						body.Write(chunk)
					}
					if strings.Contains(body.String(), "EICAR-STANDARD-ANTIVIRUS-TEST-FILE") {
						_, _ = c.Write([]byte("stream: Win.Test.EICAR_HDB-1 FOUND\n"))
					} else {
						_, _ = c.Write([]byte("stream: OK\n"))
					}
				}
			}(conn)
		}
	}()

	endpoint := "tcp://" + ln.Addr().String()
	gate := NewAntivirusGate(nil, fakeCfg{values: map[string]any{
		"avScanEnabled":    true,
		"avProvider":       "clamav",
		"avEndpoint":       endpoint,
		"avFailurePolicy":  "fail_closed",
		"avInfectedAction": "quarantine",
	}}, nil)

	// EICAR payload -> MUST quarantine!
	eicar := []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)
	verdict, err := gate.Inspect(context.Background(), ingestion.Input{
		SHA256:    "abc",
		SizeBytes: int64(len(eicar)),
		Open:      func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(eicar)), nil },
	})
	if err != nil || verdict.Action != ingestion.ActionQuarantine {
		t.Fatalf("expected quarantine verdict on EICAR, got action=%s err=%v", verdict.Action, err)
	}

	// Clean payload -> allow!
	clean := []byte("clean document")
	vClean, err := gate.Inspect(context.Background(), ingestion.Input{
		SHA256:    "def",
		SizeBytes: int64(len(clean)),
		Open:      func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(clean)), nil },
	})
	if err != nil || vClean.Action != ingestion.ActionAllow {
		t.Fatalf("expected allow on clean payload, got action=%s err=%v", vClean.Action, err)
	}

	// Negative control: unreachable AV with fail_closed -> MUST block!
	gateDown := NewAntivirusGate(nil, fakeCfg{values: map[string]any{
		"avScanEnabled":   true,
		"avProvider":      "clamav",
		"avEndpoint":      "tcp://127.0.0.1:1",
		"avFailurePolicy": "fail_closed",
	}}, nil)
	vDown, _ := gateDown.Inspect(context.Background(), ingestion.Input{
		SHA256:    "ghi",
		SizeBytes: int64(len(clean)),
		Open:      func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(clean)), nil },
	})
	if vDown.Action != ingestion.ActionBlock {
		t.Fatalf("expected fail_closed to block when AV unreachable, got %s", vDown.Action)
	}
}
