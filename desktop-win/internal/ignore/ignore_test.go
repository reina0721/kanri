package ignore

import "testing"

func TestMatcherCombinesBuiltinServerAndKanriIgnore(t *testing.T) {
	m := NewMatcher(
		[]string{"*.bak", "build/**"},
		[]string{
			"# comment",
			"node_modules/",
			"*.secret",
		},
	)

	shouldIgnore := []struct {
		p     string
		isDir bool
	}{
		{"~$Budget.xlsx", false},
		{"docs/Thumbs.db", false},
		{".kanri-tmp-abc", false},
		{".kanriignore", false},
		{"notes/draft.bak", false},
		{"build/out/app.exe", false},
		{"frontend/node_modules/pkg/index.js", false},
		{"keys/prod.secret", false},
	}
	for _, tc := range shouldIgnore {
		if !m.Match(tc.p, tc.isDir) {
			t.Fatalf("expected %q to be ignored", tc.p)
		}
	}

	shouldKeep := []string{
		"README.md",
		"docs/design.docx",
		"src/main.go",
	}
	for _, p := range shouldKeep {
		if m.Match(p, false) {
			t.Fatalf("expected %q NOT to be ignored", p)
		}
	}
}
