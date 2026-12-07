package expression_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

func TestCatalogRendersUTF8PluralAndFallback(t *testing.T) {
	fsys := fstest.MapFS{
		"en.json": &fstest.MapFile{Data: []byte(`{
			"sample.greeting": "Hello {name} & friends <ok>",
			"sample.items": {"one": "{count} item", "other": "{count} items"}
		}`)},
		"zh-Hans.json": &fstest.MapFile{Data: []byte(`{
			"sample.greeting": "你好 {name} & 朋友 <ok>",
			"sample.items": {"other": "共 {count} 项"}
		}`)},
	}
	cat := expression.LazyCatalog("sample", fsys)
	keys, err := cat.Validate()
	if err != nil || len(keys) != 2 {
		t.Fatalf("Validate = %v, %v", keys, err)
	}
	// Pure UTF-8 without HTML escaping!
	loc, msg := cat.Render([]string{"zh-CN", "en"}, "sample.greeting", map[string]any{"name": "A&B"})
	if loc != "zh-Hans" || msg != "你好 A&B & 朋友 <ok>" {
		t.Fatalf("zh-CN render = (%q, %q)", loc, msg)
	}
	// Hard fallback to English when locale is untranslated or empty (Decision D2).
	loc, msg = cat.Render([]string{"ja"}, "sample.items", map[string]any{"count": 1})
	if loc != "en" || msg != "1 item" {
		t.Fatalf("fallback singular = (%q, %q)", loc, msg)
	}
	loc, msg = cat.Render(nil, "sample.items", map[string]any{"count": 3})
	if loc != "en" || msg != "3 items" {
		t.Fatalf("empty locales plural = (%q, %q)", loc, msg)
	}
	loc, msg = cat.Render([]string{"zh-Hans"}, "sample.items", map[string]any{"count": 1})
	if loc != "zh-Hans" || msg != "共 1 项" {
		t.Fatalf("zh-Hans plural = (%q, %q)", loc, msg)
	}
}

func TestCatalogValidationRejectsParityAndNamespaceErrors(t *testing.T) {
	cases := []struct {
		name string
		ns   string
		fs   fstest.MapFS
		want string
	}{
		{
			name: "missing en baseline",
			ns:   "sample",
			fs:   fstest.MapFS{"zh-Hans.json": {Data: []byte(`{"sample.a":"x"}`)}},
			want: "missing mandatory en.json",
		},
		{
			name: "wrong namespace prefix",
			ns:   "sample",
			fs:   fstest.MapFS{"en.json": {Data: []byte(`{"other.a":"x"}`)}},
			want: "does not belong to namespace",
		},
		{
			name: "missing translation key",
			ns:   "sample",
			fs: fstest.MapFS{
				"en.json":      {Data: []byte(`{"sample.a":"x","sample.b":"y"}`)},
				"zh-Hans.json": {Data: []byte(`{"sample.a":"甲"}`)},
			},
			want: "missing key",
		},
		{
			name: "orphan translation key",
			ns:   "sample",
			fs: fstest.MapFS{
				"en.json":      {Data: []byte(`{"sample.a":"x"}`)},
				"zh-Hans.json": {Data: []byte(`{"sample.a":"甲","sample.extra":"乙"}`)},
			},
			want: "orphan key",
		},
		{
			name: "placeholder mismatch",
			ns:   "sample",
			fs: fstest.MapFS{
				"en.json":      {Data: []byte(`{"sample.a":"Wait {seconds}s"}`)},
				"zh-Hans.json": {Data: []byte(`{"sample.a":"请等待 {mins} 分钟"}`)},
			},
			want: "placeholders",
		},
		{
			name: "non canonical bcp47 filename",
			ns:   "sample",
			fs:   fstest.MapFS{"en.json": {Data: []byte(`{"sample.a":"x"}`)}, "zhs.json": {Data: []byte(`{"sample.a":"甲"}`)}},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "non canonical bcp47 filename" {
				// Test invalid filename like "zh_CN.json"
				_, err := expression.ValidateCatalog("sample", fstest.MapFS{
					"en.json":    {Data: []byte(`{"sample.a":"x"}`)},
					"zh_CN.json": {Data: []byte(`{"sample.a":"甲"}`)},
				})
				if err == nil || !strings.Contains(err.Error(), "canonical BCP-47") {
					t.Fatalf("expected BCP-47 error, got %v", err)
				}
				return
			}
			_, err := expression.ValidateCatalog(tc.ns, tc.fs)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
