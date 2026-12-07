// Package releasefeed fetches and cryptographically verifies generic Update Feed v1 channels and bundles.
package releasefeed

import (
	"context"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/extensions/integrations/releasefeed/internal/client"
)

type Settings = client.Settings

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	return client.Load(ctx, s)
}

type Inputs struct {
	Settings Settings
	Client   *http.Client
	Clock    clock.Source
	Gates    dependency.Factory
}

func Bind(in Inputs) (feed release.FeedClient, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "release.feed"}, in.Settings.Budget)
	if err != nil {
		return nil, err
	}
	return client.New(in.Settings, in.Client, in.Clock, gate), nil
}
