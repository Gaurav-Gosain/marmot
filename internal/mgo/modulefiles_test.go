package mgo

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

// TestModuleFilesVanishing: ModuleFiles walks the whole module while
// another goroutine creates and removes directories in it, as build output
// does. Every walk must succeed and find the module's .mgo file. Before the
// fix a directory removed between its listing and its walk failed the walk
// with "open ...: no such file or directory".
func TestModuleFilesVanishing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module m\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main"+Ext), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	churn := filepath.Join(root, "build", "work")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			d := filepath.Join(churn, strconv.Itoa(i%4), "c", "d")
			_ = os.MkdirAll(d, 0o755)
			_ = os.WriteFile(filepath.Join(d, "x"+Ext), []byte("package x\n"), 0o644)
			_ = os.RemoveAll(filepath.Join(churn, strconv.Itoa(i%4)))
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	for i := range 300 {
		files, err := ModuleFiles(root)
		if err != nil {
			t.Fatalf("walk %d: %v", i, err)
		}
		found := false
		for _, f := range files {
			found = found || f.Name == filepath.Join(root, "main"+Ext)
		}
		if !found {
			t.Fatalf("walk %d: main%s not found", i, Ext)
		}
	}
}
