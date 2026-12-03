// CPU profile samples carry the pprof labels of the sampled goroutine, as in
// gc. Workers burn CPU inside pprof.Do; each round makes a new label set
// and drops the old one while collections run beside them, back to back,
// so that pprof's reader takes samples and their label sets while a mark
// runs. Run it also with conform -modes cards (built with MARMOT_WB=cards,
// run with MARMOT_GC_CONC=1 MARMOT_GC_VERIFY=1): a label set held only by a sample must stay alive,
// and the verifier reports a reachable object the mark missed. The profile
// must decode, and its string table must hold the label key and both
// values.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"runtime"
	"runtime/pprof"
	"strconv"
	"sync"
	"time"
)

var sink uint64

//go:noinline
func burn(d time.Duration) {
	end := time.Now().Add(d)
	x := uint64(1)
	for time.Now().Before(end) {
		for i := 0; i < 10000; i++ {
			x = x*6364136223846793005 + 1442695040888963407
		}
	}
	sink += x
}

func main() {
	var buf bytes.Buffer
	if err := pprof.StartCPUProfile(&buf); err != nil {
		fmt.Println("start:", err)
		return
	}
	stop := make(chan struct{})
	var gcs sync.WaitGroup
	gcs.Add(1)
	go func() {
		defer gcs.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
	}()
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			role := "lblEvenWorker"
			if w%2 == 1 {
				role = "lblOddWorker"
			}
			for round := range 40 {
				// A new label set each round; the old one is dropped.
				pprof.Do(context.Background(), pprof.Labels("lblRole", role, "lblRound", strconv.Itoa(round)), func(context.Context) {
					burn(10 * time.Millisecond)
				})
			}
		}()
	}
	wg.Wait()
	close(stop)
	gcs.Wait()
	pprof.StopCPUProfile()

	zr, err := gzip.NewReader(&buf)
	if err != nil {
		fmt.Println("gzip:", err)
		return
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		fmt.Println("read:", err)
		return
	}
	fmt.Println("profile decodes: true")
	fmt.Println("label key lblRole:", bytes.Contains(raw, []byte("lblRole")))
	fmt.Println("label values of both workers:", bytes.Contains(raw, []byte("lblEvenWorker")) && bytes.Contains(raw, []byte("lblOddWorker")))
	fmt.Println("label key lblRound:", bytes.Contains(raw, []byte("lblRound")))
}
