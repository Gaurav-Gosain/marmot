package main

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// A timer that is due when it is set runs before synctest.Wait returns. One
// that needs the clock to move does not, and Wait does not move the clock.
func due(t *testing.T) {
	synctest.Test(t, func(*testing.T) {
		start := time.Now()
		var got []string
		add := func(s string) func() { return func() { got = append(got, s) } }
		time.AfterFunc(0, add("zero"))
		synctest.Wait()
		time.AfterFunc(-time.Second, add("past"))
		late := time.AfterFunc(time.Minute, add("late"))
		synctest.Wait()
		fmt.Println(got, time.Since(start))
		late.Reset(0)
		synctest.Wait()
		time.AfterFunc(0, func() { time.AfterFunc(0, add("chain")) })
		synctest.Wait()
		fmt.Println(got, time.Since(start))
		c := time.NewTimer(0).C
		synctest.Wait()
		select {
		case <-c:
			fmt.Println("channel ready")
		default:
			fmt.Println("channel empty")
		}
		time.AfterFunc(time.Second, add("second"))
		synctest.Wait()
		fmt.Println(len(got), time.Since(start))
		time.Sleep(time.Second)
		synctest.Wait()
		fmt.Println(got, time.Since(start))
	})
}

func main() {
	testing.Main(func(string, string) (bool, error) { return true, nil }, []testing.InternalTest{{Name: "due", F: due}}, nil, nil)
}
