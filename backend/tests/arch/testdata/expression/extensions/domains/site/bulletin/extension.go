package bulletin

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

//go:embed bulletin.txt
var textLayout string

//go:embed bulletin.html
var htmlLayout string

type Resources interface {
	AddResource(expression.Resource) error
}

func RegisterResources(out Resources) error {
	return out.AddResource(expression.Resource{ID: "bulletin.status", Load: func() (expression.Definition, error) {
		return expression.Definition{
			Programs:   map[string]expression.Source{"text": {Body: textLayout}, "html": {Body: htmlLayout, HTML: true}},
			Messages:   map[expression.Key]map[string]string{{Locale: "en", Name: "notice"}: {"Label": "Bulletin"}},
			Parameters: []string{"Item"},
		}, nil
	}})
}

func RegisterDisplay(out spi.UnitSink, renderer expression.Renderer) error {
	return out.Add(host.Unit{ID: "domains.bulletin.display", Start: func(context.Context, host.ResourceScope, host.TaskScope) error {
		view, err := renderer.Scope("bulletin.status")
		if err != nil {
			return err
		}
		params := map[string]string{"Item": "<01>"}
		var rendered []string
		for _, program := range []string{"text", "html"} {
			value, err := view.Render("en", "notice", program, params)
			if err != nil {
				return err
			}
			rendered = append(rendered, value)
		}
		return json.NewEncoder(os.Stdout).Encode(rendered)
	}})
}
