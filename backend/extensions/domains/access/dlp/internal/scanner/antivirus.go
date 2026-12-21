package scanner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
)

type AVProbeResult struct {
	OK        bool
	Provider  string
	Endpoint  string
	Version   string
	LatencyMs int64
	ErrorCode string
}

func ProbeAntivirus(ctx context.Context, cfg policy.Settings) AVProbeResult {
	start := time.Now()
	res := AVProbeResult{
		Provider: cfg.AVProvider,
		Endpoint: cfg.AVEndpoint,
	}
	if strings.TrimSpace(cfg.AVEndpoint) == "" {
		res.ErrorCode = "endpoint_not_configured"
		return res
	}
	timeout := time.Duration(cfg.AVTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	switch cfg.AVProvider {
	case "icap":
		ver, err := probeICAP(ctx, cfg.AVEndpoint, timeout)
		res.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			res.ErrorCode = "icap_unreachable"
			return res
		}
		res.OK = true
		res.Version = ver
		return res
	default:
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if pingErr := clamAVPing(probeCtx, cfg.AVEndpoint, timeout); pingErr != nil {
			res.LatencyMs = time.Since(start).Milliseconds()
			res.ErrorCode = "clamav_unreachable"
			return res
		}
		ver := "clamd"
		if v, vErr := clamAVVersion(probeCtx, cfg.AVEndpoint, timeout); vErr == nil && v != "" {
			ver = v
		}
		res.LatencyMs = time.Since(start).Milliseconds()
		res.OK = true
		res.Version = ver
		return res
	}
}

func parseClamAVEndpoint(raw string) (network, address string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("empty clamav endpoint")
	}
	if strings.HasPrefix(s, "unix://") {
		path := strings.TrimPrefix(s, "unix://")
		if path == "" {
			return "", "", fmt.Errorf("invalid clamav unix endpoint: %s", raw)
		}
		return "unix", path, nil
	}
	if strings.HasPrefix(s, "/") {
		return "unix", s, nil
	}
	if strings.Contains(s, "://") {
		u, uErr := url.Parse(s)
		if uErr != nil || u.Host == "" {
			return "", "", fmt.Errorf("invalid clamav endpoint: %s", raw)
		}
		hostPort := u.Host
		if !strings.Contains(hostPort, ":") {
			hostPort += ":3310"
		}
		return "tcp", hostPort, nil
	}
	if !strings.Contains(s, ":") {
		s += ":3310"
	}
	return "tcp", s, nil
}

func dialClamAV(ctx context.Context, endpoint string, timeout time.Duration) (net.Conn, func(), error) {
	network, addr, err := parseClamAVEndpoint(endpoint)
	if err != nil {
		return nil, nil, err
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, nil, err
	}
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline) // Bound all socket I/O to context/configured timeout.
	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now()) // Unblock in-flight socket read/write on context cancellation.
		_ = conn.Close()                 // Guarantee connection teardown with zero leaked goroutines.
	})
	cleanup := func() {
		stop()
		_ = conn.Close() // Best-effort close ClamAV socket on exit.
	}
	return conn, cleanup, nil
}

func readClamAVReply(conn net.Conn) (string, error) {
	br := bufio.NewReader(io.LimitReader(conn, 64<<10))
	raw, err := br.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	reply := strings.TrimSpace(strings.TrimRight(string(raw), "\x00\r\n"))
	if reply == "" && err != nil {
		return "", err
	}
	return reply, nil
}

func clamAVPing(ctx context.Context, endpoint string, timeout time.Duration) error {
	conn, cleanup, err := dialClamAV(ctx, endpoint, timeout)
	if err != nil {
		return err
	}
	defer cleanup()
	if _, err := io.WriteString(conn, "nPING\n"); err != nil {
		return err
	}
	reply, err := readClamAVReply(conn)
	if err != nil {
		return err
	}
	if !strings.EqualFold(reply, "PONG") {
		return fmt.Errorf("unexpected clamav ping reply: %q", reply)
	}
	return nil
}

func clamAVVersion(ctx context.Context, endpoint string, timeout time.Duration) (string, error) {
	conn, cleanup, err := dialClamAV(ctx, endpoint, timeout)
	if err != nil {
		return "", err
	}
	defer cleanup()
	if _, err := io.WriteString(conn, "nVERSION\n"); err != nil {
		return "", err
	}
	return readClamAVReply(conn)
}

