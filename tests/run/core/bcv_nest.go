// Row cuts in a loop that holds another loop (the sgemm micro-kernel's
// k loop). With rule V on a loop nest, the loop runs without the checks
// when kc*16 fits len(b) without wrapping. These cases must still panic
// where Go panics: kc*16 wraps to 16, and kc one past the length.
package main

import (
	"fmt"
	"strings"
)

const nr = 16

//go:noinline
func rows(b []float32, kc int, t *[nr]float32) {
	b = b[:kc*nr]
	for p := range kc {
		bp := b[p*nr : p*nr+nr]
		for j := range nr {
			t[j] += bp[j] * float32(p+1)
		}
	}
}

//go:noinline
func rowsUneven(a, b []float32, t *[nr]float32) {
	kc := min(len(a)/6, len(b)/nr)
	a, b = a[:kc*6], b[:kc*nr]
	for p := range kc {
		ap := a[p*6 : p*6+6]
		bp := b[p*nr : p*nr+nr]
		x := ap[0] + ap[5]
		for j := range nr {
			t[j] += x * bp[j]
		}
	}
}

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("%s: panic: %v\n", name, r)
		}
	}()
	f()
	fmt.Printf("%s: ok\n", name)
}

func show(t *[nr]float32) string {
	var sb strings.Builder
	for _, v := range t {
		fmt.Fprintf(&sb, " %g", v)
	}
	return sb.String()
}

func main() {
	b := make([]float32, 5*nr+3)
	for i := range b {
		b[i] = float32(i%7) - 2
	}
	a := make([]float32, 31)
	for i := range a {
		a[i] = float32(i%5) * 0.5
	}
	var t [nr]float32
	try("rows 5", func() { rows(b, 5, &t) })
	fmt.Println("t:" + show(&t))
	try("rows 0", func() { rows(b, 0, &t) })
	try("rows 6", func() { rows(b, 6, &t) })
	try("rows -1", func() { rows(b, -1, &t) })
	t = [nr]float32{}
	// kc*16 wraps to 16: the cut b[:16] succeeds, b[16:32] panics.
	try("rows wrap", func() { rows(b, 1<<60+1, &t) })
	fmt.Println("t:" + show(&t))
	t = [nr]float32{}
	try("uneven", func() { rowsUneven(a, b, &t) })
	fmt.Println("t:" + show(&t))
	try("uneven short", func() { rowsUneven(a[:5], b, &t) })
}
