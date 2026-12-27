// Check the final assignment by propagating requirements on physical
// locations back to their writers. No interval numbering or live sets from
// the allocator. The MIR is the specification, including its SSA property.
#include "MirAlloc.h"

#include "llvm/ADT/SmallVector.h"

#include <cstdio>
#include <cstdlib>

namespace marmot::tier0::mir {

const bool allocCheckOn = [] {
  const char *s = std::getenv("MARMOT_TIER0_ALLOCCHECK");
  return s && *s == '1' && !s[1];
}();

namespace {

constexpr unsigned FP = 32, Slots = 64;

struct Failure {
  uint32_t instruction;
  VId value;
  std::string why;
};

// Independent of TargetRegs. The allowed sets also exclude all fixed
// instruction registers. On x64 these include rax:rdx (mul/div, cmpxchg),
// rcx (shift), r11 and xmm13-15. With register cycle scratch, exclude r10
// too. On Apple arm64 exclude x9-11, x16-18, fp, lr, sp and v29-31.
struct ABI {
  bool x64, r10;

  bool allowed(unsigned p) const {
    if (x64) {
      if (p >= FP) return p < FP + 13;
      return p == 3 || (6 <= p && p <= 9) || (p == 10 && r10) || (12 <= p && p <= 15);
    }
    if (p >= FP) return p < FP + 29;
    return p <= 8 || (12 <= p && p <= 15) || (19 <= p && p <= 28);
  }

  bool preserved(unsigned p) const {
    if (x64) return p == 3 || (12 <= p && p <= 15);
    return (19 <= p && p <= 28) || (FP + 8 <= p && p <= FP + 15);
  }
};

bool canTie(Op op, Cls cls, bool x64) {
  switch (op) {
  case Op::Add: case Op::Sub: case Op::And: case Op::Or: case Op::Xor:
  case Op::Mul: case Op::Shl: case Op::LShr: case Op::AShr:
    return cls == Cls::Int;
  case Op::IMinMax: case Op::MulMem: return x64 && cls == Cls::Int;
  case Op::FAddMem: case Op::FMulMem:
  case Op::FAdd: case Op::FSub: case Op::FMul: case Op::FDiv:
    return x64 && cls != Cls::Int;
  default: return false;
  }
}

template <class F> void edges(const Func &f, const Inst &term, F visit) {
  switch (term.op) {
  case Op::CondBr:
    visit(f.edges[term.aux2]);
    [[fallthrough]];
  case Op::Br:
    visit(f.edges[term.extra]);
    break;
  case Op::Switch:
    for (uint32_t e : f.switches[term.extra].edges) visit(f.edges[e]);
    break;
  default: break;
  }
}

class Checker {
  const Func &f;
  const Alloc &a;
  ABI abi;
  uint32_t pc = 0;
  // At a program point, need[p] is the name that a later read requires
  // at p, or None. Outside a call every demand is in its value's home.
  std::vector<VId> need;
  std::vector<unsigned> written;
  unsigned group = 0;
  std::vector<char> scanned;

  [[noreturn]] void fail(VId v, std::string why) const {
    throw Failure{pc, v, std::move(why)};
  }

  unsigned home(VId v) const {
    const Loc &l = a.loc[v];
    if (l.k == Loc::Slot && l.slot < a.slots) return Slots + l.slot;
    if (l.k == Loc::Reg && l.reg < FP)
      return l.reg + (f.vals[v].cls == Cls::Int ? 0 : FP);
    fail(v, "Missing or invalid location");
  }

  void require(unsigned p, VId v) {
    if (need[p] != None && need[p] != v)
      fail(v, "Location also required by value " + std::to_string(need[p]));
    need[p] = v;
  }

  void read(VId v) {
    if (v == None) return;
    if (a.loc[v].k == Loc::Remat) {
      uint32_t i = f.vals[v].def;
      if (i >= f.insts.size()) fail(v, "Missing rematerialization source");
      const Inst &d = f.insts[i];
      if (d.dead || d.dst != v || (d.op != Op::Const && d.op != Op::Frame))
        fail(v, "Invalid rematerialization source");
      return;
    }
    require(home(v), v);
  }

  void define(VId v) {
    unsigned p = home(v);
    if (written[p] == group) fail(v, "Duplicate destination");
    written[p] = group;
    if (need[p] != None && need[p] != v)
      fail(need[p], "Overwritten by value " + std::to_string(v));
    need[p] = None;
  }

