# tier0: a direct code generator for dev builds

tier0 turns the backend's lowered module (the llvm dialect, after the go passes, go-to-llvm,
aggregate copies and the debug scope pass) straight into a relocatable object, without LLVM IR,
the LLVM optimizer or LLVM instruction selection. It exists for build time: the edit loop in dev
mode must be on par with `go build`, and LLVM at its fastest setting may not get there for cold
builds. Release builds and the background tier 1 keep using LLVM.

## Goals

- Throughput: at least 10 times faster than LLVM -O2 per function, measured from the lowered
  module to object bytes (the baseline to beat is LLVM at -O0 with FastISel or GlobalISel on the
  same input).
- Code: no worse than about 2 times slower than LLVM -O2 on the benchmark programs; correctness
  first, code quality second.
- Drop-in objects: same symbol names, linkage, sections and C calling convention as LLVM's
  objects, so tier0 and LLVM objects link together and with the runtime library, and every
  function can fall back to LLVM on its own.
- arm64 (Mach-O) first, then x86-64 (ELF, Mach-O).

## Interface

```
namespace marmot::tier0 {
// Emits the functions of module into a relocatable object at outObject and their pc table
// fragment (format of Pcln.h) into fragment. Functions it cannot compile are listed in
// fallback; the backend compiles those with LLVM into a second object. Returns false only
// on an internal error (err set).
bool emit(mlir::ModuleOp module, const std::string &outObject, std::string &fragment,
          std::vector<std::string> &fallback, std::string &err);
}
```

Selected with `--tier0` (implies -O 0); the backend's option key covers it, so cached objects
of the two tiers never mix.

## What the input looks like

One `builtin.module` of llvm dialect operations, close to LLVM IR:

- `llvm.func` with block arguments for phis, `llvm.mlir.global` (constants, zero initialized
  data, initializers built from constant expressions), `llvm.mlir.addressof`.
- Integer and float arithmetic, comparisons, `select`, casts (zext, sext, trunc, bitcast,
  ptrtoint, inttoptr, int/float conversions), `getelementptr` (constant and variable indices
  over structs and arrays), `load`, `store`, `alloca`.
- Control flow: `br`, `cond_br`, `switch`, `return`, `unreachable`.
- Calls: direct, indirect, to runtime functions (`rt_*`) and to other packages.
- Aggregates: first class struct values in arguments, results, `extractvalue`, `insertvalue`.
- Intrinsics: memcpy, memmove, memset, fma, and through `llvm.call_intrinsic` ctpop, ctlz,
  cttz, bswap, bitreverse, fshl, fshr, the saturating float to i64 conversions and
  frameaddress(0).
- i128 as a local value (16-byte slot, low word first): zext, sext, trunc, constants, add,
  sub, mul, and, or, xor and shifts, the shape math/bits produces. i128 in calls, memory
  or comparisons falls back.
- Atomics: `atomicrmw`, `cmpxchg`, `fence`, atomic loads and stores.
- Locations on operations, turned into line tables by the debug scope pass.

Anything else makes the function fall back to LLVM.

## Rules the code must follow (matching the LLVM path)

- A frame record (frame pointer and return address pair) in every function that is not a leaf:
  the runtime walks frames and counts them for recover.
- Never merge or fold functions, never tail call (stack traces and recover depend on frames).
- Calls stay calls: no inlining of runtime functions (the LLVM path's available_externally
  copies of rtcore.bc are an optimization only).
- `marmot_gpu_for` calls are lowered to false (CPU path).
- Package init functions need no special treatment (tier0 does not optimize).
- The garbage collector scans goroutine stacks and the registers saved at a stop
  conservatively, so any register assignment is safe for the GC; there are no stack maps.

## Design

Single pass per function, no IR of its own:

1. Scan the function once: number the values, record the last use of each value in block
   order, collect block arguments and the edges that feed them, and size the frame (allocas,
   spill slots, outgoing argument area).
2. Register assignment, in two steps:
   - first version: every value has a stack slot; within a block, values stay in a small set
     of scratch registers while they are live and not clobbered by a call (a baseline JIT
     approach). Simple, robust, and enough to pass the conformance tiers.
   - second version: linear scan over the block order with the recorded last uses, callee
     saved registers for values live across calls, spill on pressure.
