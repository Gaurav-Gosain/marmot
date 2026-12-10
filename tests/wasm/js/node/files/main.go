//go:build js

// files: the file system under Node. run.sh runs it with the
// wasm_exec_node.js of each toolchain. gc's js/wasm reaches the files through
// Node's fs. marmot's reaches them through WASI calls, which
// wasm_exec_node.js passes to Node's WASI. Before that, every call failed
// with "Not implemented on js".
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

func check(what string, err error) {
	if err != nil {
		fmt.Println(what+":", err)
		os.Exit(1)
	}
}

func main() {
	wd, err := os.Getwd()
	check("getwd", err)
	fmt.Println("getwd absolute", filepath.IsAbs(wd))
	d, err := os.MkdirTemp("", "files-*")
	check("mkdirtemp", err)
	f, err := os.CreateTemp(d, "t-*.txt")
	check("createtemp", err)
	_, err = f.WriteString("hello, ")
	check("write", err)
	_, err = f.WriteAt([]byte("world"), 7)
	check("writeat", err)
	_, err = f.Seek(0, io.SeekStart)
	check("seek", err)
	b, err := io.ReadAll(f)
	check("read", err)
	fmt.Printf("read %q\n", b)
	check("close", f.Close())
	st, err := os.Stat(f.Name())
	check("stat", err)
	fmt.Println("size", st.Size(), "dir", st.IsDir())
	check("rename", os.Rename(f.Name(), filepath.Join(d, "b.txt")))
	check("mkdir", os.Mkdir(filepath.Join(d, "sub"), 0o755))
	check("writefile", os.WriteFile(filepath.Join(d, "sub", "c.txt"), []byte("c"), 0o644))
	es, err := os.ReadDir(d)
	check("readdir", err)
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	fmt.Println("entries", names)
	_, err = os.Stat(filepath.Join(d, "missing"))
	fmt.Println("missing is not exist", os.IsNotExist(err))
	check("chdir", os.Chdir(d))
	c, err := os.ReadFile(filepath.Join("sub", "c.txt"))
	check("read relative", err)
	fmt.Printf("relative %q\n", c)
	check("removeall", os.RemoveAll(d))
	_, err = os.Stat(d)
	fmt.Println("removed", os.IsNotExist(err))
}
