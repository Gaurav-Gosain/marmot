// Every kind of blocking shows its own state in a goroutine dump, as gc
// names it. Each goroutine sleeps first, so a park that names no reason
// would show the stale "sleep".
package main

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"
)

type kind struct {
	name  string
	want  string
	block func()
}

func gid() int {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	n, _ := strconv.Atoi(string(b[:bytes.IndexByte(b, ' ')]))
	return n
}

// states maps each goroutine id in a dump of all goroutines to its state.
func states() map[int]string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	m := map[int]string{}
	for _, line := range bytes.Split(buf, []byte("\n")) {
		if !bytes.HasPrefix(line, []byte("goroutine ")) {
			continue
		}
		rest := line[len("goroutine "):]
		sp := bytes.IndexByte(rest, ' ')
		open := bytes.IndexByte(rest, '[')
		end := bytes.LastIndexByte(rest, ']')
		if sp < 0 || open < 0 || end < open {
			continue
		}
		id, err := strconv.Atoi(string(rest[:sp]))
		if err != nil {
			continue
		}
		m[id] = string(rest[open+1 : end])
	}
	return m
}

func main() {
	var (
		ch, ch2  = make(chan int), make(chan int)
		a, b     = make(chan int), make(chan int)
		nilch    chan int
		mu       sync.Mutex
		rw1, rw2 sync.RWMutex
		wg       sync.WaitGroup
		cond     = sync.NewCond(&sync.Mutex{})
	)
	r, w, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	defer w.Close()
	mu.Lock()
	rw1.Lock()
	rw2.RLock()
	wg.Add(1)
	kinds := []kind{
		{"receive", "chan receive", func() { <-ch }},
		{"send", "chan send", func() { ch2 <- 1 }},
		{"select", "select", func() {
			select {
			case <-a:
			case <-b:
			}
		}},
		{"empty select", "select (no cases)", func() { select {} }},
		{"receive from nil", "chan receive (nil chan)", func() { <-nilch }},
		{"send to nil", "chan send (nil chan)", func() { nilch <- 1 }},
		{"sleep", "sleep", func() { time.Sleep(time.Hour) }},
		{"Mutex.Lock", "sync.Mutex.Lock", func() { mu.Lock() }},
		{"RWMutex.RLock", "sync.RWMutex.RLock", func() { rw1.RLock() }},
		{"RWMutex.Lock", "sync.RWMutex.Lock", func() { rw2.Lock() }},
		{"WaitGroup.Wait", "sync.WaitGroup.Wait", func() { wg.Wait() }},
		{"Cond.Wait", "sync.Cond.Wait", func() { cond.L.Lock(); cond.Wait() }},
		{"pipe read", "IO wait", func() { r.Read(make([]byte, 1)) }},
	}
	ids := make([]int, len(kinds))
	var started sync.WaitGroup
	started.Add(len(kinds))
	for i, k := range kinds {
		go func() {
			ids[i] = gid()
			time.Sleep(time.Millisecond)
			started.Done()
			k.block()
		}()
	}
	started.Wait()
	var st map[int]string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		st = states()
		all := true
		for i, k := range kinds {
			if st[ids[i]] != k.want {
				all = false
			}
		}
		if all {
			break
		}
	}
	for i, k := range kinds {
		fmt.Printf("%s: %s\n", k.name, st[ids[i]])
	}
}
