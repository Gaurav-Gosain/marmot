// Corrupt one part of a real allocation at a time. Always check the
// unmodified allocation first. Run the standalone tier0-alloc-test target.
#include "../MirAlloc.h"

#include <cstdio>
#include <cstdlib>

using marmot::tier0::Target;
using namespace marmot::tier0::mir;

namespace {

unsigned caught = 0;

struct Example {
  Func f;
  Alloc a;
  TargetRegs regs;
  Target target = Target::X64Elf;

  Example() { block(); }
  void block() {
    f.blocks.emplace_back();
    f.blocks.back().begin = f.blocks.back().end = f.insts.size();
  }
  VId value(Cls cls = Cls::Int) {
    VId v = f.vals.size();
    f.vals.emplace_back();
    f.vals.back().cls = cls;
    return v;
  }
  VId param(Cls cls = Cls::Int) {
    VId v = value(cls);
    f.blocks.back().params.push_back(v);
    if (f.blocks.size() == 1) f.params.push_back(v);
    return v;
  }
  Inst &emit(Op op, VId x = None, VId y = None, VId z = None) {
    f.insts.push_back(Inst{op});
    ++f.blocks.back().end;
    Inst &i = f.insts.back();
    i.a = x;
    i.b = y;
    i.c = z;
    for (VId v : {x, y, z})
      if (v != None) ++f.vals[v].uses;
    return i;
  }
  VId result(Inst &i, Cls cls = Cls::Int) {
    i.dst = value(cls);
    f.vals[i.dst].def = f.insts.size() - 1;
    return i.dst;
  }
  void call(std::vector<VId> args = {}) {
    emit(Op::Call).extra = f.calls.size();
    f.calls.emplace_back();
    f.calls.back().args = args;
    for (VId v : args) ++f.vals[v].uses;
  }
  void ret(std::vector<VId> values) {
    emit(Op::Ret).extra = f.rets.size();
    f.rets.push_back({values});
    for (VId v : values) ++f.vals[v].uses;
  }
  void check() {
    auto error = allocationError(f, a, target, true, "control");
    if (!error.empty()) {
      std::fprintf(stderr, "%s\n", error.c_str());
      std::exit(1);
    }
  }
  void run() {
    a = {};
    allocate(f, regs, a);
    check();
  }
  template <class F>
  void fault(const char *name, unsigned pc, VId v, const char *why, F mutate) {
    Alloc bad = a;
    mutate(bad);
    auto error = allocationError(f, bad, target, true, name);
    std::string expected = std::string("Register allocation failed in ") + name + " at instruction " +
                           std::to_string(pc) + " for value " + std::to_string(v) + ". " + why;
    if (error.compare(0, expected.size(), expected) != 0) {
      std::fprintf(stderr, "Expected %s. Got %s\n", expected.c_str(), error.c_str());
      std::exit(1);
    }
    std::printf("Caught %s\n", error.c_str());
    ++caught;
  }
};

Loc reg(uint8_t r) { return {Loc::Reg, r, 0}; }

// A hand-written assignment independent of the allocator. For x - y
// the emitter first copies x to the result. If the result is in rdi,
// that copy destroys y before the subtraction reads it.
void subtraction() {
  Example e;
  VId x = e.param(), y = e.param();
  VId diff = e.result(e.emit(Op::Sub, x, y));
  e.ret({diff});
  e.a.loc = {reg(6), reg(7), reg(6)};
  e.a.fused.resize(2);
  e.a.saves.resize(2);
  e.a.saveSlot.assign(3, None);
  e.a.callMap.resize(2);
  e.a.callLive.resize(2);
  e.check();
  e.fault("rightTie", 0, y, "Invalid input", [&](Alloc &a) { a.loc[diff] = reg(7); });
}

void arithmetic() {
  Example e;
  VId x = e.param(), y = e.param();
  VId sum = e.result(e.emit(Op::Add, x, y));
  VId prod = e.result(e.emit(Op::Mul, sum, x));
  e.ret({prod});
  e.run(); // spill everything
  e.fault("spill", 1, x, "Location also required", [&](Alloc &a) { a.loc[sum] = a.loc[x]; });
  e.regs.gpr.caller = {6, 7, 8};
  e.regs.tieFirst = true;
  e.run();
  e.fault("early", 1, x, "Location also required", [&](Alloc &a) { a.loc[sum] = a.loc[x]; });
  e.fault("shiftCount", 0, sum, "Fixed", [&](Alloc &a) { a.loc[sum] = reg(1); });
  e.fault("staleRemat", 1, sum, "Invalid rematerialization", [&](Alloc &a) { a.loc[sum].k = Loc::Remat; });
}

void byteBranch() {
  Example e;
  e.regs.gpr.caller = {6, 7, 8};
  VId x = e.param(), base = e.param(), index = e.param();
  VId v = e.result(e.emit(Op::CmpByte, x, base, index));
  e.emit(Op::CondBr, v).aux2 = 1;
  e.block();
  e.ret({});
  e.f.edges = {{1, 0, 0}, {1, 0, 0}};
  e.f.blocks[1].preds = {0};
  e.run();
  e.fault("byteIndex", 1, index, "Location also required", [&](Alloc &a) { a.loc[index] = a.loc[base]; });
}

void memoryAdd() {
  Example e;
  e.regs.gpr.caller = {6, 7, 8};
  VId p = e.param(), x = e.param(), i = e.param();
  e.emit(Op::MemAdd, p, x, i).aux = 8;
  e.ret({});
  e.run();
  e.fault("addIndex", 0, i, "Location also required", [&](Alloc &a) { a.loc[i] = a.loc[x]; });
}

void frameArgument() {
  Example e;
  e.f.objs.push_back({64, 8});
  VId base = e.result(e.emit(Op::Frame));
  Inst &word = e.emit(Op::FrameWord, base);
  word.aux = 8;
  VId v = e.result(word);
  e.call({v});
  e.ret({});
  e.run();
  e.fault("frameWord", 2, v, "Invalid frame argument", [&](Alloc &a) { a.loc[v] = reg(6); });
}

void memoryArithmetic() {
  for (Op op : {Op::MulMem, Op::FAddMem, Op::FMulMem}) {
    Example e;
    e.regs.gpr.caller = {6, 7, 8, 9};
    e.regs.fpr.caller = {0, 1};
    e.regs.tieFirst = true;
    Cls cls = op == Op::MulMem ? Cls::Int : Cls::F64;
    VId x = e.param(cls), base = e.param(), index = e.param();
    VId v = e.result(e.emit(op, x, base, index), cls);
    e.ret({v});
    e.run();
    e.fault("address", 0, index, "Location also required", [&](Alloc &a) { a.loc[index] = a.loc[base]; });
    if (op == Op::MulMem)
      e.fault("indexTie", 0, index, "Invalid input", [&](Alloc &a) { a.loc[v] = a.loc[index]; });
  }
}

void floatTies() {
  for (Cls cls : {Cls::F32, Cls::F64}) {
    for (Op op : {Op::FAdd, Op::FSub, Op::FMul, Op::FDiv}) {
      Example e;
      e.regs.tieFirst = true;
      e.regs.fpr.caller = {0, 1, 2};
      VId x = e.param(cls), y = e.param(cls);
      VId v = e.result(e.emit(op, x, y), cls);
      e.ret({v});
      e.run();
      if (e.a.loc[x].k != Loc::Reg || e.a.loc[v].k != Loc::Reg || e.a.loc[v].reg != e.a.loc[x].reg) {
        std::fprintf(stderr, "Expected the result in the first floating-point register. Check the last use.\n");
        std::exit(1);
      }
      e.fault("floatRight", 0, y, "Invalid input", [&](Alloc &a) { a.loc[v] = a.loc[y]; });
      e.f.rets[0].pieces.push_back(x);
      ++e.f.vals[x].uses;
      e.run();
      e.fault("floatEarly", 1, x, "Location also required", [&](Alloc &a) { a.loc[v] = a.loc[x]; });
    }
  }
}

void calls() {
  Example e;
  VId p = e.param(), y = e.param();
  e.f.vals[p].ptr = true;
  e.call({p, p, y});
  e.ret({p, y});
  e.regs.callSave = true;
  e.regs.gpr.caller = {6};
  e.run(); // p has three uses and gets saved. y spills.
  e.fault("missingSave", 0, p, "Call clobbers", [](Alloc &a) { a.saves[0].clear(); });
  e.fault("sharedSave", 0, p, "Location also required", [&](Alloc &a) { a.saveSlot[p] = a.loc[y].slot; });
  e.fault("missingRoot", 0, p, "Stack map omits", [&](Alloc &a) { a.callLive[0] = {a.loc[y].slot}; });
  e.fault("missingSpill", 0, y, "Stack map omits", [&](Alloc &a) { a.callLive[0] = {a.saveSlot[p]}; });

  Example twice;
  twice.f.hasSetjmp = true;
  VId x = twice.param();
  twice.call({x});
  twice.ret({x});
  twice.run();
  twice.fault("setjmp", 0, x, "Register in", [&](Alloc &a) { a.loc[x] = reg(3); });

  Example arm;
  arm.target = Target::Arm64MachO;
  arm.regs.gpr.callee = {19};
  arm.regs.fpr.callee = {8};
  VId i = arm.param(), d = arm.param(Cls::F64);
  arm.call();
  arm.ret({i, d});
  arm.run();
  arm.fault("callee", 0, i, "Missing callee", [](Alloc &a) { a.calleeGpr = 0; });
  arm.fault("calleeFP", 0, d, "Missing callee", [](Alloc &a) { a.calleeFpr = 0; });
  arm.fault("volatileFP", 0, d, "Call clobbers", [&](Alloc &a) { a.loc[d] = reg(16); });
  arm.fault("indirectScratch", 0, i, "Fixed", [&](Alloc &a) { a.loc[i] = reg(17); });

  Example helper;
  VId a = helper.param(Cls::F64);
  VId z = helper.result(helper.emit(Op::FMA, a, a, a), Cls::F64);
  helper.regs.fmaIsCall = true;
  helper.ret({a, z});
  helper.run();
  helper.fault("fma", 0, a, "Call clobbers", [&](Alloc &bad) { bad.loc[a] = reg(0); });
  helper.target = Target::Arm64MachO;
  helper.regs.fmaIsCall = false;
  helper.regs.fpr.caller = {0, 1};
  helper.run(); // the same instruction on arm64 has no clobber

  Example mem;
  VId dst = mem.param(), src = mem.param(), count = mem.param();
  mem.emit(Op::MemCall, dst, src, count);
  mem.ret({count});
  mem.run();
  mem.fault("memmove", 0, count, "Call clobbers", [&](Alloc &bad) { bad.loc[count] = reg(6); });

  Example result;
  VId arg = result.param();
  result.call({arg});
  VId r = result.value();
  result.f.vals[r].def = 0;
  result.f.calls[0].results = {r};
  result.ret({arg});
  result.run();
  result.fault("unusedResult", 0, arg, "Overwritten", [&](Alloc &bad) { bad.loc[r] = bad.loc[arg]; });
}

void loop() {
  Example e;
  e.regs.gpr.caller = {6, 7, 8, 9};
  VId x = e.param();
  e.emit(Op::Br).extra = 0;
  e.block();
  VId p = e.param();
  VId c = e.result(e.emit(Op::ICmp, p, x));
  e.emit(Op::CondBr, c).extra = 1;
  e.f.insts.back().aux2 = 2;
  e.block();
  VId q = e.result(e.emit(Op::Add, p, p));
  e.emit(Op::Br).extra = 3;
  e.block();
  e.ret({p});
  e.f.edges = {{1, 0, 1}, {2, 1, 1}, {3, 1, 1}, {1, 1, 2}};
  e.f.edgeArgs = {x, q};
  ++e.f.vals[x].uses;
  ++e.f.vals[q].uses;
  e.f.blocks[1].preds = {0, 2};
  e.f.blocks[2].preds = e.f.blocks[3].preds = {1};
  e.run();
  // x is read in the header, never in the body. Only propagation
  // around the back edge can detect its loss in the body.
  e.fault("backEdge", 4, q, "Location also required", [&](Alloc &a) { a.loc[q] = a.loc[x]; });
  e.fault("badFusion", 3, q, "Invalid fused", [](Alloc &a) { a.fused[3] = 1; });
}

// An update in a separate latch. The header and the exit both need p.
// A read after the update in the latch must prevent the tie.
void backUpdate(bool lateRead) {
  Example e;
  e.regs.gpr.caller = {6, 7, 8, 9};
  VId initial = e.param(), step = e.param();
  e.emit(Op::Br).extra = 0;
  e.block();
  VId p = e.param();
  VId c = e.result(e.emit(Op::ICmp, p, step));
  e.emit(Op::CondBr, c).extra = 1;
  e.f.insts.back().aux2 = 2;
  e.block();
  VId q = e.result(e.emit(Op::Add, p, step));
  if (lateRead) e.result(e.emit(Op::Sub, p, step));
  e.emit(Op::Br).extra = 3;
  e.block();
  e.ret({p});
  e.f.edges = {{1, 0, 1}, {2, 1, 1}, {3, 1, 1}, {1, 1, 2}};
  e.f.edgeArgs = {initial, q};
  ++e.f.vals[initial].uses;
  ++e.f.vals[q].uses;
  e.f.blocks[1].preds = {0, 2};
  e.f.blocks[2].preds = e.f.blocks[3].preds = {1};
  e.run();
  if (e.a.loc[p].k != Loc::Reg || e.a.loc[q].k != Loc::Reg ||
      (e.a.loc[p].reg == e.a.loc[q].reg) == lateRead) {
    std::fprintf(stderr, "Unexpected loop register assignment. Check the last read in the latch.\n");
    std::exit(1);
  }
}

// A second read can only reuse the value from the same offset.
void forwardedRead() {
  Example e;
  VId p = e.param();
  VId x = e.result(e.emit(Op::Load, p));
  e.f.insts.back().aux = 8;
  VId y = e.result(e.emit(Op::Copy, x));
  e.f.insts.back().aux = 8;
  e.f.insts.back().extra = p;
  e.ret({y});
  e.run();
  e.f.insts[1].imm = 8;
  e.fault("wrongField", 1, y, "Invalid forwarded load", [](Alloc &) {});
}

} // namespace

int main() {
  setenv("MARMOT_STACKMAPS", "1", 1);
  setenv("MARMOT_TIER0_TIEBACK", "1", 1);
  setenv("MARMOT_TIER0_TIEFP", "1", 1);
  subtraction();
  arithmetic();
  byteBranch();
  memoryAdd();
  frameArgument();
  forwardedRead();
  memoryArithmetic();
  floatTies();
  calls();
  loop();
  backUpdate(false);
  backUpdate(true);
  std::printf("Caught %u allocation faults.\n", caught);
}
