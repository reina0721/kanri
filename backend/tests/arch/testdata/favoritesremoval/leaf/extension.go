package matrixextra

import (
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

func RegisterHTTP(routes transport.Routes) error {
	const id = "GET /matrix/ping"
	return routes.AddRoute(transport.Route{
		ID: id, Method: "GET", Path: "/matrix/ping", OperationOwner: "matrix-extra", OperationName: id,
		Handle: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
	})
}
