package main

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

func TestReleaseTargetsCoverHostAndBothLinuxArchitecturesOnce(t *testing.T) {
	all, err := targets("all")
	if err != nil {
		t.Fatal(err)
	}
	want := []target{{"linux", "amd64"}, {"linux", "arm64"}}
	host := target{runtime.GOOS, runtime.GOARCH}
	if !slices.Contains(want, host) {
		want = append(want, host)
	}
	if !slices.Equal(all, want) {
		t.Fatalf("wrong release matrix: %v", all)
	}
	for _, sel := range []string{"host", "amd64", "arm64"} {
		selected, err := targets(sel)
		if err != nil || len(selected) != 1 || !slices.Contains(want, selected[0]) {
			t.Fatalf("bad selector %q", sel)
		}
	}
	if _, err := targets("../arm64"); err == nil {
		t.Fatal("invalid target accepted")
	}
}

func TestReleaseHashesTheBindingActuallySelectedForItsTarget(t *testing.T) {
	for _, file := range []string{"catalog_gen.go", "catalog_c615d0c3f78980e5_gen.go"} {
		got, err := selectedBinding([]string{"profile.go", file})
		if err != nil || got != file {
			t.Fatal(got, err)
		}
	}
	for _, files := range [][]string{{"profile.go"}, {"catalog_gen.go", "catalog_other_gen.go"}} {
		if _, err := selectedBinding(files); err == nil {
			t.Fatalf("accepted invalid compiled binding set %v", files)
		}
	}
}

func TestSymbolEvidenceRejectsFallbacksAndWrongBinary(t *testing.T) {
	header := `{"name":"govulncheck-extract","version":"0.1.0"}` + "\n"
	meta := `"path":"github.com/reina0721/kanri/backend/cmd/server","goVersion":"go1.27.4","goos":"windows","goarch":"amd64"`
	target := target{"windows", "amd64"}
	artifact := artifact{Command: "server", GoVersion: "go1.27.4"}
	valid := "{" + meta + `,"pkgSymbols":[{"pkg":"main","name":"main"},{"pkg":"hello","name":"inline"}]}`
	n, err := inspectSymbols([]byte(header+valid), target, artifact)
	if err != nil || n != 2 {
		t.Fatal("lost symbol records", err)
	}
	for _, data := range []string{
		header + "{" + meta + "}", header + "{" + meta + `,"pkgSymbols":[{"name":"main","pkg":"runtime"}]}`,
		header + valid + "{}", `{"version":"new"}` + "\n" + valid,
		header + `{"path":"other","goarch":"amd64","pkgSymbols":[{"pkg":"main","name":"main"}]}`,
	} {
		if _, err := inspectSymbols([]byte(data), target, artifact); err == nil {
			t.Fatal("accepted incomplete or mismatched extraction")
		}
	}
}

func TestManifestAndComponentsAreSpecificToTheRecordedTarget(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("dist", 0755); err != nil {
		t.Fatal(err)
	}
	tg := target{"linux", "amd64"}
	m := manifest{Format: 1, Target: tg, Binaries: []artifact{{Command: "server", Modules: []module{{"example.test/library", "v1.2.3", "hash"}}}}}
	path := filepath.Join("dist", "release-linux-amd64.json")
	if err := writeJSON(path, m); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifest(tg); err != nil {
		t.Fatal(err)
	}
	other := m
	other.Target.Arch = "arm64"
	if err := writeJSON(path, other); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifest(tg); err == nil {
		t.Fatal("cross-target manifest accepted")
	}
	for _, test := range []struct {
		body string
		pass bool
	}{
		{`{"bomFormat":"CycloneDX","components":[{"name":"example.test/library","version":"v1.2.3"}]}`, true},
		{`{"bomFormat":"CycloneDX","components":[{"name":"example.test/library","version":"v1.2.2"}]}`, false},
		{`{"bomFormat":"CycloneDX","components":[]}`, false}, {`{"components":[]}`, false},
	} {
		if err := os.WriteFile(path, []byte(test.body), 0600); err != nil {
			t.Fatal(err)
		}
		if (verifyBOM(path, m.Binaries[0]) == nil) != test.pass {
			t.Fatal("wrong inventory decision")
		}
	}
}

