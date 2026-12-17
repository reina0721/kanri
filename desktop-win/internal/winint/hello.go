package winint

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrHelloDisabled    = errors.New("windows hello unlock is disabled by administrator policy")
	ErrHelloUnavailable = errors.New("windows hello prompt is unavailable on this host")
	ErrHelloCanceled    = errors.New("windows hello verification was canceled")
)

// HelloPrompter invokes the OS-native biometric/PIN verification dialog.
type HelloPrompter func(title, message string) (bool, error)

// HelloLocker caches time-bounded Windows Hello verification grants in memory.
type HelloLocker struct {
	mu            sync.RWMutex
	availableFn   func() bool
	prompter      HelloPrompter
	nowFn         func() time.Time
	unlockedUntil time.Time
}

func NewHelloLocker(prompter HelloPrompter) *HelloLocker {
	if prompter == nil {
		prompter = PromptWindowsHello
	}
	return &HelloLocker{
		availableFn: IsWindowsHelloAvailable,
		prompter:    prompter,
		nowFn:       time.Now,
	}
}

func (l *HelloLocker) Status(allowed bool, cacheMinutes int) HelloStatus {
	if cacheMinutes <= 0 {
		cacheMinutes = 15
	}
	l.mu.RLock()
	until := l.unlockedUntil
	l.mu.RUnlock()

	now := l.nowFn()
	unlocked := allowed && !until.IsZero() && now.Before(until)
	var untilMs int64
	if unlocked {
		untilMs = until.UnixMilli()
	}
	return HelloStatus{
		Available:     l.availableFn(),
		Allowed:       allowed,
		Unlocked:      unlocked,
		UnlockedUntil: untilMs,
		CacheMinutes:  cacheMinutes,
	}
}

func (l *HelloLocker) Unlock(allowed bool, cacheMinutes int, title, message string) (HelloStatus, error) {
	if !allowed {
		return l.Status(false, cacheMinutes), ErrHelloDisabled
	}
	if !l.availableFn() {
		return l.Status(allowed, cacheMinutes), ErrHelloUnavailable
	}
	if cacheMinutes <= 0 {
		cacheMinutes = 15
	}
	if cacheMinutes > 240 {
		cacheMinutes = 240
	}
	ok, err := l.prompter(title, message)
	if err != nil {
		return l.Status(allowed, cacheMinutes), err
	}
	if !ok {
		return l.Status(allowed, cacheMinutes), ErrHelloCanceled
	}
	l.mu.Lock()
	l.unlockedUntil = l.nowFn().Add(time.Duration(cacheMinutes) * time.Minute)
	l.mu.Unlock()
	return l.Status(allowed, cacheMinutes), nil
}

func (l *HelloLocker) Lock() {
	l.mu.Lock()
	l.unlockedUntil = time.Time{}
	l.mu.Unlock()
}