func scanClamAV(ctx context.Context, endpoint string, timeout time.Duration, r io.Reader) (infected bool, signature string, err error) {
	conn, cleanup, err := dialClamAV(ctx, endpoint, timeout)
	if err != nil {
		return false, "", err
	}
	defer cleanup()
	if _, err := io.WriteString(conn, "nINSTREAM\n"); err != nil {
		return false, "", err
	}
	var lenBuf [4]byte
	buf := make([]byte, 32*1024)
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(lenBuf[:], uint32(n))
			if _, werr := conn.Write(lenBuf[:]); werr != nil {
				return false, "", werr
			}
			if _, werr := conn.Write(buf[:n]); werr != nil {
				return false, "", werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return false, "", rerr
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return false, "", err
	}
	reply, err := readClamAVReply(conn)
	if err != nil {
		return false, "", err
	}
	if strings.HasSuffix(reply, " OK") || reply == "OK" {
		return false, "", nil
	}
	if strings.HasSuffix(reply, " FOUND") {
		sig := strings.TrimSuffix(reply, " FOUND")
		if idx := strings.Index(sig, ": "); idx >= 0 {
			sig = sig[idx+2:]
		}
		return true, strings.TrimSpace(sig), nil
	}
	return false, "", fmt.Errorf("clamav scan error: %s", reply)
}

func parseICAPEndpoint(raw string) (hostPort, icapURI string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("invalid ICAP endpoint: %s", raw)
	}
	hostPort = u.Host
	if !strings.Contains(hostPort, ":") {
		hostPort += ":1344"
	}
	path := u.Path
	if path == "" || path == "/" {
		path = "/avscan"
	}
	return hostPort, fmt.Sprintf("icap://%s%s", hostPort, path), nil
}

func probeICAP(ctx context.Context, endpoint string, timeout time.Duration) (string, error) {
	hostPort, icapURI, err := parseICAPEndpoint(endpoint)
	if err != nil {
		return "", err
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }() // best-effort close network connection on exit
	_ = conn.SetDeadline(time.Now().Add(timeout))
	req := fmt.Sprintf("OPTIONS %s ICAP/1.0\r\nHost: %s\r\nUser-Agent: Kanri-AV-Gate/1.0\r\nEncapsulated: null-body=0\r\n\r\n", icapURI, hostPort)
	if _, err := io.WriteString(conn, req); err != nil {
		return "", err
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return "", err
	}
	if !strings.Contains(statusLine, "200") {
		return "", fmt.Errorf("ICAP OPTIONS failed: %s", strings.TrimSpace(statusLine))
	}
	server := "ICAP/1.0"
	for {
		line, lerr := br.ReadString('\n')
		if lerr != nil || strings.TrimSpace(line) == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "server:") {
			server = strings.TrimSpace(line[len("server:"):])
		}
	}
	return server, nil
}

func scanICAP(ctx context.Context, endpoint string, timeout time.Duration, filename string, r io.Reader) (infected bool, signature string, err error) {
	hostPort, icapURI, err := parseICAPEndpoint(endpoint)
	if err != nil {
		return false, "", err
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = conn.Close() }() // best-effort close network connection on exit
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if strings.TrimSpace(filename) == "" {
		filename = "upload.bin"
	}
	httpReqHdr := fmt.Sprintf("GET /%s HTTP/1.1\r\nHost: kanri.local\r\n\r\n", url.PathEscape(filename))
	httpRespHdr := "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\n\r\n"
	resHdrOffset := len(httpReqHdr)
	resBodyOffset := resHdrOffset + len(httpRespHdr)
	icapHdr := fmt.Sprintf(
		"RESPMOD %s ICAP/1.0\r\nHost: %s\r\nAllow: 204\r\nEncapsulated: req-hdr=0, res-hdr=%d, res-body=%d\r\n\r\n",
		icapURI, hostPort, resHdrOffset, resBodyOffset,
	)
	if _, err := io.WriteString(conn, icapHdr+httpReqHdr+httpRespHdr); err != nil {
		return false, "", err
	}
	buf := make([]byte, 32*1024)
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			if _, werr := fmt.Fprintf(conn, "%x\r\n", n); werr != nil {
				return false, "", werr
			}
			if _, werr := conn.Write(buf[:n]); werr != nil {
				return false, "", werr
			}
			if _, werr := io.WriteString(conn, "\r\n"); werr != nil {
				return false, "", werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return false, "", rerr
		}
	}
	if _, err := io.WriteString(conn, "0\r\n\r\n"); err != nil {
		return false, "", err
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return false, "", err
	}
	if strings.Contains(statusLine, " 204 ") {
		return false, "", nil
	}
	for {
		line, lerr := br.ReadString('\n')
		if lerr != nil || strings.TrimSpace(line) == "" {
			break
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "x-infection-found:") || strings.HasPrefix(lower, "x-virus-id:") || strings.HasPrefix(lower, "x-violations-found:") {
			return true, strings.TrimSpace(line), nil
		}
	}
	return false, "", nil
}

