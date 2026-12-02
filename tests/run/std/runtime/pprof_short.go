// A short CPU profile has samples: about 60 ms of work spread over 8 threads
// under Start/StopCPUProfile (24 goroutines of 2.5 ms each on 8 Ps, about
// 7.5 ms per thread), as a server's startup and a few requests. Each
// thread's profile timer counts that thread's CPU time, and its first expiry
// was a full period away, so a thread that ran less than one period was never
// sampled, and such short profiles had no samples at all.
package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"runtime"
	"runtime/pprof"
	"sync"
	"time"
)

//go:noinline
func spin(d time.Duration) int {
	s := 0
	for end := time.Now().Add(d); time.Now().Before(end); {
		for i := 0; i < 1000; i++ {
			s += i * i % 7
		}
	}
	return s
}

// samples counts the Profile.sample fields (number 2) of a gzipped
// profile.proto.
func samples(gz []byte) int {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return -1
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return -1
	}
	varint := func() uint64 {
		var v uint64
		for s := uint(0); len(b) > 0; s += 7 {
			c := b[0]
			b = b[1:]
			v |= uint64(c&0x7f) << s
			if c < 0x80 {
				break
			}
		}
		return v
	}
	n := 0
	for len(b) > 0 {
		key := varint()
		switch key & 7 {
		case 0:
			varint()
		case 1:
			b = b[min(8, len(b)):]
		case 2:
			l := int(varint())
			b = b[min(l, len(b)):]
		case 5:
			b = b[min(4, len(b)):]
		default:
			return -1
		}
		if key>>3 == 2 {
			n++
		}
	}
	return n
}

func main() {
	runtime.GOMAXPROCS(8)
	var buf bytes.Buffer
	if err := pprof.StartCPUProfile(&buf); err != nil {
		fmt.Println("start:", err)
		return
	}
	var wg sync.WaitGroup
	for g := 0; g < 24; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spin(time.Millisecond * 5 / 2)
		}()
	}
	wg.Wait()
	pprof.StopCPUProfile()
	n := samples(buf.Bytes())
	if n > 0 {
		fmt.Println("short profile has samples")
	} else {
		fmt.Println("short profile samples:", n)
	}
}
