// Command testgate runs layered, SPI-graph-driven auto, or full uncached tests,
// enforces orthogonal timeout/signal/exit accounting, and rejects unexpected skips.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/reina0721/kanri/backend/tools/internal/spigraph"
)

type event struct {
	Action  string
	Package string
	Test    string  `json:",omitempty"`
	Elapsed float64 `json:",omitempty"`
}

type testID struct{ pkg, test string }

func verify(input io.Reader, output io.Writer) error {
	return verifyMode(input, output, false)
}

func verifyMode(input io.Reader, output io.Writer, allowShortSkips bool) error {
	return verifyModeWithMongoPolicy(input, output, allowShortSkips, false)
}

func verifyModeWithMongoPolicy(input io.Reader, output io.Writer, allowShortSkips, allowMongoSkips bool) error {
	decoder, encoder := json.NewDecoder(input), json.NewEncoder(output)
	active := map[testID]int{}
	emptyPackages := map[string]bool{}
	mongoSkipped := map[testID]bool{}
	packages, tests, passed := 0, 0, 0
	var failures []error
	for {
		var line struct {
			event
			Output string
		}
		if err := decoder.Decode(&line); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("invalid Go test event: %w", err)
		}
		ev := line.event
		key := testID{ev.Package, ev.Test}
		switch ev.Action {
		case "output":
			// Go reports packages without test files with a package-level skip.
			// Only accept the go tool's package-specific summary.
			if ev.Test == "" && line.Output == "?   \t"+ev.Package+"\t[no test files]\n" {
				emptyPackages[ev.Package] = true
			}
			if allowMongoSkips && (strings.Contains(line.Output, "KANRI_TEST_MONGODB_URI") ||
				strings.Contains(line.Output, "skipping MongoDB-backed test") ||
				strings.Contains(line.Output, "requires a dedicated test MongoDB") ||
				strings.Contains(line.Output, "KANRI_TEST_POSTGRES_DSN") ||
				strings.Contains(line.Output, "requires a dedicated test PostgreSQL")) {
				mongoSkipped[key] = true
			}
		case "start", "run":
			active[key]++
		case "pass", "fail", "skip":
			active[key]--
			if active[key] == 0 {
				delete(active, key)
			}
			if ev.Test == "" {
				packages++
			} else {
				tests++
				if ev.Action == "pass" {
					passed++
				}
			}
			if err := encoder.Encode(ev); err != nil {
				return err
			}
			emptyPackage := ev.Test == "" && emptyPackages[ev.Package]
			if ev.Test == "" {
				delete(emptyPackages, ev.Package)
			}
			allowedMongoSkip := allowMongoSkips && mongoSkipped[key]
			delete(mongoSkipped, key)
			if ev.Action == "fail" || (ev.Action == "skip" && !allowShortSkips && !emptyPackage && !allowedMongoSkip) {
				failures = append(failures, fmt.Errorf("%s %s %s", ev.Action, ev.Package, ev.Test))
			}
		}
	}
	if len(active) > 0 || packages == 0 || tests == 0 || ((allowShortSkips || allowMongoSkips) && passed == 0) {
		failures = append(failures, fmt.Errorf("incomplete test run: %d open items, %d package and %d test results", len(active), packages, tests))
	}
	return errors.Join(failures...)
}

type runOptions struct {
	tier          string
	race          bool
	pkgs          []string
	runRegex      string
	leaves        []string
	changed       []string
	gitBase       string
	planOnly      bool
	withRemoval   bool
	withMongo     bool
	moduleTimeout time.Duration
}

func goExecutable() string {
	if goCmd := os.Getenv("GO"); goCmd != "" {
		return goCmd
	}
	return "go"
}

func runModule(ctx context.Context, root, evidence, module, name string, opts runOptions, short bool, pkgs []string) error {
	events, err := os.Create(filepath.Join(evidence, name+".jsonl"))
	if err != nil {
		return err
	}
	defer events.Close()
	goCmd := goExecutable()
	args := []string{"test", "-count=1", "-json"}
	if opts.race {
		args = append(args, "-race")
	}
	if short {
		args = append(args, "-short")
	}
	if opts.runRegex != "" {
		args = append(args, "-run", opts.runRegex)
	}
	if len(pkgs) > 0 {
		args = append(args, pkgs...)
	} else if opts.race && module == "." {
		args = append(args, "./extensions/...", "./tests/compat/...")
	} else {
		if module == "." && !short {
			args = append(args, "-timeout=30m")
		}
		args = append(args, "./...")
	}

	var timedOut, interrupted atomic.Bool
	runCtx := ctx
	var cancel context.CancelFunc = func() {}
	if opts.moduleTimeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, opts.moduleTimeout)
	}
	defer cancel()

	cmd := exec.Command(goCmd, args...)
	cmd.Dir = filepath.Join(root, module)
	sqliteOnly := os.Getenv("KANRI_TEST_MONGODB_URI") == "" && !opts.withMongo
	if sqliteOnly {
		cmd.Env = append(os.Environ(), "KANRI_ALLOW_SQLITE_ONLY=1")
	}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}

	doneWatch := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				timedOut.Store(true)
			} else if ctx.Err() != nil {
				interrupted.Store(true)
			}
			terminateProcessTree(cmd.Process)
		case <-doneWatch:
		}
	}()

	gate := verifyModeWithMongoPolicy(stdout, events, short, sqliteOnly)
	if gate != nil {
		_, _ = io.Copy(io.Discard, stdout) // Drain remaining pipe output so child can exit cleanly.
	}
	waitErr := cmd.Wait()
	close(doneWatch)

	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}
	outcome := SubprocessOutcome{
		TimedOut:    timedOut.Load(),
		Interrupted: interrupted.Load(),
		ExitCode:    exitCode,
		WaitErr:     waitErr,
	}
	var procErr error
	if outcome.Failed() {
		procErr = fmt.Errorf("subprocess %s failed (%s)", name, outcome.FormatFacts())
	}
	return errors.Join(gate, procErr)
}

