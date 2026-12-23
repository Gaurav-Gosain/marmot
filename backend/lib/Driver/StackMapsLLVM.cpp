// Stack maps for LLVM-compiled functions (MARMOT_STACKMAPS_LLVM=1, opt-in).
//
// LLVM frames have no stack maps: the collector scans them word by word, so
// a dead spill slot or a stack object the code has not written yet keeps the
// heap objects its stale words point to. This pass writes, at each call, a
// map of the frame words that are dead there, in the form of the tier0 maps
// (pc table version 4): one bit per word below the frame pointer, 0 for a
// word the collector may skip. Words the map does not cover are scanned
// conservatively. The maps carry liveness only, no types: a word whose value
// is still needed stays in the map whatever it holds.
//
// Placement. The pass runs after StackMapLivenessID, the last pass of
// addMachinePasses before addPreEmitPass2: frame layout, stack coloring,
// branch folding, tail duplication, block placement, post-RA scheduling and
// branch relaxation have all run. The passes after it (x86-64: CFI
// instructions, retpoline and return thunks, LVI return hardening, indirect
// branch tracking; arm64: branch targets, compressed jump tables,
// unbundling) do not move a call, add one or change a frame offset.
//
// Binding. Each mapped call gets a post-instruction symbol: the AsmPrinter
// emits it right after the call, so it is the return address. Setting it
// this late cannot change branch folding or tail merging, which have run.
// The GC metadata printer below writes the maps into a section no segment
// loads. ELF .debug_marmot_smap2: the linker keeps it, marmot-pcln reads it
// from the linked binary (pcln::addStackMaps), and strip removes it with the
// DWARF, so the table comes from the same path as without maps.
// Mach-O __DWARF,__marmot_smap2: the linker drops it, and
// pcln::makeFragment turns it into the fragment's M and S lines.
//
// Liveness. LiveIntervals and LiveStacks are gone at this point, so the pass
// computes its own over the final machine code, with no target opcodes:
//   - spill slots (8-byte spill slot frame objects): by the frame index in
//     the memory operands. Only a plain store defines a slot: one memory
//     operand, an 8-byte store at offset 0, on an instruction that does not
//     load and is no call or inline asm. Every other access to the slot uses
//     it: memory operands can leave out a load (a folded read-modify-write
//     such as ADD64mi32 carries one store-only operand). A slot is dead at a
//     call when no path from the call uses it before it is defined.
//   - other stack objects (allocas): first touch. A memory operand on the
//     object (by frame index, or by an IR value whose underlying object is
//     its alloca) touches it. An object is dead at a call when no path from
//     the entry to the call has touched it.
//   - an instruction that names the frame pointer or the stack pointer as an
//     explicit operand without a memory operand the pass can place (an
//     address computation, an access with no memory operand, inline asm)
//     touches every object; one that also may load or store uses every slot.
//     So an unknown access keeps everything it could reach live.
// Candidates (pc table version 6): see LLVMStackCands below. A stack object
// the code reaches after a call only through a pointer is left out of the
// call's map and listed in the site's candidate map; the frame scan scans it
// only when a word it keeps points into it. MARMOT_STACKMAPS_LLVM_CANDS=0
// turns candidates off (step 1 maps only).
// Functions with returns_twice calls (setjmp), EH pads, variable-sized
// objects, stack realignment or no frame pointer get no maps.
// -marmot-smaps-debug=FILE prints each classification and the dead words at
// each call; marmot-smaps-mir runs the pass over hand-written MIR, so the
// lit tests cover each kind of access (llvm-stackmaps-kinds.mlir).

#include "llvm/Analysis/ValueTracking.h"
#include "llvm/CodeGen/AsmPrinter.h"
#include "llvm/CodeGen/GCMetadata.h"
#include "llvm/CodeGen/GCMetadataPrinter.h"
#include "llvm/CodeGen/MachineFrameInfo.h"
#include "llvm/CodeGen/MachineFunction.h"
#include "llvm/CodeGen/MachineFunctionPass.h"
#include "llvm/CodeGen/MachineMemOperand.h"
#include "llvm/CodeGen/Passes.h"
#include "llvm/CodeGen/PseudoSourceValue.h"
#include "llvm/CodeGen/TargetFrameLowering.h"
#include "llvm/CodeGen/TargetLowering.h"
#include "llvm/CodeGen/TargetPassConfig.h"
#include "llvm/CodeGen/TargetRegisterInfo.h"
#include "llvm/CodeGen/TargetInstrInfo.h"
#include "llvm/CodeGen/TargetSubtargetInfo.h"
#include "llvm/ADT/BitVector.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/PostOrderIterator.h"
#include "llvm/BinaryFormat/ELF.h"
#include "llvm/BinaryFormat/MachO.h"
#include "llvm/IR/GCStrategy.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/Module.h"
#include "llvm/MC/MCContext.h"
#include "llvm/MC/MCSectionELF.h"
#include "llvm/MC/MCSectionMachO.h"
#include "llvm/Support/CommandLine.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/raw_ostream.h"
#include <optional>
#include "llvm/MC/MCStreamer.h"
#include "llvm/Target/RegisterTargetPassConfigCallback.h"
#include "llvm/Target/TargetMachine.h"
#include "llvm/TargetParser/Triple.h"

