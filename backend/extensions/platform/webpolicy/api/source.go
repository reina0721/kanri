package api

import (
	"context"
	"net/http"
)

// RequestSource attaches a bounded, request-local admission classification.
type RequestSource interface {
	Context(*http.Request) context.Context
}
