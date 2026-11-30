// RuntimeBitcode.cpp: see RuntimeBitcode.h.
#include "marmot/Driver/RuntimeBitcode.h"

#include "llvm/ADT/SetVector.h"
#include "llvm/ADT/DenseMap.h"
#include "llvm/ADT/SmallPtrSet.h"
#include "llvm/Bitcode/BitcodeReader.h"
#include "llvm/Bitcode/BitcodeWriter.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/LLVMContext.h"
#include "llvm/IR/Module.h"
#include "llvm/IR/Operator.h"
#include "llvm/Linker/Linker.h"
#include "llvm/Support/MemoryBuffer.h"
#include "llvm/Support/Format.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/Support/xxhash.h"
#include <map>
#include <set>

using namespace llvm;

namespace marmot {

namespace {

// Collects the global values a function body references, looking through
// constant expressions, in a fixed order: touchesLocalState's answer for a
// function in a cycle depends on the order it visits callees in, so a
// pointer keyed set (address order) made it differ from run to run.
using RefSet = SmallSetVector<const GlobalValue *, 16>;
void collectRefs(const Function &f, RefSet &out) {
  SmallVector<const Constant *, 16> work;
  SmallPtrSet<const Constant *, 16> seen;
  for (const BasicBlock &bb : f)
    for (const Instruction &inst : bb)
      for (const Use &op : inst.operands())
        if (auto *c = dyn_cast<Constant>(op.get()))
          if (seen.insert(c).second)
            work.push_back(c);
  while (!work.empty()) {
    const Constant *c = work.pop_back_val();
    if (auto *gv = dyn_cast<GlobalValue>(c)) {
      out.insert(gv);
      continue;
    }
    for (const Use &op : c->operands())
      if (auto *cc = dyn_cast<Constant>(op.get()))
        if (seen.insert(cc).second)
          work.push_back(cc);
  }
}

class Classifier {
public:
  // True if f, or an internal function reachable from f, touches an internal
  // global variable or alias.
  bool touchesLocalState(const Function *f) {
    auto it = memo.find(f);
    if (it != memo.end())
      return it->second;
    memo[f] = false; // cycles: assume clean, the other path decides
    RefSet refs;
    collectRefs(*f, refs);
    bool bad = false;
    for (const GlobalValue *gv : refs) {
      if (isa<GlobalVariable>(gv) || isa<GlobalAlias>(gv) || isa<GlobalIFunc>(gv)) {
        if (gv->hasLocalLinkage())
          bad = true;
      } else if (auto *callee = dyn_cast<Function>(gv)) {
        if (callee->hasLocalLinkage() && !callee->isDeclaration() &&
            touchesLocalState(callee))
          bad = true;
      }
      if (bad)
        break;
    }
    memo[f] = bad;
    return bad;
  }

private:
  DenseMap<const Function *, bool> memo;
};

// markOwnFeatures gives each function compiled with features beyond the C
// runtime's own (__attribute__((target("sha2")))) a "marmot-own-features"
// attribute with those features. The runtime's own are the most common
// "target-features" string of the module (the compiler's flags; ties go to
// the shorter string). setTargetAttrs gives every function the machine's
// features and adds these after them.
void markOwnFeatures(Module &m) {
  std::map<std::string, unsigned> count;
  for (Function &f : m)
    if (!f.isDeclaration())
      if (Attribute a = f.getFnAttribute("target-features"); a.isValid())
        ++count[a.getValueAsString().str()];
  if (count.empty())
    return;
  const std::string *base = nullptr;
  unsigned best = 0;
  for (auto &[s, n] : count)
    if (!base || n > best || (n == best && s.size() < base->size()))
      base = &s, best = n;
  SmallVector<StringRef, 16> baseList;
  StringRef(*base).split(baseList, ',', -1, false);
  std::set<StringRef> baseSet(baseList.begin(), baseList.end());
  for (Function &f : m) {
    if (f.isDeclaration())
      continue;
    Attribute a = f.getFnAttribute("target-features");
    if (!a.isValid())
      continue;
    SmallVector<StringRef, 16> own;
    a.getValueAsString().split(own, ',', -1, false);
    std::string extra;
    for (StringRef x : own)
      if (x.starts_with("+") && !baseSet.count(x))
        extra += (extra.empty() ? "" : ",") + x.str();
    if (!extra.empty())
      f.addFnAttr("marmot-own-features", extra);
  }
}

} // namespace

bool prepareRuntimeBitcode(const std::string &path, RuntimeLib &lib,
                           std::string &err) {
  auto buf = MemoryBuffer::getFile(path);
  if (!buf) {
    err = path + ": " + buf.getError().message();
    return false;
  }
  LLVMContext ctx;
  auto modOr = parseBitcodeFile((*buf)->getMemBufferRef(), ctx);
  if (!modOr) {
    err = path + ": " + toString(modOr.takeError());
    return false;
  }
  Module &m = **modOr;

  for (Function &f : m)
    if (f.isDeclaration() && !f.isIntrinsic())
      lib.referenced.insert(f.getName());
  for (GlobalVariable &v : m.globals())
    if (v.isDeclaration())
      lib.referenced.insert(v.getName());

  Classifier cls;
  SmallVector<Function *, 64> toDeclare;
  for (Function &f : m) {
    if (f.isDeclaration() || f.hasLocalLinkage())
      continue;
    bool keep = !f.hasFnAttribute(Attribute::NoInline) &&
                !f.hasFnAttribute(Attribute::Naked) && !f.isInterposable() &&
                !cls.touchesLocalState(&f);
    if (keep)
      lib.importable.insert(f.getName());
    else
      toDeclare.push_back(&f);
  }
  // Imported bodies must not drag stack protectors into Go functions.
  for (Function &f : m) {
    f.removeFnAttr(Attribute::StackProtect);
    f.removeFnAttr(Attribute::StackProtectStrong);
    f.removeFnAttr(Attribute::StackProtectReq);
  }
  markOwnFeatures(m);
  for (Function *f : toDeclare) {
    f->deleteBody();
    f->setComdat(nullptr);
  }
  for (GlobalVariable &gv : m.globals()) {
    if (gv.isDeclaration() || gv.hasLocalLinkage())
      continue;
    gv.setInitializer(nullptr);
    gv.setLinkage(GlobalValue::ExternalLinkage);
    gv.setComdat(nullptr);
  }
  // Internal functions and globals that are now unreferenced are dropped by
  // the linker (LinkOnlyNeeded only pulls what the destination needs).

  SmallString<0> out;
  raw_svector_ostream os(out);
  WriteBitcodeToFile(m, os);
  lib.bitcode = MemoryBuffer::getMemBufferCopy(StringRef(out.data(), out.size()),
                                               "rtcore.prepared.bc");
  return true;
}

bool linkRuntimeBitcode(Module &m, const RuntimeLib &rt, std::string &err) {
  auto rtModOr = getLazyBitcodeModule(rt.bitcode->getMemBufferRef(), m.getContext());
  if (!rtModOr) {
    err = "runtime bitcode: " + toString(rtModOr.takeError());
    return false;
  }
  std::unique_ptr<Module> rtMod = std::move(*rtModOr);
  rtMod->setTargetTriple(m.getTargetTriple());
  rtMod->setDataLayout(m.getDataLayout());
  // The module keeps only its own top-level asm: the runtime's comes from
  // the runtime archive on every target (wasm: the __c_longjmp tag; the
  // native rtcore.bc has none). Appended to every module it would be a
  // duplicate symbol.
  std::string asmBefore = m.getModuleInlineAsm();
  if (Linker::linkModules(m, std::move(rtMod), Linker::Flags::LinkOnlyNeeded)) {
    err = "linking runtime bitcode failed";
    return false;
  }
  m.setModuleInlineAsm(asmBefore);
  for (Function &f : m)
    if (!f.isDeclaration() && rt.importable.contains(f.getName()))
      f.setLinkage(GlobalValue::AvailableExternallyLinkage);
  return true;
}

const RuntimeLib *LazyRuntimeLib::get(std::string &err) const {
  std::call_once(once, [&] { ok = prepareRuntimeBitcode(path, lib, error); });
  if (!ok)
    err = error;
  return ok ? &lib : nullptr;
}

const std::string &LazyRuntimeLib::fileHash() const {
  std::call_once(hashOnce, [&] {
    if (auto buf = MemoryBuffer::getFile(path)) {
      XXH128_hash_t h = xxh3_128bits(arrayRefFromStringRef((*buf)->getBuffer()));
      raw_string_ostream os(hash);
      os << format_hex_no_prefix(h.high64, 16) << format_hex_no_prefix(h.low64, 16);
    } else {
      hash = "missing:" + path;
    }
  });
  return hash;
}

} // namespace marmot
