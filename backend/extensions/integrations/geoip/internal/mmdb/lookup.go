package mmdb

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/oschwald/maxminddb-golang/v2"

	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
)

type cityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	Subdivisions []struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

// Reader implements geoip.Lookup over an offline MMDB file opened during host Init.
type Reader struct {
	path string

	mu sync.RWMutex
	db *maxminddb.Reader
}

func New(path string) *Reader {
	return &Reader{path: strings.TrimSpace(path)}
}

// Open memory-maps or opens the configured MMDB file. An empty path stays a graceful no-op.
func (r *Reader) Open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.path == "" || r.db != nil {
		return nil
	}
	db, err := maxminddb.Open(r.path)
	if err != nil {
		return fmt.Errorf("open geoip database: %w", err)
	}
	r.db = db
	return nil
}

// Close releases the underlying MMDB reader during host shutdown.
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return nil
	}
	db := r.db
	r.db = nil
	return db.Close()
}

func (r *Reader) LookupIP(ctx context.Context, addr netip.Addr, locales []string) (geoip.Location, bool, error) {
	if err := ctx.Err(); err != nil {
		return geoip.Location{}, false, err
	}
	if !addr.IsValid() {
		return geoip.Location{}, false, nil
	}
	addr = addr.Unmap()

	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.db == nil {
		return geoip.Location{}, false, nil
	}

	res := r.db.Lookup(addr)
	if err := res.Err(); err != nil {
		return geoip.Location{}, false, err
	}
	if !res.Found() {
		return geoip.Location{}, false, nil
	}

	var rec cityRecord
	if err := res.Decode(&rec); err != nil {
		return geoip.Location{}, false, err
	}
	loc := recordToLocation(rec, locales)
	if loc == (geoip.Location{}) {
		return geoip.Location{}, false, nil
	}
	return loc, true, nil
}

func recordToLocation(rec cityRecord, locales []string) geoip.Location {
	countryCode := rec.Country.ISOCode
	countryNames := rec.Country.Names
	if countryCode == "" && len(countryNames) == 0 {
		countryCode = rec.RegisteredCountry.ISOCode
		countryNames = rec.RegisteredCountry.Names
	}

	loc := geoip.Location{
		CountryCode: countryCode,
		CountryName: SelectLocalizedName(countryNames, locales),
		CityName:    SelectLocalizedName(rec.City.Names, locales),
	}
	if len(rec.Subdivisions) > 0 {
		loc.RegionCode = rec.Subdivisions[0].ISOCode
		loc.RegionName = SelectLocalizedName(rec.Subdivisions[0].Names, locales)
	}
	return loc
}

// SelectLocalizedName picks the best display string from an MMDB names map using BCP-47 preference fallback.
func SelectLocalizedName(names map[string]string, locales []string) string {
	if len(names) == 0 {
		return ""
	}
	lowerLookup := make(map[string]string, len(names))
	for k, v := range names {
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			continue
		}
		norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", "-"))
		lowerLookup[norm] = trimmed
	}
	if len(lowerLookup) == 0 {
		return ""
	}

	try := func(candidates ...string) (string, bool) {
		for _, c := range candidates {
			if val, ok := lowerLookup[c]; ok {
				return val, true
			}
		}
		return "", false
	}

	for _, raw := range locales {
		tag := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
		if tag == "" {
			continue
		}
		if val, ok := try(tag); ok {
			return val
		}

		// Handle Chinese script and regional tags used across GeoLite2/DB-IP databases.
		switch {
		case tag == "zh-hans" || strings.HasPrefix(tag, "zh-hans-") || tag == "zh-cn" || tag == "zh-sg":
			if val, ok := try("zh-cn", "zh-hans", "zh"); ok {
				return val
			}
		case tag == "zh-hant" || strings.HasPrefix(tag, "zh-hant-") || tag == "zh-tw" || tag == "zh-hk" || tag == "zh-mo":
			if val, ok := try("zh-tw", "zh-hant", "zh-cn", "zh"); ok {
				return val
			}
		case tag == "zh":
			if val, ok := try("zh-cn", "zh-hans", "zh"); ok {
				return val
			}
		}

		// Fall back from language-region / language-script-region to primary language subtag.
		if primary, _, hasDash := strings.Cut(tag, "-"); hasDash && primary != "" {
			if val, ok := try(primary); ok {
				return val
			}
		}
	}

	if val, ok := try("en"); ok {
		return val
	}
	for _, key := range slices.Sorted(maps.Keys(lowerLookup)) {
		return lowerLookup[key]
	}
	return ""
}
