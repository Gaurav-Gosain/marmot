// MirEmit.cpp: see MirEmit.h.
#include "MirEmit.h"

#include <algorithm>
#include <cstdlib>

namespace marmot {
namespace tier0 {
namespace mir {

void parallelMove(std::vector<Move> moves, MoveOps &ops) {
  std::vector<Move> pending;
  pending.reserve(moves.size());
  for (Move &m : moves)
    if (m.dst.k != Place::None && m.src.k != Place::None && !m.dst.same(m.src)) pending.push_back(m);
  while (!pending.empty()) {
    bool done = false;
    for (size_t i = 0; i < pending.size(); i++) {
      const Place &d = pending[i].dst;
      bool read = false;
      for (size_t j = 0; j < pending.size() && !read; j++)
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
    for (size_t i = 0; i < pending.size() && !swapped; i++) {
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
      for (size_t j = 0; j < pending.size();)
        if (pending[j].dst.same(pending[j].src))
          pending.erase(pending.begin() + long(j));
        else
          j++;
      swapped = true;
    }
    if (swapped) continue;
    // Else keep the first destination's value in the cycle place; its
    // readers read that.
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

// MARMOT_TIER0_ROTATE: 1 on, 0 off, unset the target's default (dflt).
bool rotateOn(bool dflt) {
  static const char *e = getenv("MARMOT_TIER0_ROTATE");
  if (e && *e == '1') return true;
  if (e && *e == '0') return false;
  return dflt;
}

// A rotated header whose body is the false edge branches back on the inverted
// condition (on by default, MARMOT_TIER0_ROTFIX=0 turns it off).
bool rotFixOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_TIER0_ROTFIX");
    return !(e && *e == '0');
  }();
  return on;
}

unsigned loopAlign() {
  static const unsigned n = [] {
    const char *e = getenv("MARMOT_TIER0_LOOPALIGN");
    unsigned v = e ? unsigned(atoi(e)) : 0;
    return v >= 8 && v <= 64 && !(v & (v - 1)) ? v : 0u;
  }();
  return n;
}

std::vector<char> alignedBodies(const Func &f, const std::vector<uint32_t> &loopBody) {
  std::vector<char> out(f.blocks.size(), 0);
  for (uint32_t h = 0; h < loopBody.size(); h++) {
    uint32_t b = loopBody[h];
    if (b < out.size() && f.blocks[b].preds.size() == 1 && f.blocks[b].preds[0] == h) out[b] = 1;
  }
  return out;
}

bool loopInvOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_TIER0_LOOPINV");
    return e && *e == '1';
  }();
  return on;
}

std::vector<uint16_t> invHeaders(const Func &f, const std::vector<uint32_t> &loopBody) {
  std::vector<uint16_t> out(f.blocks.size(), 0);
  for (uint32_t h = 0; h < loopBody.size() && h < out.size(); h++) {
    if (loopBody[h] == ~0u) continue;
    const BB &bl = f.blocks[h];
    unsigned n = 0;
    bool ok = !bl.dead;
    for (uint32_t i = bl.begin; ok && i < bl.end; i++) {
      const Inst &in = f.insts[i];
      if (in.dead) continue;
      n++;
      if (in.op == Op::Call || in.op == Op::MemCall) ok = false;
    }
    if (ok && n > 0 && n <= 16 && f.insts[bl.end - 1].op == Op::CondBr) out[h] = uint16_t(n);
  }
  return out;
}

bool edgeStubOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_TIER0_EDGESTUB");
    return e && *e == '1';
  }();
  return on;
}

std::vector<std::pair<uint32_t, uint32_t>> innermostLoops(const Func &f) {
  const uint32_t nb = uint32_t(f.blocks.size());
  std::vector<std::pair<uint32_t, uint32_t>> out(nb, {~0u, ~0u});
  for (uint32_t h = 0; h < nb; h++) {
    if (f.blocks[h].dead) continue;
    uint32_t l = ~0u;
    for (uint32_t p : f.blocks[h].preds)
      if (p >= h && p < nb && !f.blocks[p].dead && (l == ~0u || p > l)) l = p;
    if (l == ~0u) continue;
    for (uint32_t b = h; b <= l; b++) {
      auto &r = out[b];
      if (r.first == ~0u || l - h < r.second - r.first) r = {h, l};
    }
  }
  return out;
}

