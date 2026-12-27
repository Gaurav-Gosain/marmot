// MirAlloc.h: register assignment and frame layout for a MIR function.
//
// Positions number the live instructions in block order (a block's start
// first), except that a block that only panics comes right after its one
// predecessor. A call followed by unreachable clobbers nothing. Every value gets an interval from its definition to its last use,
// over the liveness dataflow when it is used in another block; block
// parameters are written by the edge moves at the end of each predecessor.
// A linear scan then gives each interval one register for its whole length:
// a caller saved one when no call (or library call) lies strictly inside it,
// else a callee saved one, else a stack slot. Constants and frame addresses
// are made again at each use and take no register. Slots are 8 bytes and
// shared by intervals that do not overlap.
#ifndef MARMOT_TIER0_MIRALLOC_H
#define MARMOT_TIER0_MIRALLOC_H

#include "Mir.h"

#include <vector>

namespace marmot {
namespace tier0 {
namespace mir {

struct Loc {
  enum K : uint8_t { None, Reg, Slot, Remat } k = None;
  uint8_t reg = 0;
  uint32_t slot = 0;  // spill slot index
};

// One register class: the registers to use, in order of preference.
struct RegClass {
  std::vector<unsigned> caller;  // not preserved by calls
  std::vector<unsigned> callee;  // preserved by calls (saved in the prologue when used)
};

struct TargetRegs {
  RegClass gpr, fpr;
  bool fmaIsCall = false;  // FMA is a call to the C library (x86-64-v2)
  // Two-address integer and scalar floating-point operations (x86-64)
  // may reuse the first input register when its interval ends here.
  bool tieFirst = false;
  // The default of MARMOT_TIER0_TIEBACK: an integer update may keep the
  // register of the loop parameter it replaces.
  bool tieBack = false;
  // The emitter stores and reloads the values of Alloc::saves around calls,
  // so an interval with calls inside may live in a caller saved register.
  bool callSave = false;
  // Parameters of the function without a use get no register (x86-64,
  // MARMOT_TIER0_LEAFREGS=1).
  bool dropUnusedParams = false;
};

struct Alloc {
  std::vector<Loc> loc;        // per value
  uint32_t calleeGpr = 0;      // bit r: callee saved general register r used
  uint32_t calleeFpr = 0;
  uint32_t slots = 0;          // number of 8-byte spill slots
  // Per instruction: whether it is emitted at its user instead (a compare
  // fused into its conditional branch).
  std::vector<char> fused;
  // Input: per value, the register it would best live in (where a call,
  // the return or the prologue moves it), or -1. Taken when free.
  std::vector<int16_t> hint;
  // With TargetRegs::callSave: per value kept in a caller saved register over
  // calls, its slot (~0u for the others); per instruction (a call), the values
  // to store to their slots before it and load after it.
  std::vector<uint32_t> saveSlot;
  std::vector<std::vector<VId>> saves;
  // With stack maps (stackMapsOn): per instruction, callMap is 1 at a call
  // that returns in a function without setjmp; callLive then lists the spill
  // slots that hold a value live across it. The other slots are stale there,
  // and the call's stack map leaves them out of the scan. A call with
  // callMap 0 gets no map (its frame is scanned whole): an empty callLive
  // there would say that no slot is live.
  std::vector<char> callMap;
  std::vector<std::vector<uint32_t>> callLive;
  // At a call with callMap 1: the frame objects that no path from the entry
  // has touched yet (no use of their Op::Frame value, not the call's result
  // buffer). Nothing points into them and nothing wrote them: stale stack.
  std::vector<std::vector<uint32_t>> callDeadObjs;
};

// MARMOT_STACKMAPS=1: MIR functions get a stack map at each call (MirEmit.h
// StackMaps).
bool stackMapsOn();

bool isCall(const Inst &in, const TargetRegs &t);
void allocate(const Func &f, const TargetRegs &t, Alloc &a);

// MARMOT_TIER0_ALLOCCHECK=1. The emitter supplies its target and whether
// r10 holds values instead of move cycles. Tests can inspect a rejection
// without aborting or constructing an MLIR function.
extern const bool allocCheckOn;
std::string allocationError(const Func &f, const Alloc &a, Target target, bool r10, llvm::StringRef name);
void verifyAllocation(const Func &f, const Alloc &a, Target target, bool r10);

} // namespace mir
} // namespace tier0
} // namespace marmot

#endif
