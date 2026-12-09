package pkgdoc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// A Builder compiles the program in dir (main.go and go.mod) to a WASI
// preview 1 module, for the Run buttons of examples.
type Builder func(ctx context.Context, dir string) (wasm []byte, err error)

// buildExamples compiles the examples of package p that are complete
// programs and writes their modules next to the page. It sets Run on each
// example that built and NoRun, with the reason, on each that did not.
func (s *site) buildExamples(p *Package, exs []*exampleView) error {
	jobs := s.opt.Jobs
	if jobs <= 0 {
		jobs = 4
	}
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for _, ex := range exs {
		if ex.play == nil {
			ex.NoRun = "This example is not a complete program, so it cannot run here."
			continue
		}
		if !ex.HasOutput {
			ex.NoRun = "This example has no output comment, so it is compiled but not run."
			continue
		}
		wg.Add(1)
		go func(ex *exampleView) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			wasm, why, err := s.buildExample(p, ex)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				if firstErr == nil {
					firstErr = err
				}
			case why != "":
				ex.NoRun = why
			default:
				name := "_ex/" + ex.ID + ".wasm"
				if err := s.write(p.Path+"/"+name, wasm); err != nil && firstErr == nil {
					firstErr = err
				}
				ex.Run = name
			}
		}(ex)
	}
	wg.Wait()
	return firstErr
}

// buildExample returns the module of one example, or the reason it does
// not build. Results are cached by the program, its go.mod and the
// builder's identity.
func (s *site) buildExample(p *Package, ex *exampleView) (wasm []byte, why string, err error) {
	var src bytes.Buffer
	if err := format.Node(&src, p.Fset, ex.play); err != nil {
		return nil, "This example cannot be printed as a program: " + err.Error(), nil
	}
	gomod, gosum := exampleModule(p)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s", s.opt.BuildID, gomod, gosum, src.Bytes())
	key := hex.EncodeToString(h.Sum(nil))[:32]
	if s.opt.CacheDir != "" {
		if b, err := os.ReadFile(filepath.Join(s.opt.CacheDir, key+".wasm")); err == nil {
			return b, "", nil
		}
		if b, err := os.ReadFile(filepath.Join(s.opt.CacheDir, key+".err")); err == nil {
			return nil, string(b), nil
		}
	}
	dir, err := os.MkdirTemp("", "marmot-doc-example-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)
	files := map[string][]byte{"main.go": src.Bytes(), "go.mod": []byte(gomod)}
	if gosum != "" {
		files["go.sum"] = []byte(gosum)
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return nil, "", err
		}
	}
	wasm, berr := s.opt.Build(context.Background(), dir)
	if berr != nil {
		why = "This example does not build for WebAssembly: " + firstLine(berr.Error())
	}
	if s.opt.CacheDir != "" {
		if err := os.MkdirAll(s.opt.CacheDir, 0o755); err == nil {
			if why != "" {
				os.WriteFile(filepath.Join(s.opt.CacheDir, key+".err"), []byte(why), 0o644)
			} else {
				os.WriteFile(filepath.Join(s.opt.CacheDir, key+".wasm"), wasm, 0o644)
			}
		}
	}
	return wasm, why, nil
}

// exampleModule is the go.mod (and go.sum) of an example's program. A
// module's own examples use the module through a replace directive.
func exampleModule(p *Package) (gomod, gosum string) {
	var b strings.Builder
	b.WriteString("module marmotdocexample\n\ngo 1.24\n")
	if p.ModDir != "" {
		fmt.Fprintf(&b, "\nrequire %s v0.0.0-00010101000000-000000000000\n\nreplace %s => %s\n", p.Module, p.Module, p.ModDir)
		if sum, err := os.ReadFile(filepath.Join(p.ModDir, "go.sum")); err == nil {
			gosum = string(sum)
		}
	}
	return b.String(), gosum
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
