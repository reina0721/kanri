package ingress

import (
	"context"
	"encoding/hex"
	"math"
	"net/netip"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"golang.org/x/time/rate"
)

const (
	reclaimScanBudget     = 8
	reclaimFullScanBudget = 24
)

type Policy struct {
	cfg         Settings
	scope       admission.SourceScope
	budgets     map[admission.Class]*bucketSet
	needPeer    bool
	observer    telemetry.Observer
	now         func() time.Time
	distributed admission.DistributedStore
}

// An absent peer shares the same fallback bucket. Subject and peer keys
// occupy separate namespaces even when both are derived from one request.
type key struct {
	peer    netip.Addr
	subject [32]byte
}

type entry struct {
	key     key
	limiter *rate.Limiter
	burst   int
	at      time.Time
}

type bucketSet struct {
	sync.Mutex
	cfg             Budget
	peerRate        float64
	peerBurst       int
	accountRate     float64
	accountBurst    int
	active          int
	slots           []entry
	entries         map[key]int
	cursor          int
	peerOverflow    *rate.Limiter
	accountOverflow *rate.Limiter
}

func New(cfg Settings, observer telemetry.Observer) *Policy {
	return NewWithOptions(cfg, observer, nil, nil)
}

func NewWithClock(cfg Settings, observer telemetry.Observer, source clock.Source) *Policy {
	return NewWithOptions(cfg, observer, source, nil)
}

func NewWithOptions(cfg Settings, observer telemetry.Observer, source clock.Source, distributed admission.DistributedStore) *Policy {
	now := time.Now
	if source != nil {
		now = source.Now
	}
	p := &Policy{
		cfg:         cfg,
		scope:       admission.NewSourceScope(),
		observer:    observer,
		now:         now,
		distributed: distributed,
		budgets:     make(map[admission.Class]*bucketSet),
	}
	for class, b := range cfg.budgets {
		peerRate, peerBurst := b.effectivePeerQuota()
		accountRate, accountBurst := b.effectiveAccountQuota()
		s := &bucketSet{
			cfg:          b,
			peerRate:     peerRate,
			peerBurst:    peerBurst,
			accountRate:  accountRate,
			accountBurst: accountBurst,
		}
		if peerRate > 0 || accountRate > 0 {
			s.entries = make(map[key]int)
		}
		if peerRate > 0 {
			s.peerOverflow = rate.NewLimiter(rate.Limit(peerRate), peerBurst)
			p.needPeer = true
		}
		if accountRate > 0 {
			s.accountOverflow = rate.NewLimiter(rate.Limit(accountRate), accountBurst)
		}
		p.budgets[class] = s
	}
	return p
}

// reclaimIdle sweeps up to maxSteps slots around the circular cursor, removing
// only entries whose idle window has elapsed AND whose token bucket is 100% refilled.
// Slow-refilling or rate-limited slots are skipped without head-of-line blocking
// reclamation of refilled idle slots behind them, and live quotas are never evicted.
func (s *bucketSet) reclaimIdle(now time.Time, maxSteps int) {
	steps := min(len(s.slots), maxSteps)
	for scanned := 0; scanned < steps && len(s.slots) > 0; scanned++ {
		if s.cursor >= len(s.slots) {
			s.cursor = 0
		}
		cand := &s.slots[s.cursor]
		if now.Sub(cand.at) < s.cfg.idle || cand.limiter.TokensAt(now) < float64(cand.burst) {
			s.cursor++
			if s.cursor >= len(s.slots) {
				s.cursor = 0
			}
			continue
		}
		delete(s.entries, cand.key)
		last := len(s.slots) - 1
		if s.cursor != last {
			moved := s.slots[last]
			s.slots[s.cursor] = moved
			s.entries[moved.key] = s.cursor
		} else {
			s.cursor = 0
		}
		s.slots[last] = entry{}
		s.slots = s.slots[:last]
	}
}

