package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/emit"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/validate"
)

type catalogFailure struct {
	error
	repair string
}

func (e *catalogFailure) Unwrap() error { return e.error }

func printFailure(w io.Writer, err error) {
	fmt.Fprintln(w, err)
	var failure *catalogFailure
	if errors.As(err, &failure) {
		fmt.Fprintln(w, failure.repair)
	}
}

func run(ctx context.Context, args []string) (result error) {
	if len(args) == 0 {
		return errors.New("usage: extcatalog generate|check|describe|config|openapi|template -root module-dir -profile name")
	}
	mode := args[0]
	inspect := mode == "config" || mode == "describe" || mode == "openapi"
	if mode != "generate" && mode != "check" && !inspect && mode != "template" {
		return fmt.Errorf("unknown command %q", mode)
	}
	flags := flag.NewFlagSet("extcatalog "+mode, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	rootArg := flags.String("root", ".", "consumer module root")
	moduleArg := flags.String("module", "", "expected module path")
	extensions := flags.String("extensions", "extensions", "module-relative extensions tree")
	profile := flags.String("profile", "", "catalog profile")
	targetOS := flags.String("goos", runtime.GOOS, "target GOOS")
	arch := flags.String("goarch", runtime.GOARCH, "target GOARCH")
	tags := flags.String("tags", "", "target build tags")
	reverse := flags.Bool("reverse", false, "reverse discovery enumeration")
	outPath := flags.String("out", "", "optional output file path (used by openapi)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	root, err := filepath.Abs(*rootArg)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	if *extensions == "." || !filepath.IsLocal(*extensions) {
		return errors.New("extensions must name a directory within the module")
	}
	if _, err = scan.DirectPath(root, *extensions); err != nil {
		return err
	}
	if *moduleArg != "" || mode == "template" {
		module, err := scan.Module(root)
		if err != nil {
			return err
		}
		if *moduleArg != "" && module != *moduleArg {
			return fmt.Errorf("module mismatch: go.mod declares %q", module)
		}
	}
	id := *profile
	if mode == "template" {
		id = ":assemble-template"
	} else if id == "" {
		return errors.New("missing -profile")
	} else if !inspect {
		defer func() {
			if result == nil {
				return
			}
			selection := fmt.Sprintf("-root %q -extensions %q -profile %q -goos %q -goarch %q", *rootArg, *extensions, id, *targetOS, *arch)
			if *tags != "" {
				selection += fmt.Sprintf(" -tags %q", *tags)
			}
			profilePath := filepath.Join(*rootArg, *extensions, "catalog", id, "profile.json")
			template := filepath.Join(*rootArg, *extensions, "assemble")
			result = &catalogFailure{result, fmt.Sprintf("profile: %s; live assembler template: %s (extcatalog template -root %q -extensions %q)\nregenerate: extcatalog generate %s\nverify: extcatalog check %s\nIn the backend checkout run the tool with go run ./tools/extcatalog.", profilePath, template, *rootArg, *extensions, selection, selection)}
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var cache string
	if !inspect {
		hash := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(*extensions)) + "/" + id))
		cache, err = scan.DirectPath(root, filepath.Join(".cache", "extcatalog", fmt.Sprintf("%x", hash[:12])))
		if err != nil {
			return err
		}
		unlock, err := emit.Lock(ctx, cache)
		if err != nil {
			return err
		}
		defer unlock()
	}
	if mode == "template" {
		dir, err := scan.DirectPath(root, filepath.Join(*extensions, "assemble"))
		if err != nil {
			return err
		}
		src := assemble.Template()
		entries, err := fs.ReadDir(src, ".")
		if err != nil {
			return err
		}
		files := map[string][]byte{}
		for _, entry := range entries {
			data, err := fs.ReadFile(src, entry.Name())
			if err != nil {
				return err
			}
			files[entry.Name()] = data
		}
		return emit.Template(dir, cache, files)
	}
	p, err := scan.ToolPlatforms()
	if err != nil {
		return err
	}
	if !p.Pairs[*targetOS+"/"+*arch] {
		return fmt.Errorf("unknown target %s/%s", *targetOS, *arch)
	}
	input, err := scan.Discover(root, *extensions, id, p, *reverse)
	if err != nil {
		return err
	}
	target := scan.Target{OS: *targetOS, Arch: *arch, Tags: strings.FieldsFunc(*tags, func(r rune) bool { return r == ',' || r == ' ' })}
	if len(input.Conditions) > 0 {
		target, err = target.WithToolTags()
		if err != nil {
			return err
		}
	}
	if mode == "openapi" {
		var dst io.Writer = os.Stdout
		if *outPath != "" {
			if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
				return err
			}
			f, err := os.Create(*outPath)
			if err != nil {
				return err
			}
			defer f.Close()
			dst = f
		}
		return writeOpenAPI(dst, root, input, target)
	}
	if inspect {
		return writeInventory(os.Stdout, input, target, mode)
	}
	expected, err := emit.Generate(input, p, target)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, *extensions, "catalog", id)
	if err = emit.Reconcile(dir, cache, id, expected.Files, mode == "check"); err != nil {
		return err
	}
	if mode == "check" && expected.Diagnostic != "" {
		return errors.New(expected.Diagnostic)
	}
	return nil
}

// Inspect the same selected declarations and signatures used to generate the
// target. Never start a profile or load its environment to describe its keys.
func writeInventory(w io.Writer, input scan.Inputs, target scan.Target, mode string) error {
	region := scan.Region{Active: map[string]bool{"": true}}
	for _, condition := range input.Conditions {
		region.Active[condition] = target.Allows(condition)
	}
	plan, err := validate.PlanFor(input, region)
	if err != nil {
		return err
	}
	if plan.Diagnostic != "" {
		return fmt.Errorf("profile %q: %s", input.Profile.ID, plan.Diagnostic)
	}
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if mode == "describe" {
		return encoder.Encode(plan.Manifests)
	}
	type entry struct {
		Owner   string   `json:"owner"`
		Package string   `json:"package"`
		Reader  string   `json:"reader"`
		Inputs  []string `json:"inputs"`
	}
	entries := []entry{}
	for _, id := range slices.Sorted(maps.Keys(plan.Units)) {
		u := plan.Units[id]
		keys := slices.Clone(u.Declaration.Config)
		if len(keys) == 0 {
			continue
		}
		slices.Sort(keys)
		reader := u.Declaration.Load
		if reader == "" {
			reader = u.Declaration.Register
		}
		entries = append(entries, entry{id, u.Import, reader, keys})
	}
	return encoder.Encode(entries)
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		printFailure(os.Stderr, err)
		os.Exit(1)
	}
}
