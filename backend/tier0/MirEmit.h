// MirEmit.h: what the MIR emitters of every target share: the parallel move
// (edges, call arguments and results, returns, incoming parameters) over
// abstract places, ordered so that no source is overwritten before it is
// read, with cycles broken through one scratch register per class.
#ifndef MARMOT_TIER0_MIREMIT_H
#define MARMOT_TIER0_MIREMIT_H

#include "MirAlloc.h"

#include "llvm/ADT/StringMap.h"

#include <string>

#include <vector>

namespace marmot {
namespace tier0 {
namespace mir {

// A place a move reads or writes.
struct Place {
  enum K : uint8_t {
    None,   // nothing (an undefined source, or a result nobody uses)
    Reg,    // register reg of class fp
    Slot,   // spill slot
    Mem,    // [base + off], size bytes (stack arguments, incoming or outgoing)
    Remat,  // the value of instruction inst (a constant or frame address), sources only
  } k = None;
  bool fp = false;
  uint8_t reg = 0;
  uint8_t size = 8;
  uint32_t slot = 0;
  unsigned base = 0;
  int64_t off = 0;
  uint32_t inst = 0;

  static Place reg_(unsigned r, bool fp) {
    Place p;
    p.k = Reg;
    p.reg = uint8_t(r);
    p.fp = fp;
    return p;
  }
  bool same(const Place &o) const {
    if (k != o.k) return false;
    switch (k) {
    case Reg: return reg == o.reg && fp == o.fp;
    case Slot: return slot == o.slot;
    case Mem: return base == o.base && off == o.off;
    default: return false;
    }
  }
  // Whether writing this place may change what o reads.
  bool overlaps(const Place &o) const {
    if (k == Reg && o.k == Reg) return reg == o.reg && fp == o.fp;
    if (k == Slot && o.k == Slot) return slot == o.slot;
    if (k == Mem && o.k == Mem) return base == o.base && off < o.off + o.size && o.off < off + size;
    return false;
  }
};

struct Move {
  Place dst, src;
};

// What a target provides for moves.
class MoveOps {
public:
  virtual ~MoveOps() = default;
  // Copies src to dst; at most one of them is not a register, unless the
  // target goes through scratch (it may use its move scratch registers).
  virtual void move(const Place &dst, const Place &src) = 0;
  // A register of class fp no value lives in and no move names: the cycle
  // breaker.
  virtual unsigned cycleScratch(bool fp) = 0;
  // Where a cycle of class fp keeps its first value: cycleScratch by default.
  // A memory place works too (the target moves memory to memory itself).
  virtual Place cyclePlace(bool fp) { return Place::reg_(cycleScratch(fp), fp); }
  // Exchanges two general registers in one instruction when the target can
  // (false: it cannot, and nothing was emitted).
  virtual bool swap(unsigned, unsigned) { return false; }
};

// Stack maps of one function (MARMOT_STACKMAPS=1), for the pc table
// (ModuleGen::Lines): per call that returns, the frame words the collector
// scans while the call runs. A frame is fp - 8 * frameSize/8 .. fp (fp = sp
// + frameSize after the prologue); word i is at fp - 8 * (i + 1). Every word
// is scanned except the spill slots that hold no live value across the call
// (Alloc::callLive). Values in registers are not in the map: a callee saved
// register is scanned where a callee saves it, and the frame keeps no save
// information, so the runtime never skips those slots. A call whose map
// scans every word gets no site: the frame is then scanned whole anyway.
struct StackMaps {
  std::vector<std::pair<uint32_t, std::string>> maps;
  std::vector<std::pair<uint64_t, uint32_t>> sites;
  llvm::StringMap<uint32_t> ids;
  // The call ends at retOff (from the function start).
  // dead: the sp offset and size of each frame object the call's map leaves
  // out (Alloc::callDeadObjs).
  void add(uint64_t retOff, uint64_t frameSize, uint64_t slotBase, uint32_t slots, const std::vector<uint32_t> &live,
           const std::vector<std::pair<uint64_t, uint64_t>> &dead = {});
};

// Performs the moves as if all sources were read first.
void parallelMove(std::vector<Move> moves, MoveOps &ops);

// Loops tested at the bottom: MARMOT_TIER0_ROTATE=1 on, =0 off, unset dflt
// (on for x86-64, off for arm64).
bool rotateOn(bool dflt);

// The order the emitters write the blocks in: index order, except that with
// rotate a loop header H goes right after its latch L, the live predecessor
// of H with the highest index, when L ends in a branch to H, H ends in a
// conditional branch, and H's next live block in index order (the body
// start, at most L) is one target, reached without block arguments. The
// latch then falls into the test and the test branches back to the body: a
// taken jump less per iteration, one more at loop entry. Only the layout
// changes: MirAlloc numbers the blocks in index order and its intervals
// cover every block boundary where a value is live, so any order is sound.
// The result lists every block once (dead ones too, which the emitters skip).
// On by default, MARMOT_TIER0_ROTFIX=0 off: see the emitters' CondBr.
bool rotFixOn();

// MARMOT_TIER0_LOOPALIGN=N (opt-in; N a power of two from 8 to 64, else off):
// the body of a rotated loop starts at an N-byte boundary when its only
// predecessor is the header. The padding is nops: it runs only when
// MARMOT_TIER0_LOOPINV copies the header into the entry, which then falls
// into the body.
unsigned loopAlign();
// Per block: whether it is such a body (loopBody as emitOrder filled it).
std::vector<char> alignedBodies(const Func &f, const std::vector<uint32_t> &loopBody);

// MARMOT_TIER0_LOOPINV=1 (opt-in): an entry edge into a rotated header H
// (a Br from a block P that the body follows in the emit order) gets a copy
// of H's code in place of the jump to H, so the entry falls into the body or
// branches to the exit. After P's edge moves the machine is in H's entry
// state, and the copy runs the same instructions with the same registers as
// H, so it is the jump. Only the pc rows (H's lines again) and the branch
// layout differ. invHeaders gives, per block, the number of live
// instructions of such a header that the copy may take (0: none): a rotated
// header of at most 16 of them, with no call (a call's return address would
// need a stack map of its own).
bool loopInvOn();

// MARMOT_TIER0_EDGESTUB=1 (opt-in): a CondBr whose next block in the emit
// order is one target, reached without moves, and whose other edge has moves
// and leaves the innermost loop the next block is in, branches on the
// inverted condition to a stub after the function's last block and falls into
// the next block. The stub does the edge moves and branches to the target.
// Nothing runs between the jcc and the stub, so the stub is the edge; nothing
// in it reads the flags.
bool edgeStubOn();
// Per block, the innermost loop that holds it in index order: [h, l] for a
// header h and its last latch l (the live predecessor of h with the highest
// index at or above h), {~0u, ~0u} outside every loop.
std::vector<std::pair<uint32_t, uint32_t>> innermostLoops(const Func &f);
// Whether a CondBr in block b may fall into stay and stub the edge to leave:
// stay is in b's innermost loop and leave is outside it.
bool edgeStubOk(const std::vector<std::pair<uint32_t, uint32_t>> &loops, uint32_t b, uint32_t stay, uint32_t leave);
std::vector<uint16_t> invHeaders(const Func &f, const std::vector<uint32_t> &loopBody);
// The copies' budget in instructions for one function: a tenth of its live
// instructions, at least one header's worth.
uint32_t invBudget(const Func &f);

// loopBody, when given, gets one entry per block: the body of a rotated loop
// header (emitted after its latch), ~0u for every other block.
std::vector<uint32_t> emitOrder(const Func &f, bool rotate, std::vector<uint32_t> *loopBody = nullptr);

} // namespace mir
} // namespace tier0
} // namespace marmot

#endif
