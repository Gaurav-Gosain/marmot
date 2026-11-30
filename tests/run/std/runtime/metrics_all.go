// runtime/metrics: every metric that All lists reads with the kind All
// gives it (prometheus client_golang panics on a KindBad sample), the
// metrics client_golang reads for its MemStats view are uint64 where listed,
// the memory classes add up to the total, and GOGC, the memory limit and
// forced cycles read back what was set.
package main

import (
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
)

func read(names ...string) []metrics.Sample {
	s := make([]metrics.Sample, len(names))
	for i, n := range names {
		s[i].Name = n
	}
	metrics.Read(s)
	return s
}

func main() {
	all := metrics.All()
	names := make([]string, len(all))
	for i, d := range all {
		names[i] = d.Name
	}
	s := read(names...)
	bad := 0
	for i, d := range all {
		if s[i].Value.Kind() != d.Kind {
			bad++
			fmt.Println("wrong kind:", d.Name)
		}
	}
	fmt.Println("listed metrics:", len(all) > 20, "with another kind:", bad)

	listed := map[string]metrics.ValueKind{}
	for _, d := range all {
		listed[d.Name] = d.Kind
	}
	memstats := []string{
		"/gc/heap/tiny/allocs:objects", "/gc/heap/allocs:objects", "/gc/heap/frees:objects",
		"/gc/heap/frees:bytes", "/gc/heap/allocs:bytes", "/gc/heap/objects:objects", "/gc/heap/goal:bytes",
		"/memory/classes/total:bytes", "/memory/classes/heap/objects:bytes", "/memory/classes/heap/unused:bytes",
		"/memory/classes/heap/released:bytes", "/memory/classes/heap/free:bytes", "/memory/classes/heap/stacks:bytes",
		"/memory/classes/os-stacks:bytes", "/memory/classes/metadata/mspan/inuse:bytes",
		"/memory/classes/metadata/mspan/free:bytes", "/memory/classes/metadata/mcache/inuse:bytes",
		"/memory/classes/metadata/mcache/free:bytes", "/memory/classes/profiling/buckets:bytes",
		"/memory/classes/metadata/other:bytes", "/memory/classes/other:bytes",
	}
	// client_golang reads each of these that All lists as a uint64 (and an
	// unlisted one as 0).
	other := 0
	for _, n := range memstats {
		if k, ok := listed[n]; ok && k != metrics.KindUint64 {
			other++
			fmt.Println("listed, not uint64:", n)
		}
	}
	fmt.Println("client_golang MemStats metrics listed with another kind:", other)
	fmt.Println("core MemStats metrics listed:", listed["/gc/heap/goal:bytes"] == metrics.KindUint64 && listed["/memory/classes/total:bytes"] == metrics.KindUint64 && listed["/memory/classes/heap/objects:bytes"] == metrics.KindUint64)

	var classes []string
	for _, n := range names {
		if strings.HasPrefix(n, "/memory/classes/") && n != "/memory/classes/total:bytes" {
			classes = append(classes, n)
		}
	}
	cs := read(append(classes, "/memory/classes/total:bytes")...)
	var sum uint64
	for _, x := range cs[:len(classes)] {
		sum += x.Value.Uint64()
	}
	fmt.Println("memory classes add up to total:", sum == cs[len(classes)].Value.Uint64())

	for _, n := range []string{"/gc/heap/allocs-by-size:bytes", "/gc/heap/frees-by-size:bytes"} {
		if listed[n] != metrics.KindFloat64Histogram {
			fmt.Println(n, "not listed as a histogram")
			continue
		}
		h := read(n)[0].Value.Float64Histogram()
		ok := len(h.Buckets) == len(h.Counts)+1 && math.IsInf(h.Buckets[len(h.Buckets)-1], 1)
		for i := 1; i < len(h.Buckets); i++ {
			ok = ok && h.Buckets[i] > h.Buckets[i-1]
		}
		fmt.Println(n, "buckets valid:", ok)
	}

	old := debug.SetGCPercent(50)
	lim := debug.SetMemoryLimit(1 << 40)
	g := read("/gc/gogc:percent", "/gc/gomemlimit:bytes", "/gc/heap/goal:bytes")
	fmt.Println("gogc:", g[0].Value.Uint64(), "memory limit is 1<<40:", g[1].Value.Uint64() == 1<<40, "goal > 0:", g[2].Value.Uint64() > 0)
	debug.SetGCPercent(old)
	debug.SetMemoryLimit(lim)

	runtime.GC()
	c := read("/gc/cycles/forced:gc-cycles", "/gc/cycles/automatic:gc-cycles", "/gc/cycles/total:gc-cycles")
	f, a, t := c[0].Value.Uint64(), c[1].Value.Uint64(), c[2].Value.Uint64()
	fmt.Println("forced >= 1:", f >= 1, "forced + automatic = total:", f+a == t)
}
