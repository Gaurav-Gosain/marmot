package loader

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
)

// mergeGoFiles joins Go files of one package into one source: one package
// clause, the union of their imports, then each file's declarations behind
// a //line directive, so positions name the real file and line. The
// assembly importer (slice 1b) parses a package's asm-only files through
// a file the go command listed (go refuses overlays beneath GOMODCACHE).
// Two files that give one import name to different paths are an error.
func mergeGoFiles(pkg string, names []string, srcs [][]byte) ([]byte, error) {
	type imp struct{ name, path string }
	var imps []imp
	seen := map[imp]bool{}
	byName := map[string]string{}
	var body bytes.Buffer
	fset := token.NewFileSet()
	for i, src := range srcs {
		f, err := parser.ParseFile(fset, names[i], src, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return nil, err
		}
		if f.Name.Name != pkg {
			return nil, fmt.Errorf("%s: package %s, want %s", names[i], f.Name.Name, pkg)
		}
		end := f.Name.End()
		for _, is := range f.Imports {
			path, err := strconv.Unquote(is.Path.Value)
			if err != nil {
				return nil, err
			}
			if path == "C" {
				return nil, fmt.Errorf("%s: cgo", names[i])
			}
			n := ""
			if is.Name != nil {
				n = is.Name.Name
			}
			k := imp{n, path}
			if n != "" && n != "_" && n != "." {
				if p, ok := byName[n]; ok && p != path {
					return nil, fmt.Errorf("%s: import name %s for %s and %s", names[i], n, p, path)
				}
				byName[n] = path
			}
			if !seen[k] {
				seen[k] = true
				imps = append(imps, k)
			}
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT && g.End() > end {
				end = g.End()
			}
		}
		// The declarations start on the line after the package clause or
		// the last import declaration.
		tf := fset.File(f.Pos())
		line := tf.Line(end) + 1
		if line > tf.LineCount() {
			continue
		}
		off := tf.Offset(tf.LineStart(line))
		fmt.Fprintf(&body, "\n//line %s:%d\n", names[i], line)
		body.Write(src[off:])
		if len(src) > 0 && src[len(src)-1] != '\n' {
			body.WriteByte('\n')
		}
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "package %s\n", pkg)
	for _, k := range imps {
		if k.name != "" {
			fmt.Fprintf(&out, "\nimport %s %q", k.name, k.path)
		} else {
			fmt.Fprintf(&out, "\nimport %q", k.path)
		}
	}
	out.WriteByte('\n')
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
