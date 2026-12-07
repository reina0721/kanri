package http

import (
	stdhttp "net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

func extractSessionMeta(r *stdhttp.Request, peer geoip.PeerExtractor, lookup geoip.Lookup, deviceFingerprint string) api.SessionMeta {
	meta := api.SessionMeta{
		UserAgent:         r.UserAgent(),
		DeviceFingerprint: strings.TrimSpace(deviceFingerprint),
	}
	if peer == nil {
		return meta
	}
	addr, ok := peer.ClientIP(r)
	if !ok || !addr.IsValid() {
		return meta
	}
	masked := peer.SanitizeIP(addr)
	if masked == "" {
		masked = geoip.SanitizeAddr(addr)
	}
	meta.MaskedIP = masked
	meta.IPHash = credentials.HashSessionToken(addr.Unmap().String())
	if lookup != nil {
		if loc, found, err := lookup.LookupIP(r.Context(), addr, transport.AcceptedLocales(r.Context())); err == nil && found {
			meta.GeoCountry = loc.CountryCode
			meta.GeoRegion = loc.RegionName
			if meta.GeoRegion == "" {
				meta.GeoRegion = loc.CountryName
			}
			meta.GeoCity = loc.CityName
		}
	}
	return meta
}

func preferredLocale(r *stdhttp.Request) string {
	accepted := transport.AcceptedLocales(r.Context())
	if len(accepted) > 0 && strings.TrimSpace(accepted[0]) != "" {
		return accepted[0]
	}
	return "en"
}
