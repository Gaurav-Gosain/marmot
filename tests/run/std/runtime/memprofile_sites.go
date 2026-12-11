// The heap profile attributes each sampled object to its allocation site,
// in proportion to the bytes each site allocates, and with
// MemProfileRate = 1 it counts every allocation.
//
// allocA and allocB allocate objects of one size class, 3 to 1 by count,
// interleaved, and allocC another class. A sampler that records only the
// allocation that refills a span sees one of A or B (the refill falls on
// the same position of the pattern each time). Each record's bytes are
// scaled as pprof scales them (an object of size s is sampled with
// probability 1 - exp(-s/rate)), so the estimate of each site is unbiased.
// Above the site a stack may hold only runtime frames.
package main

import (
	"fmt"
	"math"
	"runtime"
	"strings"
)

type obj [4]int64 // 32 bytes

var (
	ringP [1024]*obj
	ringS [1024][]byte
)

//go:noinline
func allocA(i int) { ringP[i%1024] = new(obj) }

//go:noinline
func allocB(i int) { ringP[(i+512)%1024] = new(obj) }

//go:noinline
func allocC(i int) { ringS[i%1024] = make([]byte, 256) }

//go:noinline
func exactA(i int) { ringP[i%1024] = new(obj) }

//go:noinline
func exactB(i int) { ringP[(i+512)%1024] = new(obj) }

//go:noinline
func exactC(i int) { ringS[i%1024] = make([]byte, 256) }

// site returns the allocation function of a record when its stack holds
// one, and the first frame above it that is not in package runtime.
func site(r *runtime.MemProfileRecord) (name, above string) {
	frames := runtime.CallersFrames(r.Stack())
	for {
		f, more := frames.Next()
		if n, ok := strings.CutPrefix(f.Function, "main."); ok && (strings.HasPrefix(n, "alloc") || strings.HasPrefix(n, "exact")) {
			return n, above
		}
		if above == "" && !strings.HasPrefix(f.Function, "runtime.") {
			above = f.Function
			if above == "" {
				above = fmt.Sprintf("%#x", f.PC)
			}
		}
		if !more {
			return "", ""
		}
	}
}

func profile() []runtime.MemProfileRecord {
	// gc publishes the records of a cycle at the end of the next one.
	runtime.GC()
	runtime.GC()
	n, _ := runtime.MemProfile(nil, true)
	for {
		p := make([]runtime.MemProfileRecord, n+50)
		m, ok := runtime.MemProfile(p, true)
		if ok {
			return p[:m]
		}
		n = m
	}
}

func main() {
	const rate = 64 << 10
	runtime.MemProfileRate = rate
	runtime.GC()
	const n = 500000 // 384 bytes an iteration: about 190 MB
	for i := 0; i < n; i++ {
		allocA(i)
		allocA(i + 1)
		allocA(i + 2)
		allocB(i)
		allocC(i)
	}
	bytes := map[string]float64{}
	badLeaf := []string{}
	var total float64
	for _, r := range profile() {
		name, above := site(&r)
		if name == "" || r.AllocObjects == 0 {
			continue
		}
		if above != "" {
			badLeaf = append(badLeaf, name+" below "+above)
		}
		size := float64(r.AllocBytes) / float64(r.AllocObjects)
		est := float64(r.AllocBytes) / (1 - math.Exp(-size/rate))
		bytes[name] += est
		total += est
	}
	want := map[string]float64{"allocA": 96.0 / 384, "allocB": 32.0 / 384, "allocC": 256.0 / 384}
	ok := total > 0
	for s, w := range want {
		got := 0.0
		if total > 0 {
			got = bytes[s] / total
		}
		if got < w-0.05 || got > w+0.05 {
			fmt.Printf("%s: %.3f of the sampled bytes, want %.3f\n", s, got, w)
			ok = false
		}
	}
	fmt.Println("per-site shares within 5 points:", ok)
	fmt.Println("only runtime frames above the allocation site:", len(badLeaf) == 0, badLeaf)

	runtime.MemProfileRate = 1
	runtime.GC()
	const k = 10000
	for i := 0; i < k; i++ {
		exactA(i)
		exactA(i + 1)
		exactA(i + 2)
		exactB(i)
		exactC(i)
	}
	count := map[string]int64{}
	for _, r := range profile() {
		if name, _ := site(&r); strings.HasPrefix(name, "exact") {
			count[name] += r.AllocObjects
		}
	}
	fmt.Println("MemProfileRate 1 counts:", count["exactA"], count["exactB"], count["exactC"])
}