func runExtcatalog(root string, args ...string) error {
	cmdArgs := append([]string{"run", "./tools/extcatalog"}, args...)
	cmd := exec.Command(goExecutable(), cmdArgs...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return fmt.Errorf("extcatalog %s: %w\n%s", strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("extcatalog %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

func runL3(ctx context.Context, root, evidence string, opts runOptions) error {
	if os.Getenv("KANRI_TEST_MONGODB_URI") == "" {
		fmt.Println("Running L3 verification in zero-Docker pure-Go SQLite mode (KANRI_TEST_MONGODB_URI unset; MongoDB-driver-specific tests will skip explicitly).")
	}
	var failures []error
	for _, m := range []struct{ dir, name string }{{"kernel", "kernel"}, {"contracts", "contracts"}, {".", "product"}} {
		if err := runModule(ctx, root, evidence, m.dir, m.name, opts, false, nil); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", m.name, err))
		}
	}
	return errors.Join(failures...)
}

func collectAutoInputs(root string, opts runOptions) ([]string, error) {
	var paths []string
	for _, leaf := range opts.leaves {
		if normalized := spigraph.NormalizeLeafFlag(leaf); normalized != "" {
			paths = append(paths, normalized+"/extension.json")
		}
	}
	paths = append(paths, opts.changed...)
	if len(paths) > 0 {
		return paths, nil
	}
	return spigraph.GitChangedFiles(root, opts.gitBase)
}

func writePlanJSON(w io.Writer, plan spigraph.ImpactPlan) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(plan)
}

func newEvidenceDir(root, tier string) (string, error) {
	dir := filepath.Join(root, ".cache", "architecture-evidence", "ci")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return os.MkdirTemp(dir, "run-"+tier+"-")
}

func runAuto(ctx context.Context, root string, opts runOptions) error {
	inputs, err := collectAutoInputs(root, opts)
	if err != nil {
		return err
	}
	top, err := spigraph.LoadTopology(root)
	if err != nil {
		return err
	}
	plan := top.Analyze(inputs)

	if opts.planOnly {
		return writePlanJSON(os.Stdout, plan)
	}
	if plan.Class == spigraph.ImpactNone {
		fmt.Println("Impact class: none (no backend code/manifest inputs changed)")
		return nil
	}

	evidence, err := newEvidenceDir(root, "auto")
	if err != nil {
		return err
	}
	if planFile, openErr := os.Create(filepath.Join(evidence, "impact-plan.json")); openErr == nil {
		_ = writePlanJSON(planFile, plan) // Best-effort diagnostic artifact write.
		_ = planFile.Close()              // File holds only non-authoritative diagnostic JSON.
	}
	fmt.Printf("Impact class: %s (leaves=%v downstream=%v profiles=%v)\n",
		plan.Class, plan.ChangedLeaves, plan.DownstreamLeaves, plan.AffectedProfiles)
	fmt.Println("Test result files:", evidence)

	if plan.Class == spigraph.ImpactBaseL3 {
		fmt.Printf("Escalating to full L3 release gate: %s\n", strings.Join(plan.Reasons, "; "))
		return runL3(ctx, root, evidence, opts)
	}
	if opts.withMongo && os.Getenv("KANRI_TEST_MONGODB_URI") == "" {
		return errors.New("auto tier with -with-mongo requires KANRI_TEST_MONGODB_URI to be set (silent skips are forbidden)")
	}

	var failures []error
	for _, profile := range plan.AffectedProfiles {
		if err := runExtcatalog(root, "check", "-profile", profile); err != nil {
			failures = append(failures, err)
		}
	}
	if plan.NeedOpenAPICheck && slices.Contains(plan.AffectedProfiles, "serverfull") {
		if err := runExtcatalog(root, "openapi", "-profile", "serverfull"); err != nil {
			failures = append(failures, err)
		}
	}

	archOpts := opts
	archOpts.runRegex = ""
	archOpts.race = false
	if err := runModule(ctx, root, evidence, ".", "auto-arch-l1", archOpts, true, []string{"./tests/arch"}); err != nil {
		failures = append(failures, fmt.Errorf("auto-arch-l1: %w", err))
	}

	if len(plan.UnitTestPkgs) > 0 {
		unitOpts := opts
		unitOpts.runRegex = ""
		if err := runModule(ctx, root, evidence, ".", "auto-units", unitOpts, !opts.withMongo, plan.UnitTestPkgs); err != nil {
			failures = append(failures, fmt.Errorf("auto-units: %w", err))
		}
	}

	if plan.CompatStaticRun != "" {
		compatOpts := opts
		compatOpts.runRegex = plan.CompatStaticRun
		if err := runModule(ctx, root, evidence, ".", "auto-compat-static", compatOpts, false, []string{"./tests/compat"}); err != nil {
			failures = append(failures, fmt.Errorf("auto-compat-static: %w", err))
		}
	}

	if opts.withMongo && plan.CompatMongoRun != "" {
		mongoOpts := opts
		mongoOpts.runRegex = plan.CompatMongoRun
		if err := runModule(ctx, root, evidence, ".", "auto-compat-mongo", mongoOpts, false, []string{"./tests/compat"}); err != nil {
			failures = append(failures, fmt.Errorf("auto-compat-mongo: %w", err))
		}
	}

	if opts.withRemoval && len(plan.RemovalLeafNames) > 0 {
		removalOpts := opts
		removalOpts.race = false
		removalOpts.runRegex = "^TestDomainExpressionPhysicalRemoval/(" + strings.Join(plan.RemovalLeafNames, "|") + ")$"
		if err := runModule(ctx, root, evidence, ".", "auto-removal", removalOpts, false, []string{"./tests/arch"}); err != nil {
			failures = append(failures, fmt.Errorf("auto-removal: %w", err))
		}
	}

	return errors.Join(failures...)
}

func run(ctx context.Context, opts runOptions) error {
	switch opts.tier {
	case "l1", "l2", "l3", "auto":
	default:
		return fmt.Errorf("unknown testgate tier %q (want l1, l2, l3, or auto)", opts.tier)
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if opts.tier == "auto" {
		return runAuto(ctx, root, opts)
	}
	evidence, err := newEvidenceDir(root, opts.tier)
	if err != nil {
		return err
	}
	fmt.Println("Test result files:", evidence)
	var failures []error
	switch opts.tier {
	case "l1":
		targets := opts.pkgs
		if len(targets) == 0 {
			targets = []string{"./tests/arch"}
		}
		if err = runModule(ctx, root, evidence, ".", "product-l1", opts, true, targets); err != nil {
			failures = append(failures, fmt.Errorf("product-l1: %w", err))
		}
	case "l2":
		if len(opts.pkgs) == 0 {
			return errors.New("l2 tier requires -pkgs")
		}
		if err = runModule(ctx, root, evidence, ".", "product-l2", opts, false, opts.pkgs); err != nil {
			failures = append(failures, fmt.Errorf("product-l2: %w", err))
		}
	case "l3":
		return runL3(ctx, root, evidence, opts)
	}
	return errors.Join(failures...)
}

func splitPackages(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func main() {
	race := flag.Bool("race", false, "run tests with the race detector")
	tier := flag.String("tier", "l3", "verification tier: l1 (fast Mongo-free static/leaf), l2 (targeted batch), l3 (full release gate), auto (SPI/DAG graph-driven incremental gate)")
	pkgs := flag.String("pkgs", "", "comma-separated package patterns for l1 or l2 tiers")
	runRegex := flag.String("run", "", "optional Go test -run filter for l1 or l2 tiers")
	leaves := flag.String("leaf", "", "comma-separated extension leaf dirs for auto tier")
	changed := flag.String("changed", "", "comma-separated changed file paths for auto tier")
	gitBase := flag.String("git-base", "HEAD", "git base ref used by auto tier when neither -leaf nor -changed is provided")
	planOnly := flag.Bool("plan-only", false, "print computed auto-tier impact plan as JSON without running tests")
	withRemoval := flag.Bool("with-removal", false, "include O(|S|) single-leaf physical removal cold build checks in auto tier")
	withMongo := flag.Bool("with-mongo", false, "include MongoDB-backed unit and targeted host compat tests in auto tier")
	moduleTimeout := flag.Duration("module-timeout", 0, "optional hard wall-clock deadline per go test invocation")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opts := runOptions{
		tier:          strings.ToLower(strings.TrimSpace(*tier)),
		race:          *race,
		pkgs:          splitPackages(*pkgs),
		runRegex:      strings.TrimSpace(*runRegex),
		leaves:        splitPackages(*leaves),
		changed:       splitPackages(*changed),
		gitBase:       strings.TrimSpace(*gitBase),
		planOnly:      *planOnly,
		withRemoval:   *withRemoval,
		withMongo:     *withMongo,
		moduleTimeout: *moduleTimeout,
	}
	if err := run(ctx, opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