3. Instruction selection by direct emission: one function per operation kind writes machine
   words through small encoders (arm64: fixed 32-bit instructions; x86-64: a minimal encoder for
   the instructions used). Constants fold into immediates where the encoding allows.
4. Block arguments: parallel moves on each edge (with a cycle breaker through a scratch
   register), critical edges split by emitting the moves in a stub.
5. Calls follow the platform C convention as LLVM lowers it, including how LLVM passes first
   class aggregates (each field in its own register, in order, falling back to the stack the way
   LLVM's calling convention does) and multi-register struct returns. On Darwin arm64, pieces
   past x7 / v7 go on the stack packed at their natural size and alignment; a top-level array
   of all i64 / ptr, all f32 or all f64 is a block, all in registers or all on the stack with
   the rest of its register class marked used. A result with more than 8 pieces of either
   class is returned through a pointer in x8. test/abi_gen.py checks this against LLVM with
   random signatures in both call directions. On x86-64 (SysV, ELF), every piece is assigned
   on its own: integers to rdi, rsi, rdx, rcx, r8, r9, floats to xmm0-7, the rest to 8-byte
   stack slots. Results use rax, rdx, rcx and xmm0, xmm1, then the x87 st0, st1 for a third
   and fourth float; anything larger goes through a pointer in rdi, returned in rax. An i1
   piece arrives with its other bits undefined and is masked. test/xpack.sh builds the same
   tests for an x86-64 Linux machine.
6. Object writer: Mach-O MH_OBJECT (arm64: `__TEXT,__text`, `__DATA,__data`, `__DATA,__const`,
   zero fill, relocations BRANCH26, PAGE21/PAGEOFF12, GOT_LOAD_* for imports, UNSIGNED for data
   pointers), then ELF (R_AARCH64_*, R_X86_64_*). Symbols with the same names and linkage as
   LLVM's objects. Compact unwind entries are not needed (no exceptions) but are cheap to add if
   the linker or a profiler wants them.
7. Line information: the pc table fragment is written directly (pc offsets per function from
   the operation locations), so no DWARF is produced or parsed in dev mode. DWARF line tables
   can be added later for debuggers.

## Code layout

- `Common.*`: type layout, symbol names, unsupported constructs.
- `Abi.*`: argument and result assignment per target (Darwin arm64, x86-64 SysV).
- `Module.*`: globals, the functions on threads, the pc table fragment, what is left for LLVM.
- `Middle.*`: `FuncPlan`, the target independent decisions for one function: operations
  emitted at their users (fused compares, folded GEPs, lazy loads and aggregate arguments),
  decided nil checks and dead blocks, linear scan register assignment over a target's
  register sets, the frame layout with slots shared by values that are not live together, and
  stack maps. An improvement there reaches every target.
- `EmitArm64.cpp`, `EmitX64.cpp`: the emitters, deriving from `FuncPlan`; they own instruction
  selection, encoding and target peepholes only.

## MIR (default on, MARMOT_TIER0_MIR=0 turns it off)

The second code generator, on its own IR (`Mir.h`), for both targets:

- `MirBuild.cpp`: the llvm dialect function to MIR. Every aggregate value (struct, array, i128)
  becomes its scalar pieces in flatten order, so `extractvalue` and `insertvalue` cost nothing,
  an aggregate load turns into a load per piece that is used, calls and returns pass pieces
  where the calling convention wants them, and an aggregate load whose only use is a store is
  one memory copy. On the way: copies forwarded, constants folded, identities applied, pure
  operations shared within a block (CSE), constant offsets folded into loads and stores,
  unused pure operations removed. Functions with an aggregate of more than 64 pieces (32 with MARMOT_TIER0_PIECES64=0), i128 in
  calls or compares, or an operation MIR lacks take the older emitters (per function).
- `MirAlloc.cpp`: liveness over the blocks and one interval per value; a linear scan gives
  each interval a caller saved register when no call lies strictly inside it, else a callee
  saved one, else an 8-byte spill slot (slots shared by intervals that do not overlap).
  Constants and frame addresses are made again at each use. Compares used only by the branch
  of their block are emitted at the branch. Functions that call `rt_setjmp` keep every value
  in memory.
- `ParMove.h` orders parallel moves for edges, arguments, results, returns and incoming
  parameters. It breaks cycles with a swap, a scratch register or a temporary slot.
- `MirEmit.*` handles block order, stack maps and the optional check in `ParMoveCheck.h`.
- `MirArm64.cpp`, `MirX64.cpp`: the emitters. Floats live in FP registers.

`MARMOT_TIER0_MOVECHECK=1` enables a check for each set of parallel moves. The check is off
by default. It replays moves and swaps with a distinct token for each input byte.
It compares the destinations with the values that the sources held before the first move.
It also checks for writes outside the destinations and cycle scratch space.
On failure, the compiler prints the function, step and assignments, then stops.
Step zero indicates invalid input. The step after the last operation can indicate a missing move.
The check covers the operations that the resolver requests. It does not decode machine instructions.

### Checking register allocation

`MARMOT_TIER0_ALLOCCHECK=1` checks each MIR function after allocation and before frame layout.
The check is off by default. A failure identifies the function, instruction and value, then stops compilation.

`MirAllocCheck.cpp` reads only the allocation result. This includes locations, fused comparisons, callee save masks,
call saves and stack maps. The checker derives uses, definitions and predecessors from MIR.
It uses no allocator intervals, liveness, hints or use counts.
It derives clobbers from the target ABI and excludes the fixed registers that each emitter uses for instructions and moves.

Each value has one location. The checker works backward from each read, recording the value required in that register or slot.
A definition satisfies the requirement. A write of another value fails the check.
At a branch, the requirements of all successors must hold together. A worklist repeats this check through loops until requirements stop changing.
Each edge reads all arguments before writing any block parameter. The prologue must supply every remaining value at entry.
The checker permits a two-address result to replace its first input only when no later use needs the old value.
It checks the defining instruction of each rematerialized constant and frame address.

The checker reverses x86-64 reloads, result writes, call clobbers, argument reads and saves in that order.
Both targets call memory helpers. Only x86-64 calls a helper for a fused multiply-add.
Every live spill or save slot must appear in `callLive` when a map restricts scanning.
This includes integers that can hold pointers. Callees preserve live registers in scanned storage.
Functions that call `rt_setjmp` use slots and whole-frame scanning.
The check covers value locations. Frame object lifetime analysis, stack map encoding and machine instruction encoding are separate.

Build the standalone target `tier0-alloc-test` to test incorrect assignments.
Run the executable from the build directory. It checks each original allocation before changing one part and checking the diagnostic.

### MIR optimizations

The following four optimizations are on by default. Set a switch to `0` to disable that optimization.

`MARMOT_TIER0_TIEFP` extends the x86-64 `MARMOT_TIER0_TIE` optimization to scalar floating-point addition, subtraction, multiplication and division.
The result can reuse the first input register at its last use. Operand order stays the same.
Setting `MARMOT_TIER0_TIE=0` also disables this optimization.

`MARMOT_TIER0_EDGEFALL` lets x86-64 branch directly to a block when each argument already occupies its destination.
This can remove an extra jump on the other path.

`MARMOT_TIER0_CMP32` uses a 32-bit comparison for 32-bit integers on x86-64.
It skips sign extension and accepts all 32-bit constants as immediate operands.

`MARMOT_TIER0_TIEBACK` lets an integer update reuse the register of a loop parameter on x86-64 and arm64.
It is off by default on arm64. Set it to `1` there to enable it.
The update must make the last read of that parameter in the block.
The block must jump directly to the header and pass the result back as that parameter.
The allocator keeps the parameter's register through its full interval, including any loop exit.
It rejects the tie if a call can clobber the result before the jump.

The next four optimizations are on by default on x86-64. They have no effect on arm64.
Only the exact value `0` disables an optimization.

`MARMOT_TIER0_INTCMP` folds integer self-comparisons in the Go front end.
The front end knows the Go type and preserves the instruction that produced the value.
This also applies to release builds. MIR drops unreachable branches and uses conditional moves for integer minimum and maximum.
Both values must already exist. The extra block must contain only a jump.

`MARMOT_TIER0_STRINGEQ` calls `runtime.memequal` in development builds after the string lengths match.
Ordering comparisons and release builds keep `runtime.cmpstring`.
The release pass recognizes that call when it removes temporary string copies.

`MARMOT_TIER0_FIELDS` forwards integer words in small frame objects.
Each object must contain only 64-bit integers. All uses must access known words directly.
Reads after the first straight-line region keep their stores.
The pass removes writes only when stores cover every word and precede each read of that word.
For repeated reads through a block parameter, it keeps the first load and requires the same offset and width.
Calls, barriers, volatile or atomic accesses and unknown addresses stop forwarding.
The allocation checker traces each copy to its source and checks each omitted zero for a complete overwrite.

`MARMOT_TIER0_SCALED` uses scaled addresses for elements of three words.
One LEA computes three times the index. Each access scales this result by eight.
A constant in a 64-bit index can move into the displacement if it fits.
Integer multiplication uses an immediate operand when the constant fits the instruction.

The next six optimizations are on by default on x86-64. Set a switch to `0` to disable the optimization.
These switches have no effect on arm64.

| Switch | Effect |
| --- | --- |
| `MARMOT_TIER0_FOLDLOAD` | Use a memory operand for integer multiplication and floating-point addition or multiplication. |
| `MARMOT_TIER0_CMPBYTE` | Compare a byte in memory for equality or inequality. |
| `MARMOT_TIER0_MEMADD` | Add a 32-bit or 64-bit integer directly to memory. |
| `MARMOT_TIER0_FRAMECOPY` | Copy large values from the frame and read argument words during parallel moves. |
| `MARMOT_TIER0_DECFLAGS` | Reuse the zero flag when a branch tests a decrement. |
| `MARMOT_TIER0_LOOPBOUNDS` | Use constant loop limits to prove bounds checks. This requires `MARMOT_TIER0_DOMCHECKS`. |

The first three switches require a single use of the load. They exclude atomic and volatile accesses.
A folded instruction keeps the source line of the load. The allocator sees the base and index before it assigns registers.
A comparison in memory can move to the branch only when the branch immediately follows it.
A memory add requires the same address and width for the load and store.
The load, add and store must have the same known source file and line.
The instruction can fault on either the read or the write.
It can cross an unconditional jump to a block with one predecessor and no parameter moves.

Frame transfers require at least eight contiguous 64-bit words without pointers or padding.
The source must fit in one frame object. A call must immediately follow the argument loads.
A bulk copy preserves overlap and can cross one unconditional jump after the compiler removes a guard.
Functions that can return twice keep the original transfers.

The loop check uses the smallest incoming length, including lengths that exchange places on a back edge.
Each counter must start at a nonnegative constant. A signed comparison must prevent each unit increment from wrapping.
The compiler keeps the check if an intermediate value can become negative or exceed the signed 64-bit limit.

`MARMOT_TIER0_DOMCHECKS` (on by default, =0 off) decides a conditional branch on a compare that a
dominating branch already decided: a block with one predecessor knows the compare of the edge
into it, every block knows what its dominators knew, and a compare with the same predicate and
operands (or swapped operands, or the inverse predicate) is decided; constants match by value.
A signed order whose smaller side is nonnegative also gives the unsigned order, so the
unsigned bounds check after a signed loop test is decided. Nonnegative: constants with the
sign bit clear, values narrower than 64 bits, and a block parameter whose incoming values are
such values, itself, or itself plus 1 computed where it is signed less than something.
The nil and bounds checks in loop bodies on values checked before the loop go away with their
panic blocks. Without it, only a nil check whose block has one earlier predecessor is decided.

`MARMOT_TIER0_ROTATE` (on by default for x86-64, off for arm64; =1 on, =0 off) tests loops at the bottom: a loop header goes right after its
latch, the live predecessor with the highest index that branches to it, when the header ends in a
conditional branch whose index-next target (the body) is reached without block arguments. The
latch falls into the test, and the test branches back to the body: one taken jump less per
iteration, one more at loop entry. Only the emit order changes (`emitOrder` in MirEmit).
`MARMOT_TIER0_ROTFIX` (on by default, =0 off): a moved header whose body is the false edge (a
bounds check, the panic on the true edge) branches back on the inverted condition. With =0, it
branches to the panic and jumps back to the body.
`MARMOT_TIER0_LOOPALIGN=N` (default off; N a power of two from 8 to 64) starts the body of a rotated
loop at an N-byte boundary when its only predecessor is the header. No block falls through into
it, so the padding (nops: multi-byte on x86-64) never runs. On the Mac, iface's ROTATE loss
(1.132 s against 0.998 s) went away with 16 (0.992 s): the loss was the loop's placement.
`MARMOT_TIER0_LOOPINV=1` (default off) removes the entry jump of a rotated loop. A block that
jumps to the header and is followed by the body gets the edge moves and a copy of the header's code
in place of the jump. It falls into the body or branches to the exit, and runs the LOOPALIGN
padding as nops. After the edge moves the machine is in the header's entry state, and the copy
uses the same registers, so it is the jump. The header has at most 16 instructions and no call.
The copies of a function take at most a tenth of its instructions (at least 16). The copy also replaces
the last branch of a conditional branch into the header (its fall-through side), never a taken side.
`MARMOT_TIER0_EDGESTUB=1` (default off) moves the edge moves of a conditional branch out of line when
its other target is the next block, reached without moves, and the edge with moves leaves the
innermost loop (in index order) that holds the next block. The branch goes on the inverted condition
to a stub after the last block (the moves, then a branch to the target) and falls into the next
block. quicksort's inner loop `for a[i] < p { i++ }` then takes one branch per iteration instead
of two. An edge with moves that stays in the loop keeps its moves inline, since a stub costs two
taken branches each time its edge runs.

`MARMOT_TIER0_LEAFREGS` (x86-64, on by default, =0 off) makes r10 a fifth caller saved register for
values. Move cycles then go through xchg between general registers, or else the 8-byte temporary
slot. fshl and fshr narrower than 64 bits reduce the amount with and when the width is a power
of two, and divide by the slot otherwise. Parameters without a use take no register.

`MARMOT_TIER0_INLCONST=1` (opt-in) leaves constants and symbol addresses out of the 24-operation limit of
leaf inlining (at most 32 of them). They cost no instruction where they are used. The frontend
lowers each Go shift with two compares and selects and their constants. So
net/textproto.validHeaderFieldByte, a 128-bit mask test called once per header byte, has 26
operations, 10 of them constants, and stayed a call. Leaf inlining stays within one module, so
wrappers in other packages (sync/atomic) are still calls.

`MARMOT_TIER0_DIVCONST` (on by default, x86-64; `=0` turns it off) divides by a constant above 1 without
div or idiv. perfcmp dev at the flip: geomean 0.936, iface 0.658, spectralnorm 0.751, fannkuch 0.892.
Powers of two take shifts, with a sign fix for signed division. Other divisors take a multiply by
the magic number (Granlund and Montgomery), and unsigned divisors of 2^63 and more take a compare.
A remainder is x - q * d. The operands arrive widened to 64 bits, so the 64-bit forms serve every
width. DivConst.h holds the magic numbers and a model of the steps. test/divconst_test.cpp checks
the model against div and idiv for every divisor from 2 to 65536 and for random pairs.
DivConstCheck.h checks each magic number against the conditions under which
verify/lean/DivConst.lean proves the steps exact for every dividend. The emitter checks them per
constant and keeps the divide when one fails.

`MARMOT_TIER0_MIR_BISECT=LO-HI` limits MIR to the functions whose name hash (FNV-1a mod 4096)
falls in the range, to find a miscompiled function; `TIER0_MIR_WHY=1` prints why a function
did not take MIR, `TIER0_MIR_STATS=1` the coverage, `TIER0_MIR_DUMP=1` the MIR,
`TIER0_MIR_TIME=1` the time per phase (arm64).

## Fallback and rollout

Every function either compiles completely in tier0 or is listed for LLVM. Coverage grows by
operation kind; the conformance suite runs with `--tier0` and every failure is either a fixed
bug or a function that falls back. A debug switch forces fallback for named functions so a
miscompile can be bisected to one function.

## Milestones

1. Measurement of LLVM at its fastest on the same inputs (fmt hello, a tests/world module, the
   compiler itself), per phase, and of tier0's throughput on its first subset: the numbers to
   beat.
2. hello and the core conformance tier through tier0 (arm64, Mach-O), the rest falling back.
3. All conformance tiers through tier0 with no fallback on the benchmark programs; code speed
   measured against -O2 and -O0.
4. ELF and x86-64.

## Testing

`sh test/run.sh <tier0-run> <llvm bin dir>` runs the intrinsic, i128 and random ABI tests
(arm64); `sh test/xpack.sh <tier0-run> <llvm bin dir> <dir>` packs them for x86-64 Linux.

- Unit tests per operation kind: small modules compiled by tier0 and by LLVM, linked into one
  program, results compared (this also checks the calling convention in both directions).
- The conformance suite with `--tier0`, and differential runs against the LLVM objects.
- Object files checked with the system tools (otool, nm, objdump) and linked with the normal
  link step.
