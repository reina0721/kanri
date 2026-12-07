package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSemVerParsingAndPrecedence(t *testing.T) {
	ordered := []string{
		"0.0.0-dev",
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-beta.2",
		"1.0.0-beta.11",
		"1.0.0-rc.1",
		"1.0.0",
		"v1.2.0",
		"1.2.1",
		"1.10.0",
		"2.0.0+20261206",
	}
	parsed := make([]SemVer, len(ordered))
	for i, raw := range ordered {
		v, err := ParseSemVer(raw)
		if err != nil {
			t.Fatalf("ParseSemVer(%q): %v", raw, err)
		}
		parsed[i] = v
	}
	for i := 0; i < len(parsed)-1; i++ {
		if CompareSemVer(parsed[i], parsed[i+1]) >= 0 {
			t.Fatalf("expected %s < %s", ordered[i], ordered[i+1])
		}
		if CompareSemVer(parsed[i+1], parsed[i]) <= 0 {
			t.Fatalf("expected %s > %s", ordered[i+1], ordered[i])
		}
	}

	// Build metadata must not affect precedence.
	a, _ := ParseSemVer("1.3.0+build.1")
	b, _ := ParseSemVer("1.3.0+build.2")
	if CompareSemVer(a, b) != 0 {
		t.Fatal("build metadata altered version precedence")
	}

	invalid := []string{"", "1.2", "01.2.3", "1.02.3", "1.2.03", "1.2.3-01", "1.2.3-", "1.2.3+", "1.2.3-a..b", "1.2.3-a_b"}
	for _, bad := range invalid {
		if _, err := ParseSemVer(bad); err == nil {
			t.Fatalf("expected invalid SemVer %q to be rejected", bad)
		}
	}
}

func TestSignatureVerificationRotationAndTamperRejection(t *testing.T) {
	oldPub, oldPriv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	newPub, newPriv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	untrustedPub, untrustedPriv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}

	spec := FormatPublicKey(oldPub.Key) + "," + base64.StdEncoding.EncodeToString(newPub.Key)
	trusted, err := ParseTrustedKeys(spec)
	if err != nil || len(trusted) != 2 {
		t.Fatalf("ParseTrustedKeys: %v (len=%d)", err, len(trusted))
	}

	payload := []byte(`{"schemaVersion":1,"channel":"stable"}`)
	dualSig, err := SignPayloadSet([]ed25519.PrivateKey{untrustedPriv, newPriv}, payload)
	if err != nil {
		t.Fatal(err)
	}
	matchedID, err := VerifyPayload(trusted, payload, dualSig)
	if err != nil || matchedID != newPub.ID {
		t.Fatalf("expected dual-signed set to match %s, got %q (%v)", newPub.ID, matchedID, err)
	}

	// Tampered payload must fail.
	if _, err := VerifyPayload(trusted, []byte(`{"schemaVersion":1,"channel":"beta"}`), dualSig); err == nil {
		t.Fatal("tampered payload accepted")
	}

	// Signature from untrusted key only must fail.
	foreignSig, err := SignPayloadSet([]ed25519.PrivateKey{untrustedPriv}, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyPayload(trusted, payload, foreignSig); err == nil {
		t.Fatalf("untrusted key %s accepted", untrustedPub.ID)
	}

	// Mismatched explicit keyId prefix must fail at configuration parse time.
	wrongPrefix := strings.Repeat("0", 16) + ":" + base64.StdEncoding.EncodeToString(oldPub.Key)
	if _, err := ParseTrustedKeys(wrongPrefix); err == nil {
		t.Fatal("mismatched keyId prefix accepted")
	}
	_ = oldPriv
}

