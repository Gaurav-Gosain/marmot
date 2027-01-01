package codegen

import (
	"testing"
	"time"
)

// TestTextBudget: a piece that does not fit waits until budget is returned;
// a piece runs when nothing holds budget, even one larger than the whole
// budget; a nil budget never waits.
func TestTextBudget(t *testing.T) {
	b := newTextBudget(100*textBytesPerInstr, false)
	a := b.acquire(60)
	got := make(chan int64)
	go func() { got <- b.acquire(60) }()
	select {
	case <-got:
		t.Fatal("a piece of 60 ran while 60 of 100 were held")
	case <-time.After(50 * time.Millisecond):
	}
	b.release(a)
	select {
	case n := <-got:
		b.release(n)
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting piece did not run after the budget was returned")
	}
	done := make(chan int64)
	go func() { done <- b.acquire(1000) }()
	select {
	case n := <-done:
		b.release(n)
	case <-time.After(5 * time.Second):
		t.Fatal("a piece larger than the budget did not run with nothing held")
	}
	if b.used != 0 {
		t.Errorf("budget held after all releases: %d", b.used)
	}
	var none *textBudget
	none.release(none.acquire(1 << 30))
	if newTextBudget(0, false) != nil {
		t.Error("a zero budget is not nil")
	}
}