#include <algorithm>
#include <cstdlib>
#include <map>
#include <mutex>
#include <string>
#include <vector>

using namespace llvm;

namespace {

const char *const kGCName = "marmot-maps";

cl::opt<std::string> smapsDebug("marmot-smaps-debug", cl::Hidden, cl::value_desc("file"),
                                cl::desc("append how the LLVM stack map pass classifies each frame access to file (- for stderr)"));

bool mapsOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_STACKMAPS_LLVM");
    return e && *e == '1';
  }();
  return on;
}

// The maps of one function, from the pass to the printer.
struct FuncMaps {
  std::vector<std::pair<uint32_t, std::string>> maps;  // words, bits
  struct Site {
    MCSymbol *ret;  // return address
    uint32_t map;
    uint32_t cand;  // 0, or 1 + the map of the candidate words
  };
  std::vector<Site> sites;
};
std::mutex tableMu;
std::map<const Function *, FuncMaps> table;


// ---- candidates (pc table version 6) ----
//
// A stack object (an alloca's frame object) is a candidate at a call when the
// code touched it before the call and reaches it after the call only through
// a pointer: no instruction on a path from the call (the call included) names
// its frame index, and none reads a register or a spill slot that may hold an
// address computed from it. A candidate is left out of the call's map; the
// frame scan scans it only when a word it keeps points into it. The address
// rule matters because LLVM may keep an address computed from the object in a
// register (the base of a strength-reduced loop, which may point outside the
// object): such a value is no valid interior pointer, so the frame scan would
// not match it. Pointers the code stores or that a call returns are Go
// pointers: they point into the object.
//
// This runs after register allocation and before frame layout
// (after FixupStatepointCallerSaved), where frame indices name objects
// exactly and rematerialized addresses are frame index operands. The final
// pass (LLVMStackMaps) takes the sets by call instruction: a call that a later
// pass copied (tail duplication) has none, and an object accessed after the
// call in the final code (a memory operand on it) stays in the map.
//
// Derived addresses: forward over register units and spill slots, the
// objects each may derive from. An instruction that names an object's frame
// index or reads a derived register or slot gives its defs those objects; a
// reload copies its slot's set, a spill sets its slot; a call result derives
// from nothing; a call clobbers by its register mask. A value loaded through a
// derived address counts as derived (x86 folds loads into arithmetic): more
// objects stay in the map, none leaves it wrongly. Then backward: the objects
// named, or read through a derived register or slot, on some path from each
// call.
// Per call: the candidate frame indices, with the call's opcode and callee.
// Instructions are recycled: a later pass may put a different call at the
// address of an erased one. The final pass uses a set only when the call there
// still has this opcode and callee.
struct CallCands {
  unsigned opc = 0;
  const void *callee = nullptr;
  SmallVector<int, 4> fis;
};
const void *calleeOf(const MachineInstr &mi) {
  if (!mi.getNumOperands()) return nullptr;
  const MachineOperand &op = mi.getOperand(0);
  if (op.isGlobal()) return op.getGlobal();
  if (op.isSymbol()) return op.getSymbolName();
  if (op.isMCSymbol()) return op.getMCSymbol();
  return nullptr;  // indirect: no candidates (the register may differ after rewriting)
}
std::mutex candMu;
std::map<const MachineFunction *, DenseMap<const MachineInstr *, CallCands>> candTable;

bool candsOn() {
  static const bool on = [] {
    const char *e = getenv("MARMOT_STACKMAPS_LLVM_CANDS");
    return !(e && *e == '0');
  }();
  return on;
}

struct LLVMStackCands : MachineFunctionPass {
  static char ID;
  LLVMStackCands() : MachineFunctionPass(ID) {}
  StringRef getPassName() const override { return "marmot LLVM stack map candidates"; }
  void getAnalysisUsage(AnalysisUsage &au) const override {
    au.setPreservesAll();
    MachineFunctionPass::getAnalysisUsage(au);
  }

