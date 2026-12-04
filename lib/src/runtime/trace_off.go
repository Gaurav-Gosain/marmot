// Execution tracing in a build without MARMOT_TRACE_V2 (the marmot_tracev2
// tag): none. StartTrace fails, as before the tracer, and no binary pays for
// it. trace_marmot.go has the tracer and declares the same functions.

//go:build !marmot_tracev2

package runtime

import _ "unsafe" // go:linkname

// StartTrace enables tracing. marmot does not support it.
func StartTrace() error { return errorString("tracing is not supported by marmot") }

// StopTrace stops tracing, if it was enabled.
func StopTrace() {}

// ReadTrace returns the next chunk of trace data; there is none.
func ReadTrace() []byte { return nil }

//go:linkname trace_userTaskCreate runtime/trace.userTaskCreate
func trace_userTaskCreate(id, parentID uint64, taskType string) {}

//go:linkname trace_userTaskEnd runtime/trace.userTaskEnd
func trace_userTaskEnd(id uint64) {}

//go:linkname trace_userRegion runtime/trace.userRegion
func trace_userRegion(id, mode uint64, regionType string) {}

//go:linkname trace_userLog runtime/trace.userLog
func trace_userLog(id uint64, category, message string) {}

//go:linkname traceClockUnitsPerSecond runtime/trace.runtime_traceClockUnitsPerSecond
func traceClockUnitsPerSecond() uint64 { return 1e9 }

func traceAdvance(stopTrace bool) {}

func traceClockNow() uint64 { return uint64(nanotime()) }
