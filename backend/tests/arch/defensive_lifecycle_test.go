package arch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
)

var guardedDiscardMethods = map[string]bool{
	"Close":             true,
	"Remove":            true,
	"RemoveAll":         true,
	"Rename":            true,
	"Write":             true,
	"WriteFile":         true,
	"Flush":             true,
	"Sync":              true,
	"Shutdown":          true,
	"Stop":              true,
	"Disconnect":        true,
	"AbortTransaction":  true,
	"CommitTransaction": true,
	"Kill":              true,
}

func isVagueIgnoreComment(text string) bool {
	cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(text), "//"), "/*"))
	cleaned = strings.TrimSpace(strings.TrimSuffix(cleaned, "*/"))
	lower := strings.ToLower(strings.Trim(cleaned, ".:;!- "))
	switch lower {
	case "", "ignore", "ignored", "expected", "ok", "noop", "no-op", "best effort", "best-effort":
		return true
	}
	return len([]rune(cleaned)) < 10
}

// scanBlankResourceDiscards inspects a parsed Go file for `_ = <call>(...)` on
// fallible lifecycle/IO methods lacking a concrete safety rationale comment.
func scanBlankResourceDiscards(fset *token.FileSet, file *ast.File, relPath string) []string {
	commentsByLine := map[int][]string{}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			pos := fset.Position(c.Slash)
			commentsByLine[pos.Line] = append(commentsByLine[pos.Line], c.Text)
		}
	}

	var violations []string
	var funcStack []string

	var walk func(ast.Node)
	walk = func(n ast.Node) {
		if n == nil {
			return
		}
		switch fn := n.(type) {
		case *ast.FuncDecl:
			funcStack = append(funcStack, fn.Name.Name)
			defer func() { funcStack = funcStack[:len(funcStack)-1] }()
		}

		if assign, ok := n.(*ast.AssignStmt); ok && assign.Tok == token.ASSIGN && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
			if ident, isIdent := assign.Lhs[0].(*ast.Ident); isIdent && ident.Name == "_" {
				if call, isCall := assign.Rhs[0].(*ast.CallExpr); isCall {
					methodName := calledMethodName(call.Fun)
					if guardedDiscardMethods[methodName] {
						line := fset.Position(assign.Pos()).Line
						endLine := fset.Position(assign.End()).Line
						if !hasValidDiscardRationale(commentsByLine, line, endLine) {
							scope := "<top>"
							if len(funcStack) > 0 {
								scope = funcStack[len(funcStack)-1]
							}
							violations = append(violations, fmt.Sprintf("%s#%s:%s", relPath, scope, methodName))
						}
					}
				}
			}
		}

		ast.Inspect(n, func(child ast.Node) bool {
			if child == n {
				return true
			}
			if _, isFn := child.(*ast.FuncDecl); isFn {
				walk(child)
				return false
			}
			// Non-FuncDecl children are visited inline below.
			return false
		})
		// Walk immediate children excluding nested FuncDecls already handled.
		ast.Inspect(n, func(child ast.Node) bool {
			if child == n {
				return true
			}
			if _, isFn := child.(*ast.FuncDecl); isFn {
				return false
			}
			if assign, ok := child.(*ast.AssignStmt); ok {
				_ = assign
			}
			return true
		})
	}
	_ = walk

	// Clean single-pass traversal tracking enclosing function declaration.
	violations = nil
	for _, decl := range file.Decls {
		fnName := "<package>"
		if fd, ok := decl.(*ast.FuncDecl); ok {
			fnName = fd.Name.Name
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			ident, ok := assign.Lhs[0].(*ast.Ident)
			if !ok || ident.Name != "_" {
				return true
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			methodName := calledMethodName(call.Fun)
			if !guardedDiscardMethods[methodName] {
				return true
			}
			startLine := fset.Position(assign.Pos()).Line
			endLine := fset.Position(assign.End()).Line
			if !hasValidDiscardRationale(commentsByLine, startLine, endLine) {
				violations = append(violations, fmt.Sprintf("%s#%s:%s", relPath, fnName, methodName))
			}
			return true
		})
	}
	return violations
}

func calledMethodName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.Ident:
		return e.Name
	default:
		return ""
	}
}

func hasValidDiscardRationale(commentsByLine map[int][]string, startLine, endLine int) bool {
	for l := startLine - 1; l <= endLine+1; l++ {
		for _, text := range commentsByLine[l] {
			if !isVagueIgnoreComment(text) {
				return true
			}
		}
	}
	return false
}

func TestBlankErrorDiscardNegativeControl(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantCount int
	}{
		{
			name: "undocumented close is rejected",
			src: `package p
func run(f closer) {
	_ = f.Close()
}`,
			wantCount: 1,
		},
		{
			name: "vague ignore comment is rejected",
			src: `package p
func run(f closer) {
	_ = f.Close() // ignore
}`,
			wantCount: 1,
		},
		{
			name: "specific invariant rationale is accepted",
			src: `package p
func run(tmp string) {
	_ = os.Remove(tmp) // Leftover temporary file holds no state anything reads.
}`,
			wantCount: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "sample.go", tc.src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			got := scanBlankResourceDiscards(fset, file, "sample.go")
			if len(got) != tc.wantCount {
				t.Fatalf("violations = %v (len %d), want len %d", got, len(got), tc.wantCount)
			}
		})
	}
}

