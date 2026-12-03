// A new goroutine inherits its creator's pprof labels, as in gc: the
// goroutines started inside pprof.Do carry its labels in the goroutine
// profile, also after Do returned, and a goroutine started outside has
// none.
package main

import (
	"bytes"
	"context"
	"fmt"
	"runtime/pprof"
	"strings"
)

//go:noinline
func labeledChild(ready chan<- struct{}, stop <-chan struct{}) {
	ready <- struct{}{}
	<-stop
}

//go:noinline
func plainChild(ready chan<- struct{}, stop <-chan struct{}) {
	ready <- struct{}{}
	<-stop
}

func main() {
	ready, stop := make(chan struct{}), make(chan struct{})
	pprof.Do(context.Background(), pprof.Labels("job", "inherit"), func(context.Context) {
		for range 3 {
			go labeledChild(ready, stop)
		}
	})
	go plainChild(ready, stop)
	for range 4 {
		<-ready
	}
	var buf bytes.Buffer
	pprof.Lookup("goroutine").WriteTo(&buf, 1)
	// Records are separated by blank lines; find each child's.
	for _, rec := range strings.Split(buf.String(), "\n\n") {
		switch {
		case strings.Contains(rec, "main.labeledChild"):
			fmt.Println("labeledChild:", strings.Contains(rec, "3 @ "), strings.Contains(rec, "# labels: {\"job\":\"inherit\"}"))
		case strings.Contains(rec, "main.plainChild"):
			fmt.Println("plainChild has labels:", strings.Contains(rec, "# labels:"))
		}
	}
	close(stop)
}
