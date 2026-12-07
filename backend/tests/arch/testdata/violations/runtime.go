package sample

import (
	"context"
	"os"
)

type concealed interface{ Resolve(string) any }
type dependencies struct{ Lookup concealed }

func request(ctx context.Context, key, token string) any {
	_ = os.Getenv("FIXTURE_AUTH")
	put := context.WithValue
	return put(ctx, key, token).Value(key)
}
