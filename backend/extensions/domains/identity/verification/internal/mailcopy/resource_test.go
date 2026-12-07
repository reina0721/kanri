package mailcopy

import (
	"encoding/json"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

func TestVerificationDefinitionRejectsIncompletePacksAndInvalidLayoutAtInit(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"locales/en.json", "{"},
		{"locales/fr.json", "{\"notice\":\"sample\",\"messages\":{}}"},
		{"verification.html", "{{.MissingField}}"},
		{"verification.html", "{{if"},
	} {
		files := fstest.MapFS{}
		if err := fs.WalkDir(assets, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			b, err := assets.ReadFile(path)
			if err == nil {
				files[path] = &fstest.MapFile{Data: b}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		files[tc.path] = &fstest.MapFile{Data: []byte(tc.body)}
		bundle := Resource()
		bundle.Load = func() (expression.Definition, error) { return definition(files) }
		if _, err := expression.Compile(bundle); err == nil {
			t.Fatal("invalid resource passed initialization", tc.path)
		}
	}
}

func TestEffectiveExpiryRejectsMalformedOwnerResources(t *testing.T) {
	original, err := assets.ReadFile("locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ field, value string }{
		{"notice", "no token"}, {"notice", "{duration} twice {duration}"}, {"minute", ""}, {"millisecond", ""},
		{"second", ""}, {"separator", "<missing>"}, {"pluralSuffix", "<missing>"},
	} {
		t.Run(tc.field+"/"+tc.value, func(t *testing.T) {
			var content map[string]json.RawMessage
			if err := json.Unmarshal(original, &content); err != nil {
				t.Fatal(err)
			}
			var copy map[string]string
			if err := json.Unmarshal(content["expiryV2"], &copy); err != nil {
				t.Fatal(err)
			}
			if tc.value == "<missing>" {
				delete(copy, tc.field)
			} else {
				copy[tc.field] = tc.value
			}
			content["expiryV2"], err = json.Marshal(copy)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(content)
			if err != nil {
				t.Fatal(err)
			}
			files := fstest.MapFS{"locales/en.json": &fstest.MapFile{Data: body}}
			layout, err := assets.ReadFile("verification.html")
			if err != nil {
				t.Fatal(err)
			}
			files["verification.html"] = &fstest.MapFile{Data: layout}
			textLayout, err := assets.ReadFile("verification.txt")
			if err != nil {
				t.Fatal(err)
			}
			files["verification.txt"] = &fstest.MapFile{Data: textLayout}
			if _, err := definition(files); err == nil || err.Error() != "locale en has invalid verification expiry copy" {
				t.Fatalf("bad resource did not fail on the offending locale: %v", err)
			}
		})
	}
}
