package runtimeconfig_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig"
)

type staticReader map[string]map[string]any

func (s staticReader) Get(_ context.Context, ns string) (map[string]any, int64, bool, error) {
	v, ok := s[ns]
	return v, 1, ok, nil
}
func (s staticReader) GetRaw(ctx context.Context, ns string) ([]byte, int64, bool, error) {
	v, ver, ok, err := s.Get(ctx, ns)
	if !ok || err != nil {
		return nil, ver, ok, err
	}
	raw, err := json.Marshal(v)
	return raw, ver, true, err
}

type captureSecuritySink struct {
	provider runtimeconfig.SecurityHeaderProvider
}

func (c *captureSecuritySink) AddSecurityHeaderProvider(p runtimeconfig.SecurityHeaderProvider) error {
	c.provider = p
	return nil
}

func TestSecurityHeadersEmptyFrameOptionsEmitsOff(t *testing.T) {
	sink := &captureSecuritySink{}
	reader := staticReader{
		"security.headers": {
			"enabled":           true,
			"frameOptions":      "",
			"referrerPolicy":    "strict-origin-when-cross-origin",
			"hsts":              "",
			"permissionsPolicy": "",
		},
	}
	if err := runtimeconfig.RegisterSecurityHeaders(runtimeconfig.SecurityHeadersInputs{
		Reader: reader,
		Out:    sink,
	}); err != nil {
		t.Fatal(err)
	}
	if sink.provider == nil {
		t.Fatal("security header provider not registered")
	}

	got := sink.provider(t.Context())
	if got.FrameOptions != "off" {
		t.Fatalf("explicit empty frameOptions must emit \"off\", got %q", got.FrameOptions)
	}
	if got.HSTS != "off" {
		t.Fatalf("explicit empty hsts must emit \"off\", got %q", got.HSTS)
	}
	if got.PermissionsPolicy != "off" {
		t.Fatalf("explicit empty permissionsPolicy must emit \"off\", got %q", got.PermissionsPolicy)
	}
	if got.ReferrerPolicy != "strict-origin-when-cross-origin" {
		t.Fatalf("ReferrerPolicy = %q", got.ReferrerPolicy)
	}
}