type antivirusGate struct {
	st        api.Store
	cfgReader runtimecfg.Reader
	clk       clock.Source
}

func (antivirusGate) Name() string { return "dlp.antivirus-scanner" }

func (g antivirusGate) Inspect(ctx context.Context, in ingestion.Input) (ingestion.Verdict, error) {
	cfg := policy.Load(ctx, g.cfgReader)
	if !cfg.AVScanEnabled {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	if in.SizeBytes > cfg.AVMaxBytes {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	var rc io.ReadCloser
	var err error
	if in.Open != nil {
		rc, err = in.Open()
		if err != nil {
			return handleAVFailure(ctx, g.st, cfg, in, g.clk, err)
		}
	} else if len(in.Data) > 0 {
		rc = io.NopCloser(bytes.NewReader(in.Data))
	} else {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	defer func() { _ = rc.Close() }() // best-effort close upload stream after scan

	timeout := time.Duration(cfg.AVTimeoutSeconds) * time.Second
	scanCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var infected bool
	var sig string
	switch cfg.AVProvider {
	case "icap":
		infected, sig, err = scanICAP(scanCtx, cfg.AVEndpoint, timeout, in.Filename, io.LimitReader(rc, cfg.AVMaxBytes))
	default:
		infected, sig, err = scanClamAV(scanCtx, cfg.AVEndpoint, timeout, io.LimitReader(rc, cfg.AVMaxBytes))
	}
	if err != nil {
		return handleAVFailure(ctx, g.st, cfg, in, g.clk, err)
	}
	if !infected {
		return ingestion.Verdict{Action: ingestion.ActionAllow, GateName: g.Name()}, nil
	}
	act := ingestion.ActionQuarantine
	if cfg.AVInfectedAction == "block" {
		act = ingestion.ActionBlock
	}
	summary := "malware_detected"
	finding := api.ScanFinding{Rule: "av." + cfg.AVProvider, Category: "malware", Severity: "critical", Snippet: sig}
	if g.st != nil {
		_ = g.st.RecordScanEvent(ctx, api.ScanEvent{
			Scanner:   "antivirus",
			SHA256:    in.SHA256,
			Filename:  in.Filename,
			MIMEType:  in.MIMEType,
			SizeBytes: in.SizeBytes,
			ActorID:   in.AccountID,
			Action:    string(act),
			Summary:   sig,
			Findings:  []api.ScanFinding{finding},
			CreatedAt: clock.Now(g.clk).UnixMilli(),
		})
	}
	return ingestion.Verdict{
		Action:   act,
		GateName: g.Name(),
		Reason:   summary,
		Findings: []ingestion.Finding{{RuleID: finding.Rule, Category: "malware", Severity: "critical", Summary: sig, Count: 1}},
	}, nil
}

func NewAntivirusGate(st api.Store, cfgReader runtimecfg.Reader, clk clock.Source) ingestion.Gate {
	return antivirusGate{st: st, cfgReader: cfgReader, clk: clk}
}

func handleAVFailure(ctx context.Context, st api.Store, cfg policy.Settings, in ingestion.Input, clk clock.Source, _ error) (ingestion.Verdict, error) {
	act := ingestion.ActionBlock
	if cfg.AVFailurePolicy == "fail_open" {
		act = ingestion.ActionAlert
	}
	code := "av_unreachable_" + cfg.AVFailurePolicy
	if st != nil {
		_ = st.RecordScanEvent(ctx, api.ScanEvent{
			Scanner:   "antivirus",
			SHA256:    in.SHA256,
			Filename:  in.Filename,
			MIMEType:  in.MIMEType,
			SizeBytes: in.SizeBytes,
			ActorID:   in.AccountID,
			Action:    string(act),
			Summary:   code,
			CreatedAt: clock.Now(clk).UnixMilli(),
		})
	}
	return ingestion.Verdict{
		Action:   act,
		GateName: "dlp.antivirus-scanner",
		Reason:   code,
	}, nil
}