  bool runOnMachineFunction(MachineFunction &mf) override {
    {
      std::lock_guard<std::mutex> lock(candMu);
      candTable.erase(&mf);
    }
    const Function &fn = mf.getFunction();
    if (!candsOn() || !fn.hasGC() || fn.getGC() != kGCName || mf.exposesReturnsTwice()) return false;
    MachineFrameInfo &mfi = mf.getFrameInfo();
    if (mfi.hasVarSizedObjects()) return false;
    std::vector<int> objs;
    DenseMap<int, unsigned> oIdx, spIdx;
    for (int fi = 0; fi < mfi.getObjectIndexEnd(); ++fi) {
      if (mfi.isDeadObjectIndex(fi) || mfi.isVariableSizedObjectIndex(fi) || mfi.isFixedObjectIndex(fi))
        continue;
      if (mfi.isSpillSlotObjectIndex(fi)) {
        unsigned k = spIdx.size();
        spIdx[fi] = k;
      } else if (mfi.getObjectSize(fi) >= 8 && mfi.getObjectAllocation(fi)) {
        oIdx[fi] = objs.size();
        objs.push_back(fi);
      }
    }
    const unsigned no = objs.size(), nsp = spIdx.size();
    if (!no || mf.size() > 4000 || no > 512) return false;
    const TargetRegisterInfo *tri = mf.getSubtarget().getRegisterInfo();
    const TargetInstrInfo *tii = mf.getSubtarget().getInstrInfo();
    const unsigned nu = tri->getNumRegUnits();
    typedef std::vector<BitVector> St;  // nu register units, then nsp spill slots
    auto fresh = [&] { return St(nu + nsp, BitVector(no)); };
    // Applies mi to s; with rd, first adds to rd the objects mi names or reads
    // through a derived register or slot.
    auto step = [&](const MachineInstr &mi, St &s, BitVector *rd) {
      BitVector in(no);
      for (const MachineOperand &op : mi.operands()) {
        if (op.isFI()) {
          if (auto it = oIdx.find(op.getIndex()); it != oIdx.end()) in.set(it->second);
        } else if (op.isReg() && op.isUse() && op.getReg().isPhysical()) {
          for (auto u : tri->regunits(op.getReg().asMCReg())) in |= s[unsigned(u)];
        }
      }
      int sfi = -1;
      if (tii->isLoadFromStackSlot(mi, sfi))
        if (auto it = spIdx.find(sfi); it != spIdx.end()) in |= s[nu + it->second];
      if (rd) *rd |= in;
      if (mi.isCall()) {
        for (const MachineOperand &op : mi.operands())
          if (op.isRegMask())
            for (unsigned r = 1; r < tri->getNumRegs(); r++)
              if (op.clobbersPhysReg(MCRegister(r)))
                for (auto u : tri->regunits(MCRegister(r))) s[unsigned(u)].reset();
        in.reset();
      }
      sfi = -1;
      if (tii->isStoreToStackSlot(mi, sfi))
        if (auto it = spIdx.find(sfi); it != spIdx.end()) {
          s[nu + it->second] = in;
          return;
        }
      for (const MachineOperand &op : mi.operands())
        if (op.isReg() && op.isDef() && op.getReg().isPhysical())
          for (auto u : tri->regunits(op.getReg().asMCReg())) {
            if (op.getSubReg() || op.isUndef()) s[unsigned(u)] |= in;
            else s[unsigned(u)] = in;
          }
    };
    DenseMap<const MachineBasicBlock *, St> dOut;
    auto entry = [&](const MachineBasicBlock *b) {
      St s = fresh();
      for (const MachineBasicBlock *p : b->predecessors())
        if (auto it = dOut.find(p); it != dOut.end())
          for (unsigned i = 0; i < s.size(); i++) s[i] |= it->second[i];
      return s;
    };
    ReversePostOrderTraversal<MachineFunction *> rpo(&mf);
    for (bool ch = true; ch;) {
      ch = false;
      for (MachineBasicBlock *b : rpo) {
        St s = entry(b);
        for (MachineInstr &mi : *b) step(mi, s, nullptr);
        auto it = dOut.find(b);
        if (it == dOut.end() || it->second != s) {
          dOut[b] = std::move(s);
          ch = true;
        }
      }
    }
    // Per instruction: the objects it uses (names, or reads derived).
    DenseMap<const MachineBasicBlock *, std::vector<BitVector>> uses;
    for (MachineBasicBlock &b : mf) {
      St s = entry(&b);
      std::vector<BitVector> v;
      for (MachineInstr &mi : b) {
        BitVector r(no);
        step(mi, s, &r);
        v.push_back(std::move(r));
      }
      uses[&b] = std::move(v);
    }
    // Forward: touched on some path from the entry (named, by frame index).
    DenseMap<const MachineBasicBlock *, BitVector> tOut, uIn;
    for (MachineBasicBlock &b : mf) tOut[&b] = BitVector(no), uIn[&b] = BitVector(no);
    auto names = [&](const MachineInstr &mi, BitVector &t) {
      for (const MachineOperand &op : mi.operands())
        if (op.isFI())
          if (auto it = oIdx.find(op.getIndex()); it != oIdx.end()) t.set(it->second);
    };
    auto tIn = [&](const MachineBasicBlock *b) {
      BitVector t(no);
      for (const MachineBasicBlock *p : b->predecessors()) t |= tOut[p];
      return t;
    };
    for (bool ch = true; ch;) {
      ch = false;
      for (MachineBasicBlock *b : rpo) {
        BitVector t = tIn(b);
        for (MachineInstr &mi : *b) names(mi, t);
        if (t != tOut[b]) tOut[b] = t, ch = true;
      }
    }
    auto uOut = [&](const MachineBasicBlock *b) {
      BitVector t(no);
      for (const MachineBasicBlock *x : b->successors()) t |= uIn[x];
      return t;
    };
    for (bool ch = true; ch;) {
      ch = false;
      for (MachineBasicBlock *b : post_order(&mf)) {
        BitVector t = uOut(b);
        auto &v = uses[b];
        for (size_t i = v.size(); i-- > 0;) t |= v[i];
        if (t != uIn[b]) uIn[b] = t, ch = true;
      }
    }
    DenseMap<const MachineInstr *, CallCands> out;
    for (MachineBasicBlock &b : mf) {
      DenseMap<const MachineInstr *, BitVector> after;
      BitVector u = uOut(&b);
      auto &v = uses[&b];
      size_t i = v.size();
      for (auto it = b.rbegin(); it != b.rend(); ++it) {
        u |= v[--i];
        if (it->isCall()) after[&*it] = u;  // the call's own uses included
      }
      BitVector t = tIn(&b);
      for (MachineInstr &mi : b) {
        names(mi, t);
        if (!mi.isCall() || mi.isReturn() || !calleeOf(mi)) continue;
        BitVector c = t;
        c.reset(after[&mi]);
        if (c.none()) continue;
        CallCands cc;
        cc.opc = mi.getOpcode();
        cc.callee = calleeOf(mi);
        for (unsigned k : c.set_bits()) cc.fis.push_back(objs[k]);
        out[&mi] = std::move(cc);
      }
    }
    if (!out.empty()) {
      std::lock_guard<std::mutex> lock(candMu);
      candTable[&mf] = std::move(out);
    }
    return false;
  }
};

