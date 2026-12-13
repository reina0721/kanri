package winpath

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ValidationReason classifies why a relative path cannot be synced cleanly to Kanri / Windows.
type ValidationReason string

const (
	ReasonEmpty           ValidationReason = "empty_segment"
	ReasonDotSegment      ValidationReason = "dot_segment"
	ReasonIllegalChar     ValidationReason = "illegal_char"
	ReasonControlChar     ValidationReason = "control_char"
	ReasonTrailingDotSp   ValidationReason = "trailing_dot_or_space"
	ReasonReservedDevice  ValidationReason = "reserved_windows_name"
	ReasonSegmentTooLong  ValidationReason = "segment_too_long"
	ReasonPathTooDeep     ValidationReason = "path_too_deep"
	ReasonPathTooLong     ValidationReason = "path_too_long"
)

// Issue describes an invalid local path discovered before push.
type Issue struct {
	RelPath string           `json:"relPath"`
	Segment string           `json:"segment"`
	Reason  ValidationReason `json:"reason"`
	Message string           `json:"message"`
}

const (
	MaxSegmentRunes = 255
	MaxRelPathDepth = 32
	MaxRelPathRunes = 2048
	// ExtendedLengthThreshold triggers \\?\ prefixing on Windows before hitting MAX_PATH (260).
	ExtendedLengthThreshold = 240
)

var reservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// NormalizeRelPath converts OS path separators to forward slashes, trims leading/trailing
// slashes, and applies Unicode NFC normalization so cross-platform sync paths stay deterministic.
func NormalizeRelPath(raw string) string {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = strings.Trim(s, "/")
	if s == "" {
		return ""
	}
	return norm.NFC.String(s)
}

// ValidateSegment mirrors Kanri backend spaces.ValidateNodeName cross-platform & Windows rules.
func ValidateSegment(segment string) *Issue {
	if segment == "" {
		return &Issue{Segment: segment, Reason: ReasonEmpty, Message: "path segment is empty"}
	}
	if segment == "." || segment == ".." {
		return &Issue{Segment: segment, Reason: ReasonDotSegment, Message: "dot segments '.' and '..' are not allowed"}
	}
	if utf8.RuneCountInString(segment) > MaxSegmentRunes {
		return &Issue{Segment: segment, Reason: ReasonSegmentTooLong, Message: "filename exceeds 255 characters"}
	}
	if strings.HasSuffix(segment, " ") || strings.HasSuffix(segment, ".") {
		return &Issue{Segment: segment, Reason: ReasonTrailingDotSp, Message: "filename cannot end with a space or period on Windows"}
	}
	for _, r := range segment {
		if r < 0x20 || r == 0x7f {
			return &Issue{Segment: segment, Reason: ReasonControlChar, Message: "filename contains control characters"}
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return &Issue{Segment: segment, Reason: ReasonIllegalChar, Message: "filename contains illegal Windows characters (< > : \" / \\ | ? *)"}
		}
	}
	base := segment
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	if _, reserved := reservedNames[strings.ToUpper(base)]; reserved {
		return &Issue{Segment: segment, Reason: ReasonReservedDevice, Message: "filename uses a reserved Windows device name"}
	}
	return nil
}

// ValidateRelPath validates a full relative sync path (slash-separated) and returns an Issue if invalid.
func ValidateRelPath(relPath string) *Issue {
	normalized := NormalizeRelPath(relPath)
	if normalized == "" {
		return &Issue{RelPath: relPath, Reason: ReasonEmpty, Message: "path is empty"}
	}
	if utf8.RuneCountInString(normalized) > MaxRelPathRunes {
		return &Issue{RelPath: normalized, Reason: ReasonPathTooLong, Message: "relative path exceeds maximum length"}
	}
	parts := strings.Split(normalized, "/")
	if len(parts) > MaxRelPathDepth {
		return &Issue{RelPath: normalized, Reason: ReasonPathTooDeep, Message: "folder nesting exceeds maximum depth (32)"}
	}
	for _, seg := range parts {
		if issue := ValidateSegment(seg); issue != nil {
			issue.RelPath = normalized
			return issue
		}
	}
	return nil
}

// ToOSPath joins a local root directory with a slash-separated relative path and applies
// Windows extended-length \\?\ (or \\?\UNC\) prefixing when needed to support paths > 260 chars.
func ToOSPath(rootDir, relPath string) (string, error) {
	if strings.TrimSpace(rootDir) == "" {
		return "", errors.New("winpath: rootDir is required")
	}
	normRel := NormalizeRelPath(relPath)
	if normRel == "" {
		return LongPath(rootDir), nil
	}
	for _, seg := range strings.Split(normRel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("winpath: unsafe relative path traversal")
		}
	}
	joined := filepath.Join(rootDir, filepath.FromSlash(normRel))
	return LongPath(joined), nil
}

// LongPath converts an absolute Windows path to \\?\ or \\?\UNC\ form when its length approaches MAX_PATH.
// On non-Windows systems it returns filepath.Clean(p).
func LongPath(p string) string {
	return longPathForOS(p, runtime.GOOS)
}

func longPathForOS(p string, goos string) string {
	if goos != "windows" {
		return filepath.Clean(p)
	}
	if strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return p
	}
	cleaned := strings.ReplaceAll(p, "/", `\`)
	// Ensure drive paths stay normalized without losing UNC prefix
	isUNC := strings.HasPrefix(cleaned, `\\`)
	if !isUNC {
		if abs, err := filepath.Abs(cleaned); err == nil {
			cleaned = abs
		}
	}
	if len(cleaned) < ExtendedLengthThreshold {
		return cleaned
	}
	if isUNC {
		return `\\?\UNC\` + strings.TrimPrefix(cleaned, `\\`)
	}
	if len(cleaned) >= 2 && cleaned[1] == ':' {
		return `\\?\` + cleaned
	}
	return cleaned
}

// StripLongPrefix removes \\?\ or \\?\UNC\ for human-readable UI display or Explorer invocation.
func StripLongPrefix(p string) string {
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(p, `\\?\UNC\`)
	}
	return strings.TrimPrefix(p, `\\?\`)
}
