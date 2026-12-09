// The main goroutine runs package initialization on the main thread, as in
// gc: init functions that block or yield resume on that thread. A library
// that must be called from the main thread can be set up in init.
package main

/*
#include <pthread.h>

static pthread_t main_thread;

__attribute__((constructor)) static void setup(void) { main_thread = pthread_self(); }

static int on_main(void) { return pthread_equal(pthread_self(), main_thread); }
*/
import "C"

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
)

var off, checks int

func check() {
	checks++
	if C.on_main() == 0 {
		off++
	}
}

func init() {
	// Goroutines that keep the other threads busy, so that goroutine 1,
	// when it wakes, is likely to be picked by another thread.
	var stop atomic.Bool
	for range 3 {
		go func() {
			for !stop.Load() {
				runtime.Gosched()
			}
		}()
	}
	defer stop.Store(true)
	check()
	for i := 0; i < 40; i++ {
		time.Sleep(200 * time.Microsecond)
		check()
		ch := make(chan int)
		go func() { ch <- 1 }()
		<-ch
		check()
		runtime.Gosched()
		check()
		if i%10 == 0 {
			runtime.GC()
			check()
		}
	}
}

func main() {
	fmt.Println("init checks:", checks, "off the main thread:", off)
}