char LLVMStackCands::ID = 0;

struct LLVMStackMaps : MachineFunctionPass {
  static char ID;
  LLVMStackMaps() : MachineFunctionPass(ID) {}
  StringRef getPassName() const override { return "marmot LLVM stack maps"; }
  void getAnalysisUsage(AnalysisUsage &au) const override {
    au.setPreservesAll();
    MachineFunctionPass::getAnalysisUsage(au);
  }

  bool runOnMachineFunction(MachineFunction &mf) override {
    const Function &fn = mf.getFunction();
    // The candidate sets of this function (LLVMStackCands), by call.
    DenseMap<const MachineInstr *, CallCands> cands;
    {
      std::lock_guard<std::mutex> lock(candMu);
      if (auto it = candTable.find(&mf); it != candTable.end()) {
        cands = std::move(it->second);
        candTable.erase(it);
      }
    }
    if (!fn.hasGC() || fn.getGC() != kGCName) return false;
    MachineFrameInfo &mfi = mf.getFrameInfo();
    const TargetSubtargetInfo &st = mf.getSubtarget();
    const TargetRegisterInfo *tri = st.getRegisterInfo();
    const TargetFrameLowering *tfl = st.getFrameLowering();
    if (mf.exposesReturnsTwice() || mfi.hasVarSizedObjects() || tri->hasStackRealignment(mf) || !tfl->hasFP(mf))
      return false;
    std::vector<MachineInstr *> calls;
    bool hasAsm = false;
    for (MachineBasicBlock &mbb : mf) {
      if (mbb.isEHPad()) return false;
      for (MachineInstr &mi : mbb) {
        if (mi.isCall() && !mi.isReturn() && !mi.getPostInstrSymbol()) calls.push_back(&mi);
        hasAsm |= mi.isInlineAsm();
      }
    }
    if (calls.empty()) return false;
    const Register fp = tri->getFrameRegister(mf);
    const Register sp = st.getTargetLowering()->getStackPointerRegisterToSaveRestore();

    // Frame objects: 8-byte spill slots (liveness) and the other objects
    // (first touch), with their words below the frame pointer.
    std::vector<int> slots, objs;
    DenseMap<int, unsigned> sIdx, oIdx;
    DenseMap<const AllocaInst *, unsigned> byAlloca;
    for (int fi = 0; fi < mfi.getObjectIndexEnd(); ++fi) {
      if (mfi.isDeadObjectIndex(fi) || mfi.isVariableSizedObjectIndex(fi) || mfi.getObjectSize(fi) <= 0) continue;
      if (mfi.getStackID(fi) != TargetStackID::Default) return false;  // scalable (SVE) objects: no fp offset
      if (mfi.isSpillSlotObjectIndex(fi)) {
        if (mfi.getObjectSize(fi) != 8) continue;
        sIdx[fi] = slots.size();
        slots.push_back(fi);
      } else {
        oIdx[fi] = objs.size();
        if (const AllocaInst *ai = mfi.getObjectAllocation(fi)) byAlloca[ai] = objs.size();
        objs.push_back(fi);
      }
    }
    const unsigned ns = slots.size(), no = objs.size();
    // A function with no slot and no object still gets maps: its pad words
    // are dead, and its other words stay live (callee-save slots, which the
    // frame scan keeps for frames without save information).
    // The frame pointer's place among the frame objects: the slot it is saved
    // in, which it points at (AArch64 frame record; x86-64 pushes rbp outside
    // the callee-saved info, so it has none).
    std::optional<int64_t> fpSlot;
    for (const CalleeSavedInfo &cs : mfi.getCalleeSavedInfo())
      if (cs.getReg() == fp.asMCReg() && !cs.isSpilledToReg()) fpSlot = mfi.getObjectOffset(cs.getFrameIdx());
    // The offset of a frame object from the frame pointer. x86-64 answers
    // getFrameIndexReference with fp. AArch64 often answers with sp; then the
    // offset comes from the saved fp slot. When both exist they must agree,
    // or the function gets no maps.
    auto fpOffset = [&](int fi, int64_t &off) {
      Register reg;
      int64_t r = tfl->getFrameIndexReference(mf, fi, reg).getFixed();
      std::optional<int64_t> bySlot;
      if (fpSlot) bySlot = mfi.getObjectOffset(fi) - *fpSlot;
      if (reg == fp) {
        if (bySlot && *bySlot != r) return false;
        off = r;
        return true;
      }
      if (!bySlot) return false;
      off = *bySlot;
      return true;
    };
    // The word indices of a frame object: word i is at fp - 8 (i + 1). Only
    // whole words below the frame pointer.
    auto words = [&](int fi, std::vector<uint32_t> &out) {
      int64_t off;
      if (!fpOffset(fi, off)) return false;
      int64_t lo = off, hi = off + mfi.getObjectSize(fi);
      for (int64_t a = (lo + 7) & ~int64_t(7); a + 8 <= hi; a += 8)
        if (a <= -8) out.push_back(uint32_t(-a / 8 - 1));
      return true;
    };
    std::vector<std::vector<uint32_t>> slotWords(ns), objWords(no);
    for (unsigned i = 0; i < ns; i++)
      if (!words(slots[i], slotWords[i])) return false;
    for (unsigned i = 0; i < no; i++)
      if (!words(objs[i], objWords[i])) return false;

    // Pad words: words between the frame pointer and the stack pointer at a
    // call that no frame object covers and that are outside the outgoing
    // argument area (alignment padding). Nothing in this function stores to
    // them, so what they hold was left by earlier callees of its callers: a
    // stale pointer there kept its object, and reached candidates, through the
    // conservative scan of the words below a map. The maps call them dead at
    // every site. Every fixed object covers (callee-save slots, the stack
    // protector, varargs save areas, incoming arguments), as does every live
    // object of any size. Only with a reserved call frame (the stack pointer
    // does not move in the body), no inline asm, and the bottom of the frame
    // known: the frame objects the target addresses from sp agree on the
    // distance from fp to sp. Else no pad words (the words stay conservative).
    std::vector<uint32_t> padWords;
    // The words a map covers at least: down to the outgoing argument area
    // when the bottom of the frame is known, else one word. A map with no
    // dead word still marks the frame as described.
    uint32_t frameWords = 1;
    if (!hasAsm && tfl->hasReservedCallFrame(mf)) {
      std::optional<int64_t> bottom;  // sp - fp at every call
      std::vector<std::pair<int64_t, int64_t>> cover;
      bool ok = true;
      for (int fi = mfi.getObjectIndexBegin(); ok && fi < mfi.getObjectIndexEnd(); ++fi) {
        bool fixed = mfi.isFixedObjectIndex(fi);
        if (!fixed && mfi.isDeadObjectIndex(fi)) continue;
        if (mfi.getObjectSize(fi) <= 0) continue;
        int64_t off;
        if (!fpOffset(fi, off)) {
          ok = false;
          break;
        }
        cover.push_back({off, off + mfi.getObjectSize(fi)});
        Register r;
        int64_t s = tfl->getFrameIndexReferencePreferSP(mf, fi, r, false).getFixed();
        if (r != sp) continue;
        if (bottom && *bottom != off - s) ok = false;
        bottom = off - s;
      }
      if (ok && bottom && *bottom < 0 && *bottom % 8 == 0) {
        int64_t args = int64_t(mfi.getMaxCallFrameSize());
        if (-(*bottom + args) >= 8) frameWords = uint32_t(-(*bottom + args) / 8);
        for (int64_t a = -8; a >= *bottom; a -= 8) {
          if (a < *bottom + args) continue;
          bool covered = false;
          for (auto &[lo, hi] : cover) covered |= lo < a + 8 && a < hi;
          if (!covered) padWords.push_back(uint32_t(-a / 8 - 1));
        }
      }
    }

    // Per instruction: slots defined, slots used, objects touched. An access
    // the pass cannot classify for sure is a use, never a def only: an
    // instruction with no memory operand, a store-only memory operand on an
    // instruction that may load (a folded read-modify-write such as ADD64mi32
    // on a spill slot carries one), a partial store, inline asm, a call.
    // -marmot-smaps-debug prints each classification (the lit tests read it).
    const TargetInstrInfo *tii = st.getInstrInfo();
    std::string dbg;
    raw_string_ostream dbgOs(dbg);
    auto note = [&](const MachineInstr &mi, StringRef kind, StringRef what) {
      dbgOs << "SMAPS " << mf.getName() << " " << kind << " " << what << " " << tii->getName(mi.getOpcode()) << "\n";
    };
    bool logging = false;
    auto effect = [&](const MachineInstr &mi, BitVector &def, BitVector &use, BitVector &touch) {
      def.reset();
      use.reset();
      bool placed = false, unknownMem = false;
      unsigned nmmo = 0;
      for (const MachineMemOperand *mmo : mi.memoperands()) {
        nmmo++;
        int fi = INT32_MIN;
        if (const PseudoSourceValue *psv = mmo->getPseudoValue()) {
          if (const auto *fs = dyn_cast<FixedStackPseudoSourceValue>(psv)) fi = fs->getFrameIndex();
          else if (psv->kind() == PseudoSourceValue::Stack) { placed = true; continue; }  // outgoing arguments
          else continue;  // constant pool, GOT, jump table: not the frame
        } else if (const Value *v = mmo->getValue()) {
          const Value *u = getUnderlyingObject(v);
          if (const auto *ai = dyn_cast<AllocaInst>(u)) {
            auto it = byAlloca.find(ai);
            if (it == byAlloca.end()) { unknownMem = true; continue; }
            touch.set(it->second);
            placed = true;
            if (logging) note(mi, "touch", "O" + std::to_string(it->second));
            continue;
          }
          continue;  // not a stack object (if it is one through fp/sp, the operand check below catches it)
        } else {
          unknownMem = true;
          continue;
        }
        placed = true;
        if (auto it = sIdx.find(fi); it != sIdx.end()) {
          StringRef kind = "use-load";
          if (mmo->isStore() && !mmo->isLoad()) {
            bool whole = mmo->getOffset() == 0 && mmo->getSize().hasValue() && mmo->getSize().getValue() == 8 &&
                         mi.getNumMemOperands() == 1;
            if (mi.isCall() || mi.isInlineAsm()) kind = "use-opaque";
            else if (mi.mayLoad()) kind = "use-rmw";
            else if (!whole) kind = "use-partial";
            else kind = "def";
          }
          (kind == "def" ? def : use).set(it->second);
          if (logging) note(mi, kind, "S" + std::to_string(it->second));
        } else if (auto it = oIdx.find(fi); it != oIdx.end()) {
          touch.set(it->second);
          if (logging) note(mi, "touch", "O" + std::to_string(it->second));
        }
      }
      if (mi.getFlag(MachineInstr::FrameSetup) || mi.getFlag(MachineInstr::FrameDestroy)) return;
      bool frameOperand = mi.isInlineAsm();
      for (const MachineOperand &op : mi.operands())
        if (op.isReg() && !op.isImplicit() && op.isUse() && (op.getReg() == fp || op.getReg() == sp)) frameOperand = true;
      // A frame address the memory operands do not place: anything is reachable.
      if (frameOperand && (!placed || unknownMem || (!nmmo && (mi.mayLoad() || mi.mayStore())))) {
        touch.set();
        bool mem = mi.mayLoad() || mi.mayStore() || mi.isInlineAsm() || mi.isCall();
        if (mem) use.set(), def.reset();
        if (logging) note(mi, mem ? (mi.isInlineAsm() ? "use-asm" : !nmmo ? "use-nommo" : "use-unplaced") : "touch-addr", "all");
      }
      if (unknownMem && (mi.mayLoad() || mi.mayStore())) {
        touch.set(), use.set(), def.reset();
        if (logging) note(mi, "use-unknown", "all");
      }
    };

    // Slots: backward liveness.
    DenseMap<const MachineBasicBlock *, BitVector> liveIn;
    for (MachineBasicBlock &mbb : mf) liveIn[&mbb] = BitVector(ns);
    BitVector def(ns), use(ns), tch(no);
    auto exitOf = [&](const MachineBasicBlock *mbb) {
      BitVector l(ns);
      for (const MachineBasicBlock *s : mbb->successors()) l |= liveIn[s];
      return l;
    };
    for (bool changed = ns > 0; changed;) {
      changed = false;
      for (MachineBasicBlock *mbb : post_order(&mf)) {
        BitVector l = exitOf(mbb);
        for (auto it = mbb->rbegin(); it != mbb->rend(); ++it) {
          effect(*it, def, use, tch);
          l.reset(def);
          l |= use;
        }
        if (l != liveIn[mbb]) liveIn[mbb] = l, changed = true;
      }
    }
    // Objects: forward first touch.
    DenseMap<const MachineBasicBlock *, BitVector> touchedOut;
    for (MachineBasicBlock &mbb : mf) touchedOut[&mbb] = BitVector(no);
    auto entryOf = [&](const MachineBasicBlock *mbb) {
      BitVector t(no);
      for (const MachineBasicBlock *p : mbb->predecessors()) t |= touchedOut[p];
      return t;
    };
    ReversePostOrderTraversal<MachineFunction *> rpo(&mf);
    for (bool changed = no > 0; changed;) {
      changed = false;
      for (MachineBasicBlock *mbb : rpo) {
        BitVector t = entryOf(mbb);
        for (MachineInstr &mi : *mbb) effect(mi, def, use, t);
        if (t != touchedOut[mbb]) touchedOut[mbb] = t, changed = true;
      }
    }

    // Objects with a memory access after each call in the final code (placed
    // memory operands only): a candidate among them stays in the map.
    auto accesses = [&](const MachineInstr &mi, BitVector &a) {
      for (const MachineMemOperand *mmo : mi.memoperands()) {
        if (const PseudoSourceValue *psv = mmo->getPseudoValue()) {
          if (const auto *fs = dyn_cast<FixedStackPseudoSourceValue>(psv))
            if (auto it = oIdx.find(fs->getFrameIndex()); it != oIdx.end()) a.set(it->second);
        } else if (const Value *v = mmo->getValue()) {
          if (const auto *ai = dyn_cast<AllocaInst>(getUnderlyingObject(v)))
            if (auto it = byAlloca.find(ai); it != byAlloca.end()) a.set(it->second);
        }
      }
    };
    DenseMap<const MachineBasicBlock *, BitVector> accIn;
    for (MachineBasicBlock &mbb : mf) accIn[&mbb] = BitVector(no);
    auto accExit = [&](const MachineBasicBlock *mbb) {
      BitVector a(no);
      for (const MachineBasicBlock *s : mbb->successors()) a |= accIn[s];
      return a;
    };
    if (!cands.empty())
      for (bool changed = no > 0; changed;) {
        changed = false;
        for (MachineBasicBlock *mbb : post_order(&mf)) {
          BitVector a = accExit(mbb);
          for (auto it = mbb->rbegin(); it != mbb->rend(); ++it) accesses(*it, a);
          if (a != accIn[mbb]) accIn[mbb] = a, changed = true;
        }
      }

    // A map at each call with a dead word.
    FuncMaps fm;
    std::map<std::string, uint32_t> mapIds;
    MCContext &ctx = mf.getContext();
    // The id of map (nwords, bits) of dead words; a set bit for every word
    // below nwords not in dead.
    auto mapOf = [&](const std::vector<uint32_t> &dead, bool invert, uint32_t minWords) {
      uint32_t nwords = minWords;
      for (uint32_t w : dead) nwords = std::max(nwords, w + 1);
      std::string bits((nwords + 7) / 8, invert ? char(0) : char(0xff));
      if (!invert && nwords % 8) bits.back() = char((1u << (nwords % 8)) - 1);
      for (uint32_t w : dead) {
        if (invert) bits[w / 8] = char(bits[w / 8] | (1u << (w % 8)));
        else bits[w / 8] = char(bits[w / 8] & ~(1u << (w % 8)));
      }
      std::string key = std::to_string(nwords) + ":" + bits;
      auto [it, fresh] = mapIds.try_emplace(key, uint32_t(fm.maps.size()));
      if (fresh) fm.maps.push_back({nwords, bits});
      return it->second;
    };
    for (MachineBasicBlock &mbb : mf) {
      // Objects accessed after each call (backward).
      DenseMap<const MachineInstr *, BitVector> accAfter;
      if (!cands.empty()) {
        BitVector a = accExit(&mbb);
        for (auto it = mbb.rbegin(); it != mbb.rend(); ++it) {
          accesses(*it, a);
          if (it->isCall()) accAfter[&*it] = a;
        }
      }
      // Dead slots after each call (backward), untouched objects (forward).
      DenseMap<const MachineInstr *, BitVector> deadSlots, untouched;
      BitVector l = exitOf(&mbb);
      for (auto it = mbb.rbegin(); it != mbb.rend(); ++it) {
        effect(*it, def, use, tch);
        if (it->isCall()) {
          BitVector d = l;
          d |= use;  // the call's own uses
          deadSlots[&*it] = d.flip();
        }
        l.reset(def);
        l |= use;
      }
      BitVector t = entryOf(&mbb);
      logging = !smapsDebug.empty();
      for (MachineInstr &mi : mbb) {
        effect(mi, def, use, t);  // the call's own operands are live in it
        if (mi.isCall()) untouched[&mi] = BitVector(t).flip();
      }
      logging = false;
      for (MachineInstr &mi : mbb) {
        if (!mi.isCall() || mi.isReturn() || mi.getPostInstrSymbol()) continue;
        std::vector<uint32_t> dead;
        for (unsigned i : deadSlots[&mi].set_bits()) dead.insert(dead.end(), slotWords[i].begin(), slotWords[i].end());
        for (unsigned i : untouched[&mi].set_bits()) dead.insert(dead.end(), objWords[i].begin(), objWords[i].end());
        // Candidates: touched before the call (else untouched above), and no
        // access after it in the final code.
        std::vector<uint32_t> cw;
        if (auto ct = cands.find(&mi); ct != cands.end() && ct->second.opc == mi.getOpcode() &&
                                       ct->second.callee == calleeOf(mi))
          for (int fi : ct->second.fis) {
            auto it = oIdx.find(fi);
            if (it == oIdx.end() || untouched[&mi].test(it->second) || accAfter[&mi].test(it->second)) continue;
            cw.insert(cw.end(), objWords[it->second].begin(), objWords[it->second].end());
          }
        std::sort(cw.begin(), cw.end());
        cw.erase(std::unique(cw.begin(), cw.end()), cw.end());
        if (!smapsDebug.empty()) {
          std::sort(dead.begin(), dead.end());
          dbgOs << "SMAPS " << mf.getName() << " site " << tii->getName(mi.getOpcode()) << " dead";
          for (uint32_t w : dead) dbgOs << " " << w;
          if (!cw.empty()) {
            dbgOs << " cand";
            for (uint32_t w : cw) dbgOs << " " << w;
          }
          dbgOs << "\n";
        }
        std::vector<uint32_t> out = dead;
        out.insert(out.end(), padWords.begin(), padWords.end());
        out.insert(out.end(), cw.begin(), cw.end());
        uint32_t id = mapOf(out, false, frameWords), cid = cw.empty() ? 0 : mapOf(cw, true, 0) + 1;
        MCSymbol *sym = ctx.createTempSymbol("smap", true);
        mi.setPostInstrSymbol(mf, sym);
        fm.sites.push_back({sym, id, cid});
      }
    }
    if (!smapsDebug.empty() && !padWords.empty()) {
      dbgOs << "SMAPS " << mf.getName() << " pad";
      for (uint32_t w : padWords) dbgOs << " " << w;
      dbgOs << "\n";
    }
    if (!smapsDebug.empty()) {
      std::lock_guard<std::mutex> lock(tableMu);
      if (smapsDebug == "-") {
        errs() << dbg;
      } else {
        std::error_code ec;
        raw_fd_ostream os(smapsDebug, ec, sys::fs::OF_Append);
        if (!ec) os << dbg;
      }
    }
    if (fm.sites.empty()) return false;
    std::lock_guard<std::mutex> lock(tableMu);
    table[&fn] = std::move(fm);
    return true;
  }
};

