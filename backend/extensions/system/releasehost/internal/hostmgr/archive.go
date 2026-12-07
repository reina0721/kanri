package hostmgr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

// PersistedState is stored atomically at <UPDATE_ROOT_DIR>/state.json.
type PersistedState struct {
	Format             int                    `json:"format"`
	SupervisorHeartbeat time.Time             `json:"supervisorHeartbeat"`
	ActiveVersion      string                 `json:"activeVersion"`
	ActiveMinRollback  string                 `json:"activeMinRollback,omitempty"`
	PreviousVersion    string                 `json:"previousVersion,omitempty"`
	Phase              release.LifecyclePhase `json:"phase"`
	PendingVersion     string                 `json:"pendingVersion,omitempty"`
	PendingOperationID string                 `json:"pendingOperationId,omitempty"`
	LastTransitionAt   *time.Time             `json:"lastTransitionAt,omitempty"`
	LastRolledBackFrom string                 `json:"lastRolledBackFrom,omitempty"`
	LastFailureReason  string                 `json:"lastFailureReason,omitempty"`
}

const stateFormat = 1

func hostTarget() release.TargetPlatform {
	return release.TargetPlatform{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func manifestFilename(t release.TargetPlatform) string {
	return "release-" + t.Name() + ".json"
}

func readState(rootDir string) (PersistedState, error) {
	var st PersistedState
	data, err := os.ReadFile(filepath.Join(rootDir, "state.json"))
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil || st.Format != stateFormat {
		return PersistedState{}, errors.New("invalid state.json")
	}
	return st, nil
}

func writeAtomicJSON(dstPath string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dstPath)
}

func verifyInstalledGeneration(genDir string, expectedVersion string, trusted []release.PublicKey, verifyHashes bool) (release.ReleaseManifest, error) {
	tg := hostTarget()
	mName := manifestFilename(tg)
	mPath := filepath.Join(genDir, mName)
	rawJSON, err := os.ReadFile(mPath)
	if err != nil {
		return release.ReleaseManifest{}, err
	}
	rawSig, err := os.ReadFile(mPath + ".sig")
	if err != nil {
		return release.ReleaseManifest{}, err
	}
	if _, err := release.VerifyPayload(trusted, rawJSON, rawSig); err != nil {
		return release.ReleaseManifest{}, err
	}
	m, err := release.ParseAndValidateReleaseManifest(rawJSON, expectedVersion, tg)
	if err != nil {
		return release.ReleaseManifest{}, err
	}
	for _, b := range m.Binaries {
		binPath := filepath.Join(genDir, b.File)
		st, err := os.Lstat(binPath)
		if err != nil || !st.Mode().IsRegular() || st.Size() != b.Bytes {
			return release.ReleaseManifest{}, fmt.Errorf("binary %s missing or size mismatch", b.File)
		}
		if verifyHashes {
			gotHash, err := fileSHA256(binPath)
			if err != nil || gotHash != b.SHA256 {
				return release.ReleaseManifest{}, fmt.Errorf("binary %s SHA-256 mismatch", b.File)
			}
		}
	}
	return m, nil
}

func listCachedGenerations(rootDir string, trusted []release.PublicKey) []string {
	relRoot := filepath.Join(rootDir, "releases")
	entries, err := os.ReadDir(relRoot)
	if err != nil {
		return []string{}
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		ver := entry.Name()
		if _, err := release.ParseSemVer(ver); err != nil {
			continue
		}
		if len(trusted) > 0 {
			if _, err := verifyInstalledGeneration(filepath.Join(relRoot, ver), ver, trusted, false); err != nil {
				continue
			}
		}
		out = append(out, ver)
	}
	slices.SortFunc(out, func(a, b string) int {
		av, _ := release.ParseSemVer(a)
		bv, _ := release.ParseSemVer(b)
		return -release.CompareSemVer(av, bv)
	})
	if out == nil {
		return []string{}
	}
	return out
}

func unpackAndVerifyBundle(archivePath string, m release.ReleaseManifest, dstDir string) error {
	expected := make(map[string]release.BinarySpec, len(m.Binaries))
	for _, b := range m.Binaries {
		expected[b.File] = b
	}
	seen := make(map[string]bool, len(m.Binaries))

	switch m.Archive.Format {
	case "tar.gz":
		if err := extractTarGz(archivePath, dstDir, expected, seen); err != nil {
			return err
		}
	case "zip":
		if err := extractZip(archivePath, dstDir, expected, seen); err != nil {
			return err
		}
	default:
		return release.NewError(release.ErrInvalidContract, "unsupported bundle archive format")
	}

	if len(seen) != len(expected) {
		return release.NewError(release.ErrInvalidContract, "bundle omitted declared binaries")
	}
	return nil
}

func extractTarGz(archivePath, dstDir string, expected map[string]release.BinarySpec, seen map[string]bool) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return release.NewError(release.ErrInvalidContract, "corrupt gzip bundle")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return release.NewError(release.ErrInvalidContract, "corrupt tar stream")
		}
		if hdr.Typeflag != tar.TypeReg {
			return release.NewError(release.ErrInvalidContract, "non-regular entry in bundle archive")
		}
		if err := writeVerifiedBinaryEntry(dstDir, hdr.Name, tr, expected, seen); err != nil {
			return err
		}
	}
}

