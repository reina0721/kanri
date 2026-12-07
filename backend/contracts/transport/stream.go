package transport

import "net/http"

// StreamRoute declares a long-lived streaming HTTP endpoint (WebSocket or SSE)
// served by the dedicated streaming listener (system.http.stream) without short
// RPC read/write timeouts.
type StreamRoute struct {
	ID, Method, Path              string
	OperationOwner, OperationName string
	Handle                        http.Handler
}

// StreamRoutes collects long-lived streaming routes ("transport.stream.routes@1").
type StreamRoutes interface {
	AddStreamRoute(StreamRoute) error
}
