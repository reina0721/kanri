// Package expression registers the resource directory of one assembled instance.
package expression

import (
	"context"
	"errors"

	port "github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/platform/expression/internal/catalog"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type Resources = catalog.Resources

func NewResources() *Resources { return new(Resources) }

type RendererInputs struct {
	Units     spi.UnitSink
	Resources *Resources
}

func Register(in RendererInputs) (result port.Renderer, err error) {
	if in.Units == nil || in.Resources == nil {
		return nil, errors.New("missing expression registration inputs")
	}
	d, initialize, err := in.Resources.Bind()
	if err != nil {
		return nil, err
	}
	err = in.Units.Add(host.Unit{ID: "platform.expression.renderer", Init: func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		return initialize(ctx)
	}})
	if err != nil {
		return nil, err
	}
	return d, nil
}
