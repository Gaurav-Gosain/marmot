// Command linkscan lists the standard library symbols that Go code outside the
// standard library pulls with //go:linkname: a function declared without a
// body whose directive names a target in a package of the standard library
// (no dot in the path's first element). It reads the .go files (tests
// excluded) under each directory argument that build for linux/amd64 with cgo
// on, and prints one line per target: the symbol and the modules that pull
// it. A directory argument that is a module cache (GOMODCACHE) names each
// module by its path without the version.
//
// The world corpus (tests/world/README.md) writes tests/world/linknames.txt:
//
//	go run ./tests/gen/linkscan -tags purego,noasm,math_big_pure_go GOMODCACHE SRC > tests/world/linknames.txt
//
// TestWorldLinknames (internal/driver) checks that marmot defines each one.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	tags := flag.String("tags", "", "build tags, comma separated (the world harness builds with purego,noasm,math_big_pure_go)")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: linkscan [-tags T] DIR...")
		os.Exit(2)
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", true
	if *tags != "" {
		ctx.BuildTags = strings.Split(*tags, ",")
	}
	by := map[string]map[string]bool{} // target -> modules
	for _, root := range flag.Args() {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // an unreadable directory (module cache permissions)
			}
			if d.IsDir() {
				if n := d.Name(); n == "testdata" || strings.HasPrefix(n, ".") && path != root {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if ok, _ := ctx.MatchFile(filepath.Dir(path), d.Name()); !ok {
				return nil
			}
			for _, t := range pulls(path) {
				if by[t] == nil {
					by[t] = map[string]bool{}
				}
				by[t][module(root, path)] = true
			}
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	targets := make([]string, 0, len(by))
	for t := range by {
		targets = append(targets, t)
	}
	slices.Sort(targets)
	fmt.Println("# Standard library symbols the world corpus pulls with //go:linkname (tests/gen/linkscan); symbol, then modules.")
	for _, t := range targets {
		mods := make([]string, 0, len(by[t]))
		for m := range by[t] {
			mods = append(mods, m)
		}
		slices.Sort(mods)
		fmt.Printf("%s %s\n", t, strings.Join(mods, " "))
	}
}

// pulls returns the standard library targets of the file's body-less
// functions.
func pulls(path string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return nil
	}
	bodyless := map[string]bool{}
	for _, decl := range f.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Body == nil {
			bodyless[fd.Name.Name] = true
		}
	}
	var out []string
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			fs := strings.Fields(c.Text)
			if len(fs) != 3 || fs[0] != "//go:linkname" || !bodyless[fs[1]] {
				continue
			}
			t := fs[2]
			pkg, ok := symbolPkg(t)
			if !ok {
				continue // a C symbol
			}
			if first, _, _ := strings.Cut(pkg, "/"); strings.Contains(first, ".") {
				continue // a package outside the standard library
			}
			out = append(out, t)
		}
	}
	return out
}

// symbolPkg is the package path of a Go symbol: up to the first dot after
// the last slash, so a method symbol (reflect.(*rtype).ptrTo) names its
// package (reflect), not "reflect.(*rtype)".
func symbolPkg(sym string) (string, bool) {
	slash := strings.LastIndex(sym, "/")
	dot := strings.Index(sym[slash+1:], ".")
	if dot <= 0 {
		return "", false
	}
	return sym[:slash+1+dot], true
}

// unescape undoes the module cache's escape of an upper case letter as !x.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '!' && i+1 < len(s) {
			i++
			b.WriteString(strings.ToUpper(s[i : i+1]))
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// module names the module of path: in a module cache (root is GOMODCACHE)
// the path up to the version, else the first directory under root.
func module(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "?"
	}
	rel = filepath.ToSlash(rel)
	if at := strings.Index(rel, "@"); at > 0 {
		return unescape(rel[:at])
	}
	first, _, _ := strings.Cut(rel, "/")
	return first
}
