// Package admission defines optional instance-local admission for costly or
// credentialed operations. Domain owners decide when a subject is verified.
package admission

import (
	"context"
	"crypto/sha256"
	"math"
	"strconv"
	"time"
)

type Class string

const (
	Login       Class = "login"
	Register    Class = "register"
	Mail        Class = "mail"
	Signing     Class = "signing"
	Credentials Class = "credentials"
	Guarded     Class = "guarded"
	Interaction Class = "interaction"
	Lookup      Class = "lookup"
	OpenAPI     Class = "openapi"
)

// DistributedStore is an optional cross-replica rate-limit store ("admission.store@1").
// Implementations execute atomic sliding-window quota checks across nodes.
type DistributedStore interface {
	Allow(ctx context.Context, bucketKey string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}

// RateQuota describes one fixed-window quota check inside AllowMulti.
type RateQuota struct {
	BucketKey string
	Limit     int
	Window    time.Duration
}

// MultiDistributedStore is an optional DistributedStore capability evaluating multiple
// quotas in a single network round trip (e.g. one Redis Lua script).
type MultiDistributedStore interface {
	AllowMulti(ctx context.Context, quotas []RateQuota) (allowed bool, retryAfter time.Duration, err error)
}

// AllowMulti evaluates all quotas atomically when supported by store, falling back to
// sequential Allow calls otherwise.
func AllowMulti(ctx context.Context, store DistributedStore, quotas []RateQuota) (bool, time.Duration, error) {
	if store == nil || len(quotas) == 0 {
		return true, 0, nil
	}
	if multi, ok := store.(MultiDistributedStore); ok {
		return multi.AllowMulti(ctx, quotas)
	}
	for _, q := range quotas {
		ok, retry, err := store.Allow(ctx, q.BucketKey, q.Limit, q.Window)
		if err != nil {
			return false, 0, err
		}
		if !ok {
			return false, retry, nil
		}
	}
	return true, 0, nil
}

// The zero subject represents anonymous work. Values are comparable and hold
// no supplied credential or original identifier.
type Subject struct{ digest [32]byte }

// Key returns the stable domain-separated digest of an already verified subject.
// Anonymous work has no subject key. Digests are for private quotas only.
func (s Subject) Key() ([32]byte, bool) {
	return s.digest, s != (Subject{})
}

func VerifiedUUID(value string) Subject {
	if value == "" {
		return Subject{}
	}
	return Subject{sha256.Sum256([]byte("uuid\x00" + value))}
}

func VerifiedUID(value int64) Subject {
	if value < 0 {
		return Subject{}
	}
	return Subject{sha256.Sum256([]byte("uid\x00" + strconv.FormatInt(value, 10)))}
}

type Policy interface {
	Begin(context.Context, Class, Subject) (func(), bool)
	AllowOrigin(context.Context, Class) bool
}

// Decision captures an admission check outcome including exact RetryAfter timing
// when rejected by rate or concurrency limits.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
	Release    func()
}

// RetryPolicy is an optional Policy facet returning real Retry-After durations.
type RetryPolicy interface {
	Policy
	BeginDecision(context.Context, Class, Subject) Decision
}

func noop() {}

func Begin(ctx context.Context, p Policy, class Class, verified Subject) (func(), bool) {
	if p == nil {
		return noop, true
	}
	return p.Begin(ctx, class, verified)
}

// BeginWithRetry performs admission control and returns (release, allowed, retryAfterSeconds).
// When allowed is false, retryAfterSeconds is a positive integer ceiling derived from the
// underlying limiter's wait duration (minimum 1 second).
func BeginWithRetry(ctx context.Context, p Policy, class Class, verified Subject) (func(), bool, int) {
	if p == nil {
		return noop, true, 0
	}
	if rp, ok := p.(RetryPolicy); ok {
		d := rp.BeginDecision(ctx, class, verified)
		rel := d.Release
		if rel == nil {
			rel = noop
		}
		if d.Allowed {
			return rel, true, 0
		}
		secs := int(math.Ceil(d.RetryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		return rel, false, secs
	}
	rel, ok := p.Begin(ctx, class, verified)
	if rel == nil {
		rel = noop
	}
	if ok {
		return rel, true, 0
	}
	return rel, false, 1
}

func AllowOrigin(ctx context.Context, p Policy, class Class) bool {
	return p == nil || p.AllowOrigin(ctx, class)
}

// BeginSigning is called after session proof and before creating an upload.
func BeginSigning(ctx context.Context, p Policy, verified Subject) (func(), bool) {
	if !AllowOrigin(ctx, p, Signing) {
		return noop, false
	}
	return Begin(ctx, p, Signing, verified)
}

// BeginSigningWithRetry checks signing origin and rate/concurrency limits, returning
// distinct originOK vs allowed results plus a real Retry-After duration in seconds.
func BeginSigningWithRetry(ctx context.Context, p Policy, verified Subject) (release func(), originOK bool, allowed bool, retryAfterSeconds int) {
	if !AllowOrigin(ctx, p, Signing) {
		return noop, false, false, 0
	}
	rel, ok, retry := BeginWithRetry(ctx, p, Signing, verified)
	return rel, true, ok, retry
}