func TestUndocumentedBlankErrorDiscardsRatchet(t *testing.T) {
	root := projectRoot(t)
	scanRoots := []string{"kernel", "contracts", "extensions", "cmd", "tools"}
	var found []string

	for _, sr := range scanRoots {
		absDir := filepath.Join(root, sr)
		err := filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "testdata" || d.Name() == ".cache" || d.Name() == "dist" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") || d.Name() == "catalog_gen.go" {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			found = append(found, scanBlankResourceDiscards(fset, file, filepath.ToSlash(rel))...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(found)

	baselinePath := filepath.Join(root, "tests", "arch", "testdata", "ignored_errors_baseline.json")
	if os.Getenv("KANRI_RECORD_ARCH_BASELINE") == "1" {
		if err := os.MkdirAll(filepath.Dir(baselinePath), 0755); err != nil {
			t.Fatal(err)
		}
		data, _ := json.MarshalIndent(found, "", "  ")
		if err := os.WriteFile(baselinePath, append(data, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}

	raw, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatalf("read %s: %v", baselinePath, err)
	}
	var allowed []string
	if err := json.Unmarshal(raw, &allowed); err != nil {
		t.Fatalf("parse %s: %v", baselinePath, err)
	}

	budget := map[string]int{}
	for _, item := range allowed {
		budget[item]++
	}
	for _, v := range found {
		if budget[v] > 0 {
			budget[v]--
			continue
		}
		t.Errorf("%s: undocumented blank error discard `_ = ...`; either handle the error or state on the same/adjacent line why discarding this specific failure preserves valid state", v)
	}
}

// TestCleanupDependencySurvivesConsumerFinalDrain verifies the microkernel P0-3
// lifecycle contract using deterministic barriers (zero sleeps):
//  1. Stop closes new admission (Quiesce) first;
//  2. Provider resources remain open and usable while in-flight consumer tasks
//     perform their final drain writes;
//  3. If a consumer hangs past ShutdownTimeout, its prerequisite provider resource
//     is retained rather than closed underneath the active consumer.
func TestCleanupDependencySurvivesConsumerFinalDrain(t *testing.T) {
	t.Run("provider stays usable until in-flight consumer task settles", func(t *testing.T) {
		var providerClosed atomic.Bool
		var finalDrainWriteOK atomic.Bool
		quiesceCalled := make(chan struct{})
		consumerPausedBeforeFinalWrite := make(chan struct{})
		releaseConsumer := make(chan struct{})

		app, err := host.New(host.Plan{
			Units: []host.Unit{
				{
					ID: "auditstore",
					Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
						return res.Defer("pool", func(context.Context) error {
							providerClosed.Store(true)
							return nil
						})
					},
				},
				{
					ID: "worker",
					Start: func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
						return tasks.Go("drain-loop", false, func(taskCtx context.Context) error {
							<-taskCtx.Done()
							close(consumerPausedBeforeFinalWrite)
							<-releaseConsumer
							// Provider MUST still be open during final cleanup write!
							if !providerClosed.Load() {
								finalDrainWriteOK.Store(true)
							}
							return nil
						})
					},
					Quiesce: func(context.Context) error {
						close(quiesceCalled)
						return nil
					},
				},
			},
			Edges: []host.Edge{{From: "worker", To: "auditstore", Reason: "requires auditstore"}},
		}, host.Options{ShutdownTimeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}

		stopDone := make(chan error, 1)
		go func() {
			stopDone <- app.Stop(context.Background())
		}()

		<-quiesceCalled
		<-consumerPausedBeforeFinalWrite

		if providerClosed.Load() {
			t.Fatal("P0 violation: provider resource closed before in-flight consumer finished cleanup")
		}
		select {
		case err := <-stopDone:
			t.Fatalf("Stop returned before consumer settled: %v", err)
		default:
		}

		close(releaseConsumer)
		if err := <-stopDone; err != nil {
			t.Fatalf("Stop returned unexpected error: %v", err)
		}
		if !finalDrainWriteOK.Load() || !providerClosed.Load() {
			t.Fatalf("expected finalDrainWriteOK=true and providerClosed=true after Stop, got write=%v closed=%v",
				finalDrainWriteOK.Load(), providerClosed.Load())
		}
	})

	t.Run("negative control: hung consumer retains prerequisite provider resource instead of closing underneath", func(t *testing.T) {
		var providerClosed atomic.Bool
		unblockHungWorker := make(chan struct{})
		defer close(unblockHungWorker)

		app, err := host.New(host.Plan{
			Units: []host.Unit{
				{
					ID: "database",
					Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
						return res.Defer("conn", func(context.Context) error {
							providerClosed.Store(true)
							return nil
						})
					},
				},
				{
					ID: "consumer",
					Start: func(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
						return tasks.Go("stuck", false, func(context.Context) error {
							<-unblockHungWorker
							return nil
						})
					},
				},
			},
			Edges: []host.Edge{{From: "consumer", To: "database", Reason: "requires database"}},
		}, host.Options{ShutdownTimeout: 40 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Start(t.Context()); err != nil {
			t.Fatal(err)
		}

		stopErr := app.Stop(context.Background())
		if stopErr == nil || !errors.Is(stopErr, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded from hung consumer, got %v", stopErr)
		}
		if providerClosed.Load() {
			t.Fatal("P0 violation: prerequisite database closed while consumer task remained active")
		}
	})
}
