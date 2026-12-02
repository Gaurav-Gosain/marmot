package driver

import (
	"os"
	"path/filepath"
	"testing"
)

// MARMOT_STATIC_NOCGO=1 makes a CGO_ENABLED=0 Linux build static when the
// musl sysroot and runtime of the target are installed, as gc's output is
// static under CGO_ENABLED=0. Without the variable, without CGO_ENABLED=0
// in the environment, or for builds that cannot be static, nothing changes.
func TestStaticNoCgo(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"build/cache/sysroot/linux-arm64-musl", "build/lib/linux-arm64-musl"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"build/cache/sysroot/linux-arm64-musl/manifest.json", "build/lib/linux-arm64-musl/librtcore.a"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, flag, cgo, goos, goarch, mode string
		race                                bool
		want                                bool
	}{
		{"static", "1", "0", "linux", "arm64", "exe", false, true},
		{"switch off", "", "0", "linux", "arm64", "exe", false, false},
		{"CGO_ENABLED not set", "1", "unset", "linux", "arm64", "exe", false, false},
		{"CGO_ENABLED=1", "1", "1", "linux", "arm64", "exe", false, false},
		{"no musl sysroot", "1", "0", "linux", "amd64", "exe", false, false},
		{"darwin", "1", "0", "darwin", "arm64", "exe", false, false},
		{"pie", "1", "0", "linux", "arm64", "pie", false, false},
		{"race", "1", "0", "linux", "arm64", "exe", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("MARMOT_STATIC_NOCGO", c.flag)
			t.Setenv("CGO_ENABLED", c.cgo)
			if c.cgo == "unset" {
				os.Unsetenv("CGO_ENABLED")
			}
			b := &build{cfg: Config{Root: root, Emit: "exe", BuildMode: c.mode, Race: c.race}, goos: c.goos, goarch: c.goarch}
			if got := b.staticNoCgo(); got != c.want {
				t.Errorf("staticNoCgo = %v, want %v", got, c.want)
			}
			if b.cfg.Static {
				t.Errorf("staticNoCgo left cfg.Static set")
			}
		})
	}
}
