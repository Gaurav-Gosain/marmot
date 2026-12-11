package runtime

import "unsafe"

// runtime/metrics.Read: the metrics marmot's runtime can tell, from the
// same numbers as ReadMemStats. runtime/metrics.All lists only these
// (lib/src/runtime/metrics/marmot_supported.go keeps the two lists in step);
// any other name is KindBad, which Read's contract allows.

// metricSample has the layout of runtime/metrics.Sample: the name, then a
// metrics.Value (kind, scalar, pointer).
type metricSample struct {
	name    string
	kind    int
	scalar  uint64
	pointer unsafe.Pointer
}

// metricHistogram has the layout of runtime/metrics.Float64Histogram.
type metricHistogram struct {
	counts  []uint64
	buckets []float64
}

// The kinds of runtime/metrics.ValueKind.
const (
	metricKindBad = iota
	metricKindUint64
	metricKindFloat64
	metricKindFloat64Histogram
)

const godebugMetricPrefix = "/godebug/non-default-behavior/"

//go:linkname readMetrics runtime/metrics.runtime_readMetrics
func readMetrics(samplesp unsafe.Pointer, n int, _ int) {
	if n == 0 {
		return
	}
	var st rtMemstats
	rt_gc_stats(&st)
	samples := unsafe.Slice((*metricSample)(samplesp), n)
	for i := range samples {
		s := &samples[i]
		v, ok := uint64(0), true
		switch s.name {
		case "/memory/classes/heap/objects:bytes":
			v = st.heapAlloc
		case "/gc/heap/live:bytes":
			v = st.lastLive // marked live by the last GC: 0 before the first
		case "/memory/classes/heap/unused:bytes":
			// Free slots and garbage in spans that hold objects. Pages
			// returned to the OS inside such spans count as released, not
			// here, so the classes still add up to the total.
			if st.heapInuse > st.heapAlloc {
				v = st.heapInuse - st.heapAlloc
			}
			if d := st.heapInuse + st.heapReleased; d > st.heapSys {
				v -= min(v, d-st.heapSys)
			}
		case "/memory/classes/heap/stacks:bytes":
			v = 0
		case "/memory/classes/heap/free:bytes":
			// In no span that holds objects, and not returned to the OS.
			if st.heapSys > st.heapInuse+st.heapReleased {
				v = st.heapSys - st.heapInuse - st.heapReleased
			}
		case "/memory/classes/heap/released:bytes":
			v = st.heapReleased
		case "/memory/classes/total:bytes":
			// The heap only: goroutine stacks and the GC's own tables are
			// separate mappings that marmot does not count, so the classes
			// outside the heap (os-stacks, metadata, other) are not served.
			v = st.heapSys
		case "/gc/heap/allocs:bytes":
			v = st.totalAlloc
		case "/gc/heap/allocs:objects":
			v = st.mallocs
		case "/gc/heap/frees:objects":
			v = st.frees
		case "/gc/heap/frees:bytes":
			if st.totalAlloc > st.heapAlloc {
				v = st.totalAlloc - st.heapAlloc
			}
		case "/gc/heap/objects:objects":
			v = st.mallocs - st.frees
		case "/gc/heap/tiny/allocs:objects":
			v = 0 // marmot has no tiny allocator: every object counts in allocs:objects
		case "/gc/heap/goal:bytes":
			v = st.heapGoal
		case "/gc/gogc:percent":
			v = uint64(st.gcPercent) // as gc: GOGC=off reads as uint64(-1)
		case "/gc/gomemlimit:bytes":
			v = uint64(rt_gc_set_memory_limit(-1))
		case "/gc/cycles/total:gc-cycles":
			v = st.numGC
		case "/gc/cycles/automatic:gc-cycles":
			v = st.numGC - st.numForcedGC
		case "/gc/cycles/forced:gc-cycles":
			v = st.numForcedGC
		case "/sched/goroutines:goroutines":
			v = uint64(NumGoroutine())
		case "/sched/gomaxprocs:threads":
			v = uint64(GOMAXPROCS(0))
		case "/gc/heap/allocs-by-size:bytes", "/gc/heap/frees-by-size:bytes":
			// marmot keeps no counts per size class: every object counts in
			// [0, 2^62), which is true, and [2^62, +Inf) stays empty. Two
			// buckets, not one, because prometheus client_golang drops the
			// first and the +Inf boundary and needs a finite bucket left.
			c := st.mallocs
			if s.name == "/gc/heap/frees-by-size:bytes" {
				c = st.frees
			}
			h := (*metricHistogram)(s.pointer)
			if h == nil {
				h = new(metricHistogram)
				s.pointer = unsafe.Pointer(h)
			}
			if cap(h.counts) < 2 {
				h.counts = make([]uint64, 2)
			}
			h.counts = h.counts[:2]
			h.counts[0], h.counts[1] = c, 0
			if cap(h.buckets) < 3 {
				h.buckets = make([]float64, 3)
			}
			h.buckets = h.buckets[:3]
			h.buckets[0], h.buckets[1], h.buckets[2] = 0, 1<<62, float64frombits(0x7ff0000000000000)
			s.kind, s.scalar = metricKindFloat64Histogram, 0
			continue
		default:
			ok = false
			if len(s.name) > len(godebugMetricPrefix) && s.name[:len(godebugMetricPrefix)] == godebugMetricPrefix {
				// A setting no package has registered had no non-default
				// events.
				ok = true
				lock(&godebugMetricsMu)
				read := godebugMetrics[s.name]
				unlock(&godebugMetricsMu)
				if read != nil {
					v = read()
				}
			}
		}
		// The pointer stays: gc leaves it for a caller's histogram.
		s.kind, s.scalar = metricKindBad, 0
		if ok {
			s.kind, s.scalar = metricKindUint64, v
		}
	}
}
