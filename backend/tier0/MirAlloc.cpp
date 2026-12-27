// MirAlloc.cpp: see MirAlloc.h.
#include "MirAlloc.h"

#include "llvm/ADT/BitVector.h"

#include <algorithm>
#include <cstdlib>

namespace marmot {
namespace tier0 {
namespace mir {

bool stackMapsOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_STACKMAPS");
    return e && *e == '1';
  }();
  return on;
}

bool isCall(const Inst &in, const TargetRegs &t) {
  return in.op == Op::Call || in.op == Op::MemCall || in.op == Op::Ret || (t.fmaIsCall && in.op == Op::FMA);
}

namespace {

// The values an instruction reads where it is emitted: its operands, the
// operands of a compare fused into it, and the pieces of calls, returns,
// switches and edges.
template <class F> void forUses(const Func &f, const Alloc &a, const Inst &in, F use) {
  auto one = [&](VId v) {
    if (v == None) return;
    const Val &x = f.vals[v];
    if (x.def != ~0u && a.fused[x.def]) {
      const Inst &d = f.insts[x.def];
      for (VId o : {d.a, d.b, d.c})
        if (o != None) use(o);
      return;
    }
    use(v);
  };
  one(in.a);
  one(in.b);
  one(in.c);
  auto edge = [&](uint32_t e) {
    const Edge &ed = f.edges[e];
    for (uint32_t i = ed.argBegin; i < ed.argEnd; i++) one(f.edgeArgs[i]);
  };
  switch (in.op) {
  case Op::Call: {
    const CallRec &c = f.calls[in.extra];
    for (VId v : c.args) one(v);
    one(c.callee);
    break;
  }
  case Op::Ret:
    for (VId v : f.rets[in.extra].pieces) one(v);
    break;
  case Op::Br: edge(in.extra); break;
  case Op::CondBr:
    edge(in.extra);
    edge(in.aux2);
    break;
  case Op::Switch:
    for (uint32_t e : f.switches[in.extra].edges) edge(e);
    break;
  default: break;
  }
}

// Results of an instruction.
template <class F> void forDefs(const Func &f, const Inst &in, F def) {
  if (in.dst != None) def(in.dst);
  if (in.op == Op::CmpXchg) def(VId(in.extra));
  if (in.op == Op::Call)
    for (VId v : f.calls[in.extra].results) def(v);
}

} // namespace

void allocate(const Func &f, const TargetRegs &t, Alloc &a) {
  const size_t nv = f.vals.size();
  a.loc.assign(nv, Loc());
  a.fused.assign(f.insts.size(), 0);
  // A compare whose only use is the conditional branch of its block is
  // emitted at the branch (flags, or cbz/cbnz against zero).
  for (const BB &b : f.blocks) {
    if (b.end == b.begin) continue;
    const Inst &term = f.insts[b.end - 1];
    if (term.op != Op::CondBr) continue;
    const Val &c = f.vals[term.a];
    if (c.def == ~0u || c.uses != 1 || c.def < b.begin || c.def >= b.end) continue;
    // A comparison in memory can fault. Never sink it past another instruction.
    Op op = f.insts[c.def].op;
    if (op == Op::ICmp || (op == Op::CmpByte && c.def == b.end - 2)) a.fused[c.def] = 1;
  }
  // Remade at each use.
  for (const Inst &in : f.insts)
    if (!in.dead && (in.op == Op::Const || in.op == Op::Frame || in.op == Op::FrameWord))
      a.loc[in.dst].k = Loc::Remat;

  // Positions and intervals.
  const unsigned nb = unsigned(f.blocks.size());
  std::vector<uint32_t> start(nv, UINT32_MAX), end(nv, 0);
  std::vector<uint32_t> defBlock(nv, ~0u);
  std::vector<std::pair<uint32_t, uint32_t>> span(nb);  // block start, terminator position
  std::vector<uint32_t> clobber;                        // positions of calls
  std::vector<std::pair<uint32_t, uint32_t>> plainCalls; // (position, instruction) of Op::Call clobbers
  std::vector<uint32_t> uses(nv, 0);
  static const char *const tieBackEnv = getenv("MARMOT_TIER0_TIEBACK");
  const bool tieBack = tieBackEnv && *tieBackEnv ? *tieBackEnv != '0' : t.tieBack;
  static const bool tieFp = [] {
    const char *e = getenv("MARMOT_TIER0_TIEFP");
    return !(e && *e == '0');
  }();
  std::vector<char> backUpdate;
  if (tieBack) backUpdate.resize(nv);
  std::vector<std::pair<VId, uint32_t>> far;            // (value, block) uses in another block
  auto wanted = [&](VId v) { return a.loc[v].k == Loc::None; };
  // A call followed by unreachable (a panic) does not return, so nothing it
  // clobbers is read again: values live over it need no callee saved
  // register. (A recovered panic leaves through rt_setjmp, and functions
  // that call it keep every value in memory.)
  auto noReturn = [&](const BB &b, uint32_t i) {
    if (f.insts[i].op != Op::Call) return false;
    for (uint32_t j = i + 1; j < b.end; j++)
      if (!f.insts[j].dead) return f.insts[j].op == Op::Unreachable;
    return false;
  };
  auto touch = [&](VId v, uint32_t p) {
    start[v] = std::min(start[v], p);
    end[v] = std::max(end[v], p);
  };
  // Numbering order: a block that only panics (one predecessor, a call and
  // unreachable at its end) comes right after its predecessor, although it
  // is emitted at the end. The values it passes to the panic then keep
  // their short intervals instead of reaching over the rest of the
  // function and its calls. Any order is sound: intervals also cover the
  // block boundaries where the dataflow finds a value live.
  std::vector<unsigned> seq;
  {
    std::vector<char> cold(nb, 0);
    std::vector<llvm::SmallVector<unsigned, 1>> after(nb);
    for (unsigned bi = 1; bi < nb; bi++) {
      const BB &b = f.blocks[bi];
      if (b.preds.size() != 1 || b.preds[0] == bi || b.end == b.begin || f.insts[b.end - 1].op != Op::Unreachable)
        continue;
      uint32_t j = b.end - 1;  // the unreachable; the call is the live instruction before it
      while (j > b.begin && f.insts[j - 1].dead) j--;
      if (j == b.begin || f.insts[j - 1].op != Op::Call) continue;
      cold[bi] = 1;
      after[b.preds[0]].push_back(bi);
    }
    for (unsigned bi = 0; bi < nb; bi++) {
      if (cold[bi]) continue;
      seq.push_back(bi);
      for (unsigned c : after[bi]) seq.push_back(c);
    }
  }
  uint32_t p = 0;
  for (unsigned bi : seq) {
    const BB &b = f.blocks[bi];
    uint32_t s = p++;
    span[bi].first = s;
    for (VId v : b.params) {
      touch(v, s);
      defBlock[v] = bi;
    }
    for (uint32_t i = b.begin; i < b.end; i++) {
      const Inst &in = f.insts[i];
      if (in.dead || a.fused[i]) continue;
      uint32_t at = p++;
      if (isCall(in, t) && !noReturn(b, i)) {
        clobber.push_back(at);
        if (in.op == Op::Call) plainCalls.push_back({at, i});
      }
      forUses(f, a, in, [&](VId v) {
        if (!wanted(v)) return;
        uses[v]++;
        touch(v, at);
        if (defBlock[v] != bi) far.push_back({v, bi});
      });
      forDefs(f, in, [&](VId v) {
        if (!wanted(v)) return;
        touch(v, at);
        defBlock[v] = bi;
      });
    }
    span[bi].second = p - 1;
    // Here end[x] still means the last actual read so far, before the
    // predecessor writes and live-out extensions below. On an unconditional
    // back edge, x can die at v = x op y if the edge gives x its next value v.
    // Any later read in the latch (including another edge argument) rules
    // this out. Uses in other blocks will see a fresh x on every visit.
    if (tieBack && !b.dead && b.end > b.begin && f.insts[b.end - 1].op == Op::Br) {
      const Edge &e = f.edges[f.insts[b.end - 1].extra];
      if (e.block != 0 && span[e.block].first && span[e.block].first < s) {
        for (uint32_t i = e.argBegin; i < e.argEnd; ++i) {
          VId v = f.edgeArgs[i], x = f.blocks[e.block].params[i - e.argBegin];
          if (defBlock[v] == bi && f.vals[v].def != None && f.insts[f.vals[v].def].a == x &&
              end[x] == start[v])
            backUpdate[v] = 1;
        }
      }
    }
  }
  // Parameters of the function that nothing reads take no register (the
  // prologue skips a parameter without a place).
  if (t.dropUnusedParams)
    for (VId v : f.params)
      if (v < nv && uses[v] == 0 && wanted(v)) {
        start[v] = UINT32_MAX;
        end[v] = 0;
      }
  // Block parameters are written at the end of every predecessor.
  for (unsigned bi = 0; bi < nb; bi++)
    for (VId v : f.blocks[bi].params)
      for (uint32_t pr : f.blocks[bi].preds) touch(v, span[pr].second);
  // Liveness of the values used in another block than their own.
  if (!far.empty()) {
    std::vector<uint32_t> gid(nv, ~0u);
    std::vector<VId> gval;
    for (auto [v, b] : far)
      if (gid[v] == ~0u) {
        gid[v] = uint32_t(gval.size());
        gval.push_back(v);
      }
    const unsigned n = unsigned(gval.size());
    std::vector<llvm::BitVector> gen(nb, llvm::BitVector(n)), in(nb, llvm::BitVector(n)), out(nb, llvm::BitVector(n));
    std::vector<std::vector<uint32_t>> kill(nb);
    for (uint32_t g = 0; g < n; g++)
      if (defBlock[gval[g]] != ~0u) kill[defBlock[gval[g]]].push_back(g);
    for (auto [v, b] : far) gen[b].set(gid[v]);
    in = gen;
    // Successors from the terminators.
    std::vector<llvm::SmallVector<uint32_t, 2>> succ(nb);
    for (unsigned bi = 0; bi < nb; bi++) {
      const BB &b = f.blocks[bi];
      if (b.end == b.begin) continue;
      const Inst &term = f.insts[b.end - 1];
      auto e = [&](uint32_t x) { succ[bi].push_back(f.edges[x].block); };
      if (term.op == Op::Br) e(term.extra);
      if (term.op == Op::CondBr) {
        e(term.extra);
        e(term.aux2);
      }
      if (term.op == Op::Switch)
        for (uint32_t x : f.switches[term.extra].edges) e(x);
    }
    llvm::BitVector o(n);
    for (bool changed = true; changed;) {
      changed = false;
      for (unsigned bi = nb; bi-- > 0;) {
        o.reset();
        for (uint32_t s : succ[bi]) o |= in[s];
        if (o == out[bi]) continue;
        out[bi] = o;
        for (uint32_t g : kill[bi]) o.reset(g);
        o |= gen[bi];
        in[bi] = o;
        changed = true;
      }
    }
    for (unsigned bi = 0; bi < nb; bi++) {
      for (int g = in[bi].find_first(); g >= 0; g = in[bi].find_next(g)) touch(gval[g], span[bi].first);
      for (int g = out[bi].find_first(); g >= 0; g = out[bi].find_next(g)) touch(gval[g], span[bi].second);
    }
  }

  // Tied loop counters (on by default, MARMOT_TIER0_TIEPARAM=0 off): loop counters (below). Block parameters by value.
  static const bool tieParam = [] {
    const char *e = getenv("MARMOT_TIER0_TIEPARAM");
    return !(e && *e == '0');  // on by default; =0 turns it off
  }();
  std::vector<uint32_t> paramOf, paramIdx;
  std::vector<char> pinned;
  if (tieParam || tieBack) pinned.assign(nv, 0);
  if (tieParam) {
    paramOf.assign(nv, ~0u);
    paramIdx.assign(nv, 0);
    for (uint32_t b = 0; b < nb; b++)
      for (uint32_t i = 0; i < f.blocks[b].params.size(); i++) {
        paramOf[f.blocks[b].params[i]] = b;
        paramIdx[f.blocks[b].params[i]] = i;
      }
  }
  // Linear scan per register class.
  std::vector<VId> order;
  for (VId v = 0; v < nv; v++)
    if (wanted(v) && start[v] != UINT32_MAX) order.push_back(v);
  std::stable_sort(order.begin(), order.end(), [&](VId x, VId y) { return start[x] < start[y]; });
  auto crosses = [&](VId v) {
    auto it = std::upper_bound(clobber.begin(), clobber.end(), start[v]);
    return it != clobber.end() && *it < end[v];
  };
  // Calls strictly inside v's interval: all of them, and the plain ones
  // (Op::Call, where the emitter can save registers around).
  auto inside = [&](const std::vector<uint32_t> &ps, VId v) {
    auto lo = std::upper_bound(ps.begin(), ps.end(), start[v]);
    auto hi = std::lower_bound(ps.begin(), ps.end(), end[v]);
    return lo < hi ? unsigned(hi - lo) : 0u;
  };
  std::vector<uint32_t> plainPos;
  for (auto [p, i] : plainCalls) plainPos.push_back(p);
  std::vector<char> saved(nv, 0);
  std::vector<VId> spilled;
  auto scan = [&](bool fp) {
    const RegClass &rc = fp ? t.fpr : t.gpr;
    uint64_t freeCaller = 0, freeCallee = 0;
    for (unsigned r : rc.caller) freeCaller |= uint64_t(1) << r;
    for (unsigned r : rc.callee) freeCallee |= uint64_t(1) << r;
    uint64_t calleeMask = freeCallee;
    std::vector<VId> active;
    VId cur = None;
    auto pick = [&](uint64_t &set, const std::vector<unsigned> &pref) -> int {
      if (cur < a.hint.size() && a.hint[cur] >= 0 && (set >> unsigned(a.hint[cur]) & 1)) {
        set &= ~(uint64_t(1) << unsigned(a.hint[cur]));
        return a.hint[cur];
      }
      for (unsigned r : pref)
        if (set >> r & 1) {
          set &= ~(uint64_t(1) << r);
          return int(r);
        }
      return -1;
    };
    for (VId v : order) {
      if ((f.vals[v].cls != Cls::Int) != fp) continue;
      if (f.hasSetjmp) {  // a longjmp restores the callee saved registers: memory only
        spilled.push_back(v);
        continue;
      }
      for (size_t k = 0; k < active.size();) {
        VId x = active[k];
        if (end[x] < start[v]) {
          unsigned r = a.loc[x].reg;
          if (calleeMask >> r & 1)
            freeCallee |= uint64_t(1) << r;
          else
            freeCaller |= uint64_t(1) << r;
          active[k] = active.back();
          active.pop_back();
        } else {
          k++;
        }
      }
      bool cross = crosses(v);
      cur = v;
      // A loop counter: v = x op y computed in the block of x, a block
      // parameter used only here, and every edge into that block either
      // passes v back as x or comes from a block before v. x is otherwise live to the back edge only
      // because the edge writes it, and the value written is v: v in x's
      // register makes the copy before the operation and the move on the
      // back edge disappear.
      if ((tieParam || tieBack) && !fp && f.vals[v].def != ~0u) {
        const Inst &d = f.insts[f.vals[v].def];
        VId x = d.a;
        bool two = d.op == Op::Add || d.op == Op::Sub || d.op == Op::And || d.op == Op::Or || d.op == Op::Xor ||
                   d.op == Op::IMinMax || d.op == Op::Mul || d.op == Op::MulMem ||
                   d.op == Op::Shl || d.op == Op::LShr || d.op == Op::AShr;
        bool canTie = two && d.dst == v && x != None && x < nv && x != d.b && x != d.c && a.loc[x].k == Loc::Reg &&
                      f.vals[x].cls == Cls::Int && !(cross && !(calleeMask >> a.loc[x].reg & 1));
        // The sole use of v is the edge. Its whole interval fits inside
        // x's reservation, which can extend beyond the latch (e.g. to a
        // loop exit). Leave x active and prevent later eviction.
        if (tieBack && canTie && backUpdate[v] && uses[v] == 1 && end[v] <= end[x] &&
            std::find(active.begin(), active.end(), x) != active.end()) {
          a.loc[v] = a.loc[x];
          pinned[x] = 1;
          continue;
        }
        if (tieParam && canTie && paramOf[x] != ~0u && f.vals[x].uses == 1) {
          uint32_t h = paramOf[x], idx = paramIdx[x];
          // v must be computed in x's own block: then each computation of v
          // follows a fresh x. A use of x further on (in a loop body after
          // the block, or for a function argument, x in the entry block) can
          // run many times for one x, and v would overwrite x on the first.
          bool ok = h != 0 && defBlock[v] == h;
          for (uint32_t pr : f.blocks[h].preds) {
            const BB &pb = f.blocks[pr];
            if (pb.end == pb.begin) continue;
            const Inst &term = f.insts[pb.end - 1];
            auto chk = [&](uint32_t e) {
              const Edge &ed = f.edges[e];
              if (ed.block != h) return;
              if (f.edgeArgs[ed.argBegin + idx] == v) return;
              if (span[pr].second < start[v]) return;  // an edge from before v (the loop entry)
              ok = false;
            };
            if (term.op == Op::Br) chk(term.extra);
            else if (term.op == Op::CondBr) {
              chk(term.extra);
              chk(term.aux2);
            } else if (term.op == Op::Switch) {
              for (uint32_t e : f.switches[term.extra].edges) chk(e);
            }
          }
          auto it = std::find(active.begin(), active.end(), x);
          if (ok && it != active.end()) {
            *it = active.back();
            active.pop_back();
            a.loc[v].k = Loc::Reg;
            a.loc[v].reg = a.loc[x].reg;
            active.push_back(v);
            // v now also holds x's register for x's write on the back
            // edge: never give it up to a later interval.
            pinned[v] = 1;
            continue;
          }
        }
      }
      // A two-address result in the register of its first operand, which
      // ends here: no copy before the operation (and none at a loop's back
      // edge when the operand is the loop counter).
      if (t.tieFirst && (!fp || tieFp) && f.vals[v].def != ~0u) {
        const Inst &d = f.insts[f.vals[v].def];
        bool two = d.op == Op::Add || d.op == Op::Sub || d.op == Op::And || d.op == Op::Or || d.op == Op::Xor ||
                   d.op == Op::IMinMax || d.op == Op::Mul || d.op == Op::MulMem ||
                   d.op == Op::Shl || d.op == Op::LShr || d.op == Op::AShr;
        VId x = d.a;
        // Scalar SSE overwrites its left input. Keep operand order even
        // for add and mul, so NaN propagation stays the same. When both
        // inputs are x, the emitter would need a temporary for the right.
        if (fp)
          two = x != d.b && (d.op == Op::FAdd || d.op == Op::FSub || d.op == Op::FMul || d.op == Op::FDiv ||
                             d.op == Op::FAddMem || d.op == Op::FMulMem);
        if (two && d.dst == v && x != None && x < nv && a.loc[x].k == Loc::Reg && end[x] == start[v] &&
            f.vals[x].cls == f.vals[v].cls && !(cross && !(calleeMask >> a.loc[x].reg & 1))) {
          auto it = std::find(active.begin(), active.end(), x);
          if (it != active.end()) {
            *it = active.back();
            active.pop_back();
            a.loc[v].k = Loc::Reg;
            a.loc[v].reg = a.loc[x].reg;
            active.push_back(v);
            continue;
          }
        }
      }
      int r = cross ? -1 : pick(freeCaller, rc.caller);
      if (r < 0) r = pick(freeCallee, rc.callee);
      // No callee saved register for an interval with calls inside: a
      // caller saved one, stored and reloaded around each call, when its
      // uses outnumber twice the calls (the slot form costs a load per use).
      if (r < 0 && cross && t.callSave) {
        unsigned nc = inside(plainPos, v);
        if (nc == inside(clobber, v) && uses[v] > 2 * nc) {
          r = pick(freeCaller, rc.caller);
          if (r >= 0) saved[v] = 1;
        }
      }
      if (r >= 0) {
        a.loc[v].k = Loc::Reg;
        a.loc[v].reg = uint8_t(r);
        active.push_back(v);
        continue;
      }
      // Full: the interval that ends last (and may take v's kind of
      // register) gives its register up.
      int fk = -1;
      for (size_t k = 0; k < active.size(); k++) {
        VId x = active[k];
        if (cross && !(calleeMask >> a.loc[x].reg & 1)) continue;
        if (!pinned.empty() && pinned[x]) continue;
        if (fk < 0 || end[x] > end[active[size_t(fk)]]) fk = int(k);
      }
      if (fk >= 0 && end[active[size_t(fk)]] > end[v]) {
        VId x = active[size_t(fk)];
        a.loc[v] = a.loc[x];
        a.loc[x] = Loc();
        saved[x] = 0;
        spilled.push_back(x);
        active[size_t(fk)] = v;
      } else {
        spilled.push_back(v);
      }
    }
  };
  scan(false);
  scan(true);
  for (VId v = 0; v < nv; v++)
    if (a.loc[v].k == Loc::Reg) {
      unsigned r = a.loc[v].reg;
      bool fp = f.vals[v].cls != Cls::Int;
      const RegClass &rc = fp ? t.fpr : t.gpr;
      if (std::find(rc.callee.begin(), rc.callee.end(), r) != rc.callee.end())
        (fp ? a.calleeFpr : a.calleeGpr) |= 1u << r;
    }
  // Spill slots, shared by intervals that do not overlap; the values saved
  // around calls get one too and keep their register.
  a.saveSlot.assign(nv, ~0u);
  a.saves.assign(f.insts.size(), {});
  for (VId v = 0; v < nv; v++)
    if (saved[v] && a.loc[v].k == Loc::Reg) spilled.push_back(v);
  std::stable_sort(spilled.begin(), spilled.end(), [&](VId x, VId y) { return start[x] < start[y]; });
  std::vector<uint32_t> slotEnd;  // per slot, the end of its current interval
  for (VId v : spilled) {
    uint32_t s = UINT32_MAX;
    for (uint32_t k = 0; k < slotEnd.size(); k++)
      if (slotEnd[k] < start[v]) {
        s = k;
        break;
      }
    if (s == UINT32_MAX) {
      s = uint32_t(slotEnd.size());
      slotEnd.push_back(0);
    }
    slotEnd[s] = end[v];
    if (saved[v] && a.loc[v].k == Loc::Reg) {
      a.saveSlot[v] = s;
      for (auto [p, i] : plainCalls)
        if (p > start[v] && p < end[v]) a.saves[i].push_back(v);
      continue;
    }
    a.loc[v].k = Loc::Slot;
    a.loc[v].slot = s;
  }
  a.slots = uint32_t(slotEnd.size());
  // Slots live across each call: those of an interval with the call strictly
  // inside (a value the call reads ends there, one it defines starts there).
  // A function that calls setjmp gets no maps (a longjmp returns to a call
  // with the slots of another point). A function with neither spill slots
  // nor frame objects needs none.
  a.callMap.assign(f.insts.size(), 0);
  a.callLive.assign(f.insts.size(), {});
  a.callDeadObjs.assign(f.insts.size(), {});
  if (stackMapsOn() && !f.hasSetjmp && (a.slots || !f.objs.empty())) {
    for (auto [p, i] : plainCalls) {
      a.callMap[i] = 1;
      for (VId v : spilled) {
        if (start[v] >= p) break;  // sorted by start
        if (end[v] <= p) continue;
        uint32_t s = a.loc[v].k == Loc::Slot ? a.loc[v].slot : a.saveSlot[v];
        if (s != ~0u) a.callLive[i].push_back(s);
      }
    }
  }
  // Frame objects before their first touch (the B note's rule 1). The
  // Op::Frame of an object sits at its alloca in the entry block and the
  // emitter rematerializes it at each use, so the first touch is the first
  // use of its value (a load or store address, a call argument, a derived
  // address, an edge argument) or the call that writes it as its result
  // buffer. A forward dataflow over the blocks: one bit per object.
  if (stackMapsOn() && !f.hasSetjmp && !f.objs.empty() && !plainCalls.empty()) {
    const unsigned no = unsigned(f.objs.size());
    // The object a value points into: an Op::Frame, or an address derived
    // from one by an Add of a non-address (an array element with an index
    // known only at run time). Defs may come after uses in the instruction
    // order (loops), so iterate to a fixed point.
    std::vector<int> objIn(f.vals.size(), -1);
    for (uint32_t i = 0; i < f.insts.size(); i++)
      if (!f.insts[i].dead && f.insts[i].op == Op::Frame && f.insts[i].dst != None)
        objIn[f.insts[i].dst] = int(f.insts[i].aux);
    auto derivedAdd = [&](const Inst &in) -> int {  // the object of an Add's base, or -1
      if (in.dead || in.op != Op::Add || in.dst == None) return -1;
      int x = in.a != None ? objIn[in.a] : -1, y = in.b != None ? objIn[in.b] : -1;
      return (x >= 0) == (y >= 0) ? -1 : std::max(x, y);
    };
    for (bool changed = true; changed;) {
      changed = false;
      for (const Inst &in : f.insts)
        if (int o = derivedAdd(in); o >= 0 && objIn[in.dst] != o) objIn[in.dst] = o, changed = true;
    }
    auto objOf = [&](VId v) -> int { return v == None ? -1 : objIn[v]; };
    auto touch = [&](const Inst &in, llvm::BitVector &s) {
      forUses(f, a, in, [&](VId v) {
        if (int o = objOf(v); o >= 0) s.set(unsigned(o));
      });
      if (in.op == Op::Call)
        if (int o = f.calls[in.extra].sretObj; o >= 0) s.set(unsigned(o));
    };
    auto skip = [&](uint32_t i) { return f.insts[i].dead || a.fused[i] || f.insts[i].op == Op::Frame; };
    std::vector<llvm::BitVector> out(nb, llvm::BitVector(no));
    auto entryOf = [&](unsigned bi) {
      llvm::BitVector s(no);
      for (unsigned p : f.blocks[bi].preds) s |= out[p];
      return s;
    };
    for (bool changed = true; changed;) {
      changed = false;
      for (unsigned bi = 0; bi < nb; bi++) {
        llvm::BitVector s = entryOf(bi);
        for (uint32_t i = f.blocks[bi].begin; i < f.blocks[bi].end; i++)
          if (!skip(i)) touch(f.insts[i], s);
        if (s != out[bi]) out[bi] = s, changed = true;
      }
    }
    std::vector<llvm::BitVector> dead(f.insts.size());
    for (unsigned bi = 0; bi < nb; bi++) {
      llvm::BitVector s = entryOf(bi);
      for (uint32_t i = f.blocks[bi].begin; i < f.blocks[bi].end; i++) {
        if (skip(i)) continue;
        touch(f.insts[i], s);  // the call's own arguments and result buffer are live in it
        if (a.callMap[i]) dead[i] = llvm::BitVector(s).flip();
      }
    }

    // Frame objects after their last touch (the B note's rule 2), for the
    // objects whose address does not escape: every use of their Op::Frame
    // value, or of an address derived from it, is the address of a load, a
    // store, a zeroing or a copy (or of a memmove), or the base of a derived
    // address. No other value then points into the object, so once no path
    // reaches another touch its words are never read again. A write counts
    // as a touch too, which keeps the rule a plain backward liveness with no
    // kills.
    llvm::BitVector esc(no);
    auto mark = [&](VId v) { if (int o = objOf(v); o >= 0) esc.set(unsigned(o)); };
    for (uint32_t i = 0; i < f.insts.size(); i++) {
      const Inst &in = f.insts[i];
      if (in.dead) continue;
      switch (in.op) {
      case Op::Frame: case Op::Zero: case Op::Copy8: break;  // a (and b) are addresses
      case Op::Load: case Op::Store: case Op::MemAdd: mark(in.b); mark(in.c); break;  // a is the address
      case Op::MemCall: mark(in.c); if (in.aux == 1) mark(in.b); break;
      case Op::Add:
        if (derivedAdd(in) >= 0) break;  // a derived address: its uses are checked instead
        forUses(f, a, in, mark);
        break;
      default:
        if (a.fused[i]) break;  // its operands are its user's
        forUses(f, a, in, mark);
        break;
      }
    }
    for (const CallRec &c : f.calls)
      if (c.sretObj >= 0) esc.set(unsigned(c.sretObj));  // the callee writes it
    if (!esc.all()) {
      std::vector<std::vector<unsigned>> succs(nb);
      for (unsigned bi = 0; bi < nb; bi++)
        for (unsigned p : f.blocks[bi].preds) succs[p].push_back(bi);
      std::vector<llvm::BitVector> liveIn(nb, llvm::BitVector(no));
      auto exitOf = [&](unsigned bi) {
        llvm::BitVector s(no);
        for (unsigned q : succs[bi]) s |= liveIn[q];
        return s;
      };
      for (bool changed = true; changed;) {
        changed = false;
        for (unsigned bi = nb; bi-- > 0;) {
          llvm::BitVector s = exitOf(bi);
          for (uint32_t i = f.blocks[bi].end; i-- > f.blocks[bi].begin;)
            if (!skip(i)) touch(f.insts[i], s);
          if (s != liveIn[bi]) liveIn[bi] = s, changed = true;
        }
      }
      for (unsigned bi = 0; bi < nb; bi++) {
        llvm::BitVector s = exitOf(bi);
        for (uint32_t i = f.blocks[bi].end; i-- > f.blocks[bi].begin;) {
          if (skip(i)) continue;
          touch(f.insts[i], s);  // live in the call: its own uses too
          if (a.callMap[i]) {
            llvm::BitVector keep = s;
            keep |= esc;
            dead[i] |= keep.flip();  // not escaping and not live
          }
        }
      }
    }
    for (uint32_t i = 0; i < f.insts.size(); i++)
      if (a.callMap[i])
        for (unsigned o : dead[i].set_bits()) a.callDeadObjs[i].push_back(o);
  }
}

} // namespace mir
} // namespace tier0
} // namespace marmot
