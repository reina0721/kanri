package spi

import "github.com/reina0721/kanri/backend/kernel/host"

// UnitSink is issued to a single selected unit for its registration call.
type UnitSink interface{ Add(host.Unit) error }

// Sink accepts typed passive contributions in an assembly scope.
type Sink[T any] interface{ Add(T) error }
