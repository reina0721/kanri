package client

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"maps"
	"net/http"
)

func NewReader(region, id, secret string, resources map[string]string, transport *http.Client, gate dependency.Gate) secrets.Reader {
	return reader{resources: maps.Clone(resources), adapter: New(region, id, secret, transport), gate: gate}
}

type reader struct {
	resources map[string]string
	adapter   Client
	gate      dependency.Gate
}

func (c reader) Configured() bool { return c.adapter.Configured() }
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
