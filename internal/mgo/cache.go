package mgo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CachedArity wraps an Arity with a cache in dir, keyed by everything a
// call's result count can depend on: salt (the tool and the environment),
// every .mgo file of the module, and every .go file, go.mod and go.sum of
// the module that holds root (a signature can change in any of them; the
// signatures of other modules are fixed by go.sum). A key that misses
// runs arity and stores its answer for all the sites asked.
func CachedArity(dir, root, salt string, files []File, arity Arity) Arity {
	return func(sites []Site) (map[Site]Result, error) {
		key, err := arityKey(root, salt, files, sites)
		if err != nil {
			return arity(sites)
		}
		path := filepath.Join(dir, key[:2], key+".json")
		if data, err := os.ReadFile(path); err == nil {
			var stored []storedResult
			if json.Unmarshal(data, &stored) == nil && len(stored) == len(sites) {
				res := map[Site]Result{}
				for i, s := range sites {
					if stored[i].Known {
						res[s] = stored[i].Result
					}
				}
				return res, nil
			}
		}
		res, err := arity(sites)
		if err != nil {
			return nil, err
		}
		stored := make([]storedResult, len(sites))
		for i, s := range sites {
			stored[i].Result, stored[i].Known = res[s]
		}
		if data, err := json.Marshal(stored); err == nil {
			// Best effort: a failed write only costs the next build a type pass.
			if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
				tmp := path + ".tmp" + fmt.Sprint(os.Getpid())
				if os.WriteFile(tmp, data, 0o644) == nil {
					_ = os.Rename(tmp, path)
				}
			}
		}
		return res, nil
	}
}

type storedResult struct {
	Result
	Known bool
}

// arityKey hashes the inputs of a type pass.
func arityKey(root, salt string, files []File, sites []Site) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "mgo arity 1\n%s\n", salt)
	for _, s := range sites {
		fmt.Fprintf(h, "site %s %d %d %q\n", s.File, s.Line, s.Col, s.Call)
	}
	for _, f := range files {
		sum := sha256.Sum256(f.Src)
		fmt.Fprintf(h, "mgo %s %x\n", f.Name, sum)
	}
	var names []string
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := e.Name()
		if e.IsDir() {
			if p != root && (n == "testdata" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if (strings.HasSuffix(n, ".go") && !IsOutput(n)) || n == "go.mod" || n == "go.sum" || n == "go.work" {
			names = append(names, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	for _, n := range names {
		data, err := os.ReadFile(n)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(h, "go %s %x\n", n, sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
