package main

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// The time that a timer and a ticker send is the bubble's time.
func sent(t *testing.T) {
	synctest.Test(t, func(*testing.T) {
		start := time.Now()
		tm := time.NewTimer(2 * time.Second)
		fmt.Println((<-tm.C).Sub(start))
		tm.Reset(3 * time.Second)
		at := <-tm.C
		fmt.Println(at.Sub(start), at.Round(0).Equal(start.Round(0).Add(5*time.Second)))
		tk := time.NewTicker(time.Minute)
		for range 3 {
			fmt.Println((<-tk.C).Sub(start))
		}
		tk.Stop()
		late := time.NewTimer(time.Second)
		time.Sleep(time.Hour)
		fmt.Println((<-late.C).Sub(start) <= time.Since(start))
		time.AfterFunc(time.Second, func() { fmt.Println("func", time.Since(start)) })
		time.Sleep(2 * time.Second)
	})
}

func main() {
	testing.Main(func(string, string) (bool, error) { return true, nil }, []testing.InternalTest{{Name: "sent", F: sent}}, nil, nil)
}
