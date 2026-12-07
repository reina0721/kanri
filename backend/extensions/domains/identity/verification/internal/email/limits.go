package email

import (
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

func sendCounts(c api.EmailChallenge, now time.Time, limits settings.CodeLimits, r *action.Delivery) (int, int) {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).UnixMilli()
	sends, attempts := 0, 0
	if c.Used {
		return sends, attempts
	}
	if c.Created >= today {
		sends = c.Sends
	}
	lastAttempt := c.Created
	if c.LastAttempt != nil {
		lastAttempt = *c.LastAttempt
	}
	if lastAttempt >= today {
		attempts = c.Attempts
	}
	switch {
	case attempts >= limits.Attempts:
		r.MaxAttempts = true
	case sends >= limits.Creates:
		r.MaxSends = true
	case c.Created > now.Add(-limits.Cooldown).UnixMilli():
		r.Cooling = true
	}
	return sends, attempts
}
