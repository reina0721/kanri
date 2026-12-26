package client

import "testing"

func TestClassifyCloudSuiteSixSuites(t *testing.T) {
	cases := []struct {
		name, preview string
		want          CloudNativeSuiteKind
	}{
		{"Spec.kdoc", "", SuiteDoc},
		{"NPS.kform", "", SuiteForm},
		{"Roadmap.kbase", "", SuiteBitable},
		{"Budget.ksheet", "", SuiteSheet},
		{"Arch.kboard", "", SuiteWhiteboard},
		{"Ideas.kmind", "", SuiteMindNote},
		{"Link", "shortcut", SuiteShortcut},
		{"Report.pdf", "", SuiteFile},
	}
	for _, tc := range cases {
		if got := ClassifyCloudSuite(tc.name, tc.preview); got != tc.want {
			t.Fatalf("ClassifyCloudSuite(%q, %q) = %q, want %q", tc.name, tc.preview, got, tc.want)
		}
	}
}
