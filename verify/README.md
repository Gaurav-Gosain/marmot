# verify: machine-checked proofs for marmot's optimizer rules

This is not a verified compiler. Each proof below is about a small model of one
rule. The model is written down next to the proof; what ties it to the C++ or Go code is
stated for every item, and none of them claims more than is written here.

Check everything with `verify/run.sh` (Bend 2 through `BEND2`, Lean 4 through `LEAN`; see the
script).

Tools:

- Bend 2 at bend2go commit `054c774`.
  Each `.bend` file is checked by bend2 and then, with `--verdict`, by the BendTT kernel
  (`bend2/bendtt.lean`, compiled with Lean 4.34.0), whose soundness is proved in Lean.
- Lean 4.34, core library only
  (no Mathlib). Every theorem prints its axioms with `#print axioms`.

## What is proved

| Item | Rule (where it is written) | Model | Proved | Tool | Tie to the code |
| --- | --- | --- | --- | --- | --- |
| B1 | go-bce B1 (BCE.cpp) | 64-bit words as Nats with abstract `half`, `mod` | constants with `0 <= i < n` signed satisfy the check `i <u n` | Bend 2 (`b2.bend`, `b1`) | certificate checking: `verify/check` re-checks each B1 removal BCE.cpp reports, on real output |
| B2 | go-bce B2 | CFG walks; executions as traces of block visits with SSA values (`b2.bend`) | a check dominated by a passed check of the same index and length cannot fail | Bend 2 (`b2`) | certificate checking (`verify/check`, the named dominating check) |
| N2 | go-bce N2 | as B2 with index 0 and the pointer as length | a dominated nil check of the same pointer cannot fail | Bend 2 (`b2`, instance) | certificate checking |
| N3 | go-bce N3 (BCE.cpp n3Root) | none | nothing: N3 rests on the assumption gc's nilcheckelim makes (go.dev/issue/27180), that pointer arithmetic does not turn a non-nil pointer into nil. A nil check of a GEP, or of a loop cursor whose back edges advance it by GEPs, tests the base pointer instead | none | certificate checking: `verify/check` re-derives the base of every nil check (bce.go n3Root, the same depth bound), requires the moved checks of the output to test it, and judges N1 and N2 removals on that base; `tests/run/opt/nilcheck_base` pins the panics of nil bases with offsets and of loops that do not run |
| B3 | go-bce B3 | CFG as an edge list; dominance by checked certificates; executions as traces (`b3.bend`) | at every visit of the check block, `i < n` unsigned, for both `slt` and `ult` guards, any number of `add %i, 1` back edges | Bend 2 (`b3`) | certificate checking: `verify/check` re-checks every B3 condition, with dominance decided by the same closed-set certificate the proof assumes |
| T1, T2, T3 | path facts B2/B3 use (`cfg.bend`) | walks of any CFG with an abstract edge relation | t after the last h; d not re-entered after the last h; d not re-entered after the last k | Bend 2 | used by B2, B3 |
| V | Rule V, Versioning.cpp, Affine.cpp | affine checked values over the iteration space, wrapping words as Ints; loop bodies as instruction lists (`RuleV.lean`) | the precondition (term and lo/hi bounds, max < min) implies every check passes in every iteration; the versioned loop equals the original, panics included | Lean (`stay_sound`, `nil_sound`, `versioned_eq`, `latch_count`; min/max bounds: `minmax_range`, `mm_add_distrib`, `mm_scale_distrib`, `last_bound`, `inner_word`, `wrap_add`, `wrap_mul`, `min_word`, `umin_nonneg`, `operand_word`) | certificate checking: `verify/check -loops-version-report` reads the report the pass writes (backend `-loops-version-report=FILE`, opt-in) and re-derives every guard of the theorems (term limits, the 2^61 bounds, mn and mx, Stay.pre, Stay.preD, nil_sound, and for a derived latch count the count and its guard, latch_count; for a min/max bound, -loops-bcv-minmax, the lower and upper forms rebuilt from the value, each leaf as an affine side, the count, operand and end guards, and mn and mx by the interval rule) among the emitted conds, comparing SCEVs as polynomials mod 2^64 (an affine add recurrence is a + b*k of its loop). Over tests/run at -O 2 with MARMOT_LOOPS_VERSION=1: 142 versioned loops, 239 dropped checks, 0 mismatches. Trusted: 388 of those guards are not run time conds but facts ScalarEvolution proved (isKnownPredicate), and the decomposition, the SCEV predicates and SCEVExpander |
| P | Rule P clause 5 (independence) | iterations as lists of steps with read and write sets (`RuleP.lean`) | every interleaving of the iterations' steps ends with the sequential loop's memory; same-base windows with the clause 5 inequalities are disjoint | Lean (`schedule_eq`, `windows_disjoint`, `strided_disjoint`) | certificate checking: `verify/check -loops-report` reads the report the pass writes (`-loops-report=FILE`, with `-par`) and re-checks every `window` and `strided` pair against the inequalities of the theorems. Reasons `noalias`, `runtime`, `rows` and `private` are taken as stated, and the checker cannot confirm that the reported numbers describe the IR |
| R | Rule P clause 3 (reductions) | folds over lists (`RuleR.lean`) | chunk partials from the identity combined in any order give the serial result, for add, sub, xor, or, and, smin, smax, umin, umax on words; binary64 add is not associative | Lean (`split_eq`, `*_ok`); the float fact by `native_decide` (trusts Lean's compiler and the FPU) | float min and max reductions are not covered: tests/run/audit/minmax_nan_payload shows slices.Min/Max over NaNs of different payloads returning a different NaN than gc (the Go spec only says the result is a NaN; observable through math.Float64bits) |
| Escape | go-escape use rules (Escape.cpp) | provenance semantics: each instruction kind of the use table, any execution path (`Escape.lean`) | if the taint closure reaches no store value, sink or non-noescape call, no memory cell and no sink ever holds the allocation's address | Lean (`no_escape`, `Cycle.cycle_inv`, `Cycle.read_current`) | certificate checking on every compile in the gate: `verify/check -escape` (go-escape) and `verify/ssacheck` (the frontend analysis, same table for SSA), see Per-compile checkers; the go.noescape contract of declarations is assumed. The cycle (slot reuse) rule is proved: `Escape.Cycle.cycle_inv` and `read_current` show that, when the allocation runs again, no instruction reads a value of an older instance. Its SSA hypothesis (each tainted name is defined after the last execution of the allocation) rests on dominance and T3 of `cfg.bend`. The checkers check the cycle clause on every compile |
| Region | region inference (region.go) | one-object pointers; the call's block with region allocations; may/must sets (`Region.lean`) | from a fresh state, every name holding a region pointer is confined, every memory cell holding one is inside a region object, no sink receives one | Lean (`confined`, `init_inv`) | none; the noescape callee contract and the pass's last-use computation are assumed |
| Region (no-scan) | frame regions (frameregion.go), allocated noscan | as Region, plus Z (names defined only by pure) and the noscan call contract ncallOK | every pointer cell of a region object points to a holder (region object or frame object), so the collector loses nothing the region refers to; the counterexample pattern is shown to break NS and to be rejected by the rule | Lean (`confined_ns`, `init_ns`, 2 non-vacuity examples) | the callee contract (a call writes into region cells only holder pointers, which frameregionwrite.go violates) |
| Defer | open-coded defers (opendefer.go) | paths in an acyclic region with a topological numbering; the runner as single steps over a pending bitmask (`Defer.lean`) | defers along any path have increasing numbers (descending = LIFO); under any interruptions the runner makes exactly the pending calls, each once, highest first | Lean (`path_increasing`, `runner_order`, `runner_once`) | tests that share no code with the pass. `TestOpenDeferOrder` (internal/codegen) checks the hypothesis of `path_increasing` on the numbering of `openDefersFor`: if a defer can run after another, it has a higher number, and no open-coded defer is on a cycle. It checks a toy package and every program of tests/run that uses defer, and it rejects three mutant numberings: reversed, by instruction index alone, and by block index in place of reverse postorder. `verify/check -opendefers` (`opendefers.sh` over tests/run) walks every path of each runner and each exit sequence in the emitted MLIR, with the bitmask as its only state. Bits go from the highest down, a bit is cleared before its call, no path returns with a bit pending, and the runner tests the bits that its function sets. Five mutants are rejected. The runtime's re-entry on panic and Goexit is assumed |
| SliceGrow | runtime slice growth (lib/src/runtime/slice.go, msize.go; the cards of the copy, malloc.c and gc.c) | nextslicecap with wrapping 64-bit ints, loop with fuel; roundupsize and sizeClassUp with the size class tables; each case of growslice's switch with uintptr words; rt_card_range (`SliceGrow.lean`) | every exit of nextslicecap returns a capacity >= newLen; roundupsize(x) >= x for every word; when growslice does not panic, no byte count wraps, the copy and the clear stay in the allocation, and the new capacity holds newLen and fits the allocation; every byte that rt_wbmove copies is on a marked card | Lean (`nextslicecap_ge`, `roundupsize_ge`, `grow1_ok`, `growPtr_ok`, `growPow2_ok`, `growAny_ok`, `grow_cards`; tables by decide) | the program `testdata/progs/appendcap.go` (cap >= len, elements kept); pinned: `model/pins.txt` (TestPins); TestSliceGrowTables checks the tables and constants against msize.go and string.go; the allocator's size and memmove are assumed |
| Ring | buffered channel ring (lib/src/runtime/chanring.go, ringPush, ringPop, close bit) | step-by-step transcription, one step per atomic op, the element copy split in two; sequential consistency (`model/ring_test.go`) | exhaustive over all interleavings for capacities 1 to 3, up to 3 senders and receivers: no torn or stale read, no overwrite of a full slot, each value received at most once and as sent at its position, per-sender FIFO per receiver; the original single encoding is caught at capacity 1 | Go test (explicit-state model check), not a proof | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87 |
| Wake | buffered channel blocking (chanring.go, chansendBuf, chanrecvBuf, closechanBuf) | ring operations atomic, c.lock, both wait queues, notify after success, retry after enqueue (`model/wake_test.go`) | exhaustive: with balanced sends and receives every goroutine finishes (no lost wake-up); with a close at any moment no goroutine stays parked and receivers drain every element sent before it; without the retry a wake-up is lost | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87; select is not modeled |
| MapMatch | map control word matches (lib/src/runtime/map.go) | 64-bit words, the control byte invariant (`MapMatch.lean`) | matchEmpty and matchFull are exact; matchH2 reports every byte equal to h2 and never an empty or deleted slot | Lean `bv_decide` (trusts Lean's compiler for the LRAT check) | the functions are transcribed by hand; pinned: `model/pins.txt` (TestPins); growth is not covered |
| RangeLoop | tier0 range loops (backend/tier0/MirBuild.cpp atLeastMinus1 and nonneg, MARMOT_TIER0_RANGELOOP, on by default) | the counter as a signed 64-bit word, the body's i = p + 1 as a wrapping add, the back edge from a block where i < X (`RangeLoop.lean`) | with the counter entering in [-1, 2^63 - 2], i never wraps and is nonnegative, and the back edge keeps that range; each entry case of the code has its lemma (a constant, a value signed less than a word on the edge, a value of at most 62 bits); x + 1 with x nonnegative and signed less than a word does not wrap; the old entry rule (any constant of at least -1, any nonnegative value) is wrong at 2^63 - 1 | Lean (`body_nonneg`, `step`, `entry_const`, `entry_guarded`, `entry_narrow`, `narrow63_wrong`, `add_guarded`, `old_rule_wrong`) | read against the code; `tests/run/opt/rangeloop_maxint` (a dev build under the old rule read s[0] where gc panics, for a constant entry and for an inner counter that enters at the outer index); `tests/run/opt/rangeloop_merge` (a count passed through a merge as n or n + 1: the check goes where n < len guards the add, and stays where nothing does); per compile, `verify/check -tier0decide` re-derives every decided branch (Per-compile checkers) |
| Probe | map probing order (lib/src/runtime/map.go) | probe i at (h + i(i+1)/2) mod 2^k (`Probe.lean`) | the first 2^k probes are pairwise different: every group is visited exactly once | Lean (`probe_injective`) | `model/pins_test.go` TestProbeShape: every probe loop of map.go starts at i = 1, steps i++ and moves by g = (g + i) & mask, and nothing else writes g or i |
| STW | stop-the-world with gc_mu and worldsema, safepoints, SIGURG acks (masked while the handler waits), syscall entry and exit, REQ_EXITSYSCALL, sysmon retake, wakep, the spinning M's phases, rt_ready from an M without a P (runtime/core sched.c, gc.c, lock.c, signal.c) (`model/stw_test.go`) | goroutines run scripts of GCs, rt_gc_stats, syscalls and parks; local run queues empty; GC helpers in `mark_test.go` | the end stays reachable from every state. Before 6ce0382 (at 0a1ba4a): two lost wake-ups found (a syscall exit queued after start_the_world looked for work; rt_ready skipping wakep while the only M is between releasing its P and dropping spinning). At 6ce0382: no stuck state. The double-GC hang (two Ms owning one P: the exit CAS wins on a P that another M took and then took into its own syscall, while p->m names that M, so SIGURG cannot stop the first) is reproduced once the model keeps the stale m->p as the code does; at 3b136e2 (p->m detached during syscalls, set by the CAS winner) no stuck state | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87; the concurrent cycle (MARMOT_GC_CONC=1: two stops, the gc_mu wait as a syscall, the retries after a signal stop) is not modeled; the first model cleared the P of an M in a syscall when its P was taken, which hid the ABA (lesson: model the stale pointers the code keeps) |
| GCConc | the concurrent GC cycle and runtime mutexes (gc.c gc_collect_body with MARMOT_GC_CONC=1; lock.c rt_lock, rt_unlock, rt_lock_nocount; sched.c rt_entersyscall, rt_exitsyscall, retake, handoffp) (`model/gcconc_test.go`) | goroutines run scripts of rt_lock, rt_unlock and allocations past the goal; an M that waits for a runtime mutex keeps its P; a stop of the world is one step | before e4a12d87 the deadlock is found (the holder of a runtime mutex waits for the cycle on gc_mu, the Ms that wait for the mutex keep every P, the collector leaves its mark with no P); at e4a12d87 every goroutine can always finish, and no M waits for a cycle or starts one while it holds a runtime mutex | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins) |
| Mark | parallel marking termination and GC helper start/stop (gc.c drain_parallel, mark_parallel, gc_helper, helpers_start, helpers_wait) (`model/mark_test.go`) | abstract work units, share to one wbuf queue, helpers joining late | when wdone is set no work is left anywhere; the end of marking (collector past helpers_wait, helpers asleep) stays reachable; a mutant without wnidle-- is caught | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87; the 200us sleep and spin are one blocked step |
| Runq | per-P run queue and steal (sched.c runqput, runqputslow, runqget, runqgrab, runqsteal) (`model/runq_test.go`) | ring size 2 or 4, one owner (puts, runnext puts, gets), one thief with stealnext; each atomic access one step | every goroutine runs exactly once (none lost, none twice), including overflow to the global queue and runnext steals; a thief without the head CAS is caught | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87; one thief only |
| Timer | timer wake path (timer.c timer_add, sched.c sched_timer_added, findrunnable: the timer check at its top and the stop loop, wakep) (`model/timer_test.go`) | one M in the stop loop without a P, one goroutine adding the first timer that then parks or runs on without scheduling, wakep's spinner; time abstracted to a due step | the timer is always eventually run by an M with a P; mutants without wakep, or with the wakep skip but no park, lose it | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at e4a12d87; the netpoll wake path is not modeled |
| TimerQ | the timer heap and the fire queue under rt_timer_reset and rt_timer_stop racing a fire (timer.c heap_add, heap_remove, hswap, timer_add, timers_check, timerproc, rt_timer_start, rt_timer_new_stopped, rt_timer_reset, rt_timer_stop) (`model/timerq_test.go`) | goroutines run scripts of start, reset and stop on their own handle; timers_check moves due timers to the fire queue one at a time, timerproc takes its head; a critical section of tlock is one step; time abstracted to a due step; the heap as slots with idx (sifts only permute slots through hswap) | a timer is in at most one of the heap and the fire queue, and at most once in each; every heap slot holds a timer whose idx is that slot; idx is -1 off the heap; the state matches the place; the throws of heap_add and heap_remove never fire. Before 73e1c4dd (reset in two critical sections) the model finds a replacement that fires between them and is then in the heap and the fire queue | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at 73e1c4dd; internal timers (itimer, rt_sleep) are not modeled |
| Preempt | asynchronous preemption against the card rules of the concurrent GC (preempt.c preempt_signal, preempt_sysmon, preempt_trap, rt_preempt_park; sched.c sched_any_async_parked, sched_any_sigstop, rt_gosched; signal.c sigurg; gc.c gc_collect_body; MARMOT_ASYNCPREEMPT=1, MARMOT_GC_CONC=1) (`model/preempt_test.go`) | goroutines mark a card and then skip it until the next call (cardDone); preemption through the stub, the park with async_parked, the resume and the restore; stops of the world at calls or by signal elsewhere; the first stop with the signal-stop retry and the async_parked check, the mark, the second stop | no store that skips the card during a concurrent mark relies on a card marked before that cycle's first stop (1 to 3 goroutines, up to 1.9 million states). Without the async_parked check, or without the signal-stop check, the lost store is found | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at bf9796f1; it assumes async_parked stays set across every safepoint between rt_gosched's return and its clear |
| MapIter | iteration over a map while the loop body deletes, inserts, updates and clears (map.go mapiterinit, mapiterstart, mapiternext, mapdelete, mapassign, grow, resize, insertNew, find, lookup, mapclear) (`model/mapiter_test.go`) | the table with its probe order, the deleted and empty markers, growthLeft and the rehash of grow; the iterator's walk over its own array and its lookup after a rebuild; groups of 2 slots; small integer keys with every assignment of home groups | for every start offset and every body of up to 3 operations: no key is produced twice; a produced key is in the map at that moment, with its current element; every key in the map for the whole loop is produced. The order before 256065cb (the iterator advanced before the body) is caught: a cleared slot is produced after a delete | Go test (model check) | transcription by hand; pinned: `model/pins.txt` (TestPins), read against the code at 256065cb |
| Sink | allocation sinking (allocsink.go) | CFG walks (`bend/sink.bend`, an instance of T3) | b dominates d, d dominates every use, d != b: on every walk at a use, b does not occur after the last d, so each use sees the object of the same execution of b; the at-most-one-d-per-b condition is the pass's own inLoopWithout check | Bend 2 | allocsink.go read against the conditions (useDominator, def dominates d, d != b, inLoopWithout) |
| Poly | Rule P clause 2 (polynomial inductions) | Nat and Int arithmetic (`Poly.lean`) | closed form equals the serial recurrence; halving in 64 bits is exact mod 2^N; halving after truncating to N bits is wrong | Lean | the counterexample reproduces on real output: `testdata/progs/polyinduct16.go` |
| DivConst | tier0 division by constants (backend/tier0/DivConst.h, MirX64.cpp Emitter::divConst, MARMOT_TIER0_DIVCONST=1) | 64-bit words as Nats and Ints; mulhu, mulhs, the shifts as floor division (`DivConst.lean`) | for every dividend: the unsigned magic sequence with and without the add fixup, d >= 2^63 as a compare, powers of two, remainders; the signed magic sequence (h += x for a negative multiplier, then the sign bit) equals Go's truncating division, signed powers of two 2^1 to 2^62; every intermediate value is a word | Lean (`udiv_magic`, `udiv_magic_add`, `udiv_big`, `sdiv_magic`, `sdiv_pow2`, `urem_eq`, `srem_eq`) | `backend/tier0/DivConstCheck.h`: Emitter::divConst lowers a divisor only when okU or okS (the exact conditions UOk and SOk, in 256-bit integers, nothing shared with the magic number code) holds, and keeps the divide otherwise; `divconstcheck_test.cpp` checks 2052158 magic numbers and rejects all 5130395 mutants |

Not proved yet: N3 (an assumption, see its row), N1 (it is a fact about the runtime and LLVM: allocation results, `alloca`
and global addresses are never null), Rule P rows and run time range checks, Rule V loaded
bounds, Rules I, T, M, loop-jam, the runtime models.

## Source pinning of the runtime models

`model/pins.txt` names each runtime function a model or a Lean file transcribes, with a hash
of its tokens (comments and layout do not count). `go test ./verify/model -run TestPins`
fails when a pinned function changes. Then read the model against the new code, fix the model
if it differs, and copy the line the test prints into pins.txt. TestPinsCover fails when a
model's header names a runtime file or a function of a pinned file that has no pin. The mark
`stale` says that the function changed after the model's last commit and nobody has read the
model against that change yet. The first pinning found 23 such functions in 8 models; all are reviewed; only the timer model needed a change (rewritten to the code at e4a12d87). Each
mark is removed only after a review of the model against the change.

## Status of findings

- Rule P polynomial inductions narrower than 64 bits (`testdata/progs/polyinduct16.go`): fixed
  by commit 43d098f ("exact polynomial inductions below 64 bits"), which
  computes binomial(k, 2) from the 64-bit counter as `Poly.binom_halving` proves. The
  program prints the same as stock Go under dev, go dialect and -par (`progs.sh`).

- tier0 range loops (`tests/run/opt/rangeloop_maxint`): a counter that entered at 2^63 - 1
  wrapped to -2^63 in the body and passed the signed loop test, and the bounds check the rule
  had dropped was the only guard. Fixed by the entry bound that `RangeLoop.lean` proves enough.

## Rule P claims the checker cannot re-check

In `backend/test/loops/Inputs/par.go` the checker reports two claims as not re-checkable,
both a store paired with itself under reason `window`:

- `main.escape`: the store `out[py*w+px]` in the loop over `px`;
- `main.rows`: the store `row[c]` (`g[r*w + c]`) in the loop over `c`.

In both the loop's step is a constant (coef 4 bytes) but the offset range [lo, hi] is the
row start `4*w*py` (or `4*w*r`), which depends on the outer loop and on `w`, so the report
says `"lo":"sym","hi":"sym"`. For a self pair the proved condition
(`RuleP.windows_disjoint`) needs only `hi - lo + size <= |coef|`, that is `hi - lo`, which
is 0 here (lo and hi are the same expression). To make such claims checkable the report
needs `span` = hi - lo whenever ScalarEvolution proves it a constant, and for pairs of
different accesses on one base `dlo`, `dhi` (offsets relative to the first access's lo).
The report has all three now; the checker uses them. Since then par.go has 30 loops, 0 problems,
0 claims not re-checkable.

## Per-compile checkers

These checkers re-check the decisions of a pass on real compiler output. Each one shares no
code with the pass it checks, and fails on a change it cannot account for. They show that the
decisions on the checked compiles are instances of the stated rule. They do not show that the
pass is right on other inputs.

| Pass | Checker | Ties | Change detector |
| --- | --- | --- | --- |
| go-bce | `verify/check -report` (corpus.sh) | B1, B2, B3, N1, N2 (Bend), B4 (Lean) | checks in the input against the output |
| go-escape | `verify/check -escape` (corpus.sh) | Escape.lean `no_escape`; the cycle rule is checked, not proved | the stack attribute and go.noescape, input against output; the summaries as a self-consistent claim set |
| frontend escape analysis (escape.go, with the default switches) | `verify/ssacheck`, MARMOT_PASSCHECK=escape | Escape.lean, use table for SSA | every stack decision of a function |
| defer record elision (panics.go, MARMOT_DEFERELIDE, on by default) | `verify/ssacheck`, MARMOT_PASSCHECK=escape | none: an allowlist of instructions that cannot panic, each entry argued in deferelide.go | every frame that drops its defer record: each instruction outside the recover block and each deferred call is on the allowlist, through callees with no defers and no recursion |
| dead initializer removal (staticinit.go, MARMOT_DEADINIT, on by default) | `verify/ssacheck`, MARMOT_PASSCHECK=escape | none: own rules, each argued in deadinit.go | every instruction that a package initializer drops: it cannot panic, no kept instruction uses it, it holds no reference to a value that stays, and it writes only into dropped objects or a variable that no reachable function reads and nothing names by symbol |
| pointer-free sections (noptr.go) | `verify/ssacheck`, MARMOT_PASSCHECK=noptr | gc layout | every variable put in such a section |
| big values (bigval.go, bigread.go) | `verify/ssacheck`, MARMOT_PASSCHECK=bigval | none needed | every copy the load path makes, every big parameter, and every load read in place without a copy (no write can run between the load and a use) |
| card barrier (wb.go, MARMOT_WB=cards) | `verify/check -cards` over all modules of a program (`marmot build -work`) | none: the rule is the collector's (gc.c scan_card) | every pointer store and every copy into memory that may be the heap has a card mark of each pointer word, with no call between them. Exempt: stack slots, globals, the current g, stored values that are allocations or static data, g and sudog pointers (go.nocard, which the checker accepts for those two types only), copies of types without pointers (go.copytype, checked against the descriptor), copies from constant globals. A call to runtime.memmove or slicecopy counts as a copy: it needs go.copytype or a caller on `cards_allow.txt`, where "needs X" requires a reachable call to X (rt_wbmove). typedmemmove copies with memmove when the build has no barrier: no safepoint comes between that check and the copy. Trusted: the C runtime (rt_wbmove and rt_wb_range are its only helpers that store pointers into the heap, and both mark cards) |
| tier0 branch decisions (backend/tier0/MirBuild.cpp decideByDominators: DOMCHECKS, RANGES, RANGELOOP; on by default in dev builds) | `verify/check -tier0decide` (tier0decide.sh), report from MARMOT_TIER0_DECIDE_REPORT=FILE | go-bce B2 (Bend) for dominating facts, RangeLoop.lean for the nonnegative and counter rules | every decided branch, re-derived on the MIR it was decided on, in the order of the walk |

The frontend checkers run inside the compiler, on by default in -release builds
(`MARMOT_PASSCHECK=0` turns them off, `MARMOT_PASSCHECK=all` turns them on in other builds), on the SSA the decision
was made on, and only read: the output is the same with them on or off. A build checks only
the packages it compiles: a -release build with a warm cache checks only what changed, and
-nocache checks every package. They trust what the
frontend knows about code it does not analyze: which body links for a function, the escape
tags of packages compiled elsewhere, and `//go:noescape` on body-less functions.

`verify/check/gate.sh` runs all of them over tests/run and tests/world (the host gate:
`at.sh REV vcheck`). Cost on the Linux host, -j 4: go-escape and go-bce about 13 minutes
without -modules and about 78 minutes with it (CORPUS_J=2, 824 programs, 20,465 modules),
the frontend checkers (dev and release builds) about 40 minutes, the tier0 decisions about 28 minutes (tests/run: 735 programs, 670,034 functions, 2,479,857 decided branches; 4.5 GB peak). The run passes 4 GB of anonymous memory at -j 4 (tests/world release builds), so it runs as a job that is not freezable, or with CORPUS_J=2.

## Certificate checking (go-bce)

`marmot-opt --go-bce='report=FILE'` writes one line per removed check: function, walk index,
rule, and for B2/N2 the dominating check (BCE.cpp), plus an N3 line for each nil check moved to its
base pointer. `verify/check` (plain Go,
no LLVM) reads the MLIR before and after the pass and the report, validates the named rule
for every removal with its own implementation of the rules and its own dominance
computation, and confirms that the report names exactly the checks that disappeared.
`verify/check/corpus.sh` runs it over conformance programs; `go test ./verify/check` has
negative cases that must be rejected. Without `-modules`, corpus.sh checks only the package of
each program. With `-modules`, it also checks every package module of a `-release` build: runtime
and std too. `MARMOT_BCE_REPORT=FILE` makes the backend write its report during that build. The
reports of the checked modules must give the same lines, so the checked modules are the ones the
backend compiled. Over tests/run/core and bench/programs this checks 242,029 removals in 3,001
modules. What this ties: the rule applications BCE.cpp makes on
those programs are instances of the proved rules. It does not show BCE.cpp is right on other
inputs.

## Files

- `bend/nat.bend`, `bend/list.bend`: Nat order and list lemmas.
- `bend/cfg.bend`: walks, dominance, T1, T2, T3.
- `bend/graph.bend`: concrete CFGs, the "only predecessor" check, dominance certificates.
- `bend/word.bend`: words, signed compare, wrapping +1.
- `bend/b2.bend`, `bend/b3.bend`: go-bce rules.
- `lean/RuleV.lean`, `lean/RuleP.lean`, `lean/RuleR.lean`, `lean/Poly.lean`: loop rules.
- `lean/DivConst.lean`: tier0 division by constants.
- `lean/RangeLoop.lean`: tier0 range loop counters.
- `check/`: the go-bce certificate checker and `corpus.sh`.
- `testdata/progs/`: programs generated from the proofs' side conditions, with expected
  output from stock Go; `progs.sh` runs them under marmot (dev, go dialect, -par).
