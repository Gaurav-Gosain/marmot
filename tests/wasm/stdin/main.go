// Command stdin reads standard input in one goroutine while the main
// goroutine counts ticks of a 20 ms timer. With a poller, a read that has
// no data yet parks only its goroutine, so the timer keeps ticking while
// the input is late. A read that blocks the program stops the ticks too.
// Each line prints whether at least five ticks came before it.
package main

import (
	"bufio"
	"fmt"
	"os"
	"time"
)

func main() {
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			lines <- sc.Text()
		}
		if err := sc.Err(); err != nil {
			fmt.Println("read error:", err)
		}
		close(lines)
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	ticks := 0
	for {
		select {
		case <-tick.C:
			ticks++
		case l, ok := <-lines:
			if !ok {
				fmt.Println("eof")
				return
			}
			v := "no ticks"
			if ticks >= 5 {
				v = "ticks"
			}
			fmt.Printf("line %q after %s\n", l, v)
			ticks = 0
		}
	}
}
