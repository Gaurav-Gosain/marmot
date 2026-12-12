// fixture: the program behind testdata/traceauto.trace. For about 600 ms,
// four workers receive jobs from a channel, take a shared mutex and
// allocate, and a fifth goroutine sleeps in a loop.
package main

import (
	"fmt"
	"sync"
	"time"
)

var (
	mu    sync.Mutex
	total int
	sink  [][]byte
)

func worker(jobs <-chan int, wg *sync.WaitGroup) {
	defer wg.Done()
	for j := range jobs {
		b := make([]byte, 64<<10)
		b[j%len(b)] = 1
		mu.Lock()
		total += len(b)
		sink = append(sink, b)
		if len(sink) > 64 {
			sink = sink[:0]
		}
		time.Sleep(200 * time.Microsecond)
		mu.Unlock()
	}
}

func sleeper(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func main() {
	jobs := make(chan int)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go worker(jobs, &wg)
	}
	go sleeper(stop)
	end := time.Now().Add(600 * time.Millisecond)
	for i := 0; time.Now().Before(end); i++ {
		jobs <- i
		time.Sleep(100 * time.Microsecond)
	}
	close(jobs)
	wg.Wait()
	close(stop)
	fmt.Println(total > 0)
}