func TestLicenseInputsAreNamedDocuments(t *testing.T) {
	for _, name := range []string{"LICENSE", "License.md", "COPYING-APACHE", "NOTICE.txt", "PATENTS"} {
		if !legalFile(name) {
			t.Fatalf("missed %s", name)
		}
	}
	for _, name := range []string{".env", "private-key.pem", "credentials.json", "go.mod", "licensedata.go"} {
		if legalFile(name) {
			t.Fatalf("unexpected license input %q", name)
		}
	}
}

func TestValidateLicensesEnforcesPermissiveAllowlist(t *testing.T) {
	permissive := []licenseEvidence{
		{Module: "std", Version: "go1.27.4", Identified: []string{"BSD-3-Clause"}},
		{Module: "github.com/maypok86/otter/v2", Version: "v2.4.0", Identified: []string{"Apache-2.0"}},
		{Module: "example.test/dual-permissive", Version: "v1.0.0", Identified: []string{"Apache-2.0", "MIT"}},
		{Module: "example.test/all-allowlisted", Version: "v1.0.0", Identified: []string{
			"0BSD", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "BlueOak-1.0.0", "CC0-1.0", "ISC", "MIT", "MIT-0", "Unlicense",
		}},
	}
	if err := validateLicenses(permissive); err != nil {
		t.Fatalf("expected permissive licenses to pass, got: %v", err)
	}

	rejected := []struct {
		name string
		row  licenseEvidence
		want string
	}{
		{
			name: "weak copyleft MPL-2.0",
			row:  licenseEvidence{Module: "github.com/hashicorp/golang-lru/v2", Version: "v2.0.7", Identified: []string{"MPL-2.0"}},
			want: `disallowed license "MPL-2.0"`,
		},
		{
			name: "strong copyleft GPL-3.0",
			row:  licenseEvidence{Module: "example.test/gpl", Version: "v1.0.0", Identified: []string{"GPL-3.0"}},
			want: `disallowed license "GPL-3.0"`,
		},
		{
			name: "network copyleft AGPL-3.0",
			row:  licenseEvidence{Module: "example.test/agpl", Version: "v1.0.0", Identified: []string{"AGPL-3.0-only"}},
			want: `disallowed license "AGPL-3.0-only"`,
		},
		{
			name: "source-available SSPL",
			row:  licenseEvidence{Module: "example.test/sspl", Version: "v1.0.0", Identified: []string{"SSPL-1.0"}},
			want: `disallowed license "SSPL-1.0"`,
		},
		{
			name: "unrecognized review-required license",
			row:  licenseEvidence{Module: "example.test/custom", Version: "v0.1.0", Review: true},
			want: "review required",
		},
		{
			name: "empty identified slice",
			row:  licenseEvidence{Module: "example.test/empty", Version: "v0.1.0"},
			want: "review required",
		},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			err := validateLicenses([]licenseEvidence{tc.row})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected rejection containing %q, got: %v", tc.want, err)
			}
		})
	}
}

func TestVerifiedLicenseDocumentPinRequiresExactSHA256(t *testing.T) {
	pinned := licenseEvidence{
		Module:    "github.com/tinylib/msgp",
		Version:   "v1.6.4",
		Documents: []licenseFile{{Name: "LICENSE", SHA256: "17df22e31ef6a84f70909eed5185f41443a03dd05b14e8dec319d5c2bd7d7b3b"}},
		Review:    true,
	}
	applyVerifiedLicenseDocuments(&pinned)
	if pinned.Review || !slices.Equal(pinned.Identified, []string{"MIT"}) {
		t.Fatalf("expected pinned MIT document to resolve cleanly, got %+v", pinned)
	}
	if err := validateLicenses([]licenseEvidence{pinned}); err != nil {
		t.Fatalf("expected pinned MIT document to pass policy, got %v", err)
	}

	// Negative control: any byte change alters SHA-256 and forces review failure.
	tampered := licenseEvidence{
		Module:    "github.com/tinylib/msgp",
		Version:   "v1.6.4",
		Documents: []licenseFile{{Name: "LICENSE", SHA256: "0000000000000000000000000000000000000000000000000000000000000000"}},
		Review:    true,
	}
	applyVerifiedLicenseDocuments(&tampered)
	if !tampered.Review || validateLicenses([]licenseEvidence{tampered}) == nil {
		t.Fatalf("expected mismatched SHA-256 document to remain review-required")
	}
}