  // Walk backward over the actual sequence in the emitters. A save
  // selected by a conservative interval need not be live on this path.
  // Only a demanded reload makes its slot live, but even a dead save
  // must not overwrite another value (including an argument).
  void call(const Inst &in) {
    const bool plain = in.op == Op::Call;
    const auto &saves = a.saves[pc];
    ++group;
    for (VId v : saves) {
      if (!plain || !abi.x64 || v >= f.vals.size() || a.loc[v].k != Loc::Reg || a.saveSlot[v] >= a.slots)
        fail(v, "Invalid call save");
      unsigned p = home(v);
      if (written[p] == group) fail(v, "Duplicate reload");
      written[p] = group;
      if (need[p] != None) {
        if (need[p] != v) fail(need[p], "Reload overwrites a live register");
        need[p] = None;
        require(Slots + a.saveSlot[v], v);
      }
    }
    ++group;
    if (plain) {
      for (VId v : f.calls[in.extra].results) define(v);
    } else if (in.dst != None) {
      define(in.dst);
    }
    for (unsigned p = 0; p < Slots; ++p)
      if (need[p] != None && !abi.preserved(p)) fail(need[p], "Call clobbers a live register");

    // A missing site means the runtime scans the entire frame. Check
    // every live slot, even integer words (e.g. a pointer after ptrtoint).
    if (a.callMap[pc]) {
      if (!plain || f.hasSetjmp) fail(0, "Invalid stack map site");
      for (uint32_t s : a.callLive[pc]) {
        if (s >= a.slots) fail(0, "Invalid stack map slot");
        scanned[s] = 1;
      }
      for (unsigned s = 0; s < a.slots; ++s)
        if (!scanned[s] && need[Slots + s] != None)
          fail(need[Slots + s], "Stack map omits live slot " + std::to_string(s));
      for (uint32_t s : a.callLive[pc]) scanned[s] = 0;
    }

    if (plain) {
      const CallRec &c = f.calls[in.extra];
      if (c.indirect) read(c.callee);
      // A deferred argument must still name a word of the original
      // object. Only other deferred arguments may precede the call.
      uint32_t first = pc;
      while (first && f.insts[first - 1].op == Op::FrameWord) --first;
      for (VId v : c.args) {
        uint32_t i = f.vals[v].def;
        if (i == None || f.insts[i].op != Op::FrameWord) {
          read(v);
          continue;
        }
        if (!abi.x64 || i < first || i >= pc || a.loc[v].k != Loc::Remat)
          fail(v, "Invalid frame argument");
      }
    } else {
      read(in.a);
      read(in.b);
      read(in.c);
    }
    ++group;
    for (VId v : saves) {
      unsigned s = Slots + a.saveSlot[v];
      if (written[s] == group) fail(v, "Duplicate call save slot");
      written[s] = group;
      if (need[s] == None) continue;
      if (need[s] != v) fail(need[s], "Call save overwrites a live slot");
      need[s] = None;
      read(v);
    }
  }

  bool frameStore(const Inst &x) const {
    if (x.op != Op::Store || x.flags || x.c != None || x.aux != 8 || x.imm < 0 || x.imm % 8 ||
        f.vals[x.b].ptr || f.vals[x.b].width != 64 || f.vals[x.b].cls != Cls::Int) return false;
    uint32_t d = f.vals[x.a].def;
    return d != None && f.insts[d].op == Op::Frame && f.insts[d].aux < f.objs.size() &&
           uint64_t(x.imm) + 8 <= f.objs[f.insts[d].aux].size;
  }

  // Replay from the read back to the nearest writer. The optimizer scans
  // forward with a table. This check uses the retained addresses instead.
  bool validForward(const BB &b, const Inst &in) const {
    if (!abi.x64 || f.hasSetjmp || in.flags || in.c != None || in.extra >= f.vals.size() ||
        in.a == None || f.vals[in.a].ptr || f.vals[in.dst].ptr ||
        f.vals[in.a].cls != Cls::Int || f.vals[in.dst].cls != Cls::Int ||
        f.vals[in.a].width != in.w || f.vals[in.dst].width != in.w)
      return false;
    for (uint32_t i = pc; i > b.begin;) {
      const Inst &x = f.insts[--i];
      if (x.dead && x.op == Op::Zero && x.extra && x.a == in.extra) return false;
      if ((!x.dead || x.extra) && frameStore(x)) {
        if (f.vals[in.extra].def == None) return false;
        if (x.a != in.extra || x.imm != in.imm) continue;
        return x.b == in.a && x.aux == in.aux && in.w == 64;
      }
      if (x.dead || (isPure(x.op) && x.op != Op::FMA)) continue;
      return x.op == Op::Load && x.dst == in.a && x.a == in.extra && f.vals[x.a].def == None &&
             !x.flags && x.c == None && x.imm == in.imm && x.aux == in.aux && x.w == in.w;
    }
    return false;
  }

