package client

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

func NewReader(region, id, secret string, resources map[string]string, transport *http.Client, gate dependency.Gate) secrets.Reader {
	return NewProviderReader(ProviderOptions{
		Provider:  "aws",
		Region:    region,
		KeyID:     id,
		KeySecret: secret,
	}, resources, transport, gate)
}

func NewProviderReader(opts ProviderOptions, resources map[string]string, transport *http.Client, gate dependency.Gate) secrets.Reader {
	return reader{
		resources: maps.Clone(resources),
		adapter:   buildProviderAdapter(opts, transport),
		gate:      gate,
	}
}

type reader struct {
	resources map[string]string
	adapter   providerAdapter
	gate      dependency.Gate
}

func (c reader) Configured() bool { return c.adapter != nil && c.adapter.Configured() }

func (c reader) Provider() string {
	if c.adapter == nil {
		return "none"
	}
	return c.adapter.ProviderName()
}

func (c reader) ListResources() []string {
	if len(c.resources) == 0 {
		return []string{}
	}
	return slices.Sorted(maps.Keys(c.resources))
}

func (c reader) DescribeResource(ctx context.Context, resource secrets.Resource) (st secrets.ResourceStatus, err error) {
	logical := string(resource)
	physical := c.resources[logical]
	if physical == "" {
		return secrets.ResourceStatus{Resource: logical, Bound: false, Status: "unbound"}, nil
	}
	if !c.Configured() {
		return secrets.ResourceStatus{Resource: logical, Bound: true, Status: "unconfigured"}, nil
	}
	work, finish, err := dependency.Begin(ctx, c.gate)
	if err != nil {
		return secrets.ResourceStatus{Resource: logical, Bound: true, Status: "error", Error: "provider_gate_unavailable"}, err
	}
	defer func() { finish(err != nil && ctx.Err() == nil) }()
	return c.adapter.Describe(work, logical, physical)
}

func (c reader) getString(ctx context.Context, name string) (value string, present bool, err error) {
	if !c.Configured() {
		return "", false, errors.New("secret reader is not configured")
	}
	work, finish, err := dependency.Begin(ctx, c.gate)
	if err != nil {
		return "", false, err
	}
	defer func() { finish(err != nil && ctx.Err() == nil) }()
	return c.adapter.GetString(work, name)
}

// ReadResource resolves a declared logical resource inside this adapter.
func (c reader) ReadResource(ctx context.Context, resource secrets.Resource) (secrets.Text, error) {
	physical := c.resources[string(resource)]
	if physical == "" {
		return secrets.Text{State: secrets.Unbound}, nil
	}
	value, present, err := c.getString(ctx, physical)
	if err != nil {
		return secrets.Text{}, err
	}
	if !present {
		return secrets.Text{State: secrets.Absent}, nil
	}
	return secrets.Text{State: secrets.Present, Value: value}, nil
}
