package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

type feedOptions struct {
	Dir                string
	Version            string
	Channel            string
	MinUpgradeFrom     string
	MinRollbackVersion string
	SigningKeyEnv      string
	ExpiresIn          time.Duration
	Now                time.Time
}

func generateSigningKeyPair() error {
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		return err
	}
	seed := base64.StdEncoding.EncodeToString(priv.Seed())
	out := struct {
		KeyID            string `json:"keyId"`
		TrustedPublicKey string `json:"trustedPublicKey"`
		SigningSeed      string `json:"signingSeed"`
	}{
		KeyID:            pub.ID,
		TrustedPublicKey: release.FormatPublicKey(pub.Key),
		SigningSeed:      seed,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func loadSigningKeys(raw string) ([]ed25519.PrivateKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("signing key is required when publishing an update feed")
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == ' ' })
	keys := make([]ed25519.PrivateKey, 0, len(parts))
	for _, p := range parts {
		k, err := release.ParsePrivateKey(p)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func commandRole(cmd string) string {
	switch cmd {
	case "server", "realtime-gateway", "async-worker":
		return "daemon"
	case "system-updater":
		return "supervisor"
	default:
		return "oneshot"
	}
}

func publishFeed(distDir string, ts []target, opts feedOptions, keys []ed25519.PrivateKey) error {
	sv, err := release.ParseSemVer(opts.Version)
	if err != nil {
		return fmt.Errorf("invalid release version: %w", err)
	}
	canonVer := sv.CoreString()
	if !release.ValidChannelName(opts.Channel) {
		return errors.New("invalid channel name")
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Second)
	}
	expiresIn := opts.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 180 * 24 * time.Hour
	}

	relDir := filepath.Join(opts.Dir, "releases", "v"+canonVer)
	chDir := filepath.Join(opts.Dir, "channels")
	if err := os.MkdirAll(relDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(chDir, 0755); err != nil {
		return err
	}

	targetRefs := make(map[string]release.TargetRef, len(ts))
	var revision string

	for _, tg := range ts {
		localManifest, err := readManifestFrom(distDir, tg)
		if err != nil {
			return err
		}
		if revision == "" {
			revision = localManifest.Source.Revision
		}
		bundleName := "bundle-" + tg.name() + ".tar.gz"
		bundlePath := filepath.Join(relDir, bundleName)
		if err := packTarGz(distDir, localManifest.Binaries, bundlePath); err != nil {
			return err
		}
		bundleHash, err := digest(bundlePath)
		if err != nil {
			return err
		}
		bundleStat, err := os.Stat(bundlePath)
		if err != nil {
			return err
		}

		specs := make([]release.BinarySpec, 0, len(localManifest.Binaries))
		for _, bin := range localManifest.Binaries {
			specs = append(specs, release.BinarySpec{
				Command:   bin.Command,
				Profile:   bin.Profile,
				File:      bin.File,
				Role:      commandRole(bin.Command),
				SHA256:    bin.SHA256,
				Bytes:     bin.Bytes,
				GoVersion: bin.GoVersion,
			})
		}

		rm := release.ReleaseManifest{
			Format:             release.BundleManifestFormat,
			Product:            release.ProductName,
			Version:            canonVer,
			Channel:            opts.Channel,
			PublishedAt:        now,
			MinUpgradeFrom:     opts.MinUpgradeFrom,
			MinRollbackVersion: opts.MinRollbackVersion,
			Target:             release.TargetPlatform{OS: tg.OS, Arch: tg.Arch},
			SourceRevision:     localManifest.Source.Revision,
			Archive: release.ArchiveSpec{
				Path:   bundleName,
				Format: "tar.gz",
				SHA256: bundleHash,
				Bytes:  bundleStat.Size(),
			},
			Binaries: specs,
		}
		if err := release.ValidateReleaseManifest(rm, canonVer, rm.Target); err != nil {
			return err
		}
		manifestFile := "release-" + tg.name() + ".json"
		manifestPath := filepath.Join(relDir, manifestFile)
		manifestBytes, err := marshalCanonicalJSON(rm)
		if err != nil {
			return err
		}
		sigBytes, err := release.SignPayloadSet(keys, manifestBytes)
		if err != nil {
			return err
		}
		if err := os.WriteFile(manifestPath, manifestBytes, 0644); err != nil {
			return err
		}
		if err := os.WriteFile(manifestPath+".sig", sigBytes, 0644); err != nil {
			return err
		}
		sum := sha256Hex(manifestBytes)
		targetRefs[tg.name()] = release.TargetRef{
			ManifestPath: "../releases/v" + canonVer + "/" + manifestFile,
			SHA256:       sum,
			Bytes:        int64(len(manifestBytes)),
		}
	}

	chPath := filepath.Join(chDir, opts.Channel+".json")
	var idx release.ChannelIndex
	if existing, err := os.ReadFile(chPath); err == nil {
		if err := json.Unmarshal(existing, &idx); err != nil {
			return fmt.Errorf("existing channel index: %w", err)
		}
	}
	idx.SchemaVersion = release.FeedSchemaVersion
	idx.Product = release.ProductName
	idx.Channel = opts.Channel
	idx.Sequence++
	idx.GeneratedAt = now
	idx.ExpiresAt = now.Add(expiresIn)

	entry := release.ChannelRelease{
		Version:            canonVer,
		PublishedAt:        now,
		MinUpgradeFrom:     opts.MinUpgradeFrom,
		MinRollbackVersion: opts.MinRollbackVersion,
		Targets:            targetRefs,
	}
	replaced := false
	for i := range idx.Releases {
		existingSV, err := release.ParseSemVer(idx.Releases[i].Version)
		if err == nil && release.CompareSemVer(existingSV, sv) == 0 {
			idx.Releases[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		idx.Releases = append(idx.Releases, entry)
	}
	slices.SortFunc(idx.Releases, func(a, b release.ChannelRelease) int {
		av, _ := release.ParseSemVer(a.Version)
		bv, _ := release.ParseSemVer(b.Version)
		return -release.CompareSemVer(av, bv)
	})
	idx.LatestVersion = idx.Releases[0].Version

	if err := release.ValidateChannelIndex(idx, opts.Channel, now, idx.Sequence); err != nil {
		return err
	}
	chBytes, err := marshalCanonicalJSON(idx)
	if err != nil {
		return err
	}
	chSig, err := release.SignPayloadSet(keys, chBytes)
	if err != nil {
		return err
	}
	if err := os.WriteFile(chPath, chBytes, 0644); err != nil {
		return err
	}
	return os.WriteFile(chPath+".sig", chSig, 0644)
}

func packTarGz(distDir string, binaries []artifact, dstPath string) error {
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		out.Close()
		return err
	}
	tw := tar.NewWriter(gz)
	for _, b := range binaries {
		srcPath := filepath.Join(distDir, b.File)
		f, err := os.Open(srcPath)
		if err != nil {
			tw.Close()
			gz.Close()
			out.Close()
			return err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			tw.Close()
			gz.Close()
			out.Close()
			return err
		}
		hdr := &tar.Header{
			Name:    b.File,
			Mode:    0755,
			Size:    st.Size(),
			ModTime: time.Unix(0, 0).UTC(),
			Format:  tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			f.Close()
			tw.Close()
			gz.Close()
			out.Close()
			return err
		}
		if _, err := io.Copy(tw, f); err != nil {
			f.Close()
			tw.Close()
			gz.Close()
			out.Close()
			return err
		}
		f.Close()
	}
	if err := tw.Close(); err != nil {
		gz.Close()
		out.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func marshalCanonicalJSON(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
