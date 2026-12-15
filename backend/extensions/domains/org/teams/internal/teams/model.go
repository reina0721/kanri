package teams

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)

func NormalizeSlug(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func ValidSlug(slug string) bool {
	return slugPattern.MatchString(slug)
}

func ValidName(name string) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	return n >= 1 && n <= 80
}

func ValidDescription(desc string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(desc)) <= 500
}

func ValidKind(kind string) bool {
	return kind == api.KindOrganization || kind == api.KindDepartment || kind == api.KindGroup
}

func ValidRole(role string) bool {
	return role == api.RoleOwner || role == api.RoleManager || role == api.RoleMember
}

func CanManageMembers(role string) bool {
	return role == api.RoleOwner || role == api.RoleManager
}

// NewID generates an RFC 9562 UUIDv7 string using cryptographic randomness.
func NewID(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}
