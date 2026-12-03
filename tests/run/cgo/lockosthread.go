// runtime.LockOSThread wires a goroutine to its thread, as in gc. The test
// checks that:
//   - a goroutine locked in init stays on the main thread in main;
//   - a locked goroutine keeps its thread across a sleep, a channel receive,
//     a blocking read, Gosched and GC, at GOMAXPROCS 1 and 4;
//   - no other goroutine runs on that thread meanwhile;
//   - the calls nest: one UnlockOSThread of two keeps the lock;
//   - UnlockOSThread with no lock in force does nothing;
//   - a goroutine that exits locked ends its thread (a thread key
//     destructor runs), and one that unlocks first does not.
package main

/*
#include <pthread.h>
#include <stdint.h>

static pthread_t main_thread;
static pthread_key_t key;
static int ended;

static void key_dtor(void *p) { __atomic_store_n(&ended, 1, __ATOMIC_SEQ_CST); }

__attribute__((constructor)) static void setup(void) {
	main_thread = pthread_self();
	pthread_key_create(&key, key_dtor);
}

static uintptr_t self(void) { return (uintptr_t)pthread_self(); }
static int on_main(void) { return pthread_equal(pthread_self(), main_thread); }
static void mark(void) { pthread_setspecific(key, (void *)1); }
static int thread_ended(void) { return __atomic_load_n(&ended, __ATOMIC_SEQ_CST); }
static void reset(void) { __atomic_store_n(&ended, 0, __ATOMIC_SEQ_CST); }
*/
import "C"

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func init() { runtime.LockOSThread() }

var locked atomic.Uintptr // thread of the locked goroutine while it holds the lock

// others runs goroutines that sample their thread until stop closes and
// counts the samples taken on the locked thread.
func others(stop chan struct{}) *atomic.Int64 {
	var hits atomic.Int64
	for range 8 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if t := locked.Load(); t != 0 && uintptr(C.self()) == t {
					hits.Add(1)
				}
				runtime.Gosched()
			}
		}()
	}
	return &hits
}

func blockers(name string, check func(string)) {
	time.Sleep(5 * time.Millisecond)
	check(name + " sleep")
	ch := make(chan int)
	go func() { time.Sleep(5 * time.Millisecond); ch <- 1 }()
	<-ch
	check(name + " channel receive")
	var fds [2]int
	if err := syscall.Pipe(fds[:]); err != nil {
		panic(err)
	}
	go func() { time.Sleep(5 * time.Millisecond); syscall.Write(fds[1], []byte{1}) }()
	var b [1]byte
	syscall.Read(fds[0], b[:])
	syscall.Close(fds[0])
	syscall.Close(fds[1])
	check(name + " read")
	for range 20 {
		runtime.Gosched()
	}
	check(name + " Gosched")
	runtime.GC()
	check(name + " GC")
}

func phase(procs int) {
	runtime.GOMAXPROCS(procs)
	stop := make(chan struct{})
	hits := others(stop)
	moved := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.UnlockOSThread() // none in force: nothing happens
		runtime.LockOSThread()
		runtime.LockOSThread()
		id := uintptr(C.self())
		locked.Store(id)
		check := func(what string) {
			if uintptr(C.self()) != id {
				moved++
				fmt.Println("moved after", what)
			}
		}
		for range 5 {
			blockers("locked twice:", check)
		}
		runtime.UnlockOSThread()
		for range 5 {
			blockers("locked once:", check)
		}
		locked.Store(0)
		runtime.UnlockOSThread()
	}()
	<-done
	close(stop)
	fmt.Printf("GOMAXPROCS %d: moved %d times, other goroutines on the locked thread %d times\n", procs, moved, hits.Load())
}

// exits runs a goroutine that marks its thread, locks it, and exits with
// unlock locks undone; it reports whether the thread ended within 5 s.
func exits(unlock bool) bool {
	C.reset()
	done := make(chan struct{})
	go func() {
		C.mark()
		runtime.LockOSThread()
		if unlock {
			runtime.UnlockOSThread()
		}
		close(done)
	}()
	<-done
	for range 500 {
		if C.thread_ended() != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func main() {
	fmt.Println("main on the main thread:", C.on_main() != 0)
	blockers("main", func(what string) {
		if C.on_main() == 0 {
			fmt.Println("main moved after", what)
		}
	})
	fmt.Println("main still on the main thread:", C.on_main() != 0)
	// main stays locked: a goroutine that exits locked on the main thread
	// parks it for good instead of ending it (gc and marmot), so the exit
	// checks below keep the other goroutines off it.
	phase(1)
	phase(4)
	fmt.Println("thread ends when the goroutine exits locked:", exits(false))
	fmt.Println("thread ends when the goroutine unlocked first:", exits(true))
	var wg sync.WaitGroup
	for range 4 { // more locked exits, while others run
		wg.Add(1)
		go func() { defer wg.Done(); runtime.LockOSThread() }()
	}
	wg.Wait()
	fmt.Println("done")
}
