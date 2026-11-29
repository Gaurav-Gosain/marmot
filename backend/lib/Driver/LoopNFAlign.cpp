// Raises the alignment of a loop top whose padding never runs (opt-in,
// MARMOT_LOOPNF_ALIGN=N, N a power of 2 above 16; unset or 0: off, and the
// pass is not in the pipeline).
//
// Block placement gives a hot loop's top block the target's loop alignment
// (x86: 16). Where that 16-byte position falls in a 64-byte line depends on
// everything placed before the function, so a gate can show a loop slower or
// faster from placement alone (rtcore: release iface 413 against 600 ms).
// -loop-align=64 fixes the position but pads every loop, and the padding of a
// loop entered by fall-through runs on each entry. This pass runs after block
// placement and raises to N only a loop's first block in layout whose layout
// predecessor cannot fall through (it ends in a jmp, ret or trap): the padding
// before it is never executed. A predecessor that ends in a noreturn call with
// no trap after it counts as falling through, so it is left as it is. Every
// other block keeps the alignment placement chose, and only blocks placement
// aligned (to 16 or more) are raised. x86 only for now.
//
// Design: .work notes of rtcore (loop alignment, option (c), after the dx
// critique).

#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/SmallVector.h"
#include "llvm/CodeGen/MachineBasicBlock.h"
#include "llvm/CodeGen/MachineFunction.h"
#include "llvm/CodeGen/MachineFunctionPass.h"
#include "llvm/CodeGen/MachineLoopInfo.h"
#include "llvm/CodeGen/Passes.h"
#include "llvm/CodeGen/TargetPassConfig.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/Target/RegisterTargetPassConfigCallback.h"
#include "llvm/Target/TargetMachine.h"

#include <cstdlib>
#include <string>

using namespace llvm;

namespace {

// The value of MARMOT_LOOPNF_ALIGN: 0 when off. A value that is not a power of
// 2 above 16 (and at most 4096) is reported once and turns the pass off.
unsigned loopNFAlign() {
  static const unsigned n = [] {
    const char *e = getenv("MARMOT_LOOPNF_ALIGN");
    if (!e || !*e || std::string(e) == "0")
      return 0u;
    char *end = nullptr;
    unsigned long v = strtoul(e, &end, 10);
    if (*end || v <= 16 || v > 4096 || (v & (v - 1))) {
      errs() << "marmot-backend: MARMOT_LOOPNF_ALIGN=" << e
             << " is not a power of 2 above 16, so loop tops keep their alignment\n";
      return 0u;
    }
    return unsigned(v);
  }();
  return n;
}

struct LoopNFAlign : MachineFunctionPass {
  static char ID;
  Align align;
  explicit LoopNFAlign(unsigned n) : MachineFunctionPass(ID), align(n) {}
  StringRef getPassName() const override { return "marmot loop top alignment"; }

  void getAnalysisUsage(AnalysisUsage &au) const override {
    au.addRequired<MachineLoopInfoWrapperPass>();
    au.setPreservesAll();
    MachineFunctionPass::getAnalysisUsage(au);
  }

  bool runOnMachineFunction(MachineFunction &mf) override {
    if (!mf.getTarget().getTargetTriple().isX86())
      return false;
    MachineLoopInfo &mli = getAnalysis<MachineLoopInfoWrapperPass>().getLI();
    if (mli.empty())
      return false;
    DenseMap<const MachineBasicBlock *, unsigned> pos;
    unsigned i = 0;
    for (const MachineBasicBlock &b : mf)
      pos[&b] = i++;
    bool changed = false;
    SmallVector<MachineLoop *, 16> work(mli.begin(), mli.end());
    while (!work.empty()) {
      MachineLoop *l = work.pop_back_val();
      work.append(l->begin(), l->end());
      MachineBasicBlock *top = nullptr;
      for (MachineBasicBlock *b : l->blocks())
        if (!top || pos[b] < pos[top])
          top = b;
      if (!top || top == &mf.front() || top->getAlignment() < Align(16) ||
          top->getAlignment() >= align)
        continue;
      MachineBasicBlock &prev = *std::prev(top->getIterator());
      if (prev.canFallThrough())
        continue;
      top->setAlignment(align, top->getMaxBytesForAlignment());
      changed = true;
    }
    return changed;
  }
};

char LoopNFAlign::ID = 0;

} // namespace

// Registers the callback once (see marmotParkClearLinked for why it is not a
// global object). It adds the pass right after block placement, and only when
// the switch is on, so the pipeline of a build without it is unchanged.
bool marmotLoopNFAlignLinked() {
  static RegisterTargetPassConfigCallback callback(
      [](TargetMachine &, PassManagerBase &, TargetPassConfig *pc) {
        if (unsigned n = loopNFAlign())
          pc->insertPass(&MachineBlockPlacementID, IdentifyingPassPtr(new LoopNFAlign(n)));
      });
  return loopNFAlign() != 0;
}
