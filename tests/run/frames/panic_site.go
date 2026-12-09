package main

// Each failed check of one function panics with the line of that check:
// two nil dereferences and two index checks in one function, each recovered,
// and the line of the function's frame read through runtime.Callers and
// runtime.Stack. With one shared panic call per function (marmot before
// MARMOT_PANICSITE at O2 and release) every check reported one line.

import (
	"fmt"
	"runtime"
	"strings"
)

type T struct{ a, b int }

//go:noinline
func g(k int, p, q *T, s []int, i, j int) int {
	switch k {
	case 0:
		return p.a // site0
	case 1:
		return q.b * 3 // site1
	case 2:
		return s[i] + 1 // site2
	case 3:
		return s[j] - 1 // site3
	}
	return 0
}

func lines() (string, string) {
	pcs := make([]uintptr, 32)
	fr := runtime.CallersFrames(pcs[:runtime.Callers(0, pcs)])
	cl := "none"
	for {
		f, more := fr.Next()
		if f.Function == "main.g" {
			cl = fmt.Sprint(f.Line)
			break
		}
		if !more {
			break
		}
	}
	buf := make([]byte, 1<<14)
	st := strings.Split(string(buf[:runtime.Stack(buf, false)]), "\n")
	sl := "none"
	for n, l := range st {
		if strings.HasPrefix(l, "main.g(") && n+1 < len(st) {
			at := st[n+1]
			if c := strings.LastIndex(at, ".go:"); c >= 0 {
				sl = strings.Fields(at[c+4:])[0]
			}
			break
		}
	}
	return cl, sl
}

func try(k int) {
	defer func() {
		r := recover()
		cl, sl := lines()
		fmt.Println(k, r != nil, "Callers", cl, "Stack", sl)
	}()
	g(k, nil, nil, []int{1, 2}, 5, 7)
}

func main() {
	for k := 0; k < 4; k++ {
		try(k)
	}
}
