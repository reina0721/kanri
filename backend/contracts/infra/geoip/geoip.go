// Package geoip defines vendor-neutral offline IP geolocation and trusted-peer extraction contracts.
package geoip

import (
	"context"
	"net/http"
	"net/netip"
)

type Location struct {
	CountryCode string
	CountryName string
	RegionCode  string
	RegionName  string
	CityName    string
}

// DisplayRegion returns the province/state name when available, falling back to country name.
func (l Location) DisplayRegion() string {
	if l.RegionName != "" {
		return l.RegionName
	}
	if l.CountryName != "" {
		return l.CountryName
	}
	return l.CountryCode
}

type Lookup interface {
	LookupIP(ctx context.Context, addr netip.Addr, locales []string) (Location, bool, error)
}

type PeerExtractor interface {
	ClientIP(r *http.Request) (netip.Addr, bool)
	SanitizeIP(addr netip.Addr) string
}

// SanitizeAddr masks IPv4 to /24 and IPv6 to /48 so session displays avoid exposing full client IPs.
func SanitizeAddr(addr netip.Addr) string {
	if !addr.IsValid() {
		return ""
	}
	u := addr.Unmap()
	if u.Is4() {
		b := u.As4()
		return netip.AddrFrom4([4]byte{b[0], b[1], b[2], 0}).String() + "/24"
	}
	if u.Is6() {
		b := u.As16()
		var masked [16]byte
		copy(masked[:6], b[:6])
		return netip.AddrFrom16(masked).String() + "/48"
	}
	return ""
}
