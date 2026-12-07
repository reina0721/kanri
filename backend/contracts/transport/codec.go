package transport

import (
	"context"
	"io"
)

type Codec[T any] interface {
	MediaType() string
	Decode(context.Context, io.Reader) (T, error)
	Encode(context.Context, io.Writer, T) error
}
