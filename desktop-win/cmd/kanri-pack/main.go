// Command kanri-pack builds, embeds Windows PE resources (icon/version/manifest),
// optionally Authenticode-signs, packages portable ZIP + modern NSIS Setup .exe + optional WiX MSI,
// and generates SHA256SUMS + signed Update Feed v1 metadata for the Kanri Windows Desktop Sync Client.
package main

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/winresgen"
)

type packConfig struct {
	version          string
	channel          string
	arch             string
	outDir           string
	downloadBaseURL  string
	signingKeyEnv    string
	updatePubKey     string
	skipFrontend     bool
	requireInstaller bool
}

type feedArtifact struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Kind      string `json:"kind"`
	File      string `json:"file"`
	URL       string `json:"url,omitempty"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
}

func main() {
	var cfg packConfig
	flag.StringVar(&cfg.version, "version", "0.1.0-rc.19", "Release version (e.g. 0.1.0-rc.19)")
	flag.StringVar(&cfg.channel, "channel", "stable", "Release channel (stable|preview)")
	flag.StringVar(&cfg.arch, "arch", "amd64", "Target Windows arch (amd64|arm64)")
	flag.StringVar(&cfg.outDir, "out", "dist", "Output directory")
	flag.StringVar(&cfg.downloadBaseURL, "download-base-url", "", "Public base URL for release artifacts in update feed")
	flag.StringVar(&cfg.signingKeyEnv, "signing-key-env", "KANRI_DESKTOP_UPDATE_PRIVKEY", "Env var holding base64 Ed25519 private key for feed signatures")
	flag.StringVar(&cfg.updatePubKey, "update-pub-key", "", "Optional base64 Ed25519 public key embedded into kanri-desktop.exe")
	flag.BoolVar(&cfg.skipFrontend, "skip-frontend", false, "Skip React UI build")
	flag.BoolVar(&cfg.requireInstaller, "require-installer", false, "Fail if NSIS makensis is unavailable")
	flag.Parse()

	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "kanri-pack: %v\n", err)
		os.Exit(1)
	}
}

func run(cfg packConfig) error {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(cfg.version), "v")
	if cleanVer == "" {
		cleanVer = "0.1.0"
	}

	if !cfg.skipFrontend {
		cmd := exec.Command("pnpm", "--dir", "../frontend", "run", "build:desktop")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("frontend build: %w", err)
		}
	}

	absOut, err := filepath.Abs(cfg.outDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return err
	}

	// 1. Generate multi-resolution kanri.ico + Windows PE resource .syso files
	icoPath := filepath.Join(absOut, "kanri.ico")
	if err := winresgen.WriteICO(icoPath); err != nil {
		return fmt.Errorf("generate kanri.ico: %w", err)
	}

	desktopSyso := filepath.Join("cmd", "kanri-desktop", fmt.Sprintf("rsrc_windows_%s.syso", cfg.arch))
	syncdSyso := filepath.Join("cmd", "kanri-syncd", fmt.Sprintf("rsrc_windows_%s.syso", cfg.arch))
	if err := winresgen.WriteSyso(winresgen.SysoOptions{
		OutputPath:       desktopSyso,
		Arch:             cfg.arch,
		Version:          cleanVer,
		FileDescription:  "Kanri Desktop — Enterprise Knowledge Base Sync Client",
		ProductName:      "Kanri Desktop",
		InternalName:     "kanri-desktop",
		OriginalFilename: "kanri-desktop.exe",
		IncludeIcon:      true,
	}); err != nil {
		return fmt.Errorf("generate desktop syso: %w", err)
	}
	defer func() { _ = os.Remove(desktopSyso) }()

	if err := winresgen.WriteSyso(winresgen.SysoOptions{
		OutputPath:       syncdSyso,
		Arch:             cfg.arch,
		Version:          cleanVer,
		FileDescription:  "Kanri Desktop Background Sync Service",
		ProductName:      "Kanri Desktop",
		InternalName:     "kanri-syncd",
		OriginalFilename: "kanri-syncd.exe",
		IncludeIcon:      true,
	}); err != nil {
		return fmt.Errorf("generate syncd syso: %w", err)
	}
	defer func() { _ = os.Remove(syncdSyso) }()

	// 2. Build kanri-desktop.exe (GUI) and kanri-syncd.exe (service daemon) with embedded version
	verFlag := fmt.Sprintf("-X github.com/reina0721/kanri/desktop-win/internal/engine.AppVersion=%s", cleanVer)
	desktopLdflags := "-s -w -H=windowsgui " + verFlag
	if strings.TrimSpace(cfg.updatePubKey) != "" {
		desktopLdflags += fmt.Sprintf(" -X main.updatePubKeyBase64=%s", strings.TrimSpace(cfg.updatePubKey))
	}
	syncdLdflags := "-s -w " + verFlag

	desktopExe := filepath.Join(absOut, "kanri-desktop.exe")
	syncdExe := filepath.Join(absOut, "kanri-syncd.exe")
	if err := buildGo(cfg.arch, desktopLdflags, desktopExe, "./cmd/kanri-desktop"); err != nil {
		return fmt.Errorf("build kanri-desktop: %w", err)
	}
	if err := buildGo(cfg.arch, syncdLdflags, syncdExe, "./cmd/kanri-syncd"); err != nil {
		return fmt.Errorf("build kanri-syncd: %w", err)
	}

	maybeAuthenticodeSign(desktopExe)
	maybeAuthenticodeSign(syncdExe)

	privKey := loadSigningKey(cfg.signingKeyEnv)
	var sumLines []string
	var artifacts []feedArtifact

	addArtifact := func(kind, filename, fullPath string) error {
		hashHex, rawHash, size, hErr := hashFile(fullPath)
		if hErr != nil {
			return hErr
		}
		sumLines = append(sumLines, fmt.Sprintf("%s  %s", hashHex, filename))
		var sigB64 string
		if len(privKey) == ed25519.PrivateKeySize {
			sigB64 = base64.StdEncoding.EncodeToString(ed25519.Sign(privKey, rawHash))
		}
		artURL := ""
		if base := strings.TrimRight(strings.TrimSpace(cfg.downloadBaseURL), "/"); base != "" {
			artURL = base + "/" + filename
		}
		artifacts = append(artifacts, feedArtifact{
			OS:        "windows",
			Arch:      cfg.arch,
			Kind:      kind,
			File:      filename,
			URL:       artURL,
			SHA256:    hashHex,
			Signature: sigB64,
			SizeBytes: size,
		})
		fmt.Printf("Packaged [%s] %s (%d bytes, sha256=%s)\n", kind, fullPath, size, hashHex)
		return nil
	}

	// 3. Build modern one-click NSIS Installer (.exe) if makensis is installed
	nsisBin := findMakensis()
	if nsisBin != "" {
		setupName := fmt.Sprintf("KanriDesktop-Setup-%s-%s.exe", cleanVer, cfg.arch)
		setupPath := filepath.Join(absOut, setupName)
		nsiScript, err := filepath.Abs(filepath.Join("packaging", "nsis", "installer.nsi"))
		if err != nil {
			return err
		}
		cmd := exec.Command(nsisBin,
			"/V2",
			"/DPRODUCT_VERSION="+cleanVer,
			"/DPRODUCT_ARCH="+cfg.arch,
			"/DDIST_DIR="+absOut,
			"/DOUT_FILE="+setupPath,
			nsiScript,
		)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("makensis failed: %w", err)
		}
		maybeAuthenticodeSign(setupPath)
		if err := addArtifact("installer", setupName, setupPath); err != nil {
			return err
		}
	} else if cfg.requireInstaller {
		return fmt.Errorf("makensis not found in PATH or standard NSIS install directories (required by -require-installer)")
	} else {
		fmt.Println("kanri-pack: makensis not found; skipping NSIS Setup .exe (install NSIS 3.x to build one-click installer)")
	}

	// 4. Build Enterprise WiX v4 MSI if wix CLI is installed
	if wixBin, err := exec.LookPath("wix"); err == nil && wixBin != "" {
		msiVer := numericMSIVersion(cleanVer)
		msiName := fmt.Sprintf("KanriDesktop-%s-%s.msi", cleanVer, cfg.arch)
		msiPath := filepath.Join(absOut, msiName)
		wxsPath, _ := filepath.Abs(filepath.Join("packaging", "wix", "KanriDesktop.wxs"))
		cmd := exec.Command(wixBin, "build",
			"-d", "ProductVersion="+msiVer,
			"-d", "DistDir="+absOut,
			"-o", msiPath,
			wxsPath,
		)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Printf("kanri-pack: warning: wix build failed (%v); continuing without MSI\n", err)
		} else {
			maybeAuthenticodeSign(msiPath)
			if err := addArtifact("msi", msiName, msiPath); err != nil {
				return err
			}
		}
	}

	// 5. Build Portable ZIP Archive
	zipName := fmt.Sprintf("kanri-desktop-windows-%s-%s.zip", cfg.arch, cleanVer)
	zipPath := filepath.Join(absOut, zipName)
	if err := packZip(zipPath, []string{desktopExe, syncdExe}); err != nil {
		return err
	}
	if err := addArtifact("portable", zipName, zipPath); err != nil {
		return err
	}

	// 6. Write SHA256SUMS and Update Feed JSON
	if err := os.WriteFile(filepath.Join(absOut, "SHA256SUMS"), []byte(strings.Join(sumLines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	feed := map[string]any{
		"schema":      1,
		"channel":     cfg.channel,
		"version":     cleanVer,
		"publishedAt": time.Now().UTC().Format(time.RFC3339),
		"artifacts":   artifacts,
	}
	rawFeed, _ := json.MarshalIndent(feed, "", "  ")
	feedPath := filepath.Join(absOut, fmt.Sprintf("desktop-update-feed-%s.json", cfg.channel))
	if err := os.WriteFile(feedPath, rawFeed, 0o644); err != nil {
		return err
	}
	fmt.Printf("Generated update feed: %s\n", feedPath)
	return nil
}

func findMakensis() string {
	if p, err := exec.LookPath("makensis"); err == nil && p != "" {
		return p
	}
	candidates := []string{
		`C:\Program Files (x86)\NSIS\makensis.exe`,
		`C:\Program Files\NSIS\makensis.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func maybeAuthenticodeSign(target string) {
	pfx := strings.TrimSpace(os.Getenv("KANRI_WIN_CERT_PFX"))
	thumb := strings.TrimSpace(os.Getenv("KANRI_WIN_CERT_THUMBPRINT"))
	if pfx == "" && thumb == "" {
		return
	}
	signtool, err := exec.LookPath("signtool")
	if err != nil {
		fmt.Println("kanri-pack: signing env configured but signtool.exe not found in PATH")
		return
	}
	tsURL := strings.TrimSpace(os.Getenv("KANRI_WIN_TIMESTAMP_URL"))
	if tsURL == "" {
		tsURL = "http://timestamp.digicert.com"
	}
	args := []string{"sign", "/fd", "SHA256", "/tr", tsURL, "/td", "SHA256"}
	if pfx != "" {
		args = append(args, "/f", pfx)
		if pass := os.Getenv("KANRI_WIN_CERT_PASSWORD"); pass != "" {
			args = append(args, "/p", pass)
		}
	} else {
		args = append(args, "/sha1", thumb)
	}
	args = append(args, target)
	cmd := exec.Command(signtool, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Printf("kanri-pack: warning: signtool failed on %s: %v\n", target, err)
	}
}

func loadSigningKey(envName string) ed25519.PrivateKey {
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil
	}
	if len(b) == ed25519.SeedSize {
		return ed25519.NewKeyFromSeed(b)
	}
	if len(b) == ed25519.PrivateKeySize {
		return ed25519.PrivateKey(b)
	}
	return nil
}

func numericMSIVersion(ver string) string {
	s := strings.TrimPrefix(strings.TrimSpace(ver), "v")
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	return strings.Join(parts[:3], ".")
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

func hashFile(path string) (string, []byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", nil, 0, err
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum), sum, n, nil
}
