// Package primitives binds the system's wall clock and secure random sources.
package primitives

import (
	"context"
	"crypto/rand"
	"io"
	"time"

	gonanoid "github.com/matoous/go-nanoid/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
)

type systemClock struct{}

func (systemClock) Now() time.Time                                  { return time.Now() }
func (systemClock) Wait(ctx context.Context, d time.Duration) error { return clock.Wait(ctx, nil, d) }

type ClockSources struct {
	Clock clock.Source
	Wait  clock.Waiter
}

func BindClock() (result ClockSources, err error) {
	c := systemClock{}
	return ClockSources{Clock: c, Wait: c}, nil
}

type RandomSources struct {
	Strings entropy.Generator
	Bytes   io.Reader
}

func BindRandom() (result RandomSources, err error) {
	return RandomSources{Strings: entropy.GenerateFunc(gonanoid.Generate), Bytes: rand.Reader}, nil
}
