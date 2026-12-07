package transport

import (
	"net/http"
)

type Layer struct {
	ID            string
	Order         int
	SkipStreaming bool
	Wrap          func(http.Handler) http.Handler
}

type Layers interface{ AddLayer(Layer) error }