char LLVMStackMaps::ID = 0;

// The strategy only names the functions to map and asks for the printer.
struct MapsGC : GCStrategy {
  MapsGC() { UsesMetadata = true; }
};

// Section format (.debug_marmot_smap2, Mach-O __marmot_smap2), per function:
// uleb name length, name (the object symbol), uleb maps, per map uleb words
// and its bytes, uleb sites, per site a 4-byte offset of the return address
// from the function start, uleb map index and uleb candidate map (0: none,
// else 1 + its index). The first format (.debug_marmot_smaps) had no
// candidate field; pcln reads both.
struct MapsPrinter : GCMetadataPrinter {
  void finishAssembly(Module &m, GCModuleInfo &, AsmPrinter &ap) override {
    std::vector<std::pair<const Function *, FuncMaps>> mine;
    {
      std::lock_guard<std::mutex> lock(tableMu);
      for (const Function &f : m)
        if (auto it = table.find(&f); it != table.end()) {
          mine.push_back({&f, std::move(it->second)});
          table.erase(it);
        }
    }
    if (mine.empty()) return;
    MCStreamer &os = *ap.OutStreamer;
    MCContext &ctx = os.getContext();
    const Triple &tt = ap.TM.getTargetTriple();
    MCSection *sec;
    if (tt.isOSBinFormatMachO())
      sec = ctx.getMachOSection("__DWARF", "__marmot_smap2", MachO::S_ATTR_DEBUG, SectionKind::getMetadata());
    else
      sec = ctx.getELFSection(".debug_marmot_smap2", ELF::SHT_PROGBITS, 0);
    os.switchSection(sec);
    for (auto &[f, fm] : mine) {
      MCSymbol *start = ap.getSymbol(f);
      StringRef name = start->getName();
      os.emitULEB128IntValue(name.size());
      os.emitBytes(name);
      os.emitULEB128IntValue(fm.maps.size());
      for (auto &[n, bits] : fm.maps) {
        os.emitULEB128IntValue(n);
        os.emitBytes(bits);
      }
      os.emitULEB128IntValue(fm.sites.size());
      for (const FuncMaps::Site &s : fm.sites) {
        ap.emitLabelDifference(s.ret, start, 4);
        os.emitULEB128IntValue(s.map);
        os.emitULEB128IntValue(s.cand);
      }
    }
  }
};

} // namespace

