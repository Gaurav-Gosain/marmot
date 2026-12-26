// Parallel moves for MIR edges, parameters, calls and returns.
#pragma once

#include <cstddef>
#include <cstdint>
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

// Performs the moves as if all sources were read first. Destinations must
// be disjoint and memory bases must stay fixed. A copy at the same address
// must not widen its source. Cycles require whole places. The emitters use
// Mem only as input or only as output in any one assignment set.
// The target must preserve the cycle place across other moves.
inline void parallelMove(std::vector<Move> moves, MoveOps &ops) {
  std::vector<Move> pending;
  pending.reserve(moves.size());
  for (Move &m : moves)
    if (m.dst.k != Place::None && m.src.k != Place::None && !m.dst.same(m.src)) pending.push_back(m);
  while (!pending.empty()) {
    bool done = false;
    for (std::size_t i = 0; i < pending.size(); i++) {
      const Place &d = pending[i].dst;
      bool read = false;
      for (std::size_t j = 0; j < pending.size() && !read; j++)
        if (j != i && d.overlaps(pending[j].src)) read = true;
      if (read) continue;
      ops.move(d, pending[i].src);
      pending.erase(pending.begin() + long(i));
      done = true;
      break;
    }
    if (done) continue;
    // Every destination is still to be read: a cycle. A move d <- s between
    // two general registers, s itself a destination still to be written,
    // that the target swaps: d gets its value, and s the old value of d, so
    // the readers of d read s and the readers of s read d from then on (a
    // cycle of k registers takes k-1 swaps). s must be a destination: a
    // register that only a move reads keeps its value.
    bool swapped = false;
    for (std::size_t i = 0; i < pending.size() && !swapped; i++) {
      Place d = pending[i].dst, s = pending[i].src;
      if (d.k != Place::Reg || s.k != Place::Reg || d.fp || s.fp) continue;
      bool sDst = false;
      for (const Move &m : pending) sDst |= m.dst.same(s);
      if (!sDst || !ops.swap(d.reg, s.reg)) continue;
      pending.erase(pending.begin() + long(i));
      for (Move &m : pending)
        if (m.src.same(d))
          m.src = s;
        else if (m.src.same(s))
          m.src = d;
      for (std::size_t j = 0; j < pending.size();)
        if (pending[j].dst.same(pending[j].src))
          pending.erase(pending.begin() + long(j));
        else
          j++;
      swapped = true;
    }
    if (swapped) continue;
    // Each remaining source reads at most one destination, and every
    // destination has a reader. Thus these moves form disjoint cycles.
    // Save the first destination and redirect its reader. This opens a
    // chain of ready moves ending at the scratch read, so the scratch
    // is free again before we can get stuck on another cycle.
    Place d = pending[0].dst;
    bool fp = false;
    for (const Move &m : pending)
      if (d.overlaps(m.src)) fp = m.src.fp;
    Place t = ops.cyclePlace(fp);
    Place from = d;
    from.fp = fp;
    ops.move(t, from);
    for (Move &m : pending)
      if (d.overlaps(m.src)) m.src = t;
  }
}

} // namespace mir
} // namespace tier0
} // namespace marmot
