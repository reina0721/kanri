package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/extensions/catalog/probe"
	"github.com/reina0721/kanri/backend/kernel/host"
)

func run() error {
	ca, err := os.ReadFile(os.Getenv("UPSTREAM_TEST_CA"))
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return errors.New("invalid test CA")
	}
	defaults := http.DefaultTransport.(*http.Transport).Clone()
	defaults.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	http.DefaultTransport = defaults
	c := probe.Catalog()
	resolution, err := assemble.Resolve(c.Profile, c.Manifests)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(resolution.Providers); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p, err := assemble.Build(ctx, c, func(ctx context.Context, keys []string) (map[string]string, error) {
		base := os.Getenv("LOCAL_UPSTREAM")
		mode := os.Getenv("MEDIA_SCENARIO")
		stream := base + "/stream/" + mode
		if mode == "untrusted-tls" {
			stream = os.Getenv("UNTRUSTED_UPSTREAM") + "/tls"
		}
		return map[string]string{
			"IMAGE_UPLOAD_ENDPOINT":     base + "/images/" + mode,
			"IMAGE_UPLOAD_BEARER_TOKEN": "synthetic",
			"VIDEO_UPLOAD_ENDPOINT":     stream,
			"VIDEO_SEARCH_ENDPOINTS":    base + "/es", "VIDEO_SEARCH_SHARED_USER": "index", "VIDEO_SEARCH_SHARED_PASSWORD": "synthetic",
			"VIDEO_UPLOAD_BEARER_TOKEN": "synthetic",
		}, ctx.Err()
	})
	if err != nil {
		return err
	}
	app, err := host.New(p, host.Options{})
	if err != nil {
		return err
	}
	if err = app.Start(ctx); err != nil {
		return err
	}
	if !app.Ready() {
		return errors.New("host not ready")
	}
	if err = app.Stop(ctx); err != nil {
		return err
	}
	if err = app.Stop(ctx); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(app.Resources())
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
