package spi

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	Major uint16 = 1
	Minor uint16 = 0
)

type Version struct{ Major, Minor, Patch uint16 }

func (v Version) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)), nil
}

func (v *Version) UnmarshalText(text []byte) error {
	fields := strings.Split(string(text), ".")
	if len(fields) != 3 {
		return errors.New("version requires major.minor.patch")
	}
	var parsed [3]uint16
	for i, field := range fields {
		if field == "" || len(field) > 1 && field[0] == '0' {
			return errors.New("invalid version component")
		}
		for _, c := range field {
			if c < '0' || c > '9' {
				return errors.New("invalid version component")
			}
		}
		n, err := strconv.ParseUint(field, 10, 16)
		if err != nil {
			return errors.New("version component out of range")
		}
		parsed[i] = uint16(n)
	}
	*v = Version{parsed[0], parsed[1], parsed[2]}
	return nil
}

// Span includes both endpoints within a single major version.
type Span struct {
	Major    uint16 `json:"major"`
	MinMinor uint16 `json:"minMinor"`
	MaxMinor uint16 `json:"maxMinor"`
}
