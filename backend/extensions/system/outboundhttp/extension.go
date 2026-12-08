package outboundhttp

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/system/outboundhttp/internal/pool"
)

type Settings = pool.Settings

func Load(ctx context.Context, section config.Section) (Settings, error) {
	return pool.Load(ctx, section)
}

type Inputs struct {
	Settings Settings
	Units    spi.UnitSink
	Observer telemetry.Observer
}

type SafeHTTPClient interface {
	Do(*http.Request) (*http.Response, error)
	Fetch(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64) (statusCode int, finalURL string, body []byte, err error)
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type Outputs struct {
	Client *http.Client
	Safe   SafeHTTPClient
}

func Bind(in Inputs) (out Outputs, err error) {
	client, err := pool.RegisterWithSettings(in.Units, http.DefaultTransport, in.Settings)
	if err != nil {
		return Outputs{}, err
	}
	if in.Observer != nil {
		client.Transport = pool.Observe(client.Transport, in.Observer)
	}
	return Outputs{
		Client: client,
		Safe:   pool.NewSafeClient(client),
	}, nil
}
