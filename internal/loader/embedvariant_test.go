package loader

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestIncrementalEmbedTestVariants(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sources := map[string]string{
		"go.mod":           "module embedvariant\n\ngo 1.27\n",
		"message.txt":      "hello\n",
		"embed.go":         "package embedded\n\nimport _ \"embed\"\n\n//go:embed message.txt\nvar Message string\n",
		"internal_test.go": "package embedded\n\nimport \"testing\"\n\nfunc TestInternal(t *testing.T) { _ = Message }\n",
		"external_test.go": "package embedded_test\n\nimport (\"testing\"; embedded \"embedvariant\")\n\nfunc TestExternal(t *testing.T) { _ = embedded.Message }\n",
	}
	for name, contents := range sources {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	_, err = Load(Config{
		Dir: dir, Root: root, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Patterns: []string{"."}, Tests: true, Incremental: true, CacheDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
}
