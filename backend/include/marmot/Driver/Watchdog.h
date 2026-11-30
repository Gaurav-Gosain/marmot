// Watchdog.h: resource ceiling for marmot-backend.
#ifndef MARMOT_DRIVER_WATCHDOG_H
#define MARMOT_DRIVER_WATCHDOG_H

#include <cstdint>
#include <string>

namespace marmot {

// Starts a background thread that ends the process with exit status 3 and
// a message on stderr when
//  - resident plus compressed (macOS phys_footprint) or swapped (Linux)
//    memory passes MARMOT_MAX_MEM_MB (default: a quarter of the machine's
//    memory, at least 3072 and at most 8192),
//  - in a batch, one job uses more CPU time than MARMOT_MAX_SECONDS
//    (default 300) plus 8 s per MB of its input, or the process uses more
//    than MARMOT_MAX_SECONDS plus 1 s per MB of all input between jobs, or
//    a job (or the process between jobs) uses no CPU for 10 minutes; in
//    --serve, one request takes longer than MARMOT_MAX_SECONDS plus what
//    watchdogAddTime added,
// and that exits quietly with status 3 when the parent process dies. A limit
// of 0 turns that check off. background (the tier 1 runner, which outlives
// the build that starts it): the memory limit only.
void startWatchdog(bool background = false);

// Adds secs to the default time limit (a guard against hangs that scales
// with the input, not a speed rule); MARMOT_MAX_SECONDS, when set, stays.
void watchdogAddTime(uint64_t secs);

// The memory the process uses now, as the watchdog counts it (resident
// and swapped on Linux, the physical footprint on macOS); 0 if unknown.
uint64_t processMemory();

// --serve: the time limit counts from the start of a request; idle time
// between requests does not count.
void watchdogRequest(bool active);

// The inputs being compiled, named in the watchdog message.
void watchdogBegin(const std::string &input);
void watchdogEnd(const std::string &input);

} // namespace marmot

#endif