  void checkWrite(const BB &b, const Inst &in) const {
    uint32_t i = f.vals[in.a].def;
    if (!abi.x64 || f.hasSetjmp || in.flags || in.c != None || i == None || f.insts[i].op != Op::Frame ||
        f.insts[i].aux >= f.objs.size())
      fail(in.a, "Invalid frame write");
    uint64_t size = f.objs[f.insts[i].aux].size;
    if (in.op == Op::Store) {
      if (f.vals[in.a].uses || !frameStore(in)) fail(in.a, "Invalid frame store");
      return;
    }
    if (in.imm || size != in.aux2 || size > 128 || size % 8) fail(in.a, "Invalid frame zero");
    for (unsigned off = 0; off < size; off += 8) {
      bool found = false;
      for (uint32_t j = pc + 1; j < b.end; ++j) {
        const Inst &x = f.insts[j];
        if ((!x.dead || x.extra) && frameStore(x)) {
          if (x.a != in.a || x.imm != off) continue;
          found = true;
          break;
        }
        if (!x.dead && (!isPure(x.op) || x.op == Op::FMA)) break;
      }
      if (!found) fail(in.a, "Incomplete frame overwrite");
    }
  }

  void instruction(const BB &b, const Inst &in) {
    if (in.dead) {
      if (in.extra && (in.op == Op::Zero || in.op == Op::Store)) checkWrite(b, in);
      return;
    }
    if (in.op == Op::Copy && !validForward(b, in)) fail(in.dst, "Invalid forwarded load");
    if (a.fused[pc]) {
      const Inst &term = f.insts[b.end - 1];
      bool byte = abi.x64 && in.op == Op::CmpByte && pc == b.end - 2;
      if ((!byte && in.op != Op::ICmp) || term.op != Op::CondBr || term.a != in.dst ||
          f.vals[in.dst].def != pc || a.loc[in.dst].k != Loc::None)
        fail(in.dst, "Invalid fused comparison");
      return;
    }
    if (in.op == Op::FrameWord) {
      uint32_t i = f.vals[in.a].def;
      if (i == None || f.insts[i].op != Op::Frame || f.insts[i].aux >= f.objs.size() ||
          in.imm < 0 || uint64_t(in.imm) + 8 > f.objs[f.insts[i].aux].size ||
          f.vals[in.dst].ptr || f.vals[in.dst].uses != 1 || in.aux != 8 || in.flags)
        fail(in.dst, "Invalid frame word");
      read(in.a);
      return;
    }
    if (in.op == Op::MemAdd && (!abi.x64 || in.dst != None || in.a == None || in.b == None ||
                                in.flags || (in.w != 32 && in.w != 64) || in.aux * 8 != in.w))
      fail(in.a, "Invalid memory add");
    if (in.op == Op::Const || in.op == Op::Frame) {
      if (a.loc[in.dst].k != Loc::Remat || f.vals[in.dst].def != pc ||
          (in.op == Op::Frame && in.aux >= f.objs.size()))
        fail(in.dst, "Invalid rematerialization");
      return;
    }
    if (in.op == Op::Call || in.op == Op::MemCall || (abi.x64 && in.op == Op::FMA))
      return call(in);
    ++group;
    if (in.dst != None) {
      define(in.dst);
      // Some instructions overwrite the destination before reading
      // their last operand. Allow only a supported first-input tie.
      for (VId v : {in.a, in.b, in.c}) {
        if (v == None || a.loc[v].k == Loc::Remat || home(v) != home(in.dst)) continue;
        if (v != in.a || a.loc[v].k != Loc::Reg || f.vals[v].cls != f.vals[in.dst].cls ||
            !canTie(in.op, f.vals[v].cls, abi.x64))
          fail(v, "Invalid input and result tie");
      }
    }
    if (in.op == Op::CmpXchg) define(in.extra);
    if (in.op == Op::CondBr && f.vals[in.a].def != None && a.fused[f.vals[in.a].def]) {
      const Inst &cmp = f.insts[f.vals[in.a].def];
      read(cmp.a);
      read(cmp.b);
      read(cmp.c);
    } else {
      read(in.a);
    }
    read(in.b);
    read(in.c);
    if (in.op == Op::Ret)
      for (VId v : f.rets[in.extra].pieces) read(v);
    if (isTerminator(in.op))
      edges(f, in, [&](const Edge &e) {
        for (uint32_t j = e.argBegin; j < e.argEnd; ++j) read(f.edgeArgs[j]);
      });
  }

public:
  Checker(const Func &f, const Alloc &a, ABI abi) : f(f), a(a), abi(abi) {}

