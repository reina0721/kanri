// Package api declares the invitation capability used by registration.
package api

import "context"

type Claims interface {
	Available(context.Context, string) (bool, error)
	Claim(context.Context, string, int64, string, int64) (bool, error)
}
