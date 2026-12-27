package driver

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

func TestInstancePartPin(t *testing.T) {
	root := t.TempDir()
	pins := rootdir.NewPins(root)
	defer pins.End()
	b := build{cfg: Config{Root: root}, pins: pins}
	text := []byte("module {}\n")
	key := fmt.Sprintf("instances-%x", sha256.Sum256(text))
	cache := build{cfg: b.cfg}
	path := cache.saveModule(key, "", [][]byte{text})
	first, ok := b.cachedInstance(key)
	if !ok {
		t.Fatal("could not pin instance")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.cachedInstance(key); ok {
		t.Fatal("hit on an evicted cache entry")
	}
	if data, err := os.ReadFile(first); err != nil || !bytes.Equal(data, text) {
		t.Fatalf("the second lookup lost the first pin: %q, %v", data, err)
	}
	other := []byte("module { llvm.func @other() }\n")
	if cache.saveModule(key, "", [][]byte{other}) == "" {
		t.Fatal("could not replace the entry")
	}
	if _, ok := b.cachedInstance(key); ok {
		t.Fatal("accepted another digest")
	}
	if data, err := os.ReadFile(first); err != nil || !bytes.Equal(data, text) {
		t.Fatalf("the replacement changed the first pin: %q, %v", data, err)
	}

	second, ok := pins.Keep(path)
	if !ok || second == first {
		t.Fatal("Keep did not preserve the earlier pin")
	}
	if data, err := os.ReadFile(first); err != nil || !bytes.Equal(data, text) {
		t.Fatalf("Keep changed the first pin: %q, %v", data, err)
	}
	if data, err := os.ReadFile(second); err != nil || !bytes.Equal(data, other) {
		t.Fatalf("wrong new pin: %q, %v", data, err)
	}
}

// A rejected first lookup must leave the importer's canonical path free.
// Each later reader can retain its own path until the backend finishes.
func TestInstancePartPinRepair(t *testing.T) {
	root := t.TempDir()
	b := build{cfg: Config{Root: root}, pins: rootdir.NewPins(root)}
	defer b.pins.End()
	cache := build{cfg: b.cfg}
	body := []byte("module {}\n")
	key := fmt.Sprintf("instances-%x", sha256.Sum256(body))
	if cache.saveModule(key, "", [][]byte{[]byte("wrong")}) == "" {
		t.Fatal("cannot seed cache")
	}
	if _, ok := b.cachedInstance(key); ok {
		t.Fatal("accepted a wrong digest")
	}
	path := cache.saveModule(key, "", [][]byte{body})
	first, ok := b.cachedInstance(key)
	if !ok || filepath.Base(first) != key+".mlir" {
		t.Fatal("repair lost the paired basename")
	}
	var paths [16]string
	var wg sync.WaitGroup
	for i := range paths {
		wg.Go(func() {
			if i%2 == 0 {
				paths[i], _ = b.cachedInstance(key)
			} else {
				paths[i], _ = b.pins.Keep(path)
			}
		})
	}
	wg.Wait()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range append(paths[:], first) {
		if data, err := os.ReadFile(p); err != nil || !bytes.Equal(data, body) || seen[p] {
			t.Fatalf("invalid or reused pin %q: %v", p, err)
		}
		seen[p] = true
	}
}
