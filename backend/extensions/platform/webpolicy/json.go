package webpolicy

import (
	"context"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/codec"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
)

type ListSettings = codec.ListSettings

func LoadListSettings(ctx context.Context, s config.Section) (ListSettings, error) {
	return codec.LoadLists(ctx, s)
}

type ListWriter interface {
	RunBounded(http.ResponseWriter, *http.Request, transport.Responder, func())
}

type JSONOutputs struct {
	Responder transport.Responder
	Lists     ListWriter
}

func BindJSON() (result JSONOutputs, err error) {
	return BindBoundedJSON(ListSettings{Active: 8, Waiting: 128})
}

func BindBoundedJSON(cfg ListSettings) (result JSONOutputs, err error) {
	return JSONOutputs{
		Responder: responder.New(),
		Lists:     codec.NewLists(cfg),
	}, nil
}
