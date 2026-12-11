// context.WithTimeout, WithDeadline, AfterFunc and WithoutCancel. Work that
// ends well before its deadline uses a deadline an hour away, and main waits
// for the AfterFunc callback, so a host stall cannot change a line.
package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

func slow(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func main() {
	long, cancelLong := context.WithTimeout(context.Background(), time.Hour)
	defer cancelLong()
	fmt.Println(slow(long, time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := slow(ctx, 10*time.Second)
	fmt.Println(err, errors.Is(err, context.DeadlineExceeded))
	dl, ok := ctx.Deadline()
	fmt.Println(ok, !dl.IsZero())
	_, ok = context.Background().Deadline()
	fmt.Println(ok)
	d2, c2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer c2()
	fmt.Println(d2.Err())
	ran := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		fmt.Println("afterfunc ran")
		close(ran)
	})
	select {
	case <-ran:
	case <-time.After(10 * time.Second):
		fmt.Println("afterfunc did not run")
	}
	fmt.Println(stop())
	fmt.Println(context.Background(), context.TODO())
	w := context.WithoutCancel(ctx)
	fmt.Println(w.Err())
}
