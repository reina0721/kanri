package transport_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

type recordTransport struct{ calls int }

func (r *recordTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestHTTPClientPinsActualDestinationAndBorrowedRedirectPolicy(t *testing.T) {
	next := new(recordTransport)
	jar, _ := cookiejar.New(nil)
	source := &http.Client{Transport: next, Timeout: time.Second, Jar: jar}
	for _, endpoint := range []string{"", "/only-path", "file://example.test/private", "https://user:private@example.test/path", "https://example.test:", "https://example.test:65536", "https://example.test:0", "http://[broken]", "http://::1/path", "https://a\\b", "https://example.test/bad%ZZ", "https://example.test/?q=%XX"} {
		client, err := transport.SameOriginClient(source, endpoint)
		if client != nil || err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe configuration accepted or echoed", err)
		}
	}
	for _, tc := range []struct {
		endpoint string
		targets  []string
	}{
		{"https://MiXeD.example.test:443/api?x=1", []string{"https://mixed.example.test/next", "https://MIXED.EXAMPLE.TEST:443/path"}},
		{"http://[::1]:80/a", []string{"http://[0:0:0:0:0:0:0:1]/", "http://[::1]:80/"}},
	} {
		client, err := transport.SameOriginClient(source, tc.endpoint)
		if err != nil || client.Jar != jar || client.Timeout != source.Timeout || source.Transport != next || source.CheckRedirect != nil {
			t.Fatal("borrowed fields changed", err)
		}
		for _, dst := range tc.targets {
			resp, err := client.Get(dst)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
		}
	}
	bound, err := transport.SameOriginClient(source, "https://origin.test/path")
	if err != nil {
		t.Fatal(err)
	}
	before := next.calls
	for _, dst := range []string{"http://origin.test/path", "https://origin.test:444/path", "https://origin.test./path", "https://sub.origin.test/path", "https://user@origin.test/path", "https://alt.test/path"} {
		if _, err := bound.Get(dst); err == nil {
			t.Fatal("request left origin", dst)
		}
	}
	shadow, _ := http.NewRequest("GET", "https://origin.test/path", nil)
	shadow.Host = "other.test"
	if _, err := bound.Do(shadow); err == nil || next.calls != before {
		t.Fatal("unexpected send")
	}
	redirect, _ := http.NewRequest("GET", "https://origin.test/other", nil)
	if err := bound.CheckRedirect(redirect, make([]*http.Request, 10)); err == nil {
		t.Fatal("default limit removed")
	}
	denied := errors.New("caller redirect denied")
	source.CheckRedirect = func(*http.Request, []*http.Request) error { return denied }
	bound, err = transport.SameOriginClient(source, "https://origin.test/path")
	if err != nil || !errors.Is(bound.CheckRedirect(redirect, nil), denied) {
		t.Fatal("lost caller redirect rejection", err)
	}
	for _, mutate := range []func(*http.Request){
		func(req *http.Request) { req.URL, _ = url.Parse("http://origin.test/path") },
		func(req *http.Request) { req.Host = "other.test" },
		func(req *http.Request) { req.URL = nil },
		func(req *http.Request) { req.URL.RawQuery = "invalid=%xx" },
	} {
		source.CheckRedirect = func(req *http.Request, _ []*http.Request) error { mutate(req); return nil }
		bound, err = transport.SameOriginClient(source, "https://origin.test/path")
		redirect, _ = http.NewRequest("GET", "https://origin.test/other", nil)
		if err != nil || bound.CheckRedirect(redirect, nil) == nil {
			t.Fatal("mutated request escaped final origin check")
		}
	}
}

func TestHTTPClientKeepsUnicodeHostBoundaries(t *testing.T) {
	next := new(recordTransport)
	bound, err := transport.SameOriginClient(&http.Client{Transport: next}, "https://i.example.test/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bound.Get("https://İ.example.test/"); err == nil || next.calls != 0 {
		t.Fatal("distinct Unicode hostname crossed the origin boundary", err)
	}
}

func TestHTTPFailureKeepsSafeCategories(t *testing.T) {
	fallback := errors.New("unavailable")
	cert := &x509.Certificate{}
	for _, err := range []error{&tls.CertificateVerificationError{Err: errors.New("private tls input")}, x509.HostnameError{Host: "private.example", Certificate: cert}, x509.CertificateInvalidError{Cert: cert}, x509.UnknownAuthorityError{Cert: cert}, x509.SystemRootsError{Err: errors.New("private root cause")}} {
		// url.Error retains the full request URL; the returned category must not.
		safe := transport.HTTPFailure(&url.Error{Op: "Post", URL: "https://private.example/path?key=value", Err: err}, fallback)
		if !errors.Is(safe, transport.ErrHTTPCertificate) || safe.Error() != "HTTP certificate verification failed" {
			t.Fatal("certificate category missing or not redacted")
		}
	}
	for _, err := range []error{context.Canceled, context.DeadlineExceeded} {
		if got := transport.HTTPFailure(fmt.Errorf("private: %w", err), fallback); got != err {
			t.Fatal("lost context category", got)
		}
	}
	if got := transport.HTTPFailure(errors.New("private address"), fallback); got != fallback {
		t.Fatal("unsafe fallback", got)
	}
}