// limit runs with the class lock held. A full table sends unseen identities
// through a bounded overflow budget rather than evicting live quotas.
func (s *bucketSet) limit(k key, ratePerSec float64, burst int, overflow *rate.Limiter, now time.Time) *rate.Limiter {
	s.reclaimIdle(now, reclaimScanBudget)
	if idx, ok := s.indexOf(k); ok {
		v := &s.slots[idx]
		v.at = now
		return v.limiter
	}
	if len(s.slots) >= s.cfg.MaxKeys {
		s.reclaimIdle(now, reclaimFullScanBudget)
		if len(s.slots) >= s.cfg.MaxKeys {
			return overflow
		}
	}
	lim := rate.NewLimiter(rate.Limit(ratePerSec), burst)
	s.entries[k] = len(s.slots)
	s.slots = append(s.slots, entry{key: k, limiter: lim, burst: burst, at: now})
	return lim
}

func (s *bucketSet) indexOf(k key) (int, bool) {
	idx, ok := s.entries[k]
	return idx, ok
}

func (p *Policy) observe(ctx context.Context, signal string, c admission.Class, outcome string) {
	if p.observer != nil {
		p.observer.Record(ctx, telemetry.Sample{Signal: signal, Operation: string(c), Outcome: outcome})
	}
}

func noop() {}

func (p *Policy) Begin(ctx context.Context, c admission.Class, subject admission.Subject) (func(), bool) {
	d := p.BeginDecision(ctx, c, subject)
	return d.Release, d.Allowed
}

func windowForQuota(ratePerSec float64, burst int) (int, time.Duration) {
	if ratePerSec <= 0 || burst <= 0 {
		return 0, 0
	}
	windowSec := float64(burst) / ratePerSec
	win := time.Duration(math.Ceil(windowSec * float64(time.Second)))
	if win < time.Millisecond {
		win = time.Millisecond
	}
	return burst, win
}

func (p *Policy) distributedEnabled() bool {
	if p.distributed == nil {
		return false
	}
	type enabledChecker interface{ Enabled() bool }
	if ec, ok := p.distributed.(enabledChecker); ok {
		return ec.Enabled()
	}
	return true
}

func (p *Policy) checkDistributed(ctx context.Context, c admission.Class, s *bucketSet, subject admission.Subject) (used bool, allowed bool, retryAfter time.Duration) {
	if !p.distributedEnabled() {
		return false, true, 0
	}
	quotas := make([]admission.RateQuota, 0, 2)
	if digest, verified := subject.Key(); verified && s.accountRate > 0 {
		limit, window := windowForQuota(s.accountRate, s.accountBurst)
		quotas = append(quotas, admission.RateQuota{
			BucketKey: "admission:" + string(c) + ":acct:" + hex.EncodeToString(digest[:]),
			Limit:     limit,
			Window:    window,
		})
	}
	if s.peerRate > 0 {
		limit, window := windowForQuota(s.peerRate, s.peerBurst)
		peer := p.source(ctx).Peer
		peerKey := "unknown"
		if peer.IsValid() {
			peerKey = peer.String()
		}
		quotas = append(quotas, admission.RateQuota{
			BucketKey: "admission:" + string(c) + ":peer:" + peerKey,
			Limit:     limit,
			Window:    window,
		})
	}
	if len(quotas) == 0 {
		return false, true, 0
	}
	distCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	ok, retry, err := admission.AllowMulti(distCtx, p.distributed, quotas)
	if err != nil {
		// Fail open to local token buckets when remote rate-limit store is slow or unreachable.
		return false, true, 0
	}
	if !ok {
		return true, false, retry
	}
	return true, true, 0
}

