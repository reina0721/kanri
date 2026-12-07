package secretreader

import (
	"context"
	"github.com/reina0721/kanri/backend/extensions/integrations/secretreader/internal/deployment"
	"net/http"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/integrations/secretreader/internal/client"
)

type Config = deployment.Config

func Load(ctx context.Context, s configport.Section) (Config, error) { return deployment.Load(ctx, s) }

type Reader = secrets.Reader

type Inputs struct {
	Settings Config
	Client   *http.Client
	Gates    dependency.Factory
}

func Bind(in Inputs) (secrets Reader, err error) {
	gate, err := dependency.Open(in.Gates, dependency.Descriptor{Purpose: "secret.read"}, in.Settings.Budget)
	if err != nil {
		return nil, err
	}
	return client.NewReader(in.Settings.Region, in.Settings.KeyID, in.Settings.KeySecret, in.Settings.Resources, in.Client, gate), nil
}