  void run() {
    const unsigned n = f.blocks.size();
    if (a.loc.size() != f.vals.size() || a.slots > f.vals.size() || a.fused.size() != f.insts.size() ||
        a.saves.size() != f.insts.size() || a.saveSlot.size() != f.vals.size() ||
        a.callMap.size() != f.insts.size() || a.callLive.size() != f.insts.size())
      fail(0, "Invalid allocation dimensions");
    for (VId v = 0; v < f.vals.size(); ++v) {
      if (a.loc[v].k != Loc::Reg) continue;
      pc = f.vals[v].def == None ? 0 : f.vals[v].def;
      unsigned p = home(v);
      if (f.hasSetjmp) fail(v, "Register in a function that returns twice");
      if (!abi.allowed(p)) fail(v, "Fixed or reserved register");
      uint32_t mask = p >= FP ? a.calleeFpr : a.calleeGpr;
      if (abi.preserved(p) && !(mask & (1u << a.loc[v].reg)))
        fail(v, "Missing callee save");
    }

    // Each block's exit requirements only grow. On every change,
    // propagate the new entry requirements to all incoming edges.
    // Parameters are simultaneous writes on those edges, so discharge
    // them before propagating. Their sources are reads at the terminator.
    std::vector<llvm::SmallVector<unsigned, 2>> pred(n);
    std::vector<unsigned> work;
    std::vector<char> queued(n);
    for (unsigned bi = 0; bi < n; ++bi) {
      const BB &b = f.blocks[bi];
      if (b.dead || b.begin == b.end) continue;
      edges(f, f.insts[b.end - 1], [&](const Edge &e) { pred[e.block].push_back(bi); });
      queued[bi] = true;
      work.push_back(bi);
    }
    need.resize(Slots + a.slots, None);
    written.resize(need.size());
    scanned.resize(a.slots);
    std::vector<std::vector<VId>> out(n, need);
    while (!work.empty()) {
      unsigned bi = work.back();
      work.pop_back();
      queued[bi] = false;
      const BB &b = f.blocks[bi];
      need = out[bi];
      for (pc = b.end; pc > b.begin;) {
        --pc;
        instruction(b, f.insts[pc]);
      }
      ++group;
      for (VId v : b.params) {
        if (bi == 0 && a.loc[v].k == Loc::None) continue; // dropped unused argument
        define(v);
      }
      for (unsigned p = 0; p < need.size(); ++p) {
        VId v = need[p];
        if (v == None) continue;
        if (bi == 0) fail(v, "No definition at entry");
        for (unsigned pr : pred[bi]) {
          VId &old = out[pr][p];
          if (old == v) continue;
          if (old != None) fail(v, "Successors also require value " + std::to_string(old));
          old = v;
          if (!queued[pr]) {
            queued[pr] = true;
            work.push_back(pr);
          }
        }
      }
    }
  }
};

} // namespace

std::string allocationError(const Func &f, const Alloc &a, Target target, bool r10, llvm::StringRef name) {
  try {
    Checker(f, a, {target == Target::X64Elf, r10}).run();
    return {};
  } catch (const Failure &e) {
    return "Register allocation failed in " + name.str() + " at instruction " + std::to_string(e.instruction) +
           " for value " + std::to_string(e.value) + ". " + e.why + ". Check the MIR allocation.";
  }
}

void verifyAllocation(const Func &f, const Alloc &a, Target target, bool r10) {
  auto fn = f.fn;
  std::string error = allocationError(f, a, target, r10, fn.getSymName());
  if (!error.empty()) {
    std::fprintf(stderr, "%s\n", error.c_str());
    std::abort();
  }
}

} // namespace marmot::tier0::mir
