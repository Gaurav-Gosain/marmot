package loader

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHeadHash: an edit asks for a new go list exactly when it changes what
// go list reads. The //go:embed lines are below the imports: with the
// listing of assets/a, a program that now embeds assets/* missed files.
func TestHeadHash(t *testing.T) {
	const base = "package p\n\nimport \"embed\"\n\n//go:embed assets/a\nvar FS embed.FS\n\nfunc F() int { return 1 }\n"
	file := filepath.Join(t.TempDir(), "p.go")
	hash := func(src string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return headHash(file)
	}
	want := hash(base)
	for _, tc := range []struct {
		name, src string
		same      bool
	}{
		{"body", "package p\n\nimport \"embed\"\n\n//go:embed assets/a\nvar FS embed.FS\n\nfunc F() int { return 2 }\n", true},
		{"wider pattern", "package p\n\nimport \"embed\"\n\n//go:embed assets/*\nvar FS embed.FS\n\nfunc F() int { return 1 }\n", false},
		{"second pattern", "package p\n\nimport \"embed\"\n\n//go:embed assets/a\n//go:embed b\nvar FS embed.FS\n\nfunc F() int { return 1 }\n", false},
		{"indented in a group", "package p\n\nimport \"embed\"\n\nvar (\n\t//go:embed assets/b\n\tFS embed.FS\n)\n\nfunc F() int { return 1 }\n", false},
		{"import", "package p\n\nimport (\n\t\"embed\"\n\t_ \"os\"\n)\n\n//go:embed assets/a\nvar FS embed.FS\n\nfunc F() int { return 1 }\n", false},
		{"in a block comment", "package p\n\nimport \"embed\"\n\n/*\n//go:embed assets/*\n*/\n//go:embed assets/a\nvar FS embed.FS\n\nfunc F() int { return 1 }\n", true},
	} {
		if got := hash(tc.src); (got == want) != tc.same {
			t.Errorf("%s: same hash %v, want %v", tc.name, got == want, tc.same)
		}
	}
}
