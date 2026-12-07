package locale

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestNegotiateBCP47PriorityAndHardEnglishFallback(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		header   string
		want     []string
	}{
		{"empty defaults to en", "", "", []string{"en"}},
		{"accept language quality ordering", "", "fr-CA;q=0.7, zh-CN;q=0.9, en-US;q=0.5", []string{"zh-Hans", "fr-CA", "fr", "en-US", "en"}},
		{"explicit query wins over accept header", "zh-TW", "en-US,en;q=0.9", []string{"zh-Hant", "en-US", "en"}},
		{"traditional hong kong", "", "zh-HK", []string{"zh-Hant", "en"}},
		{"untranslated tag keeps canonical chain ending in en without ii hack", "", "ii", []string{"ii", "en"}},
		{"malformed explicit ignored gracefully", "not@@@a-locale", "ja-JP", []string{"ja-JP", "ja", "en"}},
		{"yue cantonese preserved", "", "yue", []string{"yue", "en"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Negotiate(tc.explicit, tc.header)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Negotiate(%q, %q) = %v, want %v", tc.explicit, tc.header, got, tc.want)
			}
		})
	}
}

func TestMiddlewareAttachesAcceptedLocales(t *testing.T) {
	var seen []string
	h := Middleware()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = transport.AcceptedLocales(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/demo?locale=zh-Hans", nil)
	req.Header.Set("Accept-Language", "ja")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !slices.Equal(seen, []string{"zh-Hans", "ja", "en"}) {
		t.Fatalf("middleware locales = %v", seen)
	}
}