func extractZip(archivePath, dstDir string, expected map[string]release.BinarySpec, seen map[string]bool) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return release.NewError(release.ErrInvalidContract, "corrupt zip bundle")
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if !zf.Mode().IsRegular() {
			return release.NewError(release.ErrInvalidContract, "non-regular entry in zip bundle")
		}
		rc, err := zf.Open()
		if err != nil {
			return release.NewError(release.ErrInvalidContract, "failed opening zip entry")
		}
		err = writeVerifiedBinaryEntry(dstDir, zf.Name, rc, expected, seen)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func writeVerifiedBinaryEntry(dstDir, name string, r io.Reader, expected map[string]release.BinarySpec, seen map[string]bool) error {
	if !release.SafeFlatFilename(name) {
		return release.NewError(release.ErrInvalidContract, "unsafe archive entry filename")
	}
	spec, ok := expected[name]
	if !ok || seen[name] {
		return release.NewError(release.ErrInvalidContract, "unexpected or duplicate file in bundle archive")
	}
	dstPath := filepath.Join(dstDir, name)
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(r, spec.Bytes+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if err != nil || syncErr != nil || closeErr != nil {
		return release.NewError(release.ErrInvalidContract, "failed writing extracted binary")
	}
	if written != spec.Bytes || hex.EncodeToString(hasher.Sum(nil)) != spec.SHA256 {
		return release.NewError(release.ErrInvalidContract, "extracted binary size or SHA-256 mismatch")
	}
	seen[name] = true
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func pruneGenerations(rootDir string, keep int, active, previous string) {
	if keep < 1 {
		keep = 1
	}
	relRoot := filepath.Join(rootDir, "releases")
	entries, err := os.ReadDir(relRoot)
	if err != nil {
		return
	}
	var versions []string
	for _, entry := range entries {
		if entry.IsDir() {
			if _, err := release.ParseSemVer(entry.Name()); err == nil {
				versions = append(versions, entry.Name())
			}
		}
	}
	slices.SortFunc(versions, func(a, b string) int {
		av, _ := release.ParseSemVer(a)
		bv, _ := release.ParseSemVer(b)
		return -release.CompareSemVer(av, bv)
	})
	kept := 0
	for _, v := range versions {
		if v == active || v == previous {
			continue
		}
		if kept < keep {
			kept++
			continue
		}
		// Best-effort retention pruning: active and previous generations remain intact even if a locked directory cannot be unlinked yet.
		_ = os.RemoveAll(filepath.Join(relRoot, v))
	}
}
