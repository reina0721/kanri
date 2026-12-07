// Package release defines platform-neutral update feed contracts, signature verification, and host generation ports.
package release

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SemVer represents a strict Semantic Versioning 2.0.0 identifier.
type SemVer struct {
	Major      uint64
	Minor      uint64
	Patch      uint64
	PreRelease string
	Build      string
}

// ParseSemVer parses a semantic version string (accepting an optional leading 'v').
func ParseSemVer(raw string) (SemVer, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if s == "" {
		return SemVer{}, errors.New("empty semantic version")
	}
	var buildMeta string
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		buildMeta = s[idx+1:]
		s = s[:idx]
		if err := validateIdentifiers(buildMeta, false); err != nil {
			return SemVer{}, fmt.Errorf("invalid build metadata: %w", err)
		}
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
		if err := validateIdentifiers(pre, true); err != nil {
			return SemVer{}, fmt.Errorf("invalid pre-release: %w", err)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return SemVer{}, errors.New("semantic version requires major.minor.patch")
	}
	var nums [3]uint64
	for i, p := range parts {
		n, err := parseNumericIdentifier(p)
		if err != nil {
			return SemVer{}, err
		}
		nums[i] = n
	}
	return SemVer{
		Major:      nums[0],
		Minor:      nums[1],
		Patch:      nums[2],
		PreRelease: pre,
		Build:      buildMeta,
	}, nil
}

func parseNumericIdentifier(s string) (uint64, error) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, errors.New("invalid numeric version identifier")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("non-digit in numeric version identifier")
		}
	}
	return strconv.ParseUint(s, 10, 64)
}

func validateIdentifiers(s string, forbidLeadingZeroNumeric bool) error {
	if s == "" {
		return errors.New("empty identifier section")
	}
	for part := range strings.SplitSeq(s, ".") {
		if part == "" {
			return errors.New("empty dot-separated identifier")
		}
		allDigits := true
		for i := 0; i < len(part); i++ {
			c := part[i]
			isDigit := c >= '0' && c <= '9'
			isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
			if !isDigit && !isAlpha {
				return errors.New("illegal character in identifier")
			}
			if !isDigit {
				allDigits = false
			}
		}
		if forbidLeadingZeroNumeric && allDigits && len(part) > 1 && part[0] == '0' {
			return errors.New("leading zero in numeric pre-release identifier")
		}
	}
	return nil
}

func (v SemVer) String() string {
	var b strings.Builder
	b.WriteString(strconv.FormatUint(v.Major, 10))
	b.WriteByte('.')
	b.WriteString(strconv.FormatUint(v.Minor, 10))
	b.WriteByte('.')
	b.WriteString(strconv.FormatUint(v.Patch, 10))
	if v.PreRelease != "" {
		b.WriteByte('-')
		b.WriteString(v.PreRelease)
	}
	if v.Build != "" {
		b.WriteByte('+')
		b.WriteString(v.Build)
	}
	return b.String()
}

func (v SemVer) CoreString() string {
	if v.PreRelease != "" {
		return fmt.Sprintf("%d.%d.%d-%s", v.Major, v.Minor, v.Patch, v.PreRelease)
	}
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare returns -1 if a < b, 0 if a == b (ignoring build metadata per SemVer 2.0.0), or +1 if a > b.
func CompareSemVer(a, b SemVer) int {
	if a.Major != b.Major {
		if a.Major < b.Major {
			return -1
		}
		return 1
	}
	if a.Minor != b.Minor {
		if a.Minor < b.Minor {
			return -1
		}
		return 1
	}
	if a.Patch != b.Patch {
		if a.Patch < b.Patch {
			return -1
		}
		return 1
	}
	if a.PreRelease == b.PreRelease {
		return 0
	}
	if a.PreRelease == "" {
		return 1
	}
	if b.PreRelease == "" {
		return -1
	}
	ap := strings.Split(a.PreRelease, ".")
	bp := strings.Split(b.PreRelease, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		an, aErr := strconv.ParseUint(ap[i], 10, 64)
		bn, bErr := strconv.ParseUint(bp[i], 10, 64)
		switch {
		case aErr == nil && bErr == nil:
			if an < bn {
				return -1
			}
			return 1
		case aErr == nil && bErr != nil:
			return -1
		case aErr != nil && bErr == nil:
			return 1
		default:
			if ap[i] < bp[i] {
				return -1
			}
			return 1
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	return 1
}
