//go:build linux

package host_test

import web "net/http"

type Start func(web.Handler) error