bool edgeStubOk(const std::vector<std::pair<uint32_t, uint32_t>> &loops, uint32_t b, uint32_t stay, uint32_t leave) {
  if (b >= loops.size() || loops[b].first == ~0u) return false;
  auto in = [&](uint32_t x) { return x >= loops[b].first && x <= loops[b].second; };
  return in(stay) && !in(leave);
}

uint32_t invBudget(const Func &f) {
  uint32_t n = 0;
  for (const BB &bl : f.blocks)
    if (!bl.dead)
      for (uint32_t i = bl.begin; i < bl.end; i++) n += !f.insts[i].dead;
  return std::max<uint32_t>(n / 10, 16);
}

std::vector<uint32_t> emitOrder(const Func &f, bool rotate, std::vector<uint32_t> *loopBody) {
  const uint32_t nb = uint32_t(f.blocks.size());
  if (loopBody) loopBody->assign(nb, ~0u);
  std::vector<uint32_t> after(nb, ~0u);  // after[L]: the header emitted after L
  std::vector<char> moved(nb, 0);
  auto live = [&](uint32_t b) { return !f.blocks[b].dead && f.blocks[b].end > f.blocks[b].begin; };
  auto term = [&](uint32_t b) -> const Inst & { return f.insts[f.blocks[b].end - 1]; };
  for (uint32_t h = 1; rotate && h < nb; h++) {
    if (!live(h) || term(h).op != Op::CondBr) continue;
    uint32_t next = h + 1;
    while (next < nb && f.blocks[next].dead) next++;
    uint32_t l = 0;
    for (uint32_t p : f.blocks[h].preds)
      if (p > h && live(p)) l = std::max(l, p);
    if (l == 0 || next > l || term(l).op != Op::Br || f.edges[term(l).extra].block != h) continue;
    const Inst &t = term(h);
    const Edge &te = f.edges[t.extra], &fe = f.edges[t.aux2];
    if (te.block == fe.block) continue;
    const Edge *body = te.block == next ? &te : fe.block == next ? &fe : nullptr;
    if (!body || body->argEnd != body->argBegin) continue;
    uint32_t exit = body == &te ? fe.block : te.block;
    if (exit > h && exit <= l) continue;  // not a loop exit
    after[l] = h;
    moved[h] = 1;
    if (loopBody) (*loopBody)[h] = body->block;
  }
  std::vector<uint32_t> order;
  order.reserve(nb);
  for (uint32_t b = 0; b < nb; b++) {
    if (moved[b]) continue;
    order.push_back(b);
    if (after[b] != ~0u) order.push_back(after[b]);
  }
  if (order.size() != nb) unsupported("mir: block order");
  return order;
}

void StackMaps::add(uint64_t retOff, uint64_t frameSize, uint64_t slotBase, uint32_t slots,
                    const std::vector<uint32_t> &live, const std::vector<std::pair<uint64_t, uint64_t>> &dead) {
  if (frameSize % 8) return;
  const uint32_t nwords = uint32_t(frameSize / 8);
  std::vector<char> keep(slots, 0);
  for (uint32_t s : live)
    if (s < slots) keep[s] = 1;
  std::string bits((nwords + 7) / 8, '\0');
  for (uint32_t i = 0; i < nwords; i++) bits[i / 8] = char(bits[i / 8] | (1 << (i % 8)));
  bool cut = false;
  for (uint32_t s = 0; s < slots; s++) {
    if (keep[s]) continue;
    int64_t i = int64_t(frameSize - (slotBase + 8 * uint64_t(s))) / 8 - 1;  // sp + off = fp - 8 * (i + 1)
    if (i < 0 || i >= int64_t(nwords)) continue;
    bits[size_t(i) / 8] = char(bits[size_t(i) / 8] & ~(1 << (i % 8)));
    cut = true;
  }
  // The words that lie wholly inside a dead object (a word it shares with a
  // neighbour stays in).
  for (auto [off, size] : dead)
    for (uint64_t w = (off + 7) & ~uint64_t(7); w + 8 <= off + size; w += 8) {
      int64_t i = int64_t(frameSize - w) / 8 - 1;
      if (i < 0 || i >= int64_t(nwords)) continue;
      bits[size_t(i) / 8] = char(bits[size_t(i) / 8] & ~(1 << (i % 8)));
      cut = true;
    }
  if (!cut) return;
  auto [it, fresh] = ids.try_emplace(bits, uint32_t(maps.size()));
  if (fresh) maps.push_back({nwords, bits});
  sites.push_back({retOff, it->second});
}

} // namespace mir
} // namespace tier0
} // namespace marmot
