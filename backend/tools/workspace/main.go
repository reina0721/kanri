// Command workspace prepares the checkout-local Go workspace.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

// Paths in go.work are relative to its location under backend/.cache.
// Pin the unpublished local development revisions for operations such as
// "go list -m all", which resolve the versioned edges of every workspace module.
const workspace = `go 1.27.4

use (
	..
	../kernel
	../contracts
)

replace (
	github.com/reina0721/kanri/backend/kernel v0.0.0 => ../kernel
	github.com/reina0721/kanri/backend/contracts v0.0.0 => ../contracts
)
`

func prepare(root string) error {
	for _, name := range []string{"go.mod", "kernel/go.mod", "contracts/go.mod"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			return fmt.Errorf("prepare workspace: %w", err)
		}
	}
	cache := filepath.Join(root, ".cache")
	if err := os.MkdirAll(cache, 0755); err != nil {
		return err
	}
	target := filepath.Join(cache, "go.work")
	// A Go process on Windows can briefly hold the workspace without delete
	// sharing. Only retry sharing violations, and leave other errors intact.
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := publishWorkspace(cache, target)
		var errno syscall.Errno
		if err == nil || runtime.GOOS != "windows" || !errors.As(err, &errno) || (errno != 32 && errno != 33 && errno != 5) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func publishWorkspace(cache, target string) error {
	old, err := os.ReadFile(target)
	missing := os.IsNotExist(err)
	if err == nil && bytes.Equal(old, []byte(workspace)) {
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	file, err := os.CreateTemp(cache, ".go.work-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.WriteString(workspace); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if missing {
		// Installing a complete first copy avoids replacing another starter's
		// identical file while Go has it open.
		if err := os.Link(file.Name(), target); err == nil {
			return nil
		}
		if current, err := os.ReadFile(target); err == nil && bytes.Equal(current, []byte(workspace)) {
			return nil
		}
	}
	return os.Rename(file.Name(), target)
}

func profiles(root string) ([]string, error) {
	directory := filepath.Join(root, "extensions", "catalog")
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unexpected symlink in %s: %s", directory, entry.Name())
		}
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no profiles in %s", directory)
	}
	return names, nil
}

func main() {
	if err := prepare("."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) == 1 {
		return
	}
	if os.Args[1] != "check" {
		fmt.Fprintln(os.Stderr, "usage: workspace [check [target flags]]")
		os.Exit(2)
	}
	workfile, err := filepath.Abs(filepath.Join(".cache", "go.work"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	goCmd := os.Getenv("GO")
	if goCmd == "" {
		goCmd = "go"
	}
	names, err := profiles(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, profile := range names {
		args := []string{"run", "./tools/extcatalog", "check", "-profile", profile}
		args = append(args, os.Args[2:]...)
		cmd := exec.Command(goCmd, args...)
		cmd.Env = append(os.Environ(), "GOWORK="+workfile, "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
