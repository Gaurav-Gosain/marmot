// Copyright 2026 The marmot Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package metrics

// marmot: All lists only the metrics that marmot's runtime reads with a value
// (lib/src/runtime/metrics.go). The rest need data the runtime does not keep
// (CPU classes, per-pause times, scan work, scheduler states, and memory outside
// the heap: stacks and the GC's tables are separate mappings), so they are not
// listed, as on a gc port without them. /memory/classes/total:bytes is the heap.
// The allocs and frees by size histograms have the buckets [0, 2^62) and
// [2^62, +Inf): only their totals are real. This init runs after the one in
// description.go, which adds the GODEBUG counters.

var marmotSupported = map[string]bool{
	"/gc/cycles/automatic:gc-cycles":      true,
	"/gc/cycles/forced:gc-cycles":         true,
	"/gc/cycles/total:gc-cycles":          true,
	"/gc/gogc:percent":                    true,
	"/gc/gomemlimit:bytes":                true,
	"/gc/heap/allocs-by-size:bytes":       true,
	"/gc/heap/allocs:bytes":               true,
	"/gc/heap/allocs:objects":             true,
	"/gc/heap/frees-by-size:bytes":        true,
	"/gc/heap/frees:bytes":                true,
	"/gc/heap/frees:objects":              true,
	"/gc/heap/goal:bytes":                 true,
	"/gc/heap/live:bytes":                 true,
	"/gc/heap/objects:objects":            true,
	"/gc/heap/tiny/allocs:objects":        true,
	"/memory/classes/heap/free:bytes":     true,
	"/memory/classes/heap/objects:bytes":  true,
	"/memory/classes/heap/released:bytes": true,
	"/memory/classes/heap/stacks:bytes":   true,
	"/memory/classes/heap/unused:bytes":   true,
	"/memory/classes/total:bytes":         true,
	"/sched/gomaxprocs:threads":           true,
	"/sched/goroutines:goroutines":        true,
}

func init() {
	kept := allDesc[:0]
	for _, d := range allDesc {
		if marmotSupported[d.Name] || len(d.Name) > len("/godebug/") && d.Name[:len("/godebug/")] == "/godebug/" {
			kept = append(kept, d)
		}
	}
	allDesc = kept
}