// Registers the pass, the strategy and the printer once (as
// marmotParkClearLinked in ParkClear.cpp: not global objects).
bool marmotStackMapsLLVMOn() {
  if (!mapsOn()) return false;
  static RegisterTargetPassConfigCallback callback(
      [](TargetMachine &, PassManagerBase &, TargetPassConfig *pc) {
        pc->insertPass(&FixupStatepointCallerSavedID, IdentifyingPassPtr(new LLVMStackCands()));
        pc->insertPass(&StackMapLivenessID, IdentifyingPassPtr(new LLVMStackMaps()));
      });
  static GCRegistry::Add<MapsGC> strategy(kGCName, "marmot LLVM stack maps");
  static GCMetadataPrinterRegistry::Add<MapsPrinter> printer(kGCName, "marmot LLVM stack maps");
  return true;
}

// Marks the module's x86-64 ELF and arm64 functions for maps.
void marmotStackMapsLLVMMark(Module &m) {
  if (!marmotStackMapsLLVMOn()) return;
  const Triple &tt = m.getTargetTriple();
  // x86-64 ELF and arm64 (ELF, and Mach-O through the pc table fragments).
  // Each target comes on with a conform gcstress run with poison on it:
  // x86-64 Mach-O waits for its own.
  bool x64 = tt.getArch() == Triple::x86_64 && tt.isOSBinFormatELF();
  bool a64 = tt.getArch() == Triple::aarch64 && (tt.isOSBinFormatELF() || tt.isOSBinFormatMachO());
  if (!x64 && !a64) return;
  for (Function &f : m)
    if (!f.isDeclaration() && !f.hasGC()) f.setGC(kGCName);
}

// The lit tests' entry (marmot-smaps-mir): the pass over one machine function
// read from MIR.
void marmotStackMapsLLVMRunMIR(llvm::MachineFunction &mf) {
  LLVMStackMaps pass;
  pass.runOnMachineFunction(mf);
}