func TestChannelAndManifestValidationAndTransitionGuards(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	hash := strings.Repeat("a", 64)
	idx := ChannelIndex{
		SchemaVersion: 1,
		Product:       "kanri",
		Channel:       "stable",
		Sequence:      10,
		GeneratedAt:   now.Add(-time.Hour),
		ExpiresAt:     now.Add(24 * time.Hour),
		LatestVersion: "1.4.0",
		Releases: []ChannelRelease{
			{
				Version:            "1.4.0",
				PublishedAt:        now.Add(-time.Hour),
				MinUpgradeFrom:     "1.2.0",
				MinRollbackVersion: "1.3.0",
				Targets: map[string]TargetRef{
					"linux-amd64": {ManifestPath: "../releases/v1.4.0/release-linux-amd64.json", SHA256: hash, Bytes: 512},
				},
			},
			{
				Version:     "1.3.0",
				PublishedAt: now.Add(-48 * time.Hour),
				Targets: map[string]TargetRef{
					"linux-amd64": {ManifestPath: "../releases/v1.3.0/release-linux-amd64.json", SHA256: hash, Bytes: 512},
				},
			},
		},
	}
	raw, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseAndValidateChannelIndex(raw, "stable", now, 10); err != nil {
		t.Fatalf("valid channel index rejected: %v", err)
	}

	// Anti-replay: sequence lower than recorded watermark must fail with ErrReplaySequence.
	if _, err := ParseAndValidateChannelIndex(raw, "stable", now, 11); err == nil {
		t.Fatal("replayed sequence accepted")
	} else if kind, _ := ClassifyError(err); kind != ErrReplaySequence {
		t.Fatalf("expected ErrReplaySequence, got %v", kind)
	}

	// Anti-freeze: expired channel index must fail with ErrExpiredFeed.
	if _, err := ParseAndValidateChannelIndex(raw, "stable", now.Add(48*time.Hour), 10); err == nil {
		t.Fatal("expired channel index accepted")
	} else if kind, _ := ClassifyError(err); kind != ErrExpiredFeed {
		t.Fatalf("expected ErrExpiredFeed, got %v", kind)
	}

	// Upgrade & rollback transition compatibility gates.
	if act, issue := EvaluateTransition("1.1.0", "", "1.4.0", "1.2.0"); act != ActionUpgrade || issue != CompatUpgradeBaseTooOld {
		t.Fatalf("expected upgrade base gate, got %v %v", act, issue)
	}
	if act, issue := EvaluateTransition("1.2.5", "", "1.4.0", "1.2.0"); act != ActionUpgrade || issue != CompatOK {
		t.Fatalf("expected allowed upgrade, got %v %v", act, issue)
	}
	if act, issue := EvaluateTransition("0.0.0-dev", "", "1.4.0", "1.2.0"); act != ActionUpgrade || issue != CompatOK {
		t.Fatalf("expected dev bootstrap upgrade allowed, got %v %v", act, issue)
	}
	if act, issue := EvaluateTransition("1.4.0", "1.3.0", "1.2.5", ""); act != ActionRollback || issue != CompatRollbackBlockedBySchema {
		t.Fatalf("expected schema rollback block, got %v %v", act, issue)
	}
	if act, issue := EvaluateTransition("1.4.0", "1.3.0", "1.3.0", ""); act != ActionRollback || issue != CompatOK {
		t.Fatalf("expected rollback to 1.3.0 allowed, got %v %v", act, issue)
	}

	// Path traversal in manifest must be rejected.
	manifest := ReleaseManifest{
		Format:    1,
		Product:   "kanri",
		Version:   "1.4.0",
		Channel:   "stable",
		Target:    TargetPlatform{OS: "linux", Arch: "amd64"},
		Archive:   ArchiveSpec{Path: "../evil.tar.gz", Format: "tar.gz", SHA256: hash, Bytes: 1024},
		Binaries:  []BinarySpec{{Command: "server", Profile: "serverfull", File: "kanri-linux-amd64", SHA256: hash, Bytes: 100}},
	}
	if err := ValidateReleaseManifest(manifest, "1.4.0", TargetPlatform{OS: "linux", Arch: "amd64"}); err == nil {
		t.Fatal("path traversal archive accepted")
	}
}
