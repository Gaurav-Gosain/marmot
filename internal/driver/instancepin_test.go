package driver

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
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