func TestPublishFeedEmitsSignedMultiVersionStaticContract(t *testing.T) {
	dir := t.TempDir()
	distDir := filepath.Join(dir, "dist")
	feedDir := filepath.Join(dir, "feed")
	if err := os.MkdirAll(distDir, 0755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(distDir, "kanri-linux-amd64")
	binPayload := []byte("fake-static-elf-payload")
	if err := os.WriteFile(binPath, binPayload, 0755); err != nil {
		t.Fatal(err)
	}
	binHash, err := digest(binPath)
	if err != nil {
		t.Fatal(err)
	}
	tg := target{OS: "linux", Arch: "amd64"}
	m := manifest{
		Format: 1,
		Target: tg,
		Source: source{Revision: "abc123def456"},
		Binaries: []artifact{
			{Command: "server", Profile: "serverfull", File: "kanri-linux-amd64", SHA256: binHash, Bytes: int64(len(binPayload)), GoVersion: "go1.27.4"},
		},
	}
	if err := writeJSON(filepath.Join(distDir, "release-linux-amd64.json"), m); err != nil {
		t.Fatal(err)
	}

	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	for i, ver := range []string{"1.2.0", "1.3.0"} {
		err := publishFeed(distDir, []target{tg}, feedOptions{
			Dir:                feedDir,
			Version:            ver,
			Channel:            "stable",
			MinRollbackVersion: "1.2.0",
			Now:                now.Add(time.Duration(i) * time.Hour),
		}, []ed25519.PrivateKey{priv})
		if err != nil {
			t.Fatalf("publishFeed(%s): %v", ver, err)
		}
	}

	chBytes, err := os.ReadFile(filepath.Join(feedDir, "channels", "stable.json"))
	if err != nil {
		t.Fatal(err)
	}
	chSig, err := os.ReadFile(filepath.Join(feedDir, "channels", "stable.json.sig"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.VerifyPayload([]release.PublicKey{pub}, chBytes, chSig); err != nil {
		t.Fatalf("channel signature verify failed: %v", err)
	}
	idx, err := release.ParseAndValidateChannelIndex(chBytes, "stable", now.Add(2*time.Hour), 2)
	if err != nil {
		t.Fatalf("channel index validation failed: %v", err)
	}
	if idx.Sequence != 2 || idx.LatestVersion != "1.3.0" || len(idx.Releases) != 2 {
		t.Fatalf("unexpected channel index state: %+v", idx)
	}

	rmBytes, err := os.ReadFile(filepath.Join(feedDir, "releases", "v1.3.0", "release-linux-amd64.json"))
	if err != nil {
		t.Fatal(err)
	}
	rmSig, err := os.ReadFile(filepath.Join(feedDir, "releases", "v1.3.0", "release-linux-amd64.json.sig"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.VerifyPayload([]release.PublicKey{pub}, rmBytes, rmSig); err != nil {
		t.Fatalf("release manifest signature verify failed: %v", err)
	}
	rm, err := release.ParseAndValidateReleaseManifest(rmBytes, "1.3.0", release.TargetPlatform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("release manifest validation failed: %v", err)
	}
	if rm.Archive.Path != "bundle-linux-amd64.tar.gz" || len(rm.Binaries) != 1 {
		t.Fatalf("unexpected release manifest: %+v", rm)
	}
}
