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
// loads. ELF .debug_marmot_smaps: the linker keeps it, marmot-pcln reads it
// from the linked binary (pcln::addStackMaps), and strip removes it with the
// DWARF, so the table comes from the same path as without maps.
// Mach-O __DWARF,__marmot_smaps: the linker drops it, and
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
  std::vector<std::pair<MCSymbol *, uint32_t>> sites;  // return address, map
};
std::mutex tableMu;
std::map<const Function *, FuncMaps> table;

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
    if (!fn.hasGC() || fn.getGC() != kGCName) return false;
    MachineFrameInfo &mfi = mf.getFrameInfo();
    const TargetSubtargetInfo &st = mf.getSubtarget();
    const TargetRegisterInfo *tri = st.getRegisterInfo();
    const TargetFrameLowering *tfl = st.getFrameLowering();
    if (mf.exposesReturnsTwice() || mfi.hasVarSizedObjects() || tri->hasStackRealignment(mf) || !tfl->hasFP(mf))
      return false;
    std::vector<MachineInstr *> calls;
    for (MachineBasicBlock &mbb : mf) {
      if (mbb.isEHPad()) return false;
      for (MachineInstr &mi : mbb)
        if (mi.isCall() && !mi.isReturn() && !mi.getPostInstrSymbol()) calls.push_back(&mi);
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
    if (!ns && !no) return false;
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

    // A map at each call with a dead word.
    FuncMaps fm;
    std::map<std::string, uint32_t> mapIds;
    MCContext &ctx = mf.getContext();
    for (MachineBasicBlock &mbb : mf) {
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
        if (!smapsDebug.empty()) {
          std::sort(dead.begin(), dead.end());
          dbgOs << "SMAPS " << mf.getName() << " site " << tii->getName(mi.getOpcode()) << " dead";
          for (uint32_t w : dead) dbgOs << " " << w;
          dbgOs << "\n";
        }
        if (dead.empty()) continue;
        uint32_t nwords = 0;
        for (uint32_t w : dead) nwords = std::max(nwords, w + 1);
        std::string bits((nwords + 7) / 8, char(0xff));
        if (nwords % 8) bits.back() = char((1u << (nwords % 8)) - 1);
        for (uint32_t w : dead) bits[w / 8] = char(bits[w / 8] & ~(1u << (w % 8)));
        std::string key = std::to_string(nwords) + ":" + bits;
        auto [it, fresh] = mapIds.try_emplace(key, uint32_t(fm.maps.size()));
        if (fresh) fm.maps.push_back({nwords, bits});
        MCSymbol *sym = ctx.createTempSymbol("smap", true);
        mi.setPostInstrSymbol(mf, sym);
        fm.sites.push_back({sym, it->second});
      }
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

// Section format, per function: uleb name length, name (the object symbol),
// uleb maps, per map uleb words and its bytes, uleb sites, per site a 4-byte
// offset of the return address from the function start and uleb map index.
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
      sec = ctx.getMachOSection("__DWARF", "__marmot_smaps", MachO::S_ATTR_DEBUG, SectionKind::getMetadata());
    else
      sec = ctx.getELFSection(".debug_marmot_smaps", ELF::SHT_PROGBITS, 0);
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
      for (auto &[sym, id] : fm.sites) {
        ap.emitLabelDifference(sym, start, 4);
        os.emitULEB128IntValue(id);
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
        pc->insertPass(&StackMapLivenessID, IdentifyingPassPtr(new LLVMStackMaps()));
      });
  static GCRegistry::Add<MapsGC> strategy(kGCName, "marmot LLVM stack maps");
  static GCMetadataPrinterRegistry::Add<MapsPrinter> printer(kGCName, "marmot LLVM stack maps");
  return true;
}

// Marks the module's x86-64 ELF and arm64 Mach-O functions for maps.
void marmotStackMapsLLVMMark(Module &m) {
  if (!marmotStackMapsLLVMOn()) return;
  const Triple &tt = m.getTargetTriple();
  // x86-64 ELF, and arm64 Mach-O through the pc table fragments. Each target
  // comes on with a conform gcstress run with poison on it: arm64 ELF (the
  // pass handles its frame layout, llvm-stackmaps-arm64.mlir) and x86-64
  // Mach-O wait for theirs.
  bool x64 = tt.getArch() == Triple::x86_64 && tt.isOSBinFormatELF();
  bool a64 = tt.getArch() == Triple::aarch64 && tt.isOSBinFormatMachO();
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
