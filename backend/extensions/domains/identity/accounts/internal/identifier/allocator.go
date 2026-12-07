package identifier

import (
	"slices"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
)

// MaxUID is the largest positive integer UID safely representable in JSON numbers.
const MaxUID int64 = 1<<53 - 1

// NewAccountID generates a lowercase UUIDv7 immutable internal primary key (Decision D4).
func NewAccountID() (string, error) {
	return entropy.UUIDv7(nil)
}

// Interval represents an inclusive [Start, End] range of reserved/skipped IDs.
type Interval struct {
	Start int64
	End   int64
}

// IDJumpPolicy maps a candidate sequential ID to the next eligible public ID in O(1)/O(log K)
// purely in memory, avoiding N-step database loops inside transactions (Decision D4).
type IDJumpPolicy interface {
	NextEligible(candidate int64) int64
}

// JumpTable holds an immutable, sorted, merged snapshot of reserved ID intervals.
type JumpTable struct {
	snapshot atomic.Pointer[[]Interval]
}

// NewJumpTable compiles an initial set of skip intervals (empty by default: zero hardcoded skips).
func NewJumpTable(intervals ...Interval) *JumpTable {
	jt := &JumpTable{}
	jt.Replace(intervals)
	return jt
}

// Replace atomically swaps the in-memory interval snapshot with a normalized, merged copy.
func (jt *JumpTable) Replace(raw []Interval) {
	merged := normalizeIntervals(raw)
	jt.snapshot.Store(&merged)
}

// NextEligible returns candidate if unreserved, or End+1 of the covering reserved interval.
func (jt *JumpTable) NextEligible(candidate int64) int64 {
	if candidate < 1 {
		candidate = 1
	}
	if jt == nil {
		return candidate
	}
	ptr := jt.snapshot.Load()
	if ptr == nil || len(*ptr) == 0 {
		return candidate
	}
	intervals := *ptr
	// Binary search for the first interval whose End >= candidate.
	lo, hi := 0, len(intervals)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if intervals[mid].End < candidate {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(intervals) && candidate >= intervals[lo].Start && candidate <= intervals[lo].End {
		return intervals[lo].End + 1
	}
	return candidate
}

func normalizeIntervals(raw []Interval) []Interval {
	valid := make([]Interval, 0, len(raw))
	for _, iv := range raw {
		if iv.End < 1 {
			continue
		}
		if iv.Start < 1 {
			iv.Start = 1
		}
		if iv.Start > iv.End {
			iv.Start, iv.End = iv.End, iv.Start
		}
		valid = append(valid, iv)
	}
	if len(valid) == 0 {
		return nil
	}
	slices.SortFunc(valid, func(a, b Interval) int {
		if a.Start != b.Start {
			if a.Start < b.Start {
				return -1
			}
			return 1
		}
		if a.End < b.End {
			return -1
		}
		if a.End > b.End {
			return 1
		}
		return 0
	})
	merged := []Interval{valid[0]}
	for _, cur := range valid[1:] {
		last := &merged[len(merged)-1]
		if cur.Start <= last.End+1 {
			if cur.End > last.End {
				last.End = cur.End
			}
		} else {
			merged = append(merged, cur)
		}
	}
	return merged
}
