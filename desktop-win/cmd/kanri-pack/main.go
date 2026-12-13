// Command kanri-pack builds, optionally Authenticode-signs, packages, and generates
// SHA256SUMS + Update Feed v1 metadata for the Kanri Windows Desktop Sync Client.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	version := flag.String("version", "0.1.0", "Release version")
	channel := flag.String("channel", "stable", "Release channel (stable|preview)")
	arch := flag.String("arch", "amd64", "Target Windows arch (amd64|arm64)")
	outDir := flag.String("out", "dist", "Output directory")
	skipFrontend := flag.Bool("skip-frontend", false, "Skip React UI build")
	flag.Parse()

	if err := run(*version, *channel, *arch, *outDir, *skipFrontend); err != nil {
		fmt.Fprintf(os.Stderr, "kanri-pack: %v\n", err)
		os.Exit(1)
	}
}

func run(version, channel, arch, outDir string, skipFrontend bool) error {
	if !skipFrontend {
		cmd := exec.Command("pnpm", "--dir", "frontend", "run", "build")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("frontend build: %w", err)
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	desktopExe := filepath.Join(outDir, "kanri-desktop.exe")
	syncdExe := filepath.Join(outDir, "kanri-syncd.exe")
	if err := buildGo(arch, "-s -w -H=windowsgui", desktopExe, "./cmd/kanri-desktop"); err != nil {
		return err
	}
	if err := buildGo(arch, "-s -w", syncdExe, "./cmd/kanri-syncd"); err != nil {
		return err
	}

	zipName := fmt.Sprintf("kanri-desktop-windows-%s-%s.zip", arch, version)
	zipPath := filepath.Join(outDir, zipName)
	if err := packZip(zipPath, []string{desktopExe, syncdExe}); err != nil {
		return err
	}
	zipHash, zipSize, err := hashFile(zipPath)
	if err != nil {
		return err
	}
	sums := fmt.Sprintf("%s  %s\n", zipHash, zipName)
	if err := os.WriteFile(filepath.Join(outDir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		return err
	}
	feed := map[string]any{
		"schema":      1,
		"channel":     channel,
		"version":     version,
		"publishedAt": time.Now().UTC().Format(time.RFC3339),
		"artifacts": []map[string]any{
			{
				"os":     "windows",
				"arch":   arch,
				"file":   zipName,
				"sha256": zipHash,
				"size":   zipSize,
			},
		},
	}
	rawFeed, _ := json.MarshalIndent(feed, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, fmt.Sprintf("desktop-update-feed-%s.json", channel)), rawFeed, 0o644); err != nil {
		return err
	}
	fmt.Printf("Packaged %s (%d bytes, sha256=%s)\n", zipPath, zipSize, zipHash)
	return nil
}

func buildGo(arch, ldflags, output, pkg string) error {
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", output, pkg)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=windows", "GOARCH="+arch)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func packZip(dst string, files []string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	for _, src := range files {
		if err := addFileToZip(zw, src); err != nil {
			_ = zw.Close()
			return err
		}
	}
	return zw.Close()
}

func addFileToZip(zw *zip.Writer, src string) error {
	r, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	w, err := zw.Create(filepath.Base(src))
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return err
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
