package main

import (
	"fmt"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

// A bubble can end while the thread that parked its driver still runs the
// park function: that function must not read the bubble after another thread
// could ready the driver. Many short bubbles on many threads hit the window.
func bubbles(t *testing.T) {
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			for range 4000 {
				synctest.Test(t, func(*testing.T) {
					done := make(chan bool)
					go func() { time.Sleep(time.Second); close(done) }()
					<-done
				})
			}
		})
	}
}

func main() {
	runtime.GOMAXPROCS(8)
	testing.Main(func(string, string) (bool, error) { return true, nil }, []testing.InternalTest{{Name: "bubbles", F: bubbles}}, nil, nil)
}
