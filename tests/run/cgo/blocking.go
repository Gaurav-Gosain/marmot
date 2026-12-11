// cgo: a C call that blocks gives up its P: other goroutines run meanwhile,
// even with GOMAXPROCS(1). The first C call waits until a goroutine has run
// while it is inside C, so no tick rate is assumed. Eight parallel naps must
// take less time than the same naps in series.
package main

/*
#include <unistd.h>
static void nap(int ms) { usleep(ms * 1000); }

static int inside, seen;

// see records that a goroutine ran while waitSeen was inside C.
static void see(void) {
	if (__atomic_load_n(&inside, __ATOMIC_SEQ_CST))
		__atomic_store_n(&seen, 1, __ATOMIC_SEQ_CST);
}

// waitSeen blocks in C until see has run, or about ms pass. It reports
// whether see ran.
static int waitSeen(int ms) {
	__atomic_store_n(&inside, 1, __ATOMIC_SEQ_CST);
	for (int i = 0; i < ms && !__atomic_load_n(&seen, __ATOMIC_SEQ_CST); i++)
		usleep(1000);
	__atomic_store_n(&inside, 0, __ATOMIC_SEQ_CST);
	return __atomic_load_n(&seen, __ATOMIC_SEQ_CST);
}
*/
import "C"

import (
	"fmt"
	"runtime"
	"sync"
	"time"
)

func main() {
	runtime.GOMAXPROCS(1)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				C.see()
				time.Sleep(time.Millisecond)
			}
		}
	}()
	ran := C.waitSeen(10000) == 1
	close(stop)
	fmt.Println("other goroutine ran during the C call:", ran)
	const naps, ms = 8, 100
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < naps; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			C.nap(ms)
		}()
	}
	wg.Wait()
	fmt.Println("8 naps of 100ms overlapped:", time.Since(start) < naps*ms*time.Millisecond)
}