func (p *Policy) BeginDecision(ctx context.Context, c admission.Class, subject admission.Subject) admission.Decision {
	if !known(c) {
		return admission.Decision{Allowed: true, Release: noop}
	}
	s := p.budgets[c]
	if s == nil || (s.peerRate == 0 && s.accountRate == 0 && s.cfg.MaxInFlight == 0) {
		p.observe(ctx, "admission.rate", c, "allowed")
		return admission.Decision{Allowed: true, Release: noop}
	}
	if ctx.Err() != nil {
		p.observe(ctx, "admission.rate", c, "canceled")
		return admission.Decision{Allowed: s.cfg.Mode != "enforce", RetryAfter: time.Second, Release: noop}
	}

	// Fast-reject concurrency overload before spending a remote Redis RTT and burning
	// distributed rate-limit tokens on requests that cannot be admitted locally.
	if s.cfg.MaxInFlight > 0 {
		s.Lock()
		overloaded := s.active >= s.cfg.MaxInFlight
		s.Unlock()
		if overloaded && s.cfg.Mode == "enforce" {
			p.observe(ctx, "admission.rate", c, "concurrency")
			return admission.Decision{Allowed: false, RetryAfter: time.Second, Release: noop}
		}
	}

	var (
		usedDist  bool
		distAllow bool
		distRetry time.Duration
	)
	if p.distributedEnabled() && (s.peerRate > 0 || s.accountRate > 0) {
		usedDist, distAllow, distRetry = p.checkDistributed(ctx, c, s, subject)
	}

	s.Lock()
	reason := "allowed"
	var retryAfter time.Duration
	if s.cfg.MaxInFlight > 0 && s.active >= s.cfg.MaxInFlight {
		reason = "concurrency"
		retryAfter = time.Second
	} else if usedDist {
		if !distAllow {
			reason = "rate"
			retryAfter = distRetry
		}
	} else if s.peerRate > 0 || s.accountRate > 0 {
		now := p.now()
		var peerRes, actorRes *rate.Reservation
		allowed := true
		if s.peerRate > 0 {
			from := s.limit(key{peer: p.source(ctx).Peer}, s.peerRate, s.peerBurst, s.peerOverflow, now)
			peerRes = from.ReserveN(now, 1)
			if !peerRes.OK() {
				allowed = false
				retryAfter = max(retryAfter, time.Second)
			} else if d := peerRes.DelayFrom(now); d > 0 {
				allowed = false
				retryAfter = max(retryAfter, d)
			}
		}
		if digest, verified := subject.Key(); verified && s.accountRate > 0 {
			actor := s.limit(key{subject: digest}, s.accountRate, s.accountBurst, s.accountOverflow, now)
			actorRes = actor.ReserveN(now, 1)
			if !actorRes.OK() {
				allowed = false
				retryAfter = max(retryAfter, time.Second)
			} else if d := actorRes.DelayFrom(now); d > 0 {
				allowed = false
				retryAfter = max(retryAfter, d)
			}
		}
		if !allowed {
			// Refund tokens on rejected requests so an account-limited user does not
			// consume shared NAT/campus peer tokens.
			if peerRes != nil {
				peerRes.CancelAt(now)
			}
			if actorRes != nil {
				actorRes.CancelAt(now)
			}
			reason = "rate"
		}
	}
	allow := reason == "allowed" || s.cfg.Mode != "enforce"
	var release func() = noop
	if allow && s.cfg.MaxInFlight > 0 {
		s.active++
		release = sync.OnceFunc(func() { s.Lock(); s.active--; s.Unlock() })
	}
	s.Unlock()
	if allow && reason != "allowed" {
		reason = "would_" + reason
	}
	p.observe(ctx, "admission.rate", c, reason)
	if allow {
		retryAfter = 0
	} else if retryAfter < time.Second {
		retryAfter = time.Second
	}
	return admission.Decision{Allowed: allow, RetryAfter: retryAfter, Release: release}
}

func (p *Policy) AllowOrigin(ctx context.Context, c admission.Class) bool {
	if !known(c) {
		return true
	}
	reason := "cross"
	switch p.source(ctx).Origin {
	case admission.AbsentOrigin:
		reason = "absent"
	case admission.TrustedOrigin:
		reason = "trusted"
	}
	allow := reason != "cross" || !p.cfg.enforce[c]
	if allow && reason == "cross" {
		reason = "would_cross"
	}
	p.observe(ctx, "admission.origin", c, reason)
	return allow
}
